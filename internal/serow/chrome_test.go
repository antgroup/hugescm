package serow

// chrome_test.go covers the shared window chrome and row controls.

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/bubble"
	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/term"
	"github.com/antgroup/hugescm/modules/vt/grid"
)

func shellFloorPNG(t *testing.T, dark bool, path string) {
	t.Helper()
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(dark)
	for range 10 {
		tr.Frame()
		time.Sleep(25 * time.Millisecond)
	}
	settleShot(tr)
	var buf bytes.Buffer
	if err := png.Encode(&buf, tr.Image()); err != nil {
		t.Fatalf("encode: %v", err)
	}
	if buf.Len() == 0 {
		t.Fatalf("%s: the PNG came back empty", path)
	}
	if !shotsEnabled() {
		return
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// listPanePNG stages the Changes view with the composer earned (a draft
// keeps it up so the segment separators are all on screen) and writes
// the shell's PNG — no image is read back (子代理禁读图).
func listPanePNG(t *testing.T, dark bool, path string) {
	t.Helper()
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	if tab == nil {
		t.Fatalf("the tab never opened")
	}
	tab.commitMsg.Set("the draft holds the composer on screen")
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(dark)
	for range 10 {
		tr.Frame()
		time.Sleep(25 * time.Millisecond)
	}
	settleShot(tr)
	if _, ok := tr.Find("list column card"); !ok {
		t.Fatalf("%s: the list column card never mounted: %v", path, tr.Texts())
	}
	if !tr.HasText("LAST COMMIT") {
		t.Fatalf("%s: the LAST COMMIT segment never showed: %v", path, tr.Texts())
	}
	// The seam's pixel idiom (diagnostics_block_test's): the floor left of
	// the plate bares the mat, never the card's own surface face — the
	// rim margin is real on both appearances (in the light the mat is a
	// grade darker than the old sunken column, the batch's whole point).
	img := tr.Image()
	tk := tokens(dark)
	plate, ok := tr.Find("list column card")
	if !ok {
		t.Fatalf("%s: the plate rect never showed", path)
	}
	if got := img.RGBAAt(int(plate.X)-4, int(plate.Y+plate.H/2)); pxIs(got, tk.Surface) {
		t.Errorf("%s: the seam beside the card reads the card's face — the floor rim went missing", path)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, tr.Image()); err != nil {
		t.Fatalf("encode: %v", err)
	}
	if buf.Len() == 0 {
		t.Fatalf("%s: the PNG came back empty", path)
	}
	if !shotsEnabled() {
		return
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// plateFullPNG stages the full plate with both pane cards.
func plateFullPNG(t *testing.T, dark bool, path string) {
	t.Helper()
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	if tab == nil {
		t.Fatalf("the tab never opened")
	}
	// Active code tab with a diff behind: the working pane card's
	// content face (the "diff pane" plate) backs the plate read.
	i := 0
	for j, ft := range tab.openFiles {
		if ft.kind == fileCode {
			i = j
			break
		}
	}
	app.activateFileTab(tab, i)
	app.termOpen = true
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(dark)
	for range 10 {
		tr.Frame()
		time.Sleep(25 * time.Millisecond)
	}
	settleShot(tr)
	if _, ok := tr.Find("list column card"); !ok {
		t.Fatalf("%s: the list column card never mounted: %v", path, tr.Texts())
	}
	if _, ok := tr.Find("Terminal card"); !ok {
		t.Fatalf("%s: the terminal card never mounted: %v", path, tr.Texts())
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, tr.Image()); err != nil {
		t.Fatalf("encode: %v", err)
	}
	if buf.Len() == 0 {
		t.Fatalf("%s: the PNG came back empty", path)
	}
	if !shotsEnabled() {
		return
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// strip32AlignPNG stages the two-column band with the terminal card.
func strip32AlignPNG(t *testing.T, dark bool, path string) {
	t.Helper()
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	if tab == nil {
		t.Fatalf("the tab never opened")
	}
	i := 0
	for j, ft := range tab.openFiles {
		if ft.kind == fileCode {
			i = j
			break
		}
	}
	app.activateFileTab(tab, i)
	tab.commitMsg.Set("the draft holds the composer on screen")
	app.invalidate()
	app.termOpen = true
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(dark)
	for range 10 {
		tr.Frame()
		time.Sleep(25 * time.Millisecond)
	}
	settleShot(tr)
	if _, ok := tr.Find("list column card"); !ok {
		t.Fatalf("%s: the list column card never mounted: %v", path, tr.Texts())
	}
	if _, ok := tr.Find("Terminal card"); !ok {
		t.Fatalf("%s: the terminal card never mounted: %v", path, tr.Texts())
	}
	// The aligned column edge (item 3): the terminal card's left edge
	// reads the same x as the working pane card's (one right column, both
	// cards book the same left rim).
	term, ok := tr.Find("Terminal card")
	if !ok {
		t.Fatalf("%s: the terminal card rect missing", path)
	}
	main, ok := tr.Find("diff pane")
	if !ok {
		t.Fatalf("%s: the working pane card missing: %v", path, tr.Texts())
	}
	if d := term.X - main.X; d < -1 || d > 1 {
		t.Errorf("%s: the terminal card's left %.1f off the working card's %.1f", path, term.X, main.X)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, tr.Image()); err != nil {
		t.Fatalf("encode: %v", err)
	}
	if buf.Len() == 0 {
		t.Fatalf("%s: the PNG came back empty", path)
	}
	if !shotsEnabled() {
		return
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// blockStage renders one blockShell over a flat sunken field.
func blockStage(dark bool, name string) {
	tk, sz := tokens(dark), sizes()
	ui.Column().Style(style.Background(tk.Sunken), style.Padding(80)).Children(func() {
		chrome.BlockShell(tk, sz, name).Style(style.Width(240), style.Height(120), style.NoShrink(true))
	})
}

// blockLum averages a column's luminance between the plate's corners.
func blockLum(img *image.RGBA, x int, y0, y1 int) float64 {
	total := 0.0
	rows := 0
	for y := y0; y < y1; y++ {
		c := img.RGBAAt(x, y)
		total += 0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)
		rows++
	}
	return total / float64(rows)
}

// blockProbeBody builds the PNG probe's card.
func blockProbeBody(dark bool) {
	tk, sz := tokens(dark), sizes()
	ui.Column().Style(style.Background(tk.Sunken), style.Padding(60)).Children(func() {
		chrome.BlockShell(tk, sz, "Probe block card").Style(style.Width(460), style.Height(280), style.NoShrink(true)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(sz.Gap, sz.Pad), style.Gap(sz.XS)).Children(func() {
				ui.Text("The commit message card").Style(style.FontSize(sz.TitleSize))
				ui.Text("A resident card: a 12px corner, a paper edge, and no shadow.").Style(style.FontSize(sz.BodySize))
				ui.ScrollView().Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0), style.Radius(sz.BlockRadius)).Children(func() {
					ui.Column().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
						for i := 1; i <= 16; i++ {
							ui.Textf("history row %02d — the scroll's round clip is mygo's own", i).Style(style.FontSize(sz.MonoSize))
						}
					})
				})
			})
		})
	})
}

// TestChromeBlockGolden pins the card shell's face in both appearances:
// the corner arc, the paper edge and the sunken field around it, with no
// data or async load behind the frame (SEROW_GOLDEN=1).
func TestChromeBlockGolden(t *testing.T) {
	for _, dark := range []bool{true, false} {
		name := "chrome-block-dark"
		if !dark {
			name = "chrome-block-light"
		}
		t.Run(name, func(t *testing.T) {
			tr := ui.NewTester(func() { blockProbeBody(dark) }, float32(640), float32(420))
			tr.SetDark(dark)
			for range 6 {
				tr.Frame()
			}
			matchGolden(t, name, tr)
		})
	}
}

// pr formats a rect as the probe ledger's one-line dump (DIP px).
func pr(v ui.Rect) string {
	return fmt.Sprintf("{x %.1f y %.1f w %.1f h %.1f}", v.X, v.Y, v.W, v.H)
}

// vcsWait polls a condition across pumped frames — the history and
// file-history walkers land on background goroutines, so the family
// probe rides the probe idiom (deadline + Frame series) instead of a
// fixed frame count.
func vcsWait(t *testing.T, tr *ui.Tester, want func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tr.Frame()
		time.Sleep(25 * time.Millisecond)
		if want() {
			return
		}
	}
	t.Fatalf("pane rim family: the wait never answered: %s (texts %v)", what, tr.Texts())
}

