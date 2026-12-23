package serow

// diff_test.go covers diff rendering, controls and staging flows.

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os/exec"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/diff"
	"github.com/antgroup/hugescm/internal/serow/bubble"
	"github.com/antgroup/hugescm/internal/serow/git"
)

// openCommitCardProbe boots the scratch repository's History view —
// the same walk step5_test.go's TestHistoryDetail rides (the card
// answers a real row click, not a field write).
func openCommitCardProbe(t *testing.T, dark bool) *ui.Tester {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := dumpGitRepo(t)
	resetAppState()
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(dark)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	pump(tr, 12)
	app.tab().viewSel = viewHistory
	app.invalidate()
	pump(tr, 4)
	return tr
}

// pickCardTip clicks the tip's history row so the card's picked face
// lands: the shared body (historyPane → commitCard → commitCardBody)
// answers with the block card, whose plate Find answers by its name.
func pickCardTip(t *testing.T, tr *ui.Tester) ui.Rect {
	t.Helper()
	if err := tr.Click("merge feature/lane into main"); err != nil {
		t.Fatalf("row click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 6)
	p, ok := tr.Find("commit card")
	if !ok {
		t.Fatalf("the block card's plate never showed: %v", tr.Texts())
	}
	return p
}

// seamEdges reads the card-to-floor gaps back as floats — the margin's
// own truth is the layout, not the paint (the cast's ink would tint any
// pixel probe along the seam, so the edge distances ride the rects).
func seamEdges(floor, card ui.Rect) (left, right, top, bot float32) {
	left = card.X - floor.X
	right = floor.X + floor.W - (card.X + card.W)
	top = card.Y - floor.Y
	bot = floor.Y + floor.H - (card.Y + card.H)
	return
}

// assertSeamBreathes checks the floating piece keeps a rim off the floor.
func assertSeamBreathes(t *testing.T, floor, card ui.Rect, where string) {
	t.Helper()
	sz := sizes()
	wantLeft := app.paneLeftRim(sz)
	l, r, top, b := seamEdges(floor, card)
	// Band seams are flush; card-to-card seams carry the rim.
	if top > 1 {
		t.Errorf("%s: the top edge sits %.1fpx off the floor — the 上窗缘 0 ruling books the band seam flush (want <= 1)", where, top)
	}
	if l < wantLeft-1 || l > wantLeft+2 {
		t.Errorf("%s: the left edge reads %.1fpx — the left neighbor is the list card, so the edge books paneLeftRim %v (want %.0f±1)", where, l, wantLeft, wantLeft)
	}
	for _, e := range []struct {
		name string
		got  float32
	}{{"right", r}, {"bottom", b}} {
		if e.got < sz.WindowRim-1 || e.got > sz.WindowRim+2 {
			t.Errorf("%s: the %s edge reads %.1fpx — the window rim keeps its %v (want %.0f±1)", where, e.name, e.got, sz.WindowRim, sz.WindowRim)
		}
	}
}

// openPatchCardProbe walks the scalar chain to the patch card.
func openPatchCardProbe(t *testing.T, dark bool) (*ui.Tester, *workspaceTab, ui.Rect) {
	t.Helper()
	tr, tab := w3HistoryProbe(t)
	tr.SetDark(dark) // the pair must actually switch voices — capture idiom per diagnostics_block_test
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && len(tab.commitsSnapshot()) == 0 {
		pump(tr, 3)
	}
	rows := tab.commitsSnapshot()
	if len(rows) == 0 {
		t.Fatalf("the walk never landed: %v", tr.Texts())
	}
	if err := tr.Click(rows[0].Message); err != nil {
		t.Fatalf("history row click: %v (texts %v)", err, tr.Texts())
	}
	deadline = time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tab.mu.Lock()
		loaded := tab.commitFilesLoadedFor == tab.selCommit && len(tab.commitFiles) > 0
		tab.mu.Unlock()
		if loaded {
			break
		}
		pump(tr, 3)
		if time.Now().After(deadline) {
			t.Fatalf("the card's changeset never landed")
		}
	}
	tab.mu.Lock()
	fileRow := tab.commitFiles[0].Path
	tab.mu.Unlock()
	if err := tr.Click(fileRow); err != nil {
		t.Fatalf("stat row click: %v (texts %v)", err, tr.Texts())
	}
	deadline = time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 2)
		if tab.commitPatchSnapshot() != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the opened file's patch never landed")
		}
	}
	pump(tr, 3)
	card, ok := tr.Find("commit patch card")
	if !ok {
		t.Fatalf("dark=%v: the patch card never mounted: %v", dark, tr.Texts())
	}
	return tr, tab, card
}

