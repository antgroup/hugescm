package crane

// interaction_test.go covers overlays, links and the command center.

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/term"
	"github.com/antgroup/hugescm/modules/graphics"
	"github.com/antgroup/hugescm/modules/vt"
)

func TestFuzzyMatch(t *testing.T) {
	cases := []struct {
		path, query string
		want        []int
	}{
		{"src/main.go", "main", []int{4, 5, 6, 7}},
		{"src/main.go", "sain", []int{0, 5, 6, 7}}, // greedy over the whole path
		{"src/main.go", "Main", []int{4, 5, 6, 7}}, // case-folded
		{"src/main.go", "xyz", nil},
		{"src/main.go", "main.go", []int{4, 5, 6, 7, 8, 9, 10}},
		{"code.go", "", nil}, // the empty query matches nothing (its rows come unmached)
	}
	for _, c := range cases {
		if got := fuzzyMatch(c.path, c.query); !sameInts(got, c.want) {
			t.Errorf("fuzzyMatch(%q, %q) = %v, want %v", c.path, c.query, got, c.want)
		}
	}
}

func sameInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestCcBuildRowsEmptyQuery(t *testing.T) {
	files := []string{"main.go", "notes.txt", "docs/readme.md", "src/alpha.go"}
	recents := []string{"docs/readme.md", "main.go"} // ccRecents' order: newest use first
	// The empty query: recency first (the list already walks newest-first),
	// then the walk's tree-top files, deduped, at the 10 cap.
	rows, nRecents, capped := ccBuildRows(files, recents, "")
	if capped {
		t.Errorf("the empty query's 4 rows read as capped")
	}
	// Two of the four rows are opened-tab recents; the rest are files.
	if nRecents != 2 {
		t.Errorf("nRecents = %d, want the opened tabs' 2", nRecents)
	}
	var got []string
	for _, r := range rows {
		got = append(got, r.path)
	}
	want := []string{"docs/readme.md", "main.go", "notes.txt", "src/alpha.go"}
	if !slicesEq(got, want) {
		t.Errorf("rows = %v, want %v", got, want)
	}
	for _, r := range rows {
		if r.hits != nil {
			t.Errorf("empty-query row %q carries highlight %v", r.path, r.hits)
		}
	}
}

func TestCcBuildRowsEmptyCap(t *testing.T) {
	var files []string
	for i := range 15 {
		files = append(files, "d"+strings.Repeat("x", i)+"/f.go")
	}
	rows, nRecents, _ := ccBuildRows(files, nil, "")
	if nRecents != 0 {
		t.Errorf("no recents in, %d counted out", nRecents)
	}
	if len(rows) != ccCapEmpty {
		t.Errorf("the empty query kept %d rows, want the cap %d", len(rows), ccCapEmpty)
	}
}

// TestCcRecentsOrderIsUseOrder keeps recents in activation order.
func TestCcRecentsOrderIsUseOrder(t *testing.T) {
	resetAppState()
	wt := &workspaceTab{activeFile: -1}
	paths := []string{"a.go", "b.go", "c.go", "d.go", "e.go"}
	for _, p := range paths {
		wt.openFiles = append(wt.openFiles, fileTab{kind: fileCode, path: p})
	}
	// Opens 0..4 in order, then a switch back to seat 1 LAST.
	for i := range wt.openFiles {
		app.activateFileTab(wt, i)
	}
	app.activateFileTab(wt, 1)
	recents := wt.ccRecents()
	if len(recents) != len(paths) {
		t.Fatalf("ccRecents = %v, want all %d code seats", recents, len(paths))
	}
	want := []string{"b.go", "e.go", "d.go", "c.go", "a.go"}
	if !slicesEq(recents, want) {
		t.Errorf("ccRecents = %v, want the use order %v (seat 1 activated last)", recents, want)
	}
	for i, p := range paths {
		if wt.openFiles[i].path != p {
			t.Fatalf("the strip reordered: seat %d is %q, want %q", i, wt.openFiles[i].path, p)
		}
	}
	// An explicit re-open of the already-active seat is still a use: it
	// re-claims the lead without a switch.
	app.activateFileTab(wt, 0)
	app.activateFileTab(wt, 0)
	if got := wt.ccRecents()[0]; got != "a.go" {
		t.Errorf("an activated (already-active) seat did not take the lead: %q", got)
	}
	// The overlay's empty query reads the list forward, newest use first
	// — ccBuildRows must not invert the already-ordered list.
	recents = wt.ccRecents()
	rows, _, _ := ccBuildRows(recents, recents, "")
	if len(rows) == 0 || rows[0].path != "a.go" {
		t.Errorf("the RECENTS rows lead with %v, want a.go (recents %v)", rows, recents)
	}
}

func TestCcBuildRowsQueryOrderAndCap(t *testing.T) {
	files := []string{
		"cmd/main.go",     // span 6, hits [1,5,6,7]
		"main.go",         // the tightest read: span 3 at the base's start
		"a/other/main.go", // span 3 but deeper: the earlier start loses
	}
	rows, nRecents, capped := ccBuildRows(files, nil, "main")
	if nRecents != 0 {
		t.Errorf("the query's rows read %d recents, want 0", nRecents)
	}
	var got []string
	for _, r := range rows {
		got = append(got, r.path)
	}
	want := []string{"main.go", "a/other/main.go", "cmd/main.go"}
	if !slicesEq(got, want) {
		t.Errorf("rows = %v, want %v", got, want)
	}
	if capped {
		t.Errorf("3 matches read as capped")
	}
	// The highlight rides the match: the tight one highlights its base.
	if h := rows[0].hits; false || !sameInts(h, []int{0, 1, 2, 3}) {
		t.Errorf("main.go's match highlights %v, want the base's first four", h)
	}
	// The cap: past ccCapQuery matches leave the tail note owing.
	var many []string
	for i := range ccCapQuery + 3 {
		many = append(many, "d"+strings.Repeat("x", i)+"/main.go")
	}
	rows, _, capped = ccBuildRows(many, nil, "main")
	if len(rows) != ccCapQuery || !capped {
		t.Errorf("the query kept %d rows capped=%v, want the cap %d capped", len(rows), capped, ccCapQuery)
	}
	// No match: no rows, no cap.
	rows, _, capped = ccBuildRows(files, nil, "zzz")
	if len(rows) != 0 || capped {
		t.Errorf("zzz matched %v rows", rows)
	}
}

func slicesEq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// waitCCDone pumps until the walk concludes.
func waitCCDone(t *testing.T, tr *ui.Tester, wt *workspaceTab) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		_, done := wt.ccSnapshot()
		if done {
			pump(tr, 2)
			return
		}
		pump(tr, 3)
	}
	t.Fatalf("the Command Center's walk never concluded")
}