// bndHex renders a pixel or a theme ink as the hex the probe logs
// speak, so the failure lines read in the same ledger as the diagnosis.
func bndHex(c interface{ RGBA() (r, g, b, a uint32) }) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8&0xff, g>>8&0xff, b>>8&0xff)
}

// bndInkHex renders a theme ui.Color in the same hex form.
func bndInkHex(c style.Color) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

// labMix mixes a into b by t in Oklab, as mygo's editor.Theme.diff does
// for the washes (ui/editor/theme.go mixLab over internal/gamut's own
// sRGB decode/encode and Oklab matrices — the constants here are theirs,
// so the replica matches to the last rounding step).
func labMix(a, b style.Color, t float32) style.Color {
	toLin := func(v uint8) float64 {
		x := float64(v) / 255
		if av := math.Abs(x); av <= 0.04045 {
			return x / 12.92
		} else {
			return math.Copysign(math.Pow((av+0.055)/1.055, 2.4), x)
		}
	}
	toOklab := func(r, g, b float64) (float64, float64, float64) {
		lc := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
		mc := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
		sc := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
		return 0.2104542553*lc + 0.7936177850*mc - 0.0040720468*sc,
			1.9779984951*lc - 2.4285922050*mc + 0.4505937099*sc,
			0.0259040371*lc + 0.7827717662*mc - 0.8086757660*sc
	}
	enc := func(v float64) uint8 {
		v = math.Max(0, math.Min(v, 1))
		var e float64
		if av := math.Abs(v); av <= 0.0031308 {
			e = v * 12.92
		} else {
			e = math.Copysign(1.055*math.Pow(av, 1/2.4)-0.055, v)
		}
		return uint8(e*255 + 0.5)
	}
	lab := func(c style.Color) (float64, float64, float64) {
		r, g, b := toLin(c.R), toLin(c.G), toLin(c.B)
		return toOklab(r, g, b)
	}
	l1, a1, b1 := lab(a)
	l2, a2, b2 := lab(b)
	tf := float64(t)
	ml, ma, mb := l1+(l2-l1)*tf, a1+(a2-a1)*tf, b1+(b2-b1)*tf
	lc := ml + 0.3963377774*ma + 0.2158037573*mb
	mc := ml - 0.1055613458*ma - 0.0638541728*mb
	sc := ml - 0.0894841775*ma - 1.2914855480*mb
	lc, mc, sc = lc*lc*lc, mc*mc*mc, sc*sc*sc
	return style.Color{
		R: enc(4.0767416621*lc - 3.3077115913*mc + 0.2309699292*sc),
		G: enc(-1.2684380046*lc + 2.6097574011*mc - 0.3413193965*sc),
		B: enc(-0.0041960863*lc - 0.7034186147*mc + 1.7076147010*sc),
		A: 255,
	}
}

// deltaInk is the max per-channel step between two inks (0..255): the
// visible-contrast unit the S1 acceptance pins the washes against.
func deltaInk(a, b style.Color) int {
	m := 0
	for _, d := range [][2]uint8{{a.R, b.R}, {a.G, b.G}, {a.B, b.B}} {
		lo, hi := d[0], d[1]
		if lo > hi {
			lo, hi = hi, lo
		}
		if n := int(hi - lo); n > m {
			m = n
		}
	}
	return m
}

// sameInk is the exact-equality pixel read: the fills are solid, both
// inks are tokens, so no tolerance belongs here (a tolerance would eat
// exactly the seam this test hunts).
func sameInk(img *image.RGBA, x, y int, c style.Color) bool {
	p := img.RGBAAt(x, y)
	return p.R == c.R && p.G == c.G && p.B == c.B && p.A == 0xff
}