// openStashCardProbe picks the stash row and mounts the card.
func openStashCardProbe(t *testing.T, dark bool) *ui.Tester {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := dumpGitRepo(t)
	resetAppState()
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(dark) // the pair must actually switch voices — capture idiom per diagnostics_block_test
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	pump(tr, 12)
	app.tab().viewSel = viewStashes
	app.invalidate()
	pump(tr, 4)
	if err := tr.Click("stash@{0}"); err != nil {
		t.Fatalf("stash row click: %v (texts %v)", err, tr.Texts())
	}
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 2)
		tab := app.tab()
		if tab.stashDiffMeta() == "stash@{0}" && len(tab.stashFilesSnapshot()) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the stash's patch never landed: %v", tr.Texts())
		}
	}
	pump(tr, 3)
	return tr
}

// sepRowIs pins the drawn hairline's paint: the tokens are alpha inks
// (pxIs can never match a token against its own blend), so the
// separator's truth is the blend of the hairline ink over the surface
// face it draws on — straight src-over, ±1 a channel for the
// rasterizer's rounding, computed from the theme's own tokens. The two
// stations sit in the title row's padding gutters (x±4 off the plate's
// edges), where no text or body face ever paints, and the scan band
// rides the header's own height — tight enough that neither the title
// row's glyphs (they stop above the band) nor the body face below can
// fake a full-width hairline row.
func sepRowIs(img *image.RGBA, card ui.Rect, dark bool) bool {
	tk := tokens(dark)
	sz := sizes()
	ink, base := tk.Hairline, tk.Surface
	a := float64(ink.A) / 255
	blend := func(inkV, baseV uint8) int {
		return int(math.Round(float64(baseV)*(1-a) + float64(inkV)*a))
	}
	match := func(c color.RGBA) bool {
		near := func(x, want int) bool { d := x - want; return d <= 1 && d >= -1 }
		return near(int(c.R), blend(ink.R, base.R)) &&
			near(int(c.G), blend(ink.G, base.G)) &&
			near(int(c.B), blend(ink.B, base.B))
	}
	xs := []int{int(card.X) + 4, int(card.X+card.W) - 4}
	// Both callers wear the uniform 40px card head.
	for y := int(card.Y) + int(sz.CardHead) - 4; y <= int(card.Y)+int(sz.CardHead)+int(sz.HairlineW)+8; y++ {
		ok := true
		for _, x := range xs {
			if !match(img.RGBAAt(x, y)) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// twoHunkRepo writes one 120-line file with two edits (line 10 and line
// 100): two hunks under the 3-line context rule.
func twoHunkRepo(t *testing.T) string {
	return twoHunkRepoNamed(t, "big.go")
}

// twoHunkRepoNamed is twoHunkRepo with a caller-chosen file name (the
// narrow-window header's truncation probe).
func twoHunkRepoNamed(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tester@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	var b strings.Builder
	b.WriteString("package big\n\n")
	for i := 1; i <= 120; i++ {
		fmt.Fprintf(&b, "func f%d() string { return \"line %d\" }\n", i, i)
	}
	if err := writeWorktreeFile(dir+"/"+name, b.String()); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "big")
	body := b.String()
	body = strings.Replace(body, "func f10()", "func f10renamed()", 1)
	body = strings.Replace(body, "func f100()", "func f100renamed()", 1)
	if err := writeWorktreeFile(dir+"/"+name, body); err != nil {
		t.Fatal(err)
	}
	return dir
}

// openTwoHunkDiff boots the app on the fixture and waits for the diff
// to land, returning the tester and the tab.
func openTwoHunkDiff(t *testing.T, dark bool) (*ui.Tester, *workspaceTab) {
	t.Helper()
	resetAppState()
	if err := app.openTab(twoHunkRepo(t)); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(dark)
	pump(tr, 10)
	wt := app.tab()
	if wt == nil {
		t.Fatal("no tab")
	}
	wt.selFile, wt.pickedFile = "big.go", "big.go"
	app.invalidate()
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) &&
		(wt.diffSnapshot() == nil || wt.diffSeat.State == nil) {
		pump(tr, 3)
	}
	if wt.diffSeat.State == nil {
		t.Fatalf("the diff viewer never landed: %v", tr.Texts())
	}
	hunksBy := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(hunksBy) && len(wt.diffSeat.State.Hunks()) < 2 {
		pump(tr, 3)
	}
	return tr, wt
}

// waitDiffKey pumps until the tab's landed diff carries want, or fails.
func waitDiffKey(t *testing.T, tr *ui.Tester, tab *workspaceTab, want string) *diff.Pair {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		key, _ := tab.diffMeta()
		if key == want {
			d := tab.diffSnapshot()
			if d == nil {
				t.Fatalf("the diff landed without a pair: key %q", want)
			}
			pump(tr, 2)
			return d
		}
		pump(tr, 2)
	}
	t.Fatalf("the diff never landed on %q: the failed one is %q", want, tab.diffFailedKey())
	return nil
}