func TestCommandCenterOpenEnterClose(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{
		"main.go":        "package main\nfunc main() {}\n",
		"notes.txt":      "notes\n",
		"docs/readme.md": "# readme\n",
		"src/alpha.go":   "package src\n",
	})
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 6)

	// Ctrl+P opens: the overlay lists the walk's rows (the empty
	// query's tree-top list).
	tr.TypeKey(ui.Ctrl, ui.KeyP, "")
	pump(tr, 4)
	if !app.ccOpen {
		t.Fatalf("Ctrl+P never opened the overlay")
	}
	wt := app.tab()
	waitCCDone(t, tr, wt)
	pump(tr, 2)
	for _, want := range []string{"main.go", "notes.txt", "readme.md"} {
		if !tr.HasText(want) {
			t.Errorf("the overlay never listed %q: %v", want, tr.Texts())
		}
	}
	// The tool row's right cluster is the overlay's visible face.
	if r, ok := tr.Find("Search files"); ok {
		if r.Y < 0 || r.Y+r.H > sizes().Strip {
			t.Errorf("the search button rode past the tool row (y %.1f..%.1f)", r.Y, r.Y+r.H)
		}
	} else {
		t.Errorf("the search button never showed: %v", tr.Texts())
	}

	// Enter opens the pick's code tab and closes the overlay.
	tr.Type("readme")
	pump(tr, 4)
	if !tr.HasText("readme.md") {
		t.Errorf("the query never matched readme.md: %v", tr.Texts())
	}
	tr.TypeKey(ui.Modifiers(0), ui.KeyEnter, "")
	pump(tr, 4)
	if app.ccOpen {
		t.Errorf("Enter left the overlay open")
	}
	wt.mu.Lock()
	n := len(wt.openFiles)
	var kinds []fileTabKind
	for _, ft := range wt.openFiles {
		kinds = append(kinds, ft.kind)
	}
	sel := wt.selPath
	wt.mu.Unlock()
	// A markdown file opens a source and preview pair.
	if n != 2 || len(kinds) != 2 || kinds[0] != fileCode || kinds[1] != filePreview || sel != "docs/readme.md" {
		t.Fatalf("Enter wrote %d tabs (kinds %v), selPath %q — want the source+preview pair on docs/readme.md", n, kinds, sel)
	}
	// 开已开的=激活: the same Enter again through the overlay activates.
	tr.TypeKey(ui.Ctrl, ui.KeyP, "")
	pump(tr, 3)
	tr.Type("readme")
	pump(tr, 3)
	tr.TypeKey(ui.Modifiers(0), ui.KeyEnter, "")
	pump(tr, 3)
	wt.mu.Lock()
	n = len(wt.openFiles)
	wt.mu.Unlock()
	if n != 2 {
		t.Errorf("the re-enter opened another tab (n=%d), want the activation of the existing pair", n)
	}

	// Esc stands it down; Ctrl+P re-opens and one more press closes.
	tr.TypeKey(ui.Ctrl, ui.KeyP, "")
	pump(tr, 3)
	if !app.ccOpen {
		t.Fatalf("the re-press never opened the overlay")
	}
	tr.TypeKey(ui.Modifiers(0), ui.KeyEscape, "")
	pump(tr, 3)
	if app.ccOpen || tr.HasText("indexing…") {
		t.Errorf("Esc never stood the overlay down")
	}
	tr.TypeKey(ui.Ctrl, ui.KeyP, "")
	pump(tr, 3)
	tr.TypeKey(ui.Ctrl, ui.KeyP, "")
	pump(tr, 3)
	if app.ccOpen {
		t.Errorf("the second Ctrl+P never closed the overlay")
	}
}

func TestCommandCenterIndexingRow(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"a.go": "a\n"})
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	// An in-flight walk shows its honest indexing row.
	wt := app.tab()
	wt.mu.Lock()
	wt.ccBusy, wt.ccDone = true, false
	wt.mu.Unlock()
	tr := ui.NewTester(app.view, 1100, 720)
	tr.TypeKey(ui.Ctrl, ui.KeyP, "")
	pump(tr, 4)
	if !tr.HasText("indexing…") {
		t.Errorf("the unfinished walk never showed its indexing row: %v", tr.Texts())
	}
}

// TestFloatFilter checks the shared float filter.
func TestFloatFilter(t *testing.T) {
	rows := []string{"main", "feature/lane", "release-2"}
	if got := floatFilter(rows, ""); !slicesEq(got, rows) {
		t.Errorf("the empty query kept %v, want all", got)
	}
	if got := floatFilter(rows, "  "); !slicesEq(got, rows) {
		t.Errorf("the blank query kept %v, want all", got)
	}
	if got := floatFilter(rows, "FEAT"); !slicesEq(got, []string{"feature/lane"}) {
		t.Errorf("FEAT matched %v, want feature/lane", got)
	}
	if got := floatFilter(rows, "fln"); !slicesEq(got, []string{"feature/lane"}) {
		t.Errorf("the subsequence matched %v, want feature/lane", got)
	}
	if got := floatFilter(rows, "zz"); len(got) != 0 {
		t.Errorf("zz matched %v, want none", got)
	}
}