// expectedWashes recomputes the four diff washes from the tokens.
func expectedWashes(dark bool, tk theme) map[string]style.Color {
	add, del := tk.Success, tk.Deletion
	line, gutter := float32(0.12), float32(0.09)
	if dark {
		add, del = tk.Success, tk.Deletion
		line, gutter = float32(0.2), float32(0.15)
	}
	return map[string]style.Color{
		"addedLine":     labMix(tk.Surface, add, line),
		"deletedLine":   labMix(tk.Surface, del, line),
		"addedGutter":   labMix(tk.Surface, add, gutter),
		"deletedGutter": labMix(tk.Surface, del, gutter),
	}
}

// sweepWash walks the card's body rows and returns, per expected wash,
// the smallest per-pixel max-channel distance found and one witness
// row — the "the wash really painted" proof with real numbers.
func sweepWash(img *image.RGBA, card ui.Rect, bodyTop, bodyBot int, ws map[string]style.Color) map[string][2]int {
	best := make(map[string][2]int, len(ws))
	for name := range ws {
		best[name] = [2]int{1 << 30, 0}
	}
	w := int(card.X + card.W)
	for y := bodyTop; y <= bodyBot; y++ {
		for x := int(card.X) + 6; x < w-6; x += 4 {
			px := img.RGBAAt(x, y)
			got := style.Color{R: px.R, G: px.G, B: px.B, A: 255}
			for name, want := range ws {
				d := deltaInk(got, want)
				if d < best[name][0] {
					best[name] = [2]int{d, y}
				}
			}
		}
	}
	return best
}

// cardPhantomRepo builds the eight-file card fixture.
func cardPhantomRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Charlie")
	gitRun(t, dir, "config", "user.email", "c@z")
	files := map[string]string{
		"cmd/serow/backend.go":                 "package main\n\n// backend\nfunc backend() {}\n",
		"cmd/serow/diff.go":                    "package main\n\n// diff\nfunc diff() {}\n",
		"cmd/serow/filehist.go":                "package main\n\n// filehist\nfunc filehist() {}\n",
		"cmd/serow/filehist_test.go":           "package main\n\n// test\nfunc filehistTest() {}\n",
		"cmd/serow/shell.go":                   "package main\n\n// shell\nfunc shell() {}\n",
		"cmd/serow/uidump_test.go":             "package main\n\n// uidump\nfunc uidump() {}\n",
		"cmd/serow/views.go":                   "package main\n\n// views\nfunc views() {}\n",
		"docs/rfcs/serow-file-history-spec.md": "# spec\n\nthe file history lane\n",
	}
	for rel, body := range files {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m",
		"cmd/serow: the file history lane — a watched file's commits ride the reader")
	return dir
}

// ---- real-surface probes ----

// decoCellLoc pumps the painter and returns the live-viewport position
// of the first cell matching want, plus the canvas rect.
func decoCellLoc(t *testing.T, tr *ui.Tester, tv *term.View, want func(grid.RenderCell) bool) (row, col int, cx ui.Rect) {
	t.Helper()
	c, ok := tr.Find("Terminal")
	if !ok {
		t.Fatal("no canvas node")
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		pump(tr, 2)
		tv.RS.Update()
		off, _ := tv.Surf.ViewportStripe()
		for v := 0; v < tv.RS.Lines(); v++ {
			if v-off < 0 {
				continue
			}
			for c2, cell := range tv.RS.Row(v) {
				if want(cell) {
					return v - off, c2, c
				}
			}
		}
	}
	t.Fatal("no cell ever matched")
	return 0, 0, c
}

func hasUnderline(cell grid.RenderCell) bool { return cell.Flags.Has(grid.FlagUnderline) }
func hasDouble(cell grid.RenderCell) bool    { return cell.Flags.Has(grid.FlagDoubleUnderline) }
func hasUndercurl(cell grid.RenderCell) bool { return cell.Flags.Has(grid.FlagUndercurl) }
func hasDotted(cell grid.RenderCell) bool    { return cell.Flags.Has(grid.FlagDottedUnderline) }
func hasDashed(cell grid.RenderCell) bool    { return cell.Flags.Has(grid.FlagDashedUnderline) }
func hasStrikeout(cell grid.RenderCell) bool { return cell.Flags.Has(grid.FlagStrikeout) }
func hasHyperlink(cell grid.RenderCell) bool { return cell.Flags.Has(grid.FlagHyperlink) }

// decoNear reports whether the pixel's color sits within tolerance of
// want (the link test's absII sentence).
func decoNear(c color.RGBA, want style.Color) bool {
	rr, gg, bb, _ := c.RGBA()
	d := absII(int(rr>>8), int(want.R)) + absII(int(gg>>8), int(want.G)) + absII(int(bb>>8), int(want.B))
	return d < 90
}

// decoInkNear counts the pixels within tolerance of want in the rect.
func decoInkNear(img *image.RGBA, rect image.Rectangle, want style.Color) int {
	ink := 0
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			if decoNear(img.RGBAAt(x, y), want) {
				ink++
			}
		}
	}
	return ink
}

// decoInkRows counts the inked rows of one column within [y0, y1) —
// the thickness probe.
func decoInkRows(img *image.RGBA, x, y0, y1 int, want style.Color) int {
	rows := 0
	for y := y0; y < y1; y++ {
		if decoNear(img.RGBAAt(x, y), want) {
			rows++
		}
	}
	return rows
}