// openDiffFlow boots the shared scratch repository with code.go both
// staged and re-edited, then opens its pane through a real row click.
func openDiffFlow(t *testing.T) (tr *ui.Tester, tab *workspaceTab, dir string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir = dumpGitRepo(t)
	// The staged edit: the worktree's dirty code.go goes to the index.
	gitRun(t, dir, "add", "code.go")
	// A second, unstaged edit on top keeps the two sides' diffs apart.
	if err := writeWorktreeFile(dir+"/code.go",
		"module zeta\n\n// worktree edit, unstaged\n// yet another line\nfunc dirty() {}\n"); err != nil {
		t.Fatal(err)
	}
	resetAppState()
	tr = ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	pump(tr, 10)
	tab = app.tab()
	if !tr.HasText("code.go") {
		t.Fatalf("the working set never listed the file: %v", tr.Texts())
	}
	// A row click aims the diff at the row's included side.
	if err := tr.Click("code.go"); err != nil {
		t.Fatalf("row click: %v", err)
	}
	pump(tr, 4)
	return tr, tab, dir
}

// HEAD content of the fixture's code.go, as cat-file answers it.
const codeGoHead = "module zeta\n\n// commit 6 of the scratch repository\nfunc f6() {}\n// line 6\n"

// difSetup boots a tab on dir and mounts the tester window.
func difSetup(t *testing.T, w, h int, dark bool, scale float32, dir string) (*ui.Tester, *workspaceTab) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(w), float32(h))
	if dark {
		tr.SetDark(true)
	}
	if scale != 1 {
		tr.SetScale(scale)
	}
	pump(tr, 8)
	return tr, app.tab()
}

// difFixRepo builds the diff-probe fixture: big.go 40 rows, committed;
// the worktree edit rewrites rows 10 and 30 and inserts two lines
// after row 30, so the diff carries two separated hunks with
// collapsible unchanged lines between them and added/deleted wash to
// sample.
func difFixRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Charlie")
	gitRun(t, dir, "config", "user.email", "cha***@example.com")
	body := ""
	for i := 1; i <= 40; i++ {
		body += fmt.Sprintf("// row %02d of the diff fixture\n", i)
	}
	if err := writeWorktreeFile(dir+"/big.go", body); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "the diff fixture")
	edit := ""
	for i := 1; i <= 40; i++ {
		switch i {
		case 10, 30:
			edit += fmt.Sprintf("// row %02d EDITED on the worktree\n", i)
		default:
			edit += fmt.Sprintf("// row %02d of the diff fixture\n", i)
		}
		if i == 30 {
			edit += "// the inserted line one\n// the inserted line two\n"
		}
	}
	if err := writeWorktreeFile(dir+"/big.go", edit); err != nil {
		t.Fatal(err)
	}
	return dir
}

func difHex(img *image.RGBA, x, y int) string {
	r, g, b, _ := img.RGBAAt(x, y).RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8&0xff, g>>8&0xff, b>>8&0xff)
}

func difNear(c color.RGBA, want [3]int, tol int) bool {
	rx, gx, bx, _ := c.RGBA()
	r, g, b := int(rx>>8), int(gx>>8), int(bx>>8)
	d := func(a, b int) int { return absInt(a - b) }
	return max(d(r, want[0]), max(d(g, want[1]), d(b, want[2]))) <= tol
}

func absInt(a int) int {
	if a < 0 {
		return -a
	}
	return a
}

// difHexC colors a token the difHex way.
func difHexC(c s.Color) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