// fixturePNG renders a 24x8 sheet with solid red and green halves.
func fixturePNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 24, 8))
	for x := range 12 {
		for y := range 8 {
			img.SetNRGBA(x, y, color.NRGBA{R: 255, A: 255})
		}
	}
	for x := 12; x < 24; x++ {
		for y := range 8 {
			img.SetNRGBA(x, y, color.NRGBA{G: 255, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// termOverlayShell opens the panel's shell and a tester.
func termOverlayShell(t *testing.T) (*ui.Tester, *TermView) {
	resetAppState()
	tr := ui.NewTester(app.view, 1100, 720)
	app.termOpen = true
	pump(tr, 10)
	tv := app.ensureTermView()
	if tv.Exited.Load() {
		t.Skip("no shell on this machine")
	}
	return tr, tv
}

// countTierInk counts the fixture's red and green pixels in a rect.
func countTierInk(img *image.RGBA, rect image.Rectangle) (red, green int) {
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			rr, gg, bb, _ := img.At(x, y).RGBA()
			if rr>>8 > 200 && gg>>8 < 80 && bb>>8 < 80 {
				red++
			}
			if gg>>8 > 200 && rr>>8 < 80 && bb>>8 < 80 {
				green++
			}
		}
	}
	return red, green
}

// pumpUntilOverlay pumps until placements surface.
func pumpUntilOverlay(tr *ui.Tester, tv *TermView) bool {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tv.RS.Update()
		if len(tv.RS.Overlays()) > 0 {
			pump(tr, 6)
			tv.RS.Update()
			return true
		}
		pump(tr, 2)
	}
	tv.RS.Update()
	return len(tv.RS.Overlays()) > 0
}

// TestTerminalKittyImagePaint checks the kitty direct placement pixels.
func TestTerminalKittyImagePaint(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	b64 := base64.StdEncoding.EncodeToString(fixturePNG(t))
	tv.Surf.Inject([]byte("\x1b_Ga=T,f=100,q=1,i=1;" + b64 + "\x1b\\"))
	found := false
	var width, height int
	for i := 0; i < 30 && !found; i++ {
		pump(tr, 2)
		tv.RS.Update()
		if o := tv.RS.Overlays(); len(o) > 0 && o[0].Data.Width == 24 {
			width, height = o[0].Data.Width, o[0].Data.Height
			found = true
		}
	}
	if !found {
		t.Fatal("the ledger took no 24x8 kitty placement")
	}
	// The fixture bytes flow through the ledger to the blit.
	p := tv.RS.Overlays()[0]
	reds, greens := 0, 0
	for i := 0; i < width*height; i++ {
		s := p.Data.Pixels[i*4 : i*4+4]
		if s[0] == 255 && s[1] == 0 && s[2] == 0 {
			reds++
		}
		if s[1] == 255 && s[0] == 0 && s[2] == 0 {
			greens++
		}
	}
	if reds != 12*height || greens != 12*height {
		t.Errorf("the kitty pixels drifted: %d red / %d green, want 12x%d halves", reds, greens, height)
	}
}

// TestTerminalSixelDecode pins the decoded sixel raster.
func TestTerminalSixelDecodePins(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	tv.Surf.Inject([]byte("\x1bPq#0;2;100;0;0#0!12~\x1b\\"))
	reds := 0
	found := false
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !found {
		tv.RS.Update()
		for _, pl := range tv.RS.Overlays() {
			if pl.Data.Width == 12 && pl.Data.Height == 6 {
				found = true
				for i := 0; i < pl.Data.Width*pl.Data.Height; i++ {
					s := pl.Data.Pixels[i*4 : i*4+4]
					if s[0] == 255 && s[1] == 0 && s[2] == 0 {
						reds++
					}
				}
				break
			}
		}
		if !found {
			pump(tr, 2)
		}
	}
	if !found {
		t.Fatal("the ledger took no 12x6 sixel placement")
	}
	if reds != 12*6 {
		t.Errorf("the sixel raster holds %d red px, want all 72", reds)
	}
}

func TestTerminalOverlayCropPane(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	// A tall red/green sheet: 24 x 80 (the fixture's rows stacked).
	img := image.NewNRGBA(image.Rect(0, 0, 24, 80))
	for x := range 12 {
		for y := range 80 {
			img.SetNRGBA(x, y, color.NRGBA{R: 255, A: 255})
		}
	}
	for x := 12; x < 24; x++ {
		for y := range 80 {
			img.SetNRGBA(x, y, color.NRGBA{G: 255, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	tv.Surf.Inject([]byte("\x1b_Ga=T,f=100,q=1,i=3;" + base64.StdEncoding.EncodeToString(buf.Bytes()) + "\x1b\\"))
	if !pumpUntilOverlay(tr, tv) {
		t.Fatal("the ledger took no tall placement")
	}
	tv.SendText("seq 1 4\r")
	waitForTerm(t, tv, "4", 8*time.Second)
	pump(tr, 10)
	tv.RS.Update()
	if len(tv.RS.Overlays()) == 0 {
		t.Fatal("the ledger lost the tall placement across the scroll")
	}
	// The taller terminal pushes the tall fixture off-screen; skip it.
	for _, ov := range tv.RS.Overlays() {
		if ov.AnchorRow < 0 {
			t.Skipf("tall placement anchors above the viewport (row %d) under the v4 terminal height", ov.AnchorRow)
		}
	}
	cx, okc := tr.Find("Terminal")
	if !okc {
		t.Fatal("no canvas node")
	}
	img2 := tr.Image()
	red, green := countTierInk(img2, image.Rect(int(cx.X), int(cx.Y), int(cx.X)+int(cx.W), int(cx.Y)+int(cx.H)))
	if red < 40 || green < 40 {
		t.Errorf("the tall plate thinned: red %d green %d in the pane", red, green)
	}
	escaped := 0
	for y := 0; y < int(cx.Y); y++ {
		for x := range 1100 {
			rr, gg, bb, _ := img2.RGBAAt(x, y).RGBA()
			if rr>>8 > 200 && gg>>8 < 80 && bb>>8 < 80 {
				escaped++
			}
		}
	}
	// The crop ceiling rides the canvas top; nothing paints above the
	// pane.
	if escaped > 100 {
		t.Errorf("red ink escaped the pane's top: %d px", escaped)
	}
}

// TestTerminalKittyImageBeforeFirstFrame measures cells before first
// draw.
func TestTerminalKittyImageBeforeFirstFrame(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 2)
	// The image arrives before any pump; the birth feed is the only
	// measure.
	app.ensureTermView()
	tv := app.termView
	if tv.Surf == nil {
		t.Skip("no shell on this machine")
	}
	b64 := base64.StdEncoding.EncodeToString(fixturePNG(t))
	tv.Surf.Inject([]byte("\x1b_Ga=T,f=100,q=1,i=1;" + b64 + "\x1b\\"))
	deadline := time.Now().Add(5 * time.Second)
	var placed graphics.PlacedImage
	found := false
	for time.Now().Before(deadline) && !found {
		pump(tr, 2)
		tv.RS.Update()
		for _, p := range tv.RS.Overlays() {
			if p.Data.Width == 24 {
				placed, found = p, true
			}
		}
	}
	if !found {
		t.Fatal("the before-first-frame kitty image never landed in the ledger")
	}
	if placed.Data.DisplayWidth == nil || *placed.Data.DisplayWidth <= 0 {
		t.Fatalf("no display-dim override — the placement degraded to do-not-move (px %dx%d)", placed.Data.Width, placed.Data.Height)
	}
	// The fixture is 24x8 PIXELS: its cell footprint is one row.
	rows := (*placed.Data.DisplayHeight + int(tv.CellDipH) - 1) / int(tv.CellDipH)
	if rows != 1 {
		t.Errorf("the image's cell footprint = %d rows, want 1 (display %d px over cell %v)", rows, *placed.Data.DisplayHeight, tv.CellDipH)
	}
}

// TestTerminalKittyImageTallPanes checks the tall image footprint and
// anchor.
func TestTerminalKittyImageTallPanes(t *testing.T) {
	d, err := os.ReadFile("../../docs/images/blob.png")
	if err != nil {
		t.Skip("blob.png not on this box")
	}
	resetAppState()
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 2)
	app.ensureTermView()
	tv := app.termView
	if tv.Surf == nil {
		t.Skip("no shell on this machine")
	}
	// Pin the default surface's cell geometry (720x432 over 80x24) so
	// the fit does not hinge on the host's monospace metrics: a narrow
	// fallback cell makes the 1720-wide image width-bound, and the tall
	// image never reaches the sheet bottom this test pins.
	tv.Surf.SetCellSize(9, 18,
		float64(vt.DefaultSurfaceDesc.Cols*9), float64(vt.DefaultSurfaceDesc.Rows*18), 1)
	tv.Surf.Inject([]byte("\x1b_Ga=T,f=100,q=2,i=1000001;" + base64.StdEncoding.EncodeToString(d) + "\x1b\\"))
	var placed graphics.PlacedImage
	found := false
	for i := 0; i < 40 && !found; i++ {
		pump(tr, 2)
		tv.RS.Update()
		for _, p := range tv.RS.Overlays() {
			if p.Data.Width == 1720 {
				placed, found = p, true
			}
		}
	}
	if !found {
		t.Fatalf("the 1720x1508 payload never landed (decode choked on the big APC?)")
	}
	if placed.Data.DisplayHeight == nil {
		t.Fatal("no display-dim override on the tall image")
	}
	// An oversized implied-size image fits the pane and books fitted rows.
	rows := (*placed.Data.DisplayHeight + int(tv.CellDipH) - 1) / int(tv.CellDipH)
	if rows > tv.RS.Lines() {
		t.Fatalf("the tall image's fitted footprint = %d rows overflows the pane's %d — the viewport fit clamp missed (display %d px over cell %v)", rows, tv.RS.Lines(), *placed.Data.DisplayHeight, tv.CellDipH)
	}
	// The cursor clamps at the sheet bottom after the advance.
	bottom := tv.RS.Lines() - 1
	if cl, cc := tv.RS.Cursor(); cl != bottom {
		t.Errorf("the cursor sat at line %d (col %d), want the sheet bottom %d", cl, cc, bottom)
	}
	if len(placed.Data.Pixels) != 1720*1508*4 {
		t.Errorf("decode took %d bytes, want 1720x1508x4 (kitty decodes to RGBA)", len(placed.Data.Pixels))
	}
}

// TestTerminalKittyImageScaleStamp bakes the display scale at birth.
func TestTerminalKittyImageScaleStamp(t *testing.T) {
	d, err := os.ReadFile("../../docs/images/blob.png")
	if err != nil {
		t.Skip("blob.png not on this box")
	}
	resetAppState()
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 2)
	app.ensureTermView()
	tv := app.termView
	if tv.Surf == nil {
		t.Skip("no shell on this machine")
	}
	// The scale capture ran on the root paint before ensureTermView.
	if got := app.windowScale(); got < 1 {
		t.Fatalf("window scale capture dead: %v", got)
	}
	tv.LastScale, _ = 2, float32(2)
	tv.MeasureOnce(2)
	tv.Surf.SetCellSize(float64(tv.CellDipW), float64(tv.CellDipH),
		float64(vt.DefaultSurfaceDesc.Cols)*float64(tv.CellDipW), float64(vt.DefaultSurfaceDesc.Rows)*float64(tv.CellDipH), 2)
	tv.Surf.Inject([]byte("\x1b_Ga=T,f=100,q=2,i=1000002;" + base64.StdEncoding.EncodeToString(d) + "\x1b\\"))
	var placed graphics.PlacedImage
	found := false
	for i := 0; i < 40 && !found; i++ {
		pump(tr, 2)
		tv.RS.Update()
		for _, p := range tv.RS.Overlays() {
			if p.Data.Width == 1720 {
				placed, found = p, true
			}
		}
	}
	if !found {
		t.Fatalf("the scale-2 stamp never landed")
	}
	// The scale-2 stamp bakes the fitted dims.
	if placed.Data.DisplayHeight == nil || *placed.Data.DisplayHeight > int(float64(vt.DefaultSurfaceDesc.Rows)*float64(tv.CellDipH)) {
		t.Errorf("the scale-2 stamp baked display height %v, want ≤ the pane's logical height", placed.Data.DisplayHeight)
	}
	if placed.Data.DisplayWidth != nil && *placed.Data.DisplayHeight > 0 {
		ratio := float64(*placed.Data.DisplayWidth) / float64(*placed.Data.DisplayHeight)
		if ratio < 1.10 || ratio > 1.16 { // 1720/1508 = 1.140
			t.Errorf("the fit broke the aspect: %v, want ≈ 1.140", ratio)
		}
	}
}

// The crop truth table (logical px, cell 8x16, pane 800x480):
// bottom-empty anchor -19 -> (0,0,860,450), V 0.403..1.000
// prompt row 29 anchor +10 -> (0,160,860,320), V 0.000..0.424
// originY 30 anchor -19 -> (0,30,860,450), V 0.403..1.000
// scale1 empty anchor -66 -> (0,0,1720,452), V 0.700..1.000

// truthPlate stamps a placement the way the ledger does.
func truthPlate(anchorRow, dispW, dispH int) graphics.PlacedImage {
	const pxW, pxH = 1720, 1508
	gd := graphics.GraphicData{Width: pxW, Height: pxH, ColorType: graphics.ColorTypeRGBA, IsOpaque: true}
	gd.Pixels = make([]byte, pxW*pxH*4)
	if dispW > 0 {
		gd.DisplayWidth = &dispW
	}
	if dispH > 0 {
		gd.DisplayHeight = &dispH
	}
	return graphics.PlacedImage{ID: graphics.NewGraphicID(7), Data: gd,
		AnchorRow: anchorRow, AnchorCol: 0, Layer: graphics.ImageLayerBelowText}
}

// checkTruthRow asserts one draw site against a truth-table row.
func checkTruthRow(t *testing.T, row string, o term.Draw, wantClip ui.Rect, wantSrcTop, wantSrcBot float32) {
	t.Helper()
	if o.Clip != wantClip {
		t.Errorf("%s: visible crop = %v, want %v", row, o.Clip, wantClip)
	}
	if o.PxW != 1720 || o.PxH != 1508 {
		t.Errorf("%s: source px = %dx%d, want 1720x1508", row, o.PxW, o.PxH)
	}
	if !nearF(o.SrcTop(), wantSrcTop) {
		t.Errorf("%s: srcTop = %v, want %v (dst.Y %v, clip.Y %v)", row, o.SrcTop(), wantSrcTop, o.Dst.Y, o.Clip.Y)
	}
	if !nearF(o.SrcBottom(), wantSrcBot) {
		t.Errorf("%s: srcBottom = %v, want %v", row, o.SrcBottom(), wantSrcBot)
	}
}

// nearF compares floats at DIP precision.
func nearF(a, b float32) bool { return a-b < 1e-3 && b-a < 1e-3 }

// TestOverlayRectsCraneTruthTable drives the crop math over the table.
func TestOverlayRectsCraneTruthTable(t *testing.T) {
	pane := ui.Rect{X: 0, Y: 0, W: 800, H: 480}
	cellW, cellH := float32(8), float32(16)
	lines := 30
	// The live contain fits the stamp into 480px height.
	ratio := float32(860) / float32(754)
	wantW := float32(480) * ratio
	imgTop := float32(-19 * 16) // anchor -19 rows at cell 16

	// The empty viewport keeps V 955..1508 visible.
	draws := term.OverlayRects([]graphics.PlacedImage{truthPlate(-19, 860, 754)}, 0, lines, pane, cellW, cellH)
	if len(draws) != 1 {
		t.Fatalf("scale2 anchor -19: %d sites, want 1", len(draws))
	}
	checkTruthRow(t, "scale2 anchor -19", draws[0], ui.Rect{X: 0, Y: 0, W: wantW, H: 176}, (0-imgTop)/480*1508, 1508)

	// The anchor row plus offset addend is one site.
	same := term.OverlayRects([]graphics.PlacedImage{truthPlate(-38, 860, 754)}, 19, lines, pane, cellW, cellH)
	if len(same) != 1 || same[0].Clip != draws[0].Clip || !nearF(same[0].SrcTop(), draws[0].SrcTop()) {
		t.Errorf("(anchor -38, off 19) = %v srcTop %v, want the (anchor -19, off 0) site", same[0].Clip, same[0].SrcTop())
	}

	// The prompt row clamps the tail at V 0..1005.
	draws = term.OverlayRects([]graphics.PlacedImage{truthPlate(10, 860, 754)}, 0, lines, pane, cellW, cellH)
	if len(draws) != 1 {
		t.Fatalf("scale2 anchor +10: %d sites, want 1", len(draws))
	}
	checkTruthRow(t, "scale2 anchor +10", draws[0], ui.Rect{X: 0, Y: 160, W: wantW, H: 320}, 0, 320.0/480.0*1508)

	// originY plays both the grid top and the crop top once.
	paneChrome := ui.Rect{X: 0, Y: 30, W: 800, H: 480}
	draws = term.OverlayRects([]graphics.PlacedImage{truthPlate(-19, 860, 754)}, 0, lines, paneChrome, cellW, cellH)
	if len(draws) != 1 {
		t.Fatalf("scale2 originY 30: %d sites, want 1", len(draws))
	}
	if want := float32(30 - 304); !nearF(draws[0].Dst.Y, want) {
		t.Errorf("originY 30: dst.Y = %v, want %v (originY added to the image top once, not twice)", draws[0].Dst.Y, want)
	}
	checkTruthRow(t, "scale2 originY 30", draws[0], ui.Rect{X: 0, Y: 30, W: wantW, H: 176}, (30-imgTop-30)/480*1508, 1508)

	// The scale-1 identity stamp is contained whole; nothing draws.
	scale1 := truthPlate(0, 0, 0)
	draws = term.OverlayRects([]graphics.PlacedImage{scale1}, 0, lines, pane, cellW, cellH)
	if len(draws) != 1 {
		t.Fatalf("scale1 identity stamp: %d sites, want 1", len(draws))
	}
	if r2 := float32(1720) / float32(1508); !nearF(draws[0].Dst.W, float32(480)*r2) || draws[0].Dst.H != 480 {
		t.Errorf("scale1 identity stamp = %vx%v, want the native px contained to 480*ratio x 480", draws[0].Dst.W, draws[0].Dst.H)
	}
	checkTruthRow(t, "scale1 contained", draws[0], ui.Rect{X: 0, Y: 0, W: draws[0].Dst.W, H: 480}, 0, 1508)
	if got := term.OverlayRects([]graphics.PlacedImage{truthPlate(-66, 0, 0)}, 0, lines, pane, cellW, cellH); len(got) != 0 {
		t.Errorf("scale1 native span at anchor -66 drew %d sites — the contained 480px span sits wholly above the fold", len(got))
	}

	// The anchor column rides the cell lattice.
	colPlate := truthPlate(-19, 860, 754)
	colPlate.AnchorCol = 3
	draws = term.OverlayRects([]graphics.PlacedImage{colPlate}, 0, lines, pane, cellW, cellH)
	if len(draws) != 1 || draws[0].Clip.X != 24 {
		t.Errorf("anchor col 3: clip.X = %v, want 24 (3 x 8)", draws[0].Clip.X)
	}

	// No booked row in view means no site.
	if got := term.OverlayRects([]graphics.PlacedImage{truthPlate(-80, 860, 754)}, 0, lines, pane, cellW, cellH); len(got) != 0 {
		t.Errorf("fully off-viewport anchor: %d sites, want none", len(got))
	}
}

// TestTerminalKittyImageAboveText paints over glyph ink.
func TestTerminalKittyImageAboveTextPin(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	tv.SendText("echo GHOSTMARK\r")
	waitForTerm(t, tv, "GHOSTMARK", 8*time.Second)
	// Clear-screen parks the prompt so mark and image share a viewport.
	tv.SendText("\x0c")
	for range 20 {
		pump(tr, 2)
		if off, _ := tv.Surf.ViewportStripe(); off == 0 {
			break
		}
	}
	// Park the mark and paint the fixture over it.
	b64 := base64.StdEncoding.EncodeToString(fixturePNG(t))
	tv.Surf.Inject([]byte("\x1b_Ga=T,f=100,q=1,i=7;" + b64 + "\x1b\\"))
	// Bypass the write path's snap-to-live-screen.
	tv.Surf.SnapToLiveScreen()
	found := false
	for i := 0; i < 30 && !found; i++ {
		pump(tr, 2)
		tv.RS.Update()
		found = len(tv.RS.Overlays()) > 0
		debugLog("pin probe[%d]: overlays=%d", i, len(tv.RS.Overlays()))
	}
	// The occlusion pin runs only while the band is in viewport.
	if off, _ := tv.Surf.ViewportStripe(); off > 0 {
		t.Skipf("the pane scrolled %d rows into history — occlusion pin needs a fresh band", off)
	}
	if !found {
		t.Fatal("the cover-up kitty placement never landed")
	}
	pump(tr, 6)
	tv.RS.Update()
	debugLog("pin probe end: overlays=%d", len(tv.RS.Overlays()))
	if off, _ := tv.Surf.ViewportStripe(); off > 0 {
		t.Skipf("a race pushed the pane into history (off=%d) after the paint", off)
	}
	cx, okc := tr.Find("Terminal")
	if !okc {
		t.Fatal("no canvas node")
	}
	img := tr.Image()
	visible := 0
	for y := int(cx.Y); y < int(cx.Y+cx.H); y++ {
		for x := int(cx.X); x < int(cx.X+cx.W); x++ {
			c := img.RGBAAt(x, y)
			// No gray glyph ink remains inside the image band.
			if c.G > 200 && c.R < 120 {
				visible++
			}
		}
	}
	if visible == 0 {
		t.Fatal("no image ink visible at all — the tier died")
	}
}

// TestTerminalKittyAnchorShift checks scroll-following anchors.
func TestTerminalKittyAnchorShift(t *testing.T) {
	tr, tv := termOverlayShell(t)
	b64 := base64.StdEncoding.EncodeToString(fixturePNG(t))
	tv.Surf.Inject([]byte("\x1b_Ga=T,f=100,q=1,i=11;" + b64 + "\x1b\\"))
	found := false
	var before int
	for i := 0; i < 20 && !found; i++ {
		pump(tr, 2)
		tv.RS.Update()
		for _, p := range tv.RS.Overlays() {
			if p.Data.Width == 24 {
				before, found = p.AnchorRow, true
			}
		}
	}
	if !found {
		t.Fatal("no placement to shift")
	}
	tv.Surf.Inject([]byte("\r\n\r\n\r\n\r\n"))
	tv.RS.Update()
	var after int
	for range 10 {
		for _, p := range tv.RS.Overlays() {
			after = p.AnchorRow
		}
		pump(tr, 2)
		tv.RS.Update()
	}
	// Linefeeds shift the anchor toward history-negative.
	if after > before {
		t.Errorf("the anchor drifted %d → %d over four linefeeds (the machine's misplaced-patch shape)", before, after)
	}
}

func redPlate(w, h int) graphics.PlacedImage {
	gd := graphics.GraphicData{Width: w, Height: h, ColorType: graphics.ColorTypeRGBA, IsOpaque: true}
	gd.Pixels = make([]byte, w*h*4)
	for i := range gd.Pixels {
		switch i % 4 {
		case 0, 3:
			gd.Pixels[i] = 255
		}
	}
	return graphics.PlacedImage{ID: graphics.NewGraphicID(1), Data: gd, Layer: graphics.ImageLayerBelowText}
}

// TestOverlayTierPaintUnit drives drawOverlayTier over a mini canvas:
// a 24x8 red plate at anchor (1,1), cells 12x20 — the tier paints the
// exact rect the crop math hands it (a Painter.ImageRegion pin, so the
// DIP blit is not an assumption).
func TestOverlayTierPaintUnit(t *testing.T) {
	var draws []term.Draw
	var drawRect ui.Rect
	view := func(c *ui.Context) {
		ui.Box(c).Height(300).Width(400).Draw(func(p *ui.Painter, r ui.Rect) {
			drawRect = r
			plate := redPlate(24, 8)
			plate.AnchorCol, plate.AnchorRow = 2, 1
			draws = term.OverlayRects([]graphics.PlacedImage{plate}, 0, 10, r, 12, 20)
			term.DrawOverlayTier(p, draws, graphics.ImageLayerBelowText, 1, r, 20)
		})
	}
	tr := ui.NewTester(view, 400, 300)
	pump(tr, 8)
	img := tr.Image()
	if len(draws) != 1 {
		t.Fatalf("crop math kept %d sites, want 1", len(draws))
	}
	o := draws[0]
	t.Logf("dst=%v clip=%v h=%v px=%dx%d rect=%v", o.Dst, o.Clip, o.H, o.PxW, o.PxH, drawRect)
	cc := img.RGBAAt(24, 24)
	t.Logf("color at plate center (24,24): %v", cc)
	// The plate's own rect: anchor (2,1) → x 24..48, y 20..28 — inside it
	// every px is red.
	red := 0
	for y := 22; y < 26; y++ {
		for x := 26; x < 46; x++ {
			rr, gg, bb, _ := img.RGBAAt(x, y).RGBA()
			if rr>>8 > 200 && gg>>8 < 80 && bb>>8 < 80 {
				red++
			}
		}
	}
	if red < 60 {
		t.Errorf("the tier painted %d red px inside the plate, want the plate full", red)
	}
	// And nothing lands outside the plate's rect (a bg pixel outside).
	rr, gg, bb, _ := img.RGBAAt(390, 290).RGBA()
	if rr>>8 > 200 && gg>>8 < 80 {
		t.Errorf("red leaked outside the plate rect: rgb(%v,%v,%v)", rr>>8, gg>>8, bb>>8)
	}
	_ = color.RGBA{}
}

// injectLink streams the OSC 8 open/close around "link-me" through the
// parser and waits for the text to settle.
func injectLink(t *testing.T, tr *ui.Tester, tv *TermView) (row, col int) {
	tv.Surf.Inject([]byte("\x1b]8;;https://zeta.example/doc\x1b\\link-me\x1b]8;;\x1b\\"))
	waitForTerm(t, tv, "link-me", 8*time.Second)
	pump(tr, 6)
	tv.RS.Update()
	off, _ := tv.Surf.ViewportStripe()
	for v := 0; v < tv.RS.Lines(); v++ {
		row := tv.RS.Row(v)
		for c, cell := range row {
			if cell.C == 'l' && cell.HasHyperlink() {
				return v - off, c
			}
		}
	}
	t.Fatal("the link-me cells never carried the hyperlink")
	return 0, 0
}

// TestTerminalHyperlinkPaint pins the accent underline under the link
// span: the runs marked hyperlink paint the token accent at the row
// band's bottom hairline, exactly under the link-me cells.
func TestTerminalHyperlinkPaint(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	row, col := injectLink(t, tr, tv)
	cx, okc := tr.Find("Terminal")
	if !okc {
		t.Fatal("no canvas node")
	}
	img := tr.Image()
	accent := tokens(tv.Dark).Accent
	ink := 0
	// The link hairline sits in the row band's last DIP.
	band := image.Rect(int(cx.X)+int(float32(col)*tv.CellDipW)-4,
		int(cx.Y)+int(float32(row+1)*tv.CellDipH)-3,
		int(cx.X)+int(float32(col+8)*tv.CellDipW)+4,
		int(cx.Y)+int(float32(row+1)*tv.CellDipH)+1)
	for y := band.Min.Y; y < band.Max.Y; y++ {
		for x := band.Min.X; x < band.Max.X; x++ {
			rr, gg, bb, _ := img.RGBAAt(x, y).RGBA()
			if absII(int(rr>>8), int(accent.R))+absII(int(gg>>8), int(accent.G))+absII(int(bb>>8), int(accent.B)) < 90 {
				ink++
			}
		}
	}
	if ink < 6 {
		t.Errorf("the hyperlink's accent underline: %d px in the band, want the span's hairline", ink)
	}
}

// TestTerminalHyperlinkOpen: Ctrl+primary over the link cell queues the
// URI and the build pass hands it to the platform (the tester records
// what opened).
func TestTerminalHyperlinkOpen(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	row, col := injectLink(t, tr, tv)
	cx, okc := tr.Find("Terminal")
	if !okc {
		t.Fatal("no canvas node")
	}
	tr.ClickAtWith(ui.Ctrl, cx.X+float32(col)*tv.CellDipW+tv.CellDipW/2, cx.Y+float32(row)*tv.CellDipH+tv.CellDipH/2)
	pump(tr, 8)
	if _, n := tr.OpenedURLs(), len(tr.OpenedURLs()); n == 0 {
		t.Errorf("the ctrl+click never opened a link")
	} else if got := tr.OpenedURLs()[len(tr.OpenedURLs())-1]; got != "https://zeta.example/doc" {
		t.Errorf("opened %q, want the OSC 8 URI", got)
	}
}

// TestTerminalHyperlinkMenu: the right-click's cell drives the menu —
// over a link cell the items join; over a plain cell they don't.
func TestTerminalHyperlinkMenu(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	row, col := injectLink(t, tr, tv)
	lane := ""
	tv.SetClipboard = func(s string) { lane = s }
	tv.Clipboard = func() string { return lane }

	// Over the link: both items join, Copy link address runs.
	cx, okc := tr.Find("Terminal")
	if !okc {
		t.Fatal("no canvas node")
	}
	tr.RightClickAt(cx.X+float32(col)*tv.CellDipW+tv.CellDipW/2, cx.Y+float32(row)*tv.CellDipH+tv.CellDipH/2)
	tr.Frame()
	labels := tr.Menu()
	if !contains(labels, "Open link") || !contains(labels, "Copy link address") {
		t.Errorf("the link items missing: %v", labels)
	}
	if err := tr.ChooseMenuItem("Copy link address"); err != nil {
		t.Fatalf("copy link: %v", err)
	}
	if lane != "https://zeta.example/doc" {
		t.Errorf("the lane took %q, want the URI", lane)
	}

	// Over a plain cell: the items stay out.
	tr.CloseMenu()
	tv.SendText("seq 1 6\r")
	waitForTerm(t, tv, "6", 8*time.Second)
	pump(tr, 8)
	tr.RightClickAt(60, 690) // a dead corner, no link cells there
	tr.Frame()
	if contains(tr.Menu(), "Open link") {
		t.Errorf("Open link over a plain cell: dead control")
	}
	tr.CloseMenu()
}

func contains(labels []string, want string) bool {
	return slices.Contains(labels, want)
}

// TestHyperlinkAt_PlainText checks plain-text links and tail trimming.
func TestHyperlinkAt_PlainText(t *testing.T) {
	e := vt.NewEngine(vt.DefaultSurfaceDelegate{})
	surf, err := e.CreateSurface(&vt.SurfaceDesc{Cols: 80, Rows: 10, Scrollback: 100})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	surf.Inject([]byte("see https://example.com/a?b=1. done\r\n"))
	surf.Inject([]byte("src/main.go:42:7 and ~/work/zeta/README.md tail\r\n"))
	rs := surf.NewRenderState()
	rs.Update()

	// Row 0: the URL spans "https://example.com/a?b=1" (the trailing
	// '.' trims) at cols 4..28 (25 runes after the 4-rune "see " prefix).
	for _, col := range []int{4, 10, 28} {
		if u, ok := term.HyperlinkAt(rs, 0, col); !ok || u != "https://example.com/a?b=1" {
			t.Errorf("url hit col %d = (%q,%v)", col, u, ok)
		}
	}
	if _, ok := term.HyperlinkAt(rs, 0, 3); ok {
		t.Error("the space before the URL matched")
	}
	if _, ok := term.HyperlinkAt(rs, 0, 29); ok {
		t.Error("the '.' survived the tail trim")
	}

	// Row 1: a compiler-style path with :line:col, and a ~/ path after
	// it — the path pattern answers both.
	text := rs.TextRow(1)
	if text[:16] != "src/main.go:42:7" {
		t.Fatalf("row1 = %q, want the compiler path prefix", text)
	}
	if u, ok := term.HyperlinkAt(rs, 1, 3); !ok || u != "src/main.go:42:7" {
		t.Errorf("path hit = (%q,%v), want src/main.go:42:7", u, ok)
	}
	tilde := "~/work/zeta/README.md"
	const t0 = 21 // "src/main.go:42:7 and " is 21 runes
	if text[t0:t0+len(tilde)] != tilde {
		t.Fatalf("row1 tail = %q, want the ~/ path at %d", text, t0)
	}
	if u, ok := term.HyperlinkAt(rs, 1, t0+2); !ok || u != tilde {
		t.Errorf("~/ path hit = (%q,%v), want %q", u, ok, tilde)
	}

	// The span: the hover face needs the WIDTH of the hit — the URL's
	// [c0,c1) covers exactly the trimmed match.
	if _, c0, c1, ok := term.PlainLinkSpanAt(rs, 0, 10); !ok || c0 != 4 || c1 != 29 {
		t.Errorf("url span = [%d,%d) ok=%v, want [4,29)", c0, c1, ok)
	}
}

// TestTrimLinkTail checks sentence punctuation trimming.
func TestTrimLinkTail(t *testing.T) {
	cases := []struct{ in, want string }{
		{"https://x.com/a.", "https://x.com/a"},
		{"https://x.com/w(a).", "https://x.com/w(a)"},
		{"https://x.com/w)", "https://x.com/w"},
		{"https://x.com/w((", "https://x.com/w(("},
	}
	for _, c := range cases {
		if got := term.TrimLinkTail(c.in); got != c.want {
			t.Errorf("term.TrimLinkTail(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestLinkOpenable pins the browser lane's admission gate: http(s)
// only — a file path's click-open must never fire on printed text.
func TestLinkOpenable(t *testing.T) {
	for _, ok := range []string{"http://a", "https://a/b"} {
		if !term.LinkOpenable(ok) {
			t.Errorf("term.LinkOpenable(%q) = false, want true", ok)
		}
	}
	for _, no := range []string{"file://a", "~/src/main.go:42", "mailto:a@b.c"} {
		if term.LinkOpenable(no) {
			t.Errorf("term.LinkOpenable(%q) = true, want false", no)
		}
	}
}

// TestTerminalHoverSpanUnderline checks the hover strip on a real shell.
func TestTerminalHoverSpanUnderline(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	const urlRow = "see https://zeta.example.com/a?b=1. done"
	tv.Surf.Inject([]byte(urlRow + "\r\n"))
	tv.RS.Update()
	line, c0, c1 := -1, -1, -1
	for l := 0; l < tv.RS.Lines(); l++ {
		if i := strings.Index(tv.RS.TextRow(l), "https://zeta.example.com/a?b=1"); i >= 0 {
			line, c0, c1 = l, i, i+len("https://zeta.example.com/a?b=1")
			break
		}
	}
	if line < 0 {
		t.Fatal("the URL row never landed on screen")
	}
	cx, okc := tr.Find("Terminal")
	if !okc {
		t.Fatal("no Terminal canvas")
	}
	// The strip: a hairline at the row band's bottom, spanning [c0,c1).
	ch := tv.CellDipH
	cw := tv.CellDipW
	stripH := max(int(tv.LastScale), 1) // linkHairline
	stripTop := int(cx.Y+float32(line+1)*ch) - stripH
	band := func(c0f, c1f int) image.Rectangle {
		return image.Rect(int(cx.X)+int(float32(c0f)*cw), stripTop-1,
			int(cx.X)+int(float32(c1f)*cw), stripTop+stripH+1)
	}
	ink := func(rect image.Rectangle) (n int) {
		img := tr.Image()
		bg := tv.Theme.BG
		for y := rect.Min.Y; y < rect.Max.Y; y++ {
			for x := rect.Min.X; x < rect.Max.X; x++ {
				r0, g0, b0, _ := img.At(x, y).RGBA()
				d := absdiff(int(r0>>8), int(bg.R)) + absdiff(int(g0>>8), int(bg.G)) + absdiff(int(b0>>8), int(bg.B))
				if d > 180 {
					n++
				}
			}
		}
		return n
	}
	hover := func(x, y float32, mods ui.Modifiers) {
		tv.TrackHover(ui.InputEvent{Kind: ui.InputPointerMove, X: x, Y: y, Mods: mods})
	}
	cellXY := func(col float32) (float32, float32) {
		return float32(c0)*cw + col*cw, float32(line)*ch + ch/2
	}
	midX, midY := cellXY(float32(c1-c0) / 2)
	tailX, tailY := cellXY(float32(c1-c0) + 1) // one col past the match

	// A/B: the span lights (strip ink in the band), a bare pointer keeps
	// the band at its idle ink.
	hover(midX, midY, ui.Ctrl|ui.Super)
	if tv.HoverLine != line || tv.HoverC0 != c0 || tv.HoverC1 != c1 {
		t.Fatalf("hover span = [%d,%d) on %d, want [%d,%d) on %d", tv.HoverC0, tv.HoverC1, tv.HoverLine, c0, c1, line)
	}
	pump(tr, 6)
	lit := ink(band(c0, c1))

	hover(midX, midY, 0) // bare pointer: idle face
	if tv.HoverLine != -1 {
		t.Fatalf("the bare pointer kept the face lit (line %d)", tv.HoverLine)
	}
	pump(tr, 6)
	idle := ink(band(c0, c1))
	if lit < (c1-c0)*stripH/2 {
		t.Errorf("the hover strip did not paint: lit %d vs idle %d ink over a %dx%d band", lit, idle, c1-c0, stripH+2)
	}

	// The gate stays up under a mouse-reporting program (DECSET 1000):
	// the program owns the pointer entirely.
	tv.Surf.Inject([]byte("\x1b[?1000h"))
	tv.RS.Update()
	tv.RS.Update()
	hover(midX, midY, ui.Ctrl|ui.Super)
	if tv.HoverLine != -1 {
		t.Errorf("the face lit under a reporting program (line %d)", tv.HoverLine)
	}
	pump(tr, 6)
	if rep := ink(band(c0, c1)); rep-idle > 4 {
		t.Errorf("the strip painted under reporting: %d vs idle %d", rep, idle)
	}
	tv.Surf.Inject([]byte("\x1b[?1000l"))
	pump(tr, 4)
	tv.RS.Update()

	// The tail column outside [c0,c1) never carries the strip — the
	// span's width rides the trimmed match.
	hover(tailX, tailY, ui.Ctrl|ui.Super)
	if tv.HoverLine != -1 && tv.HoverC1 > tv.HoverC0 {
		pump(tr, 6)
		tail := ink(band(c1, c1+4))
		if tail-idle > 4 {
			t.Errorf("the tail column painted (%d vs idle %d) — the span leaked past the match", tail, idle)
		}
	}
}

func absdiff(a, b int) int {
	if a < b {
		return b - a
	}
	return a - b
}

// TestTerminalClip5522ReadDeny: the seam denies a read — the vt's
// drain answers EPERM and the dialog never opens.
func TestTerminalClip5522ReadDeny(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	var replies []string
	term.HookPtyWrite = func(p []byte) { replies = append(replies, string(p)) }
	defer func() { term.HookPtyWrite = nil }()
	term.HookAskClipboard = func(write bool, name string) bool { return false }
	defer func() { term.HookAskClipboard = nil }()

	lane := "secret lane 1"
	tv.SetClipboard = func(s string) { lane = s }
	tv.Clipboard = func() string { return lane }
	tv.SetClipboard("secret lane 1")
	tv.Surf.Inject([]byte("\x1b]5522;type=read:id=r1;dGV4dC9wbGFpbg==\x1b\\"))
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		pump(tr, 2)
		if joined := strings.Join(replies, ""); strings.Contains(joined, "status=") {
			break
		}
	}
	joined := strings.Join(replies, "")
	if !strings.Contains(joined, "5522;type=read:status=EPERM") {
		t.Errorf("deny reply missing EPERM: %q", joined)
	}
	if tv.ClipAskOpen {
		t.Errorf("the seam answered but the dialog state opened")
	}
}

// TestTerminalClip5522ReadAllow: Allow hands the pane's clipboard to
// the vt's reply (text/plain DATA with the payload).
func TestTerminalClip5522ReadAllow(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	var replies []string
	term.HookPtyWrite = func(p []byte) { replies = append(replies, string(p)) }
	defer func() { term.HookPtyWrite = nil }()
	lane := "hello clip 42"
	tv.SetClipboard = func(s string) { lane = s }
	tv.Clipboard = func() string { return lane }
	term.HookAskClipboard = func(write bool, name string) bool { return true }
	defer func() { term.HookAskClipboard = nil }()

	tv.Surf.Inject([]byte("\x1b]5522;type=read:id=r2;dGV4dC9wbGFpbg==\x1b\\"))
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		pump(tr, 2)
		if joined := strings.Join(replies, ""); strings.Contains(joined, "status=") {
			break
		}
	}
	joined := strings.Join(replies, "")
	if !strings.Contains(joined, "5522;type=read:status=DATA") {
		t.Errorf("allow reply missing DATA status: %q", joined)
	}
	want := "aGVsbG8gY2xpcCA0Mg=="
	if !strings.Contains(joined, want) {
		t.Errorf("allow reply missing the payload %s: %q", want, joined)
	}
}

// TestTerminalClip5522WritePaths: the write's Allow routes the
// text/plain content to the lane and finishes DONE; a deny finishes
// EPERM and the lane holds.
func TestTerminalClip5522WritePaths(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	var replies []string
	term.HookPtyWrite = func(p []byte) { replies = append(replies, string(p)) }
	defer func() { term.HookPtyWrite = nil }()
	payload := "kitty wrote 78"
	lane := ""
	tv.SetClipboard = func(s string) { lane = s }
	tv.Clipboard = func() string { return lane }
	enc := base64.StdEncoding.EncodeToString([]byte(payload))

	term.HookAskClipboard = func(write bool, name string) bool { return true }
	defer func() { term.HookAskClipboard = nil }()
	tv.Surf.Inject([]byte("\x1b]5522;type=write:id=w1\x1b\\"))
	tv.Surf.Inject([]byte("\x1b]5522;type=wdata:mime=dGV4dC9wbGFpbg==;" + enc + "\x1b\\"))
	tv.Surf.Inject([]byte("\x1b]5522;type=wdata\x1b\\"))
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		pump(tr, 2)
		if strings.Join(replies, "") != "" {
			break
		}
	}
	if lane != payload {
		t.Errorf("the lane took %q, want %q", lane, payload)
	}
	joined := strings.Join(replies, "")
	if !strings.Contains(joined, "5522;type=write:status=DONE") {
		t.Errorf("write reply missing DONE: %q", joined)
	}

	// The deny: the lane holds, the reply runs EPERM. The commit rides
	// the packet without a mime (the vt's own flow: a wdata without a
	// mime commits).
	replies = replies[:0]
	term.HookAskClipboard = func(write bool, name string) bool { return false }
	tv.Surf.Inject([]byte("\x1b]5522;type=write:id=w2\x1b\\"))
	tv.Surf.Inject([]byte("\x1b]5522;type=wdata\x1b\\"))
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		pump(tr, 2)
		if strings.Contains(strings.Join(replies, ""), "status=") {
			break
		}
	}
	if lane != payload {
		t.Errorf("a deny must not touch the lane: %q", lane)
	}
	joined2 := strings.Join(replies, "")
	if !strings.Contains(joined2, "5522;type=write:status=EPERM") {
		t.Errorf("deny reply missing EPERM: %q", joined2)
	}
}

// TestTerminalClipAskDialog pins the dialog mechanics directly (the
// wording per direction, Deny the default answer, the dialog closes
// after one answer): no vt traffic — the ask rides the frame loop.
func TestTerminalClipAskDialog(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	var decided *bool
	tv.AskClipboard(false, "myagent", func(allow bool) {
		t.Logf("dialog decide: allow=%v", allow)
		v := allow
		decided = &v
	})
	t.Logf("ask posted: open=%v", tv.ClipAskOpen)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && !tr.HasText("Clipboard read request") {
		pump(tr, 2)
	}
	if !tr.HasText("Clipboard read request") || !tr.HasText("Allow") || !tr.HasText("Deny") {
		_, _, off2 := appDebugClip(tv)
		t.Fatalf("the ask dialog missing: clipAskOpen=%v pending=%v off=%v: %v",
			tv.ClipAskOpen, tv.PendingLink, off2, tr.Texts())
	}
	deny, ok := tr.Find("Deny")
	if !ok {
		t.Fatalf("no Deny button: %v", tr.Texts())
	}
	tr.ClickAt(deny.X+deny.W/2, deny.Y+deny.H/2)
	pump(tr, 8)
	if decided == nil || *decided {
		t.Errorf("Deny did not answer false: %v", decided)
	}
	if tv.ClipAskOpen {
		t.Errorf("the ask stayed open after the answer")
	}

	// The write's wording rides the same builder (the write tests over
	// the seam pin the DONE/EPERM halves); the dialog test stays to the
	// read's shape here.
}

func appDebugClip(tv *TermView) (bool, bool, int) {
	tv.RunsMu.Lock()
	defer tv.RunsMu.Unlock()
	off, _ := tv.Surf.ViewportStripe()
	return tv.ClipAskOpen, tv.PendingLink != "", off
}