// dumpDeco is the memory rule's PNG self-check: DECO_DUMP=1 drops the
// frames the assertions counted so a human (or the implementer) can
// eyeball the decorations.
func dumpDeco(t *testing.T, name string, img *image.RGBA) {
	t.Helper()
	if os.Getenv("DECO_DUMP") == "" {
		return
	}
	f, err := os.Create("/tmp/deco_" + name + ".png")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

// zzGray8 collapses a pixel to one gray step — the channel mean; the
// tokens are near-neutral, so a single 0..255 ladder carries both
// appearances. RGBAAt hands back color.RGBA, the premultiplied read —
// an opaque token's channels read back verbatim (pxIs's note).
func zzGray8(px color.RGBA) int {
	return (int(px.R) + int(px.G) + int(px.B)) / 3
}

// zzSeamState builds the judged face: Changes view, a picked dirty file
// (a real diff behind the working pane card), the terminal panel open —
// the verdict's own state — and returns the tester plus the two cards'
// rects.
func zzSeamState(t *testing.T, dark bool) (tr *ui.Tester, bottom, term ui.Rect) {
	t.Helper()
	resetAppState()
	dir := scratchGitRepo(t, map[string]string{
		"hello.txt": "hello\nline two\nline three\n",
	})
	// The dirt: one worktree edit so the Changes list holds a picked
	// row and the working pane card carries a diff, the judged face.
	if err := writeWorktreeFile(dir+"/hello.txt", "hello\nline two\nCHANGED\nnew tail\n"); err != nil {
		t.Fatalf("dirty the worktree: %v", err)
	}
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	if tab == nil {
		t.Fatalf("the tab never opened")
	}
	tab.viewSel = viewChanges
	app.invalidate()
	tab.selFile = "hello.txt"
	app.invalidate()
	app.termOpen = true
	app.invalidate()
	app.termCollapsed = false
	app.invalidate()
	app.termZoom = false
	tr = ui.NewTester(app.view, float32(1200), float32(800))
	tr.SetDark(dark) // probe 先 SetDark — the capture idiom
	pump(tr, 10)
	var ok bool
	bottom, ok = tr.Find("diff pane")
	if !ok {
		t.Fatalf("the working diff pane never mounted: %v", tr.Texts())
	}
	term, ok = tr.Find("Terminal card")
	if !ok {
		t.Fatalf("the terminal card never mounted: %v", tr.Texts())
	}
	// One card must end where the other's sky begins — the seam the
	// verdict judged; any overlap is a different defect and no seam to
	// walk.
	if int(bottom.Y+bottom.H) > int(term.Y) {
		t.Fatalf("the cards overlap (%.1f..%.1f vs %.1f) — no seam to scan",
			bottom.Y, bottom.Y+bottom.H, term.Y)
	}
	return tr, bottom, term
}

// zzDumpPNG writes the probe's capture for the human's pixel read; a
// trivial byte count means the capture lied (diagnosticsPNG's own floor).
func zzDumpPNG(t *testing.T, tr *ui.Tester, name string) {
	t.Helper()
	settleShot(tr)
	var buf bytes.Buffer
	if err := png.Encode(&buf, tr.Image()); err != nil {
		t.Fatalf("encode %s: %v", name, err)
	}
	if buf.Len() < 1024 {
		t.Fatalf("%s: the PNG came back tiny (%d B)", name, buf.Len())
	}
	if !shotsEnabled() {
		return
	}
	p := filepath.Join("/tmp/diagnostics-png", name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
}

const (
	probeRowCellW = 440
	probeRowCellH = 112
	probeRowScale = 2
)

// listRowCell is one cell of the board.
type listRowCell struct {
	name  string
	state chrome.RowState
	// hover and focus drive the two live states; the rest are built in.
	hover bool
	focus bool
}

func listRowCells() []listRowCell {
	return []listRowCell{
		{name: "rest"},
		{name: "hover", hover: true},
		{name: "selected", state: chrome.RowState{Selected: true}},
		{name: "focus", focus: true},
		{name: "disabled", state: chrome.RowState{Disabled: true}, hover: true}, // hovered to prove "no wash"
		{name: "dirty", state: chrome.RowState{Dirty: true}},
		{name: "error", state: chrome.RowState{Failed: true}},
		{name: "loading", state: chrome.RowState{Loading: true}},
		{name: "drag", state: chrome.RowState{Dragging: true}},
	}
}

// listRowCellView draws one cell: a card on the window floor carrying a
// caps state label and the row itself. The drag cell keeps its clipping
// open so the float shadow can breathe over the card edge, as a lifted
// piece does.
func listRowCellView(cell listRowCell, dark bool) {
	ui.Current().SetTheme(appTheme(dark))
	tk := tokens(dark)
	sz := sizes()
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(tk.Floor), style.Padding(sz.Gap)).
		Children(func() {
			card := ui.Column().Style(style.Width(style.Fill), style.NoShrink(true), style.Background(tk.Surface), style.BorderWidth(sz.HairlineW), style.BorderColor(tk.BlockEdge), style.Radius(sz.CardRadius), style.Padding(sz.SheetInset), style.Gap(sz.XS)).
				Label(cell.name + " card")
			if !cell.state.Dragging {
				card.Style(style.Overflow(style.Clip))
			}
			card.Children(func() {
				ui.Text(strings.ToUpper(cell.name)).Style(style.FontSize(sz.CardCaps), style.FontWeight(600), style.LetterSpacing(0.10*sz.CardCaps), style.TextColor(tk.Muted), style.NoShrink(true))
				listRowSpecimen(tk, sz, cell)
			})
		})
}

// listRowSpecimen is the row itself: the same anatomy as a Changes row
// (status letter, name, directory, trailing counts), driven only by the
// family's state grammar.
func listRowSpecimen(tk theme, sz metrics, cell listRowCell) {
	row := ui.ButtonBase().Key("list row "+cell.name).
		Style(style.Height(sz.RowH), style.Width(style.Fill), style.NoShrink(true), style.Radius(sz.RadiusS), style.Padding(0, sz.Gap, 0, sz.Gap), style.Gap(sz.Gap)).
		Label("row " + cell.name)
	row.Style(chrome.RowFaceState(tk, cell.state))
	row = chrome.RowDisabled(row, cell.state)
	chrome.RowStateMark(row, cell.state, tk, sz)
	row = chrome.RowDragLift(row, cell.state, tk.Dark)
	row.Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(sz.Gap)).Children(func() {
			ui.Text("M").Style(style.Font(diffFont), style.FontSize(sz.MonoSize), style.TextColor(chrome.RowInk(tk, cell.state)), style.NoShrink(true))
			ui.Text("shell.go").Style(style.FontSize(sz.BodySize), style.TextColor(chrome.RowInk(tk, cell.state)), style.Shrink(1), style.MaxLines(1), style.MinWidth(sz.RowMinVis))
			ui.Text("cmd/serow").Style(style.FontSize(sz.BodySize), style.TextColor(chrome.RowMutedInk(tk, cell.state)), style.Shrink(1), style.MaxLines(1), style.MinWidth(0))
			ui.Spacer().Style(style.Grow(1))
			ui.Text("+12").Style(style.Font(diffFont), style.FontSize(sz.MonoSize), style.TextColor(chrome.RowVoice(cell.state, tk.Success)), style.NoShrink(true))
			ui.Text("−3").Style(style.Font(diffFont), style.FontSize(sz.MonoSize), style.TextColor(chrome.RowVoice(cell.state, tk.DeleText)), style.NoShrink(true))
			if cell.state.Dirty {
				// The dirty dot's slot (5px + one 4px step): the state
				// overlay owns the trailing padding, the content yields it.
				ui.Box().Style(style.Width(5+sz.XS), style.NoShrink(true))
			}
		})
	})
}