func hex3(v [3]uint8) string { return fmt.Sprintf("#%02x%02x%02x", v[0], v[1], v[2]) }

func hexOfAdded(dark bool) string {
	if dark {
		return "#5ecc71"
	}
	return "#0dbe4e"
}

func hexOfDeleted(dark bool) string {
	if dark {
		return "#ff6762"
	}
	return "#ff2e3f"
}

// difMixOklab replicates mygo theme.mixLab for two opaque colors with
// token.go's own oklch round-trip (the same Oklab matrices): lab is
// oklch's L with a=C·cos(H), b=C·sin(H), mixed linearly by t.
func difMixOklab(a, b s.Color, t float32) [3]uint8 {
	la, lb := bubble.OKColorFromStyle(a), bubble.OKColorFromStyle(b)
	f := float64(t)
	aA, aB := la.C*math.Cos(la.H*math.Pi/180), la.C*math.Sin(la.H*math.Pi/180)
	bA, bB := lb.C*math.Cos(lb.H*math.Pi/180), lb.C*math.Sin(lb.H*math.Pi/180)
	mixL := la.L + (lb.L-la.L)*f
	mixAX := aA + (bA-aA)*f
	mixBX := aB + (bB-aB)*f
	c := math.Sqrt(mixAX*mixAX + mixBX*mixBX)
	h := math.Atan2(mixBX, mixAX) * 180 / math.Pi
	if h < 0 {
		h += 360
	}
	rgb := bubble.OKColor{L: mixL, C: c, H: h}.Style()
	return [3]uint8{rgb.R, rgb.G, rgb.B}
}

// difRuns walks a column and returns every run of pixels that departs
// from the face (surface) past tol.
func difRuns(img *image.RGBA, x, y0, y1 int, face s.Color, tol int) [][2]int {
	var out [][2]int
	start := -1
	flush := func(end int) {
		if start >= 0 {
			out = append(out, [2]int{start, end})
			start = -1
		}
	}
	faceC := [3]int{int(face.R), int(face.G), int(face.B)}
	for y := y0; y <= y1; y++ {
		if !difNear(img.RGBAAt(x, y), faceC, tol) {
			if start < 0 {
				start = y
			}
		} else if start >= 0 {
			flush(y - 1)
		}
	}
	if start >= 0 {
		flush(y1)
	}
	return out
}

// img2 grabs a fresh capture (the sampled face may have redrawn).
func img2(x, y int, tr *ui.Tester) *image.RGBA { return tr.Image() }

// r5Hex renders a pixel the probe ledger speaks.
func r5Hex(px color.RGBA) string {
	return fmt.Sprintf("#%02x%02x%02x", px.R, px.G, px.B)
}

// r5Ink renders a theme ink likewise.
func r5Ink(c s.Color) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

// r5Near reports byte-distance within tol on every channel.
func r5Near(px color.RGBA, c [3]int, tol int) bool {
	d := func(a, b int) int {
		if a < b {
			return b - a
		}
		return a - b
	}
	return d(int(px.R), c[0]) <= tol && d(int(px.G), c[1]) <= tol && d(int(px.B), c[2]) <= tol
}

// r5Cmp compares two pixels channel-wise, tol bound.
func r5Cmp(a, b color.RGBA) int {
	d := func(x, y uint8) int {
		if x < y {
			return int(y - x)
		}
		return int(x - y)
	}
	return max(d(a.R, b.R), max(d(a.G, b.G), d(a.B, b.B)))
}

// r5Gas runs one diff fixture tab (the four-hunk washes) and waits
// for the face — the diff-domain probe's own fixture shape, self-owned
// so the acceptance never leans on a probe file staying in the tree.
func r5Gas(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Charlie")
	gitRun(t, dir, "config", "user.email", "cha***@example.com")
	body := ""
	for i := 1; i <= 40; i++ {
		body += fmt.Sprintf("// row %02d of the diff fixture\n", i)
	}
	if err := writeWorktreeFile(dir+"/big.go", body); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "the diff fixture")
	edit := ""
	for i := 1; i <= 40; i++ {
		switch i {
		case 10, 30:
			edit += fmt.Sprintf("// row %02d EDITED on the worktree\n", i)
		default:
			edit += fmt.Sprintf("// row %02d of the diff fixture\n", i)
		}
		if i == 30 {
			edit += "// the inserted line one\n// the inserted line two\n"
		}
	}
	if err := writeWorktreeFile(dir+"/big.go", edit); err != nil {
		t.Fatal(err)
	}
	return dir
}

