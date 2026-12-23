package serow

// pickers_test.go covers branch, repo and float pickers.

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/session"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// fx3Repo is the fix fixture with a clean working set.
func fx3Repo(t *testing.T, extraBranches int) string {
	t.Helper()
	dir := flt2Repo(t, extraBranches)
	gitRun(t, dir, "checkout", "--", "code.go")
	if err := os.Remove(dir + "/untracked.txt"); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return dir
}

// fx3Runs walks one device-px column and returns the [start,end] runs
// whose pixel satisfies want (the finder probe's flt2ScanRuns, local
// so this file stands when the probe files are cleaned up).
func fx3Runs(img *image.RGBA, x, y0, y1 int, want func(color.RGBA) bool) [][2]int {
	runs := [][2]int{}
	start, open := -1, false
	for y := y0; y <= y1; y++ {
		p := img.RGBAAt(x, y)
		if want(p) {
			if !open {
				start, open = y, true
			}
		} else if open {
			runs = append(runs, [2]int{start, y - 1})
			open = false
		}
	}
	if open {
		runs = append(runs, [2]int{start, y1})
	}
	return runs
}

// fx3In reports whether a sits wholly inside b.
func fx3In(a, b ui.Rect) bool {
	return a.X >= b.X && a.Y >= b.Y && a.X+a.W <= b.X+b.W && a.Y+a.H <= b.Y+b.H
}

// fx3OpenPicker opens the branch picker over a prepared app and waits
// for its rows: it returns the plate, the labeled scroll viewport, the
// anchor item and the tab's branch snapshot (the loader's ordering:
// current first, the rest alphabetized).
func fx3OpenPicker(t *testing.T, tr *ui.Tester) (panel, scroll, anchor ui.Rect, list []string) {
	t.Helper()
	if err := tr.Click("Current branch main; switch branch"); err != nil {
		t.Fatalf("branch widget never showed: %v", err)
	}
	landed := false
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && !landed {
		tr.Frame()
		time.Sleep(20 * time.Millisecond)
		_, landed = tr.Find("b01")
	}
	if !landed {
		t.Fatalf("the picker's rows never landed: %v", tr.Texts())
	}
	wt := app.tab()
	wt.mu.Lock()
	list = append([]string(nil), wt.branches...)
	wt.mu.Unlock()
	var ok bool
	panel, ok = tr.Find("Branch picker")
	if !ok {
		t.Fatalf("the picker plate missing: %v", tr.Texts())
	}
	scroll, ok = tr.Find("Branch list")
	if !ok {
		t.Fatalf("the row scroll's labeled viewport missing: %v", tr.Texts())
	}
	anchor, ok = tr.Find("Current branch main; switch branch")
	if !ok {
		t.Fatal("the anchor item missing")
	}
	// The filter keeps its AutoFocus (the finder's exonerated line —
	// pinned here so the Scroll rework cannot quietly drop it).
	if _, ok := tr.Find("Switch or type to create a branch…"); !ok {
		t.Fatal("the filter's placeholder missing")
	}
	return panel, scroll, anchor, list
}

// HOVER_DUMP=1 writes the pre/post frames next to each other so a human
// (or the shell) can see the wash the regression asserts.
func dumpHoverFrames(t *testing.T, before, after *image.RGBA) {
	t.Helper()
	if os.Getenv("HOVER_DUMP") == "" {
		return
	}
	for name, img := range map[string]*image.RGBA{"before": before, "after": after} {
		f, err := os.Create("/tmp/switch_hover_" + name + ".png")
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
}

func cloneFrame(img *image.RGBA) *image.RGBA {
	dst := image.NewRGBA(img.Bounds())
	draw.Draw(dst, dst.Bounds(), img, img.Bounds().Min, draw.Src)
	return dst
}

func flt2Repo(t *testing.T, extraBranches int) string {
	t.Helper()
	dir := dumpGitRepo(t)
	for i := 1; i <= extraBranches; i++ {
		gitRun(t, dir, "branch", fmt.Sprintf("b%02d", i))
	}
	return dir
}

// flt2Px reads one device pixel as [r,g,b].
func flt2Px(img *image.RGBA, x, y int) [3]uint8 {
	r, g, b, _ := img.RGBAAt(x, y).RGBA()
	return [3]uint8{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8)}
}