// renderListRowCell renders one cell and returns its image, the row's DIP
// rect, the name text's rect and the +count's rect. The live states are
// driven after the first frames: the pointer moves onto the row (hover),
// or Tab hands it the keyboard focus.
func renderListRowCell(t *testing.T, dark bool, cell listRowCell) (*image.RGBA, ui.Rect, ui.Rect, ui.Rect) {
	t.Helper()
	tr := ui.NewTester(func() { listRowCellView(cell, dark) }, float32(probeRowCellW), float32(probeRowCellH))
	tr.SetScale(probeRowScale)
	pump(tr, 3)
	if cell.hover || cell.focus {
		r, ok := tr.Find("row " + cell.name)
		if !ok {
			t.Fatalf("%s/%s: row never showed", themeName(dark), cell.name)
		}
		if cell.hover {
			tr.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
		}
		if cell.focus {
			tr.Key(0, ui.KeyTab)
		}
		pump(tr, 3)
	}
	r, ok := tr.Find("row " + cell.name)
	if !ok {
		t.Fatalf("%s/%s: row never showed", themeName(dark), cell.name)
	}
	name, ok := tr.Find("shell.go")
	if !ok {
		t.Fatalf("%s/%s: name never showed", themeName(dark), cell.name)
	}
	count, ok := tr.Find("+12")
	if !ok {
		t.Fatalf("%s/%s: count never showed", themeName(dark), cell.name)
	}
	return tr.Image(), r, name, count
}

func themeName(dark bool) string {
	if dark {
		return "dark"
	}
	return "light"
}

// --- pixel helpers (rects are DIPs; the image is probeRowScale px/DIP) ---

func probeRGBA(c style.Color) color.RGBA {
	return color.RGBA{R: c.R, G: c.G, B: c.B, A: 255}
}

func probeDist(a, b color.RGBA) int {
	dr, dg, db := int(a.R)-int(b.R), int(a.G)-int(b.G), int(a.B)-int(b.B)
	return dr*dr + dg*dg + db*db
}

func probeSample(img *image.RGBA, x, y float32) color.RGBA {
	return img.RGBAAt(int(x*probeRowScale), int(y*probeRowScale))
}

// probeScan reports whether the DIP rect carries want exactly.
func probeScan(img *image.RGBA, r ui.Rect, want style.Color) bool {
	x0 := int(r.X * probeRowScale)
	y0 := int(r.Y * probeRowScale)
	x1 := int((r.X + r.W) * probeRowScale)
	y1 := int((r.Y + r.H) * probeRowScale)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if pxIs(img.RGBAAt(x, y), want) {
				return true
			}
		}
	}
	return false
}

// probeClosest is the nearest distance from the rect's pixels to want —
// the text-ink check's measure, since glyph anti-aliasing never promises
// one exact pixel.
func probeClosest(img *image.RGBA, r ui.Rect, want style.Color) int {
	x0 := int(r.X * probeRowScale)
	y0 := int(r.Y * probeRowScale)
	x1 := int((r.X + r.W) * probeRowScale)
	y1 := int((r.Y + r.H) * probeRowScale)
	best := 1 << 30
	w := probeRGBA(want)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if d := probeDist(img.RGBAAt(x, y), w); d < best {
				best = d
			}
		}
	}
	return best
}

func probeRowMid(r ui.Rect) float32 { return r.Y + r.H/2 }