// r5Open boots the tester on dir with the two-hunk diff mounted.
func r5Open(t *testing.T, w, h int, dark bool, scale float32, dir string) (*ui.Tester, *workspaceTab) {
	t.Helper()
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(w), float32(h))
	if dark {
		tr.SetDark(true)
	}
	if scale != 1 {
		tr.SetScale(scale)
	}
	pump(tr, 8)
	wt := app.tab()
	wt.selFile = "big.go"
	app.invalidate()
	pump(tr, 10)
	return tr, wt
}

// r5StashCorner reads the parity reference: the stash card (whose body
// Scroll already carried mygo's native radius clip) returns its
// bottom-corner diagonal in the given theme. The dump repo carries
// the two-file stash.
func r5StashCorner(t *testing.T, dark bool) [7]color.RGBA {
	t.Helper()
	tr := openStashCardProbe(t, dark)
	card, ok := tr.Find("stash card")
	if !ok {
		t.Fatalf("dark=%v: the stash card never mounted", dark)
	}
	img := tr.Image()
	x0, y1 := int(card.X), int(card.Y+card.H)
	var out [7]color.RGBA
	for d := 0; d <= 6; d++ {
		out[d] = img.RGBAAt(x0+d, y1-d)
	}
	return out
}

// r5Corner reads one card's bottom-left corner diagonal d=0..6.
func r5Corner(img *image.RGBA, r ui.Rect) [7]color.RGBA {
	x0, y1 := int(r.X), int(r.Y+r.H)
	var out [7]color.RGBA
	for d := 0; d <= 6; d++ {
		out[d] = img.RGBAAt(x0+d, y1-d)
	}
	return out
}

// r5FaceOf walks the History lane on the fixture tab until the commit
// patch card exists for big.go (the probe's own pick chain), leaving
// the tab on the patch face.
func r5CommitPatchFace(t *testing.T, tr *ui.Tester, wt *workspaceTab) ui.Rect {
	t.Helper()
	wt.viewSel = viewHistory
	app.invalidate()
	pump(tr, 8)
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for {
		if cs := wt.commitsSnapshot(); len(cs) > 0 {
			wt.mu.Lock()
			wt.selCommit = cs[0].Hash
			wt.mu.Unlock()
			app.invalidate()
			pump(tr, 8)
			if err := tr.Click("big.go"); err != nil {
				t.Fatalf("commit file row missing: %v", err)
			}
			pump(tr, 8)
			pc, ok := tr.Find("commit patch card")
			if !ok {
				t.Fatalf("the commit patch card never mounted: %v", tr.Texts())
			}
			return pc
		}
		pump(tr, 2)
		if time.Now().After(deadline) {
			t.Fatalf("the history lanes never loaded")
		}
	}
}

// r5FileHistPatchFace walks the files lane until the narrowed patch
// card exists for big.go. The patch loader aims (fileHistSel, selPath)
// — the pick read — so the drive plants selPath too, and the wait keys
// on the same read.
func r5FileHistPatchFace(t *testing.T, tr *ui.Tester, wt *workspaceTab) ui.Rect {
	t.Helper()
	// The face only reaches the files pane when no file tab holds it
	// (mainPane's own precedence) — the lane walk that bound a diff tab
	// upstream hands it back first.
	wt.mu.Lock()
	wt.openFiles = nil
	wt.mu.Unlock()
	wt.viewSel = viewFiles
	app.invalidate()
	pump(tr, 6)
	r5Wait(t, tr, func() bool { return wt.treeHead != "" }, "treeHead")
	wt.mu.Lock()
	wt.selPath = "big.go"
	wt.fileHistPath, wt.fileHistSel, wt.fileHistPatchOpen = "big.go", "", false
	wt.mu.Unlock()
	app.invalidate()
	rows := r5WaitRows(t, tr, wt, "big.go")
	wt.mu.Lock()
	wt.fileHistSel = rows[0].Hash
	wt.mu.Unlock()
	app.invalidate()
	pump(tr, 8)
	wt.mu.Lock()
	wt.fileHistPatchOpen = true
	wt.mu.Unlock()
	app.invalidate()
	r5Wait(t, tr, func() bool {
		key := wt.fileHistPatchKey
		return key == rows[0].Hash+"\x00"+"big.go"
	}, "fileHistPatchKey")
	pc, ok := tr.Find("filehist patch card")
	if !ok {
		t.Fatalf("the filehist patch card never mounted: %v", tr.Texts())
	}
	return pc
}