// flt2ScanRuns walks a column and returns the [start,end] runs whose
// pixel matches want.
func flt2ScanRuns(img *image.RGBA, x, y0, y1 int, want func(r, g, b uint8) bool) [][2]int {
	runs := [][2]int{}
	start, open := -1, false
	for y := y0; y <= y1; y++ {
		p := flt2Px(img, x, y)
		if want(p[0], p[1], p[2]) {
			if !open {
				start, open = y, true
			}
		} else if open {
			runs = append(runs, [2]int{start, y - 1})
			open = false
		}
	}
	if open {
		runs = append(runs, [2]int{start, y1})
	}
	return runs
}

// probeShot writes the tester's frame to bin/serow/<name>.png.
func probeShot(t *testing.T, tr *ui.Tester, name string) {
	t.Helper()
	if !shotsEnabled() {
		return
	}
	settleShot(tr)
	out := "../../bin/serow"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(out + "/" + name + ".png")
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, tr.Image()); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// probeWaitCommits pumps until the history walk lands (Graph's loader
// answers off the UI thread).
func probeWaitCommits(t *testing.T, tr *ui.Tester, tab *workspaceTab) {
	t.Helper()
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && len(tab.commitsSnapshot()) == 0 {
		pump(tr, 3)
	}
	if len(tab.commitsSnapshot()) == 0 {
		t.Fatalf("the history walk never landed: %v", tr.Texts())
	}
}

// fBase is the overflow fixture's file label (path == base name: the
// fixture commits at the repo root).
func fBase(i int) string {
	return fmt.Sprintf("a-very-long-overflow-seat-label-number-%02d-well-past-the-ceiling-chip.txt", i)
}

// f2Setup opens the app on the overflow fixture, collapsed sidebar (the
// strip's overflow rig: five 220-ceiling seats), and returns the tester,
// tab and the five labels.
func f2Setup(t *testing.T, dark bool) (*ui.Tester, *workspaceTab, []string) {
	t.Helper()
	resetAppState()
	dir := stripOverflowRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	if dark {
		tr.SetDark(true)
	}
	pump(tr, 8)
	app.sidebarCollapsed = true
	app.invalidate()
	pump(tr, 4)
	wt := app.tab()
	var labels []string
	for i := range 5 {
		app.openCodeTab(wt, fBase(i))
		fWantEditor(t, tr, wt, i)
		labels = append(labels, fBase(i))
	}
	pump(tr, 4)
	return tr, wt, labels
}

// fStripRect is the strip's viewport (the reveal test's own accounting).
func fStripRect(t *testing.T, tr *ui.Tester) ui.Rect {
	t.Helper()
	sz := sizes()
	card := mustFind(t, tr, "reader pane")
	return ui.Rect{X: card.X, Y: card.Y + sz.HairlineW, W: card.W, H: sz.TabRowH}
}

// fWantEditor lands the code tab's editor: only a built face (its
// reader doc loaded, its State born) can hold a pen.
func fWantEditor(t *testing.T, tr *ui.Tester, wt *workspaceTab, idx int) *editor.State {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 4)
		wt.mu.Lock()
		st := wt.openFiles[idx].ed
		wt.mu.Unlock()
		if st != nil {
			return st
		}
	}
	t.Fatalf("tab %d's editor never built", idx)
	return nil
}

// fPx samples the DIP point (x, y) in the tester's device-pixel image.
func fPx(img *image.RGBA, w, h int, x, y float32) [3]int {
	sx := float32(img.Rect.Max.X) / float32(w)
	sy := float32(img.Rect.Max.Y) / float32(h)
	c := img.RGBAAt(int(x*sx+0.5), int(y*sy+0.5))
	return [3]int{int(c.R), int(c.G), int(c.B)}
}

// fNarrowSeed builds the overflow fixture with seven seats and writes
// the restore session (sidebar standing, active = the tail).
func fNarrowSeed(t *testing.T, dir string) {
	t.Helper()
	files := make([]session.OpenFile, 7)
	for i := range 7 {
		files[i] = session.OpenFile{Kind: "code", Path: fBase(i)}
	}
	sess := session.Data{
		RecentRepos: []string{dir},
		// viewChanges (not the Files view): the fixture's own tree would
		// label rows with the same file names the seats carry — Find
		// can't tell the two apart, and the Changes list carries neither.
		Tabs: []session.TabRecord{{
			Path:       dir,
			View:       viewNames[viewChanges],
			SidebarW:   250,
			OpenFiles:  files,
			ActiveFile: 6,
		}},
		Active: 0,
	}
	body, err := json.Marshal(sess)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := writeSessionFile(body); err != nil {
		t.Fatalf("writeSessionFile: %v", err)
	}
}