func checkListRowCell(t *testing.T, dark bool, tk theme, cell listRowCell, img *image.RGBA, row, name, count ui.Rect) {
	t.Helper()
	mid := probeRowMid(row)
	faceX := row.X + 4 // inside the row's leading padding, on the face
	face := func() color.RGBA { return probeSample(img, faceX, mid) }
	switch cell.name {
	case "rest":
		if got := face(); !pxIs(got, tk.Surface) {
			t.Errorf("%s/rest: face %v, want the card surface %v (no wash)",
				themeName(dark), got, tk.Surface)
		}
	case "hover":
		if got := face(); !pxIs(got, tk.Sunken2) {
			t.Errorf("%s/hover: face %v, want the raise face %v",
				themeName(dark), got, tk.Sunken2)
		}
		if pxIs(face(), tk.Accent) {
			t.Errorf("%s/hover: the accent leaked into a hover", themeName(dark))
		}
	case "selected":
		if got := face(); !pxIs(got, tk.Sunken) {
			t.Errorf("%s/selected: face %v, want the shelf %v",
				themeName(dark), got, tk.Sunken)
		}
		mark := ui.Rect{X: row.X + 1, Y: mid - 1, W: 2, H: 2}
		if !probeScan(img, mark, tk.Ink) {
			t.Errorf("%s/selected: the 2px ink left mark is missing", themeName(dark))
		}
	case "focus":
		// The ring is 2 DIP wide, one DIP outside the row: the strip just
		// off each edge must carry the accent. All four sides prove it is
		// not clipped.
		ring := []ui.Rect{
			{X: row.X - 4, Y: mid - 1, W: 3, H: 2},
			{X: row.X + row.W + 1, Y: mid - 1, W: 3, H: 2},
			{X: row.X + row.W/2 - 1, Y: row.Y - 4, W: 2, H: 3},
			{X: row.X + row.W/2 - 1, Y: row.Y + row.H + 1, W: 2, H: 3},
		}
		for i, strip := range ring {
			if !probeScan(img, strip, tk.Accent) {
				t.Errorf("%s/focus: ring side %d missing the accent (clipped?)",
					themeName(dark), i)
			}
		}
	case "disabled":
		// 40% ink, never a wash — the cell is under the pointer too.
		if got := face(); !pxIs(got, tk.Surface) {
			t.Errorf("%s/disabled: face %v, want the card surface %v (no wash)",
				themeName(dark), got, tk.Surface)
		}
		full := probeClosest(img, name, tk.Ink)
		forty := probeClosest(img, name, tk.Surface.Mix(tk.Ink, 0.4))
		if forty >= full {
			t.Errorf("%s/disabled: the name ink reads closer to full ink (d²=%d) than to 40%% (d²=%d)",
				themeName(dark), full, forty)
		}
		// The semantic voices dim with the rest of the row.
		fullCount := probeClosest(img, count, tk.Success)
		dimCount := probeClosest(img, count, tk.Surface.Mix(tk.Success, 0.4))
		if dimCount >= fullCount {
			t.Errorf("%s/disabled: the +count stays at full voice (d²=%d) instead of 40%% (d²=%d)",
				themeName(dark), fullCount, dimCount)
		}
	case "dirty":
		// The dot's slot: 5px at sz.gap in from the row's trailing edge.
		dot := ui.Rect{
			X: row.X + row.W - 11, Y: mid - 1,
			W: 2, H: 2,
		}
		if !probeScan(img, dot, tk.Muted) {
			t.Errorf("%s/dirty: the 5px muted dot is missing", themeName(dark))
		}
	case "error":
		edge := ui.Rect{X: row.X - 1, Y: mid - 1, W: 2, H: 2}
		if !probeScan(img, edge, tk.Deletion) {
			t.Errorf("%s/error: the 1px deletion edge is missing", themeName(dark))
		}
		if probeClosest(img, name, tk.Deletion) >= probeClosest(img, name, tk.Ink) {
			t.Errorf("%s/error: the name ink is not the deletion voice", themeName(dark))
		}
	case "loading":
		bar := ui.Rect{X: row.X + 8, Y: row.Y, W: row.W - 16, H: 1}
		if !probeScan(img, bar, tk.Muted) {
			t.Errorf("%s/loading: the 2px bar is missing from the row's top edge", themeName(dark))
		}
	case "drag":
		lift := ui.Rect{X: row.X - 1, Y: mid - 1, W: 2, H: 2}
		if !probeScan(img, lift, tk.HairlineStrong) {
			t.Errorf("%s/drag: the lifted piece's 1px line2 edge is missing", themeName(dark))
		}
	}
	// The row must never wear the accent except the focus ring.
	if cell.name != "focus" && !cell.state.Failed && probeScan(img, row, tk.Accent) {
		t.Errorf("%s/%s: the accent appears inside the row's box", themeName(dark), cell.name)
	}
}

// saveListRowBoard stitches the nine cells into a 3×3 board with hairline
// separators and writes it to bin/serow.
func saveListRowBoard(t *testing.T, dark bool, imgs []*image.RGBA) {
	t.Helper()
	if len(imgs) != 9 {
		t.Fatalf("board needs nine cells, got %d", len(imgs))
	}
	cw := imgs[0].Rect.Dx()
	ch := imgs[0].Rect.Dy()
	board := image.NewRGBA(image.Rect(0, 0, 3*cw, 3*ch))
	sep := probeRGBA(tokens(dark).HairlineStrong)
	for i, img := range imgs {
		col, row := i%3, i/3
		x, y := col*cw, row*ch
		draw.Draw(board, image.Rect(x, y, x+cw, y+ch), img, image.Point{}, draw.Src)
		probeStroke(board, x, y, cw, ch, sep)
	}
	name := fmt.Sprintf("../../bin/serow/probe-listrow-states-%s.png", themeName(dark))
	if !shotsEnabled() {
		return
	}
	f, err := os.Create(name)
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	if err := png.Encode(f, board); err != nil {
		f.Close()
		t.Fatalf("encode %s: %v", name, err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close %s: %v", name, err)
	}
	t.Logf("%s: wrote 9 states", name)
}

func probeStroke(img *image.RGBA, x, y, w, h int, c color.RGBA) {
	for i := x; i < x+w; i++ {
		img.SetRGBA(i, y, c)
		img.SetRGBA(i, y+h-1, c)
	}
	for j := y; j < y+h; j++ {
		img.SetRGBA(x, j, c)
		img.SetRGBA(x+w-1, j, c)
	}
}

func viewName(v viewKind) string {
	switch v {
	case viewGraph:
		return "graph"
	case viewFiles:
		return "files"
	}
	return fmt.Sprintf("view-%d", int(v))
}

// statusProbeSetup opens the given view over a 200-commit fixture and
// waits for the loaders to land.
func statusProbeSetup(t *testing.T, view viewKind) (*ui.Tester, *workspaceTab, string) {
	t.Helper()
	dir := statusProbeFixture(t)
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	t.Cleanup(resetAppState)
	tab.viewSel = view
	app.invalidate()
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	probeWaitCommits(t, tr, tab)
	pump(tr, 4)
	return tr, tab, dir
}

// statusProbeFixture builds a plain long history (no merges: pure
// volume is the real machine's shape).
func statusProbeFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if o, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, o)
		}
	}
	run("init", "-q", "--initial-branch=main")
	run("config", "user.name", "Charlie")
	run("config", "user.email", "charlie@example.com")
	if err := os.WriteFile(dir+"/readme.md", []byte("# the long walk\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-q", "-m", "the trunk's base")
	for i := 1; i <= 200; i++ {
		if err := os.WriteFile(dir+"/walk.txt", fmt.Appendf(nil, "step %d\n", i), 0o644); err != nil {
			t.Fatal(err)
		}
		run("add", ".")
		run("commit", "-q", "-m", "the walk's step")
	}
	return dir
}