func r5Wait(t *testing.T, tr *ui.Tester, want func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for {
		if want() {
			pump(tr, 2)
			return
		}
		pump(tr, 2)
		if time.Now().After(deadline) {
			t.Fatalf("%s never landed", what)
		}
	}
}

func r5WaitRows(t *testing.T, tr *ui.Tester, wt *workspaceTab, path string) []git.CommitRow {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		wt.mu.Lock()
		bound, got := wt.fileHistPath, append([]git.CommitRow(nil), wt.fileHistRows...)
		wt.mu.Unlock()
		if bound == path && len(got) > 0 {
			pump(tr, 4)
			return got
		}
		pump(tr, 2)
	}
	t.Fatalf("the file-history rows never landed for %q", path)
	return nil
}

// fixR5Pin does the mask-zone ledger for one face: d∈{1..3} matches the
// stash card's blend (the plate's arc speaking the floor), and reads
// neither the canvas face nor the change-bar green.
func fixR5Pin(t *testing.T, name, face string, corner [7]color.RGBA, ref [7]color.RGBA, tk theme) {
	t.Helper()
	for d := 1; d <= 3; d++ {
		if r5Near(corner[d], r5SumOf(tk.Sunken), 3) {
			t.Errorf("%s %s corner d=%d: %s reads the paper ink %s — the square canvas leaked past the arc", name, face, d, r5Hex(corner[d]), r5Ink(tk.Sunken))
		}
		if r5Near(corner[d], r5SumOf(tk.Success), 8) || r5Near(corner[d], r5SumOf(tk.DeleText), 8) {
			t.Errorf("%s %s corner d=%d: %s reads a change-bar ink (success %s / deleText %s) — the bar bled into the arc", name, face, d, r5Hex(corner[d]), r5Ink(tk.Success), r5Ink(tk.DeleText))
		}
		if got := r5Cmp(corner[d], ref[d]); got > 2 {
			t.Errorf("%s %s corner d=%d: %s, want the stash card's own blend %s (Δ%d)", name, face, d, r5Hex(corner[d]), r5Hex(ref[d]), got)
		}
	}
}

// ---- helpers ----

func r5SumOf(c s.Color) [3]int { return [3]int{int(c.R), int(c.G), int(c.B)} }

// sampleRuns walks a column and returns every run of pixels leaving
// face past tol — the probe's own run walker, locally owned.
func sampleRuns(img *image.RGBA, x, y0, y1 int, face s.Color, tol int) [][2]int {
	var out [][2]int
	start := -1
	flush := func(end int) {
		if start >= 0 {
			out = append(out, [2]int{start, end})
			start = -1
		}
	}
	faceC := [3]int{int(face.R), int(face.G), int(face.B)}
	for y := y0; y <= y1; y++ {
		if !r5Near(img.RGBAAt(x, y), faceC, tol) {
			if start < 0 {
				start = y
			}
		} else if start >= 0 {
			flush(y - 1)
		}
	}
	if start >= 0 {
		flush(y1)
	}
	return out
}

func chgSetup(t *testing.T, dark bool) (*ui.Tester, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	if dark {
		tr.SetDark(true)
	}
	pump(tr, 8)
	return tr, dir
}

func chgHex(img *image.RGBA, x, y int) string {
	r, g, b, _ := img.RGBAAt(x, y).RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8&0xff, g>>8&0xff, b>>8&0xff)
}

func chgDelta(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

func chgFirstX(img *image.RGBA, y int, x0, x1 int, bgR, bgG, bgB uint8, tol int) int {
	r, g, b := bgR, bgG, bgB
	for x := x0; x <= x1; x++ {
		c := img.RGBAAt(x, y)
		cr, cg, cb, _ := c.RGBA()
		sr, sg, sb := uint8(cr>>8), uint8(cg>>8), uint8(cb>>8)
		if chgDelta(sr, r) > tol || chgDelta(sg, g) > tol || chgDelta(sb, b) > tol {
			return x
		}
	}
	return x1 + 1
}

func chgSurf(tk theme) (uint8, uint8, uint8) {
	return tk.Surface.R, tk.Surface.G, tk.Surface.B
}