// fNarrowRestore runs the whole restore chain at 900x720 (the sidebar
// standing): loadSession, build, settle.
func fNarrowRestore(t *testing.T, name string, dark bool) (*ui.Tester, *workspaceTab) {
	t.Helper()
	resetAppState()
	dir := stripOverflowRepoN(t, 7)
	fNarrowSeed(t, dir)
	app.loadSession()
	wt := app.tab()
	if wt == nil {
		t.Fatalf("%s: no tab restored", name)
	}
	wt.mu.Lock()
	got := wt.activeFile
	wt.mu.Unlock()
	if got != 6 {
		t.Fatalf("%s: restored activeFile = %d, want 6", name, got)
	}
	tr := ui.NewTester(app.view, float32(900), float32(720))
	if dark {
		tr.SetDark(true)
	}
	return tr, wt
}

// stripOverflowRepoN builds the overflow fixture with n seats whose
// labels each clamp to the 220 chip ceiling.
func stripOverflowRepoN(t *testing.T, n int) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init")
	run("config", "user.email", "probe@zeta")
	run("config", "user.name", "probe")
	run("config", "commit.gpgsign", "false")
	for i := range n {
		name := filepath.Join(dir, fBase(i))
		if err := os.WriteFile(name, fmt.Appendf(nil, "overflow fixture #%d\n", i), 0o644); err != nil {
			t.Fatal(err)
		}
		run("add", ".")
	}
	out, err := exec.Command("git", "-C", dir, "commit", "-m", "overflow fixture").CombinedOutput()
	if err != nil {
		t.Fatalf("commit: %v\n%s", err, out)
	}
	return dir
}

// r8HoverAt parks the pointer far from the row, samples quiet, hovers
// the rect's center, samples washed. Returns both reads.
func r8HoverAt(t *testing.T, tr *ui.Tester, r ui.Rect, px, py int) (quiet, washed [3]int) {
	t.Helper()
	tr.MoveTo(ui.Point{X: 2, Y: 2})
	tr.Advance(300 * time.Millisecond)
	pump(tr, 4)
	quiet = dPixel(tr.Image(), px, py)
	tr.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tr.Advance(300 * time.Millisecond)
	pump(tr, 4)
	washed = dPixel(tr.Image(), px, py)
	return quiet, washed
}

// r8WashSpeaks pins the two-part verdict: the pixel moved at least one
// channel (a wash speaks at all) and the move reads the hairline dose —
// relational, because hairline is an alpha token over an unknown base.
func r8WashSpeaks(t *testing.T, name string, dark bool, quiet, washed [3]int) {
	t.Helper()
	if d := dDelta(quiet, washed); d < 1 {
		t.Errorf("R8 %s: hover wash still absent: quiet=%v washed=%v delta=%d", name, quiet, washed, d)
		return
	}
	base := colorAt(quiet)
	baseCol := s.RGBA(base.R, base.G, base.B, 1)
	got := colorAt(washed)
	var ok bool
	if dark {
		// dark hairline is white at 0.06: every channel climbs.
		ok = washedOver(got, baseCol)
	} else {
		// light hairline is black at 0.06: every channel eases down.
		ok = washedUnder(got, baseCol)
	}
	if !ok {
		t.Errorf("R8 %s: the hovered pixel %v is not the hoverFace hairline dose over the quiet base %v", name, washed, quiet)
	}
}

// r8Exact pins an opaque-token verdict byte-exact.
func r8Exact(t *testing.T, name string, got [3]int, want s.Color) {
	t.Helper()
	if !pxIs(colorAt(got), want) {
		t.Errorf("R8 %s: pixel %v is not the standing token %v byte-exact", name, got, want)
	}
}

// The fixture rows use the 36px float pitch.
func szRowH() float32 { return sizes().FloatRowH }