// r6Same is the byte-equal pixel read (sameInk's exact-equality rule:
// solid fills and tokens, no tolerance).
func r6Same(p color.RGBA, c style.Color) bool {
	return p.R == c.R && p.G == c.G && p.B == c.B
}

// r6Washes recomputes the line washes mygo mixes over the family feed
// (ui/editor/theme.go diff(): line mix 0.12 light / 0.2 dark over the
// theme Background with Added/Deleted — codeTheme now feeds
// tk.success/tk.deletion, so the replica here uses the tokens).
func r6Washes(dark bool, tk theme) map[string]style.Color {
	line := float32(0.12)
	if dark {
		line = 0.2
	}
	return map[string]style.Color{
		"addedLine":   labMix(tk.Surface, tk.Success, line),
		"deletedLine": labMix(tk.Surface, tk.Deletion, line),
	}
}

// tokenHue walks oklch's H of a color (token.go's own round-trip).
func tokenHue(c style.Color) float64 {
	h := bubble.OKColorFromStyle(c).H
	if h < 0 {
		h += 360
	}
	return h
}

func hueGap(a, b float64) float64 {
	d := math.Abs(a - b)
	if d > 180 {
		d = 360 - d
	}
	return d
}

// r6CoreInk walks a rect and returns the pixel furthest from the face
// surface together with its delta from the wanted token ink.
func r6CoreInk(img *image.RGBA, r ui.Rect, face style.Color, want style.Color) (color.RGBA, int) {
	var best color.RGBA
	bestD := -1
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			p := img.RGBAAt(x, y)
			got := style.Color{R: p.R, G: p.G, B: p.B}
			offFace := deltaInk(got, face)
			if offFace > bestD {
				bestD = offFace
				best = p
			}
		}
	}
	if bestD < 0 {
		return best, 0
	}
	return best, deltaInk(style.Color{R: best.R, G: best.G, B: best.B}, want)
}

// r6Col colors a read-back pixel the pCol way.
func r6Col(p color.RGBA) string { return fmt.Sprintf("#%02x%02x%02x", p.R, p.G, p.B) }

// r7rgb byte-splits a token color.
func r7rgb(c style.Color) [3]uint8 { return [3]uint8{c.R, c.G, c.B} }

// r7Count counts the device pixels of rect whose rgb byte-equal want.
func r7Count(img *image.RGBA, rect ui.Rect, want [3]uint8) int {
	hits := 0
	for y := int(rect.Y); y < int(rect.Y+rect.H); y++ {
		for x := int(rect.X); x < int(rect.X+rect.W); x++ {
			r, g, b, _ := img.RGBAAt(x, y).RGBA()
			if uint8(r>>8) == want[0] && uint8(g>>8) == want[1] && uint8(b>>8) == want[2] {
				hits++
			}
		}
	}
	return hits
}

// within reports |got-want| <= tol.
func within(got, want, tol float32) bool {
	d := got - want
	if d < 0 {
		d = -d
	}
	return d <= tol
}

// flatScanX walks x from x0 toward x1 inside the y band until a pixel
// stops reading the band's own background (sampled at x0+dx, mid y) —
// the row's first painted content column, or 0 when nothing broke free.
func flatScanX(img *image.RGBA, yTop, yBot, x0, x1 int) int {
	bg := img.RGBAAt(x0, (yTop+yBot)/2)
	for x := x0; x != x1; {
		for y := yTop; y <= yBot; y++ {
			if img.RGBAAt(x, y) != bg {
				return x
			}
		}
		if x1 > x0 {
			x++
		} else {
			x--
		}
	}
	return 0
}

// inkBox gathers the bounding box of pixels inside rect that sit near
// any of the voices (channel-wise tolerance), for midline probes.
func inkBox(img *image.RGBA, r ui.Rect, voices ...[3]int) (top, bot, left, right int) {
	top, left, bot, right = -1, -1, -1, -1
	x0, y0 := int(r.X), int(r.Y)
	for y := y0; y < y0+int(r.H); y++ {
		for x := x0; x < x0+int(r.W); x++ {
			c := img.RGBAAt(x, y)
			cr, cg, cb := int(c.R), int(c.G), int(c.B)
			for _, v := range voices {
				if absII(cr, v[0]) <= 48 && absII(cg, v[1]) <= 48 && absII(cb, v[2]) <= 48 {
					if top < 0 {
						top = y
					}
					bot = y
					if left < 0 || x < left {
						left = x
					}
					if x > right {
						right = x
					}
					break
				}
			}
		}
	}
	return
}

// voice3 lifts a theme color to the probe's channel triple.
func voice3(c style.Color) [3]int { return [3]int{int(c.R), int(c.G), int(c.B)} }

// midOf reports a midline, or 0 when the box found no ink.
func midOf(top, bot int) int {
	if top < 0 {
		return 0
	}
	return (top + bot) / 2
}

func mustFind(t *testing.T, tr *ui.Tester, s string) ui.Rect {
	t.Helper()
	r, ok := tr.Find(s)
	if !ok {
		t.Fatalf("alignment audit: %q never showed: %v", s, tr.Texts())
	}
	return r
}

// f rounds a float for the log table.
func f(v float32) string { return fmt.Sprintf("%.1f", v) }

func pH(c interface{ RGBA() (r, g, b, a uint32) }) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8&0xff, g>>8&0xff, b>>8&0xff)
}

func pCol(c style.Color) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

func pRect(v ui.Rect) string {
	return fmt.Sprintf("{x %.1f y %.1f w %.1f h %.1f}", v.X, v.Y, v.W, v.H)
}

func pSetup(t *testing.T, w, h int, dark bool) (*ui.Tester, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(w), float32(h))
	if dark {
		tr.SetDark(true)
	}
	pump(tr, 8)
	return tr, dir
}

// colTransitions prints the vertical color transitions along one image
// column, so the logs read as a seam ledger (one line per change).
func colTransitions(t *testing.T, tr *ui.Tester, x, y0, y1 int, banner string) {
	t.Helper()
	img := tr.Image()
	prev := ""
	for y := y0; y <= y1; y++ {
		hex := pH(img.RGBAAt(x, y))
		if hex != prev {
			t.Logf("%s x=%d y=%3d %s", banner, x, y, hex)
			prev = hex
		}
	}
}

// statusH keeps the literal out of the probe (the sheet's statusH line).
func statusH() float32 { return sizes().StatusH }

func execLook() (string, error) { return exec.LookPath("git") }

func gRect(v ui.Rect) string {
	return fmt.Sprintf("{x %.1f y %.1f w %.1f h %.1f}", v.X, v.Y, v.W, v.H)
}

func gCol(c style.Color) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

// d4Repo builds a stash-free one-commit repository with a dirty working
// tree: the stashes empty state must read the verb button ENABLED
// (backend can stash, tree holds changes) so its painted face supports
// the edge pins. The disabled no-face branch is measured on a clean
// twin.
func d4Repo(t *testing.T, dirty bool) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "--initial-branch=main")
	run("config", "user.name", "Charlie")
	run("config", "user.email", "cha***@example.com")
	run("config", "commit.gpgsign", "false")
	if err := exec.Command("sh", "-c",
		fmt.Sprintf("printf 'package main\\nfunc main() {}\\n' > %s/main.go", dir)).Run(); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-q", "-m", "the only commit")
	if dirty {
		if err := exec.Command("sh", "-c",
			fmt.Sprintf("printf '// an edit awaiting the stash\\n' >> %s/main.go", dir)).Run(); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// dSetup opens the app on a scratch repository at a given view — the
// probe rigs are per-file so this one stays self-contained (tracked
// fixtures only: gitRun, filesDumpRepo, dumpGitRepo, pump).
func dSetup(t *testing.T, w, h int, dark bool, dir string) (*ui.Tester, *workspaceTab) {
	t.Helper()
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(w), float32(h))
	if dark {
		tr.SetDark(true)
	}
	pump(tr, 8)
	return tr, app.tab()
}

// dWaitTreeRow pumps until the files tree lists and the named row shows.
func dWaitTreeRow(t *testing.T, tr *ui.Tester, tab *workspaceTab, dir, name string) ui.Rect {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	listed := false
	for time.Now().Before(deadline) {
		var failed bool
		_, listed, _, failed = tab.treeListing(dir)
		if failed {
			t.Fatalf("TreeDir %q failed", dir)
		}
		pump(tr, 2)
		if r, ok := tr.Find(name); ok {
			return r
		}
	}
	if !listed {
		t.Fatalf("TreeDir %q never listed", dir)
	}
	t.Fatalf("tree row %q never showed", name)
	return ui.Rect{}
}

func dPixel(img *image.RGBA, x, y int) [3]int {
	c := img.RGBAAt(x, y)
	return [3]int{int(c.R), int(c.G), int(c.B)}
}

func dDelta(a, b [3]int) int {
	d := max(b[2]-a[2], max(a[2]-b[2], max(b[1]-a[1], max(a[1]-b[1], a[0]-b[0]))))
	return d
}

func dThemeName(dark bool) string {
	if dark {
		return "dark"
	}
	return "light"
}

func colorAt(p [3]int) color.RGBA {
	// pxIs compares channels verbatim (opaque tokens pass through the
	// premultiplied RGBA unchanged), so an opaque rgb projection keeps
	// the comparison honest.
	return color.RGBA{R: uint8(p[0]), G: uint8(p[1]), B: uint8(p[2]), A: 255}
}

// d8Books renders the settings surface at the window's own size.
func d8Books(t *testing.T, dark bool, pane int) *ui.Tester {
	t.Helper()
	resetAppState()
	app.settingsPane.Set(pane)
	tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWindowBook()))
	tr.SetDark(dark)
	pump(tr, 6)
	return tr
}

func p4Wait(t *testing.T, tr *ui.Tester, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		pump(tr, 2)
	}
	t.Fatalf("p4: %s never landed: %v", what, tr.Texts())
}

func selectedRowBand(img *image.RGBA, card ui.Rect, scale int, tk theme) (ui.Rect, bool) {
	if scale < 1 {
		scale = 1
	}
	halfW := int((card.W-2*float32(8))*float32(scale)) / 2
	bx0 := int(card.X*float32(scale)) + 1
	bx1 := int((card.X+card.W)*float32(scale)) - 1
	by0 := int(card.Y*float32(scale)) + 1
	by1 := int((card.Y+card.H)*float32(scale)) - 1
	x0, y0, x1, y1 := -1, -1, -1, -1
	for y := by0; y <= by1; y++ {
		cnt, cL, cR := 0, -1, -1
		for x := bx0; x <= bx1; x++ {
			if pxIs(img.RGBAAt(x, y), tk.Sunken) {
				cnt++
				if cL < 0 {
					cL = x
				}
				cR = x
			}
		}
		if cnt < halfW || cL < 0 {
			continue
		}
		// The 2 DIP ink mark starts one hairline into the row: its
		// device span is [cL+scale, cL+3*scale). Every pixel there must
		// read ink — the filter's shelf band carries no such bar.
		ok := true
		for dx := scale; dx < 3*scale; dx++ {
			if !pxIs(img.RGBAAt(cL+dx, y), tk.Ink) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		if y0 < 0 {
			y0 = y
		}
		y1 = y
		if x0 < 0 || cL < x0 {
			x0 = cL
		}
		if cR > x1 {
			x1 = cR
		}
	}
	if x0 < 0 {
		return ui.Rect{}, false
	}
	return ui.Rect{
		X: float32(x0) / float32(scale),
		Y: float32(y0) / float32(scale),
		W: float32(x1-x0+1) / float32(scale),
		H: float32(y1-y0+1) / float32(scale),
	}, true
}
