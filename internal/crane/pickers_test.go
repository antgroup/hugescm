package crane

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
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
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

func TestFixR3PickerScrollReveal(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	sz := sizes()
	type measured struct {
		name      string
		pitch     float32
		textH     float32
		viewportH float32
	}
	var book []measured
	for _, dark := range []bool{true, false} {
		name := "dark"
		if !dark {
			name = "light"
		}
		t.Run(name, func(t *testing.T) {
			resetAppState()
			fx3NewTester := func() *ui.Tester {
				tr := ui.NewTester(app.view, 1100, 720)
				if dark {
					tr.SetDark(true)
				}
				return tr
			}
			if err := app.openTab(fx3Repo(t, 40)); err != nil {
				t.Fatalf("open: %v", err)
			}
			tr := fx3NewTester()
			tr.Frame()
			pump(tr, 4)
			panel, scroll, anchor, list := fx3OpenPicker(t, tr)
			if len(list) != 42 {
				t.Fatalf("%s: branch list = %d rows, want 42 (main + b01..b40 + feature/lane)", name, len(list))
			}
			// (d1) The AttachTo pairing survives: the plate grows UP
			// from the status bar item, and the plate stays whole
			// inside the window (the finder's clamp evidence: a bare
			// panel got clamped to h=681 while its content ran 1250).
			if panel.Y+panel.H > anchor.Y+0.5 {
				t.Errorf("%s: plate bottom %.1f sits below the anchor's top %.1f — the upward pairing leaked", name, panel.Y+panel.H, anchor.Y)
			}
			if !fx3In(panel, ui.Rect{X: 0, Y: 0, W: 1100, H: 720}) {
				t.Errorf("%s: plate rect %s runs outside the window", name, gRect(panel))
			}
			t.Logf("%s: plate %s viewport %s", name, gRect(panel), gRect(scroll))
			// The row pitch is the Command Center's 36.
			r1, ok1 := tr.Find("b01")
			r2, ok2 := tr.Find("b02")
			if !ok1 || !ok2 {
				t.Fatalf("%s: the first rows missing: %v", name, tr.Texts())
			}
			pitch := r2.Y - r1.Y
			if pitch != sz.FloatRowH {
				t.Errorf("%s: row pitch %.1f — want the CC's %.0f exactly (a gap would read %.0f)", name, pitch, sz.FloatRowH, sz.FloatRowH+6)
			}
			wantViewH := float32(ccRowsVisible) * sz.FloatRowH
			if d := scroll.H - wantViewH; d < -0.5 || d > 0.5 {
				t.Errorf("%s: row viewport H %.1f — want the CC's %d-row ceiling %v", name, scroll.H, ccRowsVisible, wantViewH)
			}
			book = append(book, measured{name: name, pitch: pitch, textH: r1.H, viewportH: scroll.H})
			// (a) The keyboard pick walks INSIDE the viewport now: 25
			// Down later the pick is b25's row, its rect wholly inside
			// the labeled scroll (the finder's case: rect y=1222, the
			// window never showed it).
			for range 25 {
				tr.TypeKey(ui.Modifiers(0), ui.KeyDown, "")
			}
			tr.Frame()
			pump(tr, 4)
			if app.bpSel != 25 {
				t.Fatalf("%s: bpSel = %d after 25×Down, want 25", name, app.bpSel)
			}
			if got := list[app.bpSel]; got != "b25" {
				t.Fatalf("%s: the pick landed on %q, want b25", name, got)
			}
			pickRow, ok := tr.Find("b25")
			if !ok {
				t.Fatalf("%s: the picked row's text missing", name)
			}
			if !fx3In(pickRow, scroll) {
				t.Errorf("%s: picked row %s outside the scroll viewport %s — the keyboard walked invisible again", name, gRect(pickRow), gRect(scroll))
			}
			// The pick wash: after the reveal the viewport shows the
			// pick, and its sunken2 wash is the ONLY one the picker
			// paints on that column — the current branch's standing
			// wash rides row 0, which the ten-row ceiling legitimately
			// scrolled out (the wash belongs to the row; the scroll
			// owns the visibility; the two-ink account is pinned on a
			// small list in TestFixR3PickerCurrentPickTwoWashes). One
			// row tall, its box covering the picked row's own rect.
			// (The scan is bounded to the viewport: the plate/shadow's
			// own inks may coincide with sunken2 elsewhere in the
			// window — light's edge — and they are not the list's.)
			tk := tokens(dark)
			sunken := func(p color.RGBA) bool { return pxIs(p, tk.Sunken) }
			img := tr.Image()
			cx := int(scroll.X + scroll.W/2)
			runs := fx3Runs(img, cx, int(scroll.Y), int(scroll.Y+scroll.H), sunken)
			if len(runs) != 1 {
				t.Errorf("%s: sunken2 runs %v in the viewport column — want exactly 1 (the pick)", name, runs)
			} else {
				h := runs[0][1] - runs[0][0] + 1
				if h != int(sz.FloatRowH) {
					t.Errorf("%s: the pick's sunken2 run is %dpx tall, want one %vDIP row", name, h, sz.FloatRowH)
				}
				if !(float32(runs[0][0]) <= pickRow.Y+0.5 && float32(runs[0][1])+1 >= pickRow.Y+pickRow.H-0.5) {
					t.Errorf("%s: the sunken2 run [%d,%d] does not cover the picked row's rect %s", name, runs[0][0], runs[0][1], gRect(pickRow))
				}
			}
			// The reveal is one-shot and never hijacks the pick's own
			// scroll (the strip's F1 discipline): a manual Y stands
			// through pumping with no pick change, and the next pick
			// change re-reveals.
			app.bpListSc.Y = 2 * sz.FloatRowH
			tr.Frame()
			pump(tr, 4)
			if app.bpListSc.Y != 2*sz.FloatRowH {
				t.Errorf("%s: the user's scroll drifted to %.1f with no pick change — the reveal did not stand down", name, app.bpListSc.Y)
			}
			tr.TypeKey(ui.Modifiers(0), ui.KeyDown, "")
			tr.Frame()
			pump(tr, 4)
			p26, ok := tr.Find("b26")
			if !ok {
				t.Fatalf("%s: the next pick's row missing", name)
			}
			if !fx3In(p26, scroll) {
				t.Errorf("%s: the next pick's row %s outside the viewport %s — a pick change must re-reveal", name, gRect(p26), gRect(scroll))
			}
			// (no wrap) The clamp: ↓ past the tail and ↑ past the head
			// stick inside the list — wrap-around is the float-9 HOLD,
			// this pin only proves the boundary never trips.
			for range 60 {
				tr.TypeKey(ui.Modifiers(0), ui.KeyDown, "")
			}
			tr.Frame()
			if app.bpSel != len(list)-1 {
				t.Errorf("%s: bpSel = %d at the tail clamp, want %d", name, app.bpSel, len(list)-1)
			}
			for range 60 {
				tr.TypeKey(ui.Modifiers(0), ui.KeyUp, "")
			}
			tr.Frame()
			if app.bpSel != 0 {
				t.Errorf("%s: bpSel = %d at the head clamp, want 0", name, app.bpSel)
			}
			// The reopen resets to the top row with a fresh scroll
			// (the loader's current-first ordering), and cleanliness
			// for the theme loop.
			tr.Click("Current branch main; switch branch")
			tr.Frame()
			time.Sleep(20 * time.Millisecond)
			tr.Click("Current branch main; switch branch")
			tr.Frame()
			time.Sleep(20 * time.Millisecond)
			pump(tr, 2)
			resetAppState()
		})
	}
	// 双主题 rect 相等: the pitch, the row text height and the viewport
	// ceiling read identically in both themes (float-8's ledger line).
	if len(book) == 2 {
		a, b := book[0], book[1]
		if a.pitch != b.pitch || a.textH != b.textH || a.viewportH != b.viewportH {
			t.Errorf("themes disagree: %v", book)
		}
	}
}

// TestFixR3PickerCurrentPickTwoWashes pins the current-vs-pick double
// ink account (float-1's acceptance, the small-list half): with the
// whole list inside the viewport and the pick moved AWAY from the
// current branch (not to the adjacent row — two adjacent washes kiss
// and read as one run on a center-column scan), the picker paints
// exactly TWO sunken2 runs — the current branch's standing wash on the
// list's top row (main, the loader's current-first ordering) and the
// pick's moving one on b02 — each exactly one row tall, one row of
// transparent-between apart.
func TestFixR3PickerCurrentPickTwoWashes(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	sz := sizes()
	resetAppState()
	if err := app.openTab(fx3Repo(t, 3)); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 4)
	_, scroll, _, list := fx3OpenPicker(t, tr)
	if len(list) != 5 {
		t.Fatalf("branch list = %d rows, want 5", len(list))
	}
	tr.TypeKey(ui.Modifiers(0), ui.KeyDown, "")
	tr.TypeKey(ui.Modifiers(0), ui.KeyDown, "")
	tr.Frame()
	pump(tr, 4)
	if app.bpSel != 2 {
		t.Fatalf("bpSel = %d after two Down, want 2", app.bpSel)
	}
	tk := tokens(true)
	sunken := func(p color.RGBA) bool { return pxIs(p, tk.Sunken) }
	img := tr.Image()
	cx := int(scroll.X + scroll.W/2)
	runs := fx3Runs(img, cx, int(scroll.Y), int(scroll.Y+scroll.H), sunken)
	if len(runs) != 2 {
		t.Fatalf("sunken2 runs %v in the viewport column — want exactly 2 (the current branch's standing wash + the pick's moving one)", runs)
	}
	h0 := runs[0][1] - runs[0][0] + 1
	h1 := runs[1][1] - runs[1][0] + 1
	if h0 != int(sz.FloatRowH) || h1 != int(sz.FloatRowH) {
		t.Errorf("the two washes are %dpx and %dpx tall — want one %vDIP row each", h0, h1, sz.FloatRowH)
	}
	if d := runs[1][0] - runs[0][0]; d != 2*int(sz.FloatRowH) {
		t.Errorf("the two washes' starts sit %dpx apart — want one skipped row (2·%v): main, then b02", d, sz.FloatRowH)
	}
	// The standing wash sits one skipped row ABOVE the pick's; the
	// capsTitle rides the scroll above it (the section head scrolls
	// with the rows it names, the CC's own lexical order), so row 0 is
	// not the viewport's literal top — the pair's structure (two rows,
	// one transparent between) is the pin here.
	pickRow, ok := tr.Find("b02")
	if !ok {
		t.Fatalf("the picked row's text missing: %v", tr.Texts())
	}
	if !(float32(runs[1][0]) <= pickRow.Y+0.5 && float32(runs[1][1])+1 >= pickRow.Y+pickRow.H-0.5) {
		t.Errorf("the second wash [%d,%d] does not cover the picked b02 row's rect %s", runs[1][0], runs[1][1], gRect(pickRow))
	}
	resetAppState()
}

// TestFixR3PickerEnterActivates pins the Enter leg of the picker's
// keyboard chain (float-7's vocabulary, one panel at a time): Enter on
// a CLEAN tree walks pickBranch's gate and switches to the picked
// branch — the branch chip's own name follows, and the popover stands
// down.
func TestFixR3PickerEnterActivates(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	if err := app.openTab(fx3Repo(t, 3)); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 4)
	_, _, _, list := fx3OpenPicker(t, tr)
	// The pick rides the field's HandleInput (the filter keeps its
	// AutoFocus, so the arrows land on the list without a click): one
	// Down puts the pick on b01.
	tr.TypeKey(ui.Modifiers(0), ui.KeyDown, "")
	tr.Frame()
	if app.bpSel != 1 {
		t.Fatalf("bpSel = %d after one Down, want 1", app.bpSel)
	}
	want := list[app.bpSel]
	if want != "b01" {
		t.Fatalf("the pick is %q, want b01", want)
	}
	tr.TypeKey(ui.Modifiers(0), ui.KeyEnter, "")
	landed := false
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && !landed {
		pump(tr, 2)
		landed = app.tab().branchName() == want && !app.branchPickerOpen
	}
	if !landed {
		t.Fatalf("Enter never activated the picked branch %q (branch %q, picker open %v, texts %v)", want, app.tab().branchName(), app.branchPickerOpen, tr.Texts())
	}
	if app.tab().branchName() != want {
		t.Fatalf("branch = %q, want %q", app.tab().branchName(), want)
	}
	if fmt.Sprintf("%v", app.confirmSwitch) == "true" {
		t.Fatalf("the clean tree raised the dirty confirm — the gate misread the fixture")
	}
	resetAppState()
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

func TestSwitchRepoHoverWash(t *testing.T) {
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 10)
	before := cloneFrame(tr.Image())

	r, ok := tr.Find("Switch repository")
	if !ok {
		t.Fatalf("the switch control never showed: %v", tr.Texts())
	}
	tr.Move(r.X+r.W/2, r.Y+r.H/2)
	// The wash is a 120ms chase (the Tester's own clock only Advance
	// moves — pump's wall sleeps do nothing to it), so walk it settled.
	tr.Advance(200 * time.Millisecond)
	tr.Frame()
	after := tr.Image()
	dumpHoverFrames(t, before, after)

	bx0, by0, bx1, by1, n := 1<<30, 1<<30, -1, -1, 0
	for y := 0; y < after.Bounds().Dy(); y++ {
		for x := 0; x < after.Bounds().Dx(); x++ {
			if before.RGBAAt(x, y) != after.RGBAAt(x, y) {
				n++
				if x < bx0 {
					bx0 = x
				}
				if y < by0 {
					by0 = y
				}
				if x > bx1 {
					bx1 = x
				}
				if y > by1 {
					by1 = y
				}
			}
		}
	}
	if n == 0 {
		t.Fatal("hovering the switch control changed no pixels: the wash never painted")
	}
	// The wash is the control's own box; AA may spill a pixel on the
	// rounded corners' fringe.
	wantX0, wantY0 := int(r.X), int(r.Y)
	if bx0 < wantX0-1 || by0 < wantY0-1 || bx1 > wantX0+int(r.W) || by1 > wantY0+int(r.H) {
		t.Errorf("hover wash bbox = (%d,%d)-(%d,%d), want the control box (%d,%d)+%vx%v",
			bx0, by0, bx1, by1, wantX0, wantY0, r.W, r.H)
	}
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

// flt2HexAt formats one device pixel.
func flt2HexAt(img *image.RGBA, x, y int) string {
	p := flt2Px(img, x, y)
	return fmt.Sprintf("#%02x%02x%02x", p[0], p[1], p[2])
}

// ---- the branch picker's row budget ----

func TestProbeFlt2PickerOverflow(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	dir := flt2Repo(t, 40)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 4)
	if err := tr.Click("Current branch main; switch branch"); err != nil {
		t.Fatalf("branch widget never showed: %v", err)
	}
	landed := false
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && !landed {
		pump(tr, 2)
		_, landed = tr.Find("b40")
	}
	if !landed {
		t.Fatalf("the picker's rows never landed")
	}
	panel, ok := tr.Find("Branch picker")
	if !ok {
		t.Log("Branch picker plate not found by label")
	}
	t.Logf("panel rect %s window H=720", gRect(panel))
	head, _ := tr.Find("LOCAL BRANCHES")
	mainRow, _ := tr.Find("feature/lane")
	t.Logf("LOCAL BRANCHES head y=%.1f  feature/lane row y=%.1f..%.1f", head.Y, mainRow.Y, mainRow.Y+mainRow.H)
	// Count the branch rows the tree still holds vs what the window shows.
	shown, clipped := 0, 0
	for i := 1; i <= 40; i++ {
		r, found := tr.Find(fmt.Sprintf("b%02d", i))
		if !found {
			continue
		}
		if r.Y >= 0 && r.Y+r.H <= 720 {
			shown++
		} else {
			clipped++
		}
	}
	t.Logf("b01..b40 rows: fully inside window %d, clipped/over-edge %d", shown, clipped)
	// Pixel truth at the panel's center x: the current branch's row
	// wears sunken2 (dark #2d3038) — is that wash inside the window?
	img := tr.Image()
	sunken2 := func(r, g, b uint8) bool { return r == 45 && g == 48 && b == 56 }
	runs := flt2ScanRuns(img, int(panel.X+panel.W/2), 0, 719, sunken2)
	t.Logf("sunken2 runs in window column x=%.0f: %v", panel.X+panel.W/2, runs)
	// The keyboard pick: down 25 rows, then read where the wash went.
	for range 25 {
		tr.TypeKey(ui.Modifiers(0), ui.KeyDown, "")
	}
	pump(tr, 4)
	img = tr.Image()
	runs = flt2ScanRuns(img, int(panel.X+panel.W/2), 0, 719, sunken2)
	t.Logf("after 25x Down: sunken2 runs %v (run count %d)", runs, len(runs))
	t.Logf("app.bpSel=%d rows=%d", app.bpSel, 40+2)
	resetAppState()
}

// ---- the floats' row hover ----

func TestProbeFlt2FloatRowHover(t *testing.T) {
	resetAppState()
	// Control: the welcome page's recent row paints a hover chase.
	dir := flt2Repo(t, 0)
	app.mu.Lock()
	app.recentRepos = []string{dir}
	app.mu.Unlock()
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 4)
	row, ok := tr.Find(dir)
	if !ok {
		t.Fatalf("welcome recent row missing")
	}
	img := tr.Image()
	cx, cy := int(row.X+row.W/2), int(row.Y+row.H/2)
	before := flt2Px(img, cx, cy)
	tr.Move(row.X+row.W/2, row.Y+row.H/2)
	pump(tr, 2)
	tr.Advance(150 * time.Millisecond)
	pump(tr, 2)
	img = tr.Image()
	after := flt2Px(img, cx, cy)
	t.Logf("control welcome row: before #%02x%02x%02x after #%02x%02x%02x changed=%v",
		before[0], before[1], before[2], after[0], after[1], after[2], before != after)
	resetAppState()

	// Case 1: the recents menu's rows (a plain recent + the chooser).
	resetAppState()
	other := filepath.Join(t.TempDir(), "second-repo")
	app.mu.Lock()
	app.recentRepos = []string{dir, other}
	app.mu.Unlock()
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	pump(tr, 6)
	if err := tr.Click("Switch repository"); err != nil {
		t.Fatalf("repo item missing")
	}
	pump(tr, 6)
	panel, _ := tr.Find("Recent repositories")
	t.Logf("recents panel %s", gRect(panel))
	rrowEl, okR := tr.Access("Recent " + other)
	rrow := rrowEl.Bounds
	chooser, okC := tr.Find("Choose directory…")
	for _, tc := range []struct {
		name  string
		rect  ui.Rect
		found bool
	}{{"recent row", rrow, okR}, {"chooser row", chooser, okC}} {
		if !tc.found {
			t.Logf("recents %s: ABSENT", tc.name)
			continue
		}
		cx, cy := int(tc.rect.X+tc.rect.W/2), int(tc.rect.Y+tc.rect.H/2)
		img := tr.Image()
		before := flt2Px(img, cx, cy)
		tr.Move(tc.rect.X+tc.rect.W/2, tc.rect.Y+tc.rect.H/2)
		pump(tr, 2)
		tr.Advance(150 * time.Millisecond)
		pump(tr, 2)
		img = tr.Image()
		after := flt2Px(img, cx, cy)
		t.Logf("recents %s: before #%02x%02x%02x after #%02x%02x%02x changed=%v",
			tc.name, before[0], before[1], before[2], after[0], after[1], after[2], before != after)
	}
	resetAppState()

	// Case 2: the branch picker's plain row (not current, not picked).
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	pump(tr, 4)
	if err := tr.Click("Current branch main; switch branch"); err != nil {
		t.Fatal(err)
	}
	pump(tr, 8)
	bp, _ := tr.Find("Branch picker")
	frow, okF := tr.Find("feature/lane")
	if okF {
		cx, cy := int(frow.X+frow.W/2), int(frow.Y+frow.H/2)
		img := tr.Image()
		before := flt2Px(img, cx, cy)
		tr.Move(frow.X+frow.W/2, frow.Y+frow.H/2)
		pump(tr, 2)
		tr.Advance(150 * time.Millisecond)
		pump(tr, 2)
		img = tr.Image()
		after := flt2Px(img, cx, cy)
		t.Logf("picker plain row: before #%02x%02x%02x after #%02x%02x%02x changed=%v",
			before[0], before[1], before[2], after[0], after[1], after[2], before != after)
	} else {
		t.Logf("picker feature/lane row ABSENT")
	}
	_ = bp
	resetAppState()

	// Case 3: the Command Center's plain row.
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	pump(tr, 4)
	app.ccToggle()
	pump(tr, 2)
	rowDone := false
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && !rowDone {
		pump(tr, 2)
		_, rowDone = tr.Find("code.go")
	}
	if !rowDone {
		t.Logf("CC walk never landed rows")
		return
	}
	crow, okE := tr.Find("code.go")
	if okE {
		cx, cy := int(crow.X+crow.W/2), int(crow.Y+crow.H/2)
		img := tr.Image()
		before := flt2Px(img, cx, cy)
		tr.Move(crow.X+crow.W/2, crow.Y+crow.H/2)
		pump(tr, 2)
		tr.Advance(150 * time.Millisecond)
		pump(tr, 2)
		img = tr.Image()
		after := flt2Px(img, cx, cy)
		t.Logf("CC plain row: before #%02x%02x%02x after #%02x%02x%02x changed=%v",
			before[0], before[1], before[2], after[0], after[1], after[2], before != after)
	}
	app.ccReset()
	resetAppState()
}

// ---- the Command Center's honest lines ----

func TestProbeFlt2CCContentLine(t *testing.T) {
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 4)
	app.ccToggle()
	pump(tr, 1)
	// The pre-walk honesty line rides the shell inset or the content
	// line?
	if idx, ok := tr.Find("indexing…"); ok {
		t.Logf("indexing… x=%.1f", idx.X)
	} else {
		t.Log("indexing… not visible (the walk was already done)")
	}
	// Wait for the walk, then the reference caps head (rides the row
	// content line: shell inset + gap; RECENTS is open code tabs' paths,
	// an untabbed dump repo has none — FILES is the head over rows).
	deadline := time.Now().Add(slowWait(6 * time.Second))
	ref, okRef := ui.Rect{}, false
	for time.Now().Before(deadline) && !okRef {
		pump(tr, 2)
		ref, okRef = tr.Find("FILES")
	}
	if !okRef {
		t.Fatalf("FILES head missing")
	}
	rowY := float32(0)
	for _, p := range []string{"code.go", "main.go", "untracked.txt"} {
		if r, ok := tr.Find(p); ok {
			t.Logf("row %s: x=%.1f y=%.1f h=%.1f", p, r.X, r.Y, r.H)
			rowY = r.Y
			break
		}
	}
	t.Logf("FILES head x=%.1f y=%.1f; first row y=%.1f (pitch vs rowH 22)",
		ref.X, ref.Y, rowY)
	// Type the no-match query: the input is auto-focused.
	tr.Type("zzz")
	pump(tr, 4)
	nm, okNm := ui.Rect{}, false
	deadline = time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && !okNm {
		pump(tr, 2)
		nm, okNm = tr.Find("No matches")
	}
	if !okNm {
		t.Fatalf("No matches never showed")
	}
	t.Logf("No matches x=%.1f  FILES-head x=%.1f  delta=%.1f (rule-2: delta 0)",
		nm.X, ref.X, nm.X-ref.X)
	// The picker's twin for the contrast (it hangs the gap).
	resetAppState()
	dir2 := dumpGitRepo(t)
	if err := app.openTab(dir2); err != nil {
		t.Fatal(err)
	}
	pump(tr, 4)
	if err := tr.Click("Current branch main; switch branch"); err != nil {
		t.Fatal(err)
	}
	pump(tr, 8)
	tr.Type("zzz")
	pump(tr, 4)
	head, okH := tr.Find("LOCAL BRANCHES")
	create, okC := tr.Find("Create branch")
	match, okM := tr.Find("No branches match")
	if okH {
		t.Logf("picker LOCAL BRANCHES x=%.1f", head.X)
	}
	if okC {
		t.Logf("picker Create-branch x=%.1f delta vs head=%.1f", create.X, create.X-head.X)
	}
	if okM {
		t.Logf("picker No-branches-match x=%.1f delta vs head=%.1f", match.X, match.X-head.X)
	}
	resetAppState()
}

// ---- the markdown reader's type ----

func TestProbeFlt2ReaderType(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			// The pure truth first: what the app_THEME carries (the sheet
			// never overrides FontSize/Font) and what the reader's opts
			// inherit from it.
			th := appTheme(dark)
			mt := markdown.DefaultTheme(th)
			sz := sizes()
			t.Logf("ui.Theme FontSize=%v Font=%q | sheet bodySize=%v bodyLine=%v monoSize=%v monoLine=%v",
				th.FontSize, th.Font, sz.BodySize, sz.BodyLine, sz.MonoSize, sz.MonoLine)
			t.Logf("markdown opts: FontSize=%v LineHeight=%v CodeFont=%q CodeSize(em)=%v CodeLineHeight=%v",
				mt.FontSize, mt.LineHeight, mt.CodeFont, mt.CodeSize, mt.CodeLineHeight)
			t.Logf("markdown code block: bg=%v border=%v padding(em)=%v radius=%v | inline bg=%v",
				gCol(mt.CodeBlockBackground), gCol(mt.CodeBlockBorder), mt.CodeBlockPadding, mt.CodeBlockRadius,
				gCol(mt.CodeBackground))
			t.Logf("tokens: codeBg=%v surface=%v", gCol(tokens(dark).CodeBg), gCol(tokens(dark).Surface))

			resetAppState()
			dir := markdownReaderRepo(t)
			if err := app.openTab(dir); err != nil {
				t.Fatal(err)
			}
			tr := ui.NewTester(app.view, 1100, 720)
			tr.SetDark(dark)
			pump(tr, 6)
			if wt := app.tab(); wt == nil {
				t.Fatal("no tab")
			} else {
				wt.mu.Lock()
				wt.viewSel = viewFiles
				wt.treeOpenDirs = map[string]bool{"": true, "docs": true, "docs/rfcs": true}
				wt.selPath = "docs/rfcs/crane-files-spec.md"
				wt.mu.Unlock()
				pump(tr, 8)
			}
			pane, _ := tr.Find("reader pane")
			h1, okH := tr.Find("the files spec")
			para, okP := tr.Find("The reader renders CommonMark:")
			list, okL := tr.Find("headings and lists")
			block, okB := tr.Find("Code, go")
			if okH {
				t.Logf("%s h1: rect %s  dx-from-pane=%.1f dy-from-pane=%.1f",
					name, gRect(h1), h1.X-pane.X, h1.Y-pane.Y)
			}
			if okP {
				t.Logf("%s paragraph line: H=%.1f  dx=%.1f", name, para.H, para.X-pane.X)
			}
			if okL {
				t.Logf("%s list item: rect %s", name, gRect(list))
			}
			if okB {
				t.Logf("%s code block: rect %s", name, gRect(block))
				img := tr.Image()
				// A pixel in the block's gutter-ish area, right of the
				// label, past the head row: the block's background wash.
				bx := int(block.X + block.W - 8)
				by := int(block.Y + block.H/2)
				t.Logf("%s code block pixel %d,%d: %s  (token codeBg %v)",
					name, bx, by, flt2HexAt(img, bx, by), gCol(tokens(dark).CodeBg))
			}
			resetAppState()
		})
	}
}

// ---- the reader's code inks against the token pair ----

func TestProbeFlt2CodeInk(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		tk := tokens(dark)
		th := appTheme(dark)
		mt := markdown.DefaultTheme(th)
		over := func(top ui.Color, alpha float32, base ui.Color) ui.Color {
			r := float32(top.R)*alpha + float32(base.R)*(1-alpha)
			g := float32(top.G)*alpha + float32(base.G)*(1-alpha)
			b := float32(top.B)*alpha + float32(base.B)*(1-alpha)
			return ui.RGB(uint8(r+0.5), uint8(g+0.5), uint8(b+0.5))
		}
		surface := tk.Surface
		inlineA := float32(mt.CodeBackground.A) / 255
		blockA := float32(mt.CodeBlockBackground.A) / 255
		inline := over(th.Text, inlineA, surface)
		block := over(th.Text, blockA, surface)
		ink := func(c ui.Color) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }
		t.Logf("%s opt-derived alphas: inline %.3f block %.3f (CodeFont %q CodeSize %.3f)",
			name, inlineA, blockA, mt.CodeFont, mt.CodeSize)
		t.Logf("%s inline-code wash %s vs token codeBg %s (delta %+d/%+d/%+d)  block wash %s (delta %+d/%+d/%+d)  base surface %s",
			name, ink(inline), ink(tk.CodeBg),
			int(inline.R)-int(tk.CodeBg.R), int(inline.G)-int(tk.CodeBg.G), int(inline.B)-int(tk.CodeBg.B),
			ink(block),
			int(block.R)-int(tk.CodeBg.R), int(block.G)-int(tk.CodeBg.G), int(block.B)-int(tk.CodeBg.B),
			ink(surface))
	}
}

// probeShot writes the tester's frame to bin/crane/<name>.png.
func probeShot(t *testing.T, tr *ui.Tester, name string) {
	t.Helper()
	out := "../../bin/crane"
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

// TestProbeCloseTabSwitchState closes and switches with real clicks.
func TestProbeCloseTabSwitchState(t *testing.T) {
	tr, tab, _ := openTabFlow(t)

	// The tree opens three code tabs: two pinned, the last a preview.
	pinTreeRow(t, tr, "top.go")
	waitReaderDoc(t, tr, tab, "top.go")
	if err := tr.Click("src"); err != nil {
		t.Fatalf("src click: %v", err)
	}
	waitTreeListing(t, tr, tab, "src")
	pinTreeRow(t, tr, "one.go")
	waitReaderDoc(t, tr, tab, "src/one.go")
	if err := tr.Click("notes.blueprint"); err != nil {
		t.Fatalf("notes.blueprint click: %v (texts %v)", err, tr.Texts())
	}
	waitReaderDoc(t, tr, tab, "notes.blueprint")
	tab.mu.Lock()
	n, act := len(tab.openFiles), tab.activeFile
	tab.mu.Unlock()
	if n != 3 || act != 2 {
		t.Fatalf("the set never filled: %d tabs, active %d", n, act)
	}

	// Switch to the MIDDLE seat by its label (the strip's real verb),
	// then close the ACTIVE tab by its ×.
	if err := tr.Click("one.go"); err != nil {
		t.Fatalf("one.go seat click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 2)
	tab.mu.Lock()
	act = tab.activeFile
	tab.mu.Unlock()
	if act != 1 {
		t.Fatalf("the seat click left active %d", act)
	}
	probeShot(t, tr, "probe-close-before")
	if err := tr.Click("Close one.go"); err != nil {
		t.Fatalf("× click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 4)
	tab.mu.Lock()
	n, act, sel := len(tab.openFiles), tab.activeFile, tab.selPath
	tab.mu.Unlock()
	t.Logf("after close: %d tabs, active %d, selPath %q", n, act, sel)
	probeShot(t, tr, "probe-close-after")
	switch {
	case n != 2:
		t.Fatalf("the close left %d tabs", n)
	case act != 1:
		t.Fatalf("the close left active %d (notes.blueprint slid into slot 1)", act)
	}
	if sel != "notes.blueprint" {
		t.Errorf("after the close the tree's pick holds %q while the pane rides notes.blueprint — the slide-in never re-aims", sel)
	}

	// Now the SWITCH: click the pane's own file row in the tree (one.go's
	// seat was the closed one, so the tree row click targets the same
	// name the seat carries) — the no-op activation guard must not leave
	// a stale pick.
	if err := tr.Click("notes.blueprint"); err != nil {
		t.Fatalf("notes.blueprint switch click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 4)
	tab.mu.Lock()
	act, sel = tab.activeFile, tab.selPath
	tab.mu.Unlock()
	t.Logf("after switch click: active %d, selPath %q", act, sel)
	probeShot(t, tr, "probe-close-switched")
	if act != 1 {
		t.Errorf("the switch click moved active to %d", act)
	}
	if sel != "notes.blueprint" {
		t.Errorf("after the switch click the tree's pick holds %q (the no-op guard swallowed the re-aim)", sel)
	}

	// Switching by seat must re-aim a stale pick.
	if err := tr.Click("top.go"); err != nil {
		t.Fatalf("top.go seat switch: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 3)
	tab.mu.Lock()
	act, sel = tab.activeFile, tab.selPath
	tab.mu.Unlock()
	t.Logf("after seat switch: active %d, selPath %q", act, sel)
	if act != 0 {
		t.Errorf("the seat switch left active %d", act)
	}
	if sel != "top.go" {
		t.Errorf("after the seat switch the tree's pick holds %q", sel)
	}
	probeShot(t, tr, "probe-close-seat-switched")

	// Ctrl+Tab cycles the ring after the close.
	app.cycleFileTab(1)
	pump(tr, 2)
	tab.mu.Lock()
	act, sel = tab.activeFile, tab.selPath
	tab.mu.Unlock()
	t.Logf("after cycle: active %d, selPath %q", act, sel)
	if act != 1 {
		t.Errorf("the cycle left active %d", act)
	}
	if sel != "notes.blueprint" {
		t.Errorf("after the cycle the tree's pick holds %q", sel)
	}

	// The close of a NON-active tab: the active index follows the move,
	// and the pane keeps its face (the ×'s own rule, no reveal churn).
	app.activateFileTab(tab, 0)
	pump(tr, 2)
	if err := tr.Click("Close notes.blueprint"); err != nil {
		t.Fatalf("non-active × click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 4)
	tab.mu.Lock()
	n, act, sel = len(tab.openFiles), tab.activeFile, tab.selPath
	tab.mu.Unlock()
	t.Logf("after non-active close: %d tabs, active %d, selPath %q", n, act, sel)
	if n != 1 || act != 0 || tab.openFiles[0].path != "top.go" {
		t.Fatalf("the non-active close left %d tabs, active %d, rest %v", n, act, tab.openFiles)
	}
	if sel != "top.go" {
		t.Errorf("after the non-active close the tree's pick holds %q", sel)
	}

	// Closing the active rightmost tab hands the face left.
	tr, tab, _ = openTabFlow(t)
	pinTreeRow(t, tr, "top.go")
	waitReaderDoc(t, tr, tab, "top.go")
	if err := tr.Click("src"); err != nil {
		t.Fatalf("src click: %v", err)
	}
	waitTreeListing(t, tr, tab, "src")
	pinTreeRow(t, tr, "one.go")
	waitReaderDoc(t, tr, tab, "src/one.go")
	if err := tr.Click("notes.blueprint"); err != nil {
		t.Fatalf("notes.blueprint click: %v (texts %v)", err, tr.Texts())
	}
	waitReaderDoc(t, tr, tab, "notes.blueprint")
	pump(tr, 2)
	tab.mu.Lock()
	n, act = len(tab.openFiles), tab.activeFile
	tab.mu.Unlock()
	if n != 3 || act != 2 {
		t.Fatalf("the set never filled for the rightmost leg: %d tabs, active %d", n, act)
	}
	probeShot(t, tr, "probe-close-rightmost-before")
	if err := tr.Click("Close notes.blueprint"); err != nil {
		t.Fatalf("rightmost × click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 4)
	tab.mu.Lock()
	n, act, sel = len(tab.openFiles), tab.activeFile, tab.selPath
	tab.mu.Unlock()
	t.Logf("after rightmost-active close: %d tabs, active %d, selPath %q", n, act, sel)
	probeShot(t, tr, "probe-close-rightmost-after")
	if n != 2 || act != 1 || tab.openFiles[act].path != "src/one.go" {
		t.Fatalf("the rightmost close left %d tabs, active %d, rest %v", n, act, tab.openFiles)
	}
	if sel != "src/one.go" {
		t.Errorf("after the rightmost close the tree's pick holds %q — the dead file kept the face", sel)
	}
	waitReaderDoc(t, tr, tab, "src/one.go")
	pump(tr, 2)
	// The editor's buffer paints on the canvas (not a tester text), so
	// the switch reads from the state: the pane's own editor holds
	// one.go's lines, and the closed file's markdown body is gone.
	if ft := tab.openFiles[tab.activeFile]; ft.ed == nil ||
		!strings.Contains(ft.ed.Buffer.String(), "the flow's known line") {
		t.Errorf("the pane's editor never switched to one.go: %v", ft.ed)
	}
	if tr.HasText("the docs tree") {
		t.Errorf("the closed file's markdown body still owns the pane")
	}
	probeShot(t, tr, "probe-close-rightmost-switched")

	// The file-history lane's leg (the real-machine report's own scene):
	// while a lane binding is up, the lane owns the code tab's face —
	// a close of that tab must not hand the lane to the neighbor.
	openTabFlow(t) // fresh fixture: three tabs again
	// (openTabFlow resets the app; rebuild the set.)
	tr, tab, _ = openTabFlow(t)
	// Pin top.go: the lane's close leg names its × below.
	pinTreeRow(t, tr, "top.go")
	waitReaderDoc(t, tr, tab, "top.go")
	// The reader's History entrance binds the lane on top.go.
	tab.bindFileHistory()
	app.wantFileHistory(tab)
	pump(tr, 6)
	tab.mu.Lock()
	bound := tab.fileHistPath
	tab.mu.Unlock()
	if bound == "" {
		t.Fatalf("the lane never bound: selPath %q", tab.selPath)
	}
	// A second tab opens and activates: the lane should hand its face
	// back (the moved-pick rule, filetab.go's activation re-aim).
	if err := tr.Click("src"); err != nil {
		t.Fatalf("src click: %v", err)
	}
	waitTreeListing(t, tr, tab, "src")
	if err := tr.Click("one.go"); err != nil {
		t.Fatalf("one.go click: %v (texts %v)", err, tr.Texts())
	}
	waitReaderDoc(t, tr, tab, "src/one.go")
	pump(tr, 3)
	tab.mu.Lock()
	face, act := tab.fileHistPath, tab.activeFile
	tab.mu.Unlock()
	t.Logf("after the second tab opens: face %q, active %d", face, act)
	if face != "" {
		t.Errorf("opening the second tab left the lane bound on %q — the lane still owns the face", face)
	}
	// The close leg: bind again, then close the BOUND tab by its ×.
	app.activateFileTab(tab, 0)
	pump(tr, 3)
	tab.bindFileHistory()
	pump(tr, 3)
	probeShot(t, tr, "probe-close-lane-bind")
	if !tr.HasText("Back to file reader") {
		t.Fatalf("the lane never took the face: %v", tr.Texts())
	}
	// The strip stays while the lane is bound, so the close still works.
	if err := tr.Click("Close top.go"); err != nil {
		t.Fatalf("bound tab × click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 4)
	tab.mu.Lock()
	n, act, face = len(tab.openFiles), tab.activeFile, tab.fileHistPath
	tab.mu.Unlock()
	t.Logf("after the bound tab's close: %d tabs, active %d, lane face %q", n, act, face)
	probeShot(t, tr, "probe-close-lane-tail")
	if face != "" {
		t.Errorf("closing the bound tab left the lane bound on %q — the neighbor rides a dead file's history", face)
	}
}

// TestProbeGraphOverflow fixtures an octopus merge (nine names converge
// in one row: eight branch parents + the trunk) with LONG branch names,
// rides the Graph view at the real window and a narrow one, and dumps
// both — the overflow report's winner is in the pixels.
func TestProbeGraphOverflow(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if o, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, o)
		}
	}
	run("init", "-q", "--initial-branch=main")
	run("config", "user.name", "Charlie")
	run("config", "user.email", "cha***@example.com")
	run("config", "commit.gpgsign", "false")
	if err := os.WriteFile(dir+"/trunk.go", []byte("module octo\n\nfunc trunk() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-q", "-m", "the trunk's base")
	// Eight strands, one disjoint file each, then a REAL octopus put
	// together by hand — `git merge` with many heads declines often
	// (the octopus strategy answers "not something we can merge" on
	// anything ort cannot chain), and the report needs a row whose
	// parents bill ten lanes. commit-tree takes the parents verbatim.
	parents := []string{"HEAD"}
	for i := 1; i <= 8; i++ {
		name := fmt.Sprintf("feature/parallel-work-branch-%02d-long-slug", i)
		run("checkout", "-qb", name)
		if err := os.WriteFile(dir+fmt.Sprintf("/b%02d.go", i), []byte(fmt.Sprintf("module octo\n\nfunc b%d() {}\n", i)), 0o644); err != nil {
			t.Fatal(err)
		}
		run("add", ".")
		run("commit", "-q", "-m", fmt.Sprintf("branch %02d: one parallel strand of the octopus", i))
		out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
		if err != nil {
			t.Fatal(err)
		}
		parents = append(parents, strings.TrimSpace(string(out)))
	}
	// The octopus's tree: the base plus every strand's own file.
	run("checkout", "-q", "main")
	for i := 1; i <= 8; i++ {
		run("checkout", fmt.Sprintf("feature/parallel-work-branch-%02d-long-slug", i), "--", fmt.Sprintf("b%02d.go", i))
	}
	out, err := exec.Command("git", "-C", dir, "write-tree").CombinedOutput()
	if err != nil {
		t.Fatalf("write-tree: %v\n%s", err, out)
	}
	tree := strings.TrimSpace(string(out))
	args := []string{"commit-tree", tree, "-m", "merge the octopus: eight strands land together"}
	for _, p := range parents {
		args = append(args, "-p", p)
	}
	out, err = exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("commit-tree: %v\n%s", err, out)
	}
	oct := strings.TrimSpace(string(out))
	if o, serr := exec.Command("git", "-C", dir, "update-ref", "refs/heads/main", oct).CombinedOutput(); serr != nil {
		t.Fatalf("update-ref: %v\n%s", serr, o)
	}
	run("reset", "--hard", "-q", "main")
	if err := os.WriteFile(dir+"/tail.go", []byte("module octo\n\nfunc tail() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-q", "-m", "the trunk's tail after the octopus")

	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	t.Cleanup(resetAppState)
	tab.viewSel = viewGraph
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	probeWaitCommits(t, tr, tab)
	pump(tr, 4)
	tab.mu.Lock()
	lanes := 0
	if len(tab.graphData.g) > 0 {
		lanes = tab.graphData.g[0].lanes
	}
	tab.mu.Unlock()
	t.Logf("the octopus walk answers %d lanes", lanes)
	if lanes < 9 {
		t.Errorf("the fixture never grew wide: %d lanes (a nine-parent merge should bill ten)", lanes)
	}
	if !tr.HasText("merge the octopus") {
		t.Errorf("the graph rows never showed the merge subject: %v", tr.Texts())
	}
	probeShot(t, tr, "probe-graph-1100")
	// The narrow window: the list column is where the overflow lives.
	tr2 := ui.NewTester(app.view, 740, 560)
	tr2.SetDark(true)
	for range 8 {
		tr2.Frame()
		time.Sleep(30 * time.Millisecond)
	}
	probeWaitCommits(t, tr2, tab)
	pump(tr2, 4)
	probeShot(t, tr2, "probe-graph-740")
}

// TestProbeSettingsAppearancePane re-shreds the settings window's
// appearance pane at the real window — the third report head's pixel
// input (the design-language pass reads the PNG, not the build).
func TestProbeSettingsAppearancePane(t *testing.T) {
	resetAppState()
	app.settingsPane = 0
	tr := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
	tr.SetDark(true)
	for range 8 {
		tr.Frame()
		time.Sleep(20 * time.Millisecond)
	}
	if !tr.HasText("INTERFACE") {
		t.Errorf("the pane never landed: %v", tr.Texts())
	}
	probeShot(t, tr, "probe-settings-appearance")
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
	tr := ui.NewTester(app.view, 1100, 720)
	if dark {
		tr.SetDark(true)
	}
	pump(tr, 8)
	app.sidebarCollapsed = true
	pump(tr, 4)
	wt := app.tab()
	var labels []string
	for i := range 5 {
		app.openCodeTab(wt, fBase(i))
		pump(tr, 4)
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

// TestProbeF1RestoreReveal checks the restored active seat stays in view.
func TestProbeF1RestoreReveal(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr, wt := fNarrowRestore(t, name, dark)
			pump(tr, 12)
			strip := fStripRect(t, tr)
			seat, ok := tr.Find(fBase(6))
			if !ok {
				t.Fatalf("%s: the restored active seat never showed", name)
			}
			t.Logf("%s narrow: strip=%v activeSeat=%v stripX=%.1f maxX=%.1f revealed=%d",
				name, strip, seat, wt.stripSc.X, wt.stripSc.MaxX, wt.stripRevealed)
			if seat.X < strip.X-0.5 || seat.X+seat.W > strip.X+strip.W+0.5 {
				t.Errorf("%s F1 CONFIRMED: the restored active seat %v rides outside the strip viewport %v (X=%.1f MaxX=%.1f) — the first-frame reveal read a fresh MaxX and never re-fires",
					name, seat, strip, wt.stripSc.X, wt.stripSc.MaxX)
			}
		})
	}
}

// fNarrowSeed builds the overflow fixture with seven seats and writes
// the restore session (sidebar standing, active = the tail).
func fNarrowSeed(t *testing.T, dir string) {
	t.Helper()
	files := make([]sessOpenFile, 7)
	for i := range 7 {
		files[i] = sessOpenFile{Kind: "code", Path: fBase(i)}
	}
	sess := sessionData{
		RecentRepos: []string{dir},
		// viewChanges (not the Files view): the fixture's own tree would
		// label rows with the same file names the seats carry — Find
		// can't tell the two apart, and the Changes list carries neither.
		Tabs: []tabRecord{{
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
	tr := ui.NewTester(app.view, 900, 720)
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
		if err := os.WriteFile(name, []byte(fmt.Sprintf("overflow fixture #%d\n", i)), 0o644); err != nil {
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

// TestProbeF2InactiveDirtyDot pins the dirty dot's voice across the set:
// the unsaved marker takes the ×'s slot while the pointer is away, and
// its ink rides the ×-slot's ink switch — the ACTIVE seat's ink, an
// inactive seat's TRANSPARENT unless hovered. The pin asks the marker to
// speak on both seats (the marker's verb "this face holds text you have
// not written" does not name hover).
func TestProbeF2InactiveDirtyDot(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr, wt, labels := f2Setup(t, dark)
			// Seat 4 is active (last opened). Dirty IT: the active dot is
			// the reference. Then seat 0, whose tab is inactive: the case
			// under trial.
			var sts [2]*editor.State
			for i, idx := range []int{4, 0} {
				sts[i] = fWantEditor(t, tr, wt, idx)
			}
			sts[0].Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "dirty"})
			sts[1].Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "dirty"})
			pump(tr, 8)
			if !wt.openFiles[4].dirty() || !wt.openFiles[0].dirty() {
				t.Fatalf("%s: seats refuse to go dirty (4: %v / 0: %v)",
					name, wt.openFiles[4].dirty(), wt.openFiles[0].dirty())
			}
			// The pointer parks far away, so no hover muddies the read.
			tr.Move(5, 5)
			tr.Advance(300 * time.Millisecond)
			pump(tr, 6)
			img := tr.Image()
			closeHit := func(label string) ui.Rect {
				hit, ok := tr.Find("Close " + label)
				if !ok {
					t.Fatalf("%s: no close hit for %q", name, label)
				}
				return hit
			}
			a4 := closeHit(labels[4])
			a0 := closeHit(labels[0])
			act := fPx(img, 1100, 720, a4.X+a4.W/2, a4.Y+a4.H/2)
			inact := fPx(img, 1100, 720, a0.X+a0.W/2, a0.Y+a0.H/2)
			// The dot's ground: the ACTIVE seat's face is the plane's ink
			// (surface), the inactive ground is the shelf.
			inHair := sizes().HairlineW + 4
			actGround := fPx(img, 1100, 720, a4.X+inHair, a4.Y+inHair)
			inactGround := fPx(img, 1100, 720, a0.X+2, a0.Y+4)
			t.Logf("%s: actDot=%v actGround=%v inactDot=%v inactGround=%v",
				name, act, actGround, inact, inactGround)
			if d := dDelta(act, actGround); d < 1 {
				t.Errorf("%s: the ACTIVE dirty dot itself reads absent (%v vs ground %v)", name, act, actGround)
			}
			if d := dDelta(inact, inactGround); d < 1 {
				t.Errorf("%s F2 CONFIRMED: the INACTIVE dirty dot is invisible (dot %v == shelf ground %v, delta %d) — the marker's ink rides the ×-slot's voice (transparent off hover)",
					name, inact, inactGround, dDelta(inact, inactGround))
			}
		})
	}
}

// TestProbeF4CCEscLayer checks the Esc seat between overlay and alert.
func TestProbeF4CCEscLayer(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr, wt, _ := f2Setup(t, dark)
			st := fWantEditor(t, tr, wt, 4)
			st.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "dirty"})
			pump(tr, 6)
			app.requestCloseFileTab(wt, 4)
			pump(tr, 6)
			if !app.confirmDirty {
				t.Fatalf("%s: the dirty triad never opened", name)
			}
			tr.Key(ui.Ctrl, ui.KeyP)
			pump(tr, 6)
			if !app.ccOpen {
				t.Logf("%s: CC refuses to open over the triad — the modal wins the seat (record as disproof)", name)
				return
			}
			tr.Key(0, ui.KeyEscape)
			pump(tr, 6)
			t.Logf("%s: after Esc — ccOpen=%v confirmDirty=%v", name, app.ccOpen, app.confirmDirty)
			switch {
			case app.ccOpen && app.confirmDirty:
				t.Errorf("%s F4 CASE: Esc moved nothing (ccOpen AND confirmDirty both still true — some other layer ate the key)", name)
			case !app.ccOpen && !app.confirmDirty:
				t.Errorf("%s F4 CASE: Esc folded BOTH the overlay and the triad in one press (the layering is undivided)", name)
			default:
				t.Logf("%s: layered clean — CC=%v triad=%v (record as disproof)", name, app.ccOpen, app.confirmDirty)
			}
		})
	}
}

// TestProbeF5ClippedHoverWash echoes the strip's hover wash under the
// scroll: park the strip so the HEAD seat straddles the viewport's left
// edge (the seven-seat 900 rig pays the scroll room), hover the visible
// half, and sample both sides of the clip — the wash must stop at the
// clip (AA ±1): inside speaks the wash, outside reads the floor.
func TestProbeF5ClippedHoverWash(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			sz := sizes()
			tr, wt := fNarrowRestore(t, name, dark)
			pump(tr, 12)
			strip := fStripRect(t, tr)
			// Park a manual scroll so seat 0 straddles the viewport's LEFT
			// edge: it spans content 0..220, so X=110 shows its right half.
			wt.stripSc.X = 110
			wt.stripRevealed = wt.activeFile // park the one-shot
			pump(tr, 6)
			seat, ok := tr.Find(fBase(0))
			if !ok || seat.H != sz.TabRowH {
				t.Fatalf("%s: seat 0 not a visible seat under the park (%v)", name, seat)
			}
			// The label reads the CLIPPED rect (X==the viewport's content
			// line, W the visible half only): the seat straddles in
			// content, the pointer-side face the clip bounds.
			if seat.X != strip.X+1 || seat.W >= sz.TabMax || seat.W <= 0 {
				t.Fatalf("%s: expected the clipped face (X=viewport+hairline, W the visible half), got %v", name, seat)
			}
			// Unhovered reference first (pointer parked off the strip).
			tr.Move(5, 400)
			tr.Advance(300 * time.Millisecond)
			pump(tr, 4)
			quiet := fPx(tr.Image(), 900, 720, strip.X+8, strip.Y+strip.H/2)
			// Hover the straddling half.
			tr.Move(strip.X+20, strip.Y+strip.H/2)
			tr.Advance(300 * time.Millisecond)
			pump(tr, 4)
			img := tr.Image()
			midY := strip.Y + strip.H/2
			washIn := fPx(img, 900, 720, strip.X+8, midY)   // inside: the washed half
			floorOut := fPx(img, 900, 720, strip.X-4, midY) // outside: the floor/plate
			t.Logf("%s: seat %v quiet=%v washInside=%v floorOutside=%v",
				name, seat, quiet, washIn, floorOut)
			if d := dDelta(washIn, quiet); d == 0 {
				t.Errorf("%s F5 SEED: hover moved no ink at all inside the clip (%v) — the probe could not wash the straddling seat", name, washIn)
			}
			if d := dDelta(washIn, floorOut); d == 0 {
				t.Errorf("%s F5 CASE: the wash reads IDENTICAL across the clip edge (%v vs %v) — the wash bleeds past the viewport", name, washIn, floorOut)
			} else {
				t.Logf("%s: wash stops at the clip (inside vs outside delta %d) — record as disproof of the bleed",
					name, dDelta(washIn, floorOut))
			}
		})
	}
}

// TestProbeF6CCPickReveal rides the CC-pick landing: with the strip
// manually parked hard right (the one-shot parked), the landing verb
// (ccPick → openCodeTab; the probe drives the shared verb) appends a new
// file and must still reveal THAT seat.
func TestProbeF6CCPickReveal(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			sz := sizes()
			tr, wt, _ := f2Setup(t, dark)
			wt.stripSc.X = 1e6
			wt.stripRevealed = wt.activeFile
			pump(tr, 6)
			parked := wt.stripSc.X
			picked := "cc-picked-overflow-target-well-past-the-ceiling-chip.txt"
			app.openCodeTab(wt, picked)
			pump(tr, 8)
			strip := fStripRect(t, tr)
			seat, ok := tr.Find(picked)
			if !ok || seat.H != sz.TabRowH {
				t.Fatalf("%s F6: the picked seat never showed (found=%v)", name, ok)
			}
			t.Logf("%s: parked X was %.1f, seat %v strip %v stripX %.1f revealed %d",
				name, parked, seat, strip, wt.stripSc.X, wt.stripRevealed)
			if seat.X < strip.X-0.5 || seat.X+seat.W > strip.X+strip.W+0.5 {
				t.Errorf("%s F6 CONFIRMED: the picked seat %v rides outside the viewport %v — the landing reveal missed (parked X=%.1f, stripRevealed=%d)",
					name, seat, strip, parked, wt.stripRevealed)
			}
		})
	}
}

// TestProbeK1CCTypingNoDoubleSend prevents double-sent keystrokes.
func TestProbeK1CCTypingNoDoubleSend(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr, wt, _ := f2Setup(t, dark)
			st := fWantEditor(t, tr, wt, 4)
			v0 := st.Buffer.Version()
			tr.Key(ui.Ctrl, ui.KeyP)
			pump(tr, 6)
			if !app.ccOpen {
				t.Fatalf("%s: the CC never opened", name)
			}
			tr.Type("overflow")
			pump(tr, 6)
			t.Logf("%s: ccQuery=%q bufferVer %d -> %d", name, app.ccQuery, v0, st.Buffer.Version())
			if app.ccQuery != "overflow" {
				t.Errorf("%s: the CC input missed the typing (query=%q) — the keyboard went somewhere else", name, app.ccQuery)
			}
			if st.Buffer.Version() != v0 {
				t.Errorf("%s K1 CASE: the overlay's typing reached the editor buffer too (ver %d -> %d) — the letters double-send", name, v0, st.Buffer.Version())
			}
			// Enter picks: the first match of "overflow" opens/activates its
			// code tab and the overlay stands down.
			tr.Key(0, ui.KeyEnter)
			pump(tr, 6)
			if app.ccOpen {
				t.Errorf("%s: the CC stood up after Enter — the pick never landed", name)
			}
			wt.mu.Lock()
			got := wt.activeFile
			wt.mu.Unlock()
			t.Logf("%s: after Enter activeFile=%d", name, got)
			if got < 0 {
				t.Errorf("%s: Enter picked nothing", name)
			}
		})
	}
}

// TestRecentsMenuTakesTyping pins the recents filter's keyboard: its
// dialog is placed over the status item, and the filter must take the
// keys rather than have its AutoFocus cleared by the dialog scope.
func TestRecentsMenuTakesTyping(t *testing.T) {
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 10)
	if err := tr.Click("Switch repository"); err != nil {
		t.Fatalf("open recents: %v", err)
	}
	pump(tr, 6)
	tr.Type("ze")
	pump(tr, 4)
	if app.recentsQuery != "ze" {
		t.Fatalf("the recents filter missed the typing: query=%q", app.recentsQuery)
	}
}

// r8HoverAt parks the pointer far from the row, samples quiet, hovers
// the rect's center, samples washed. Returns both reads.
func r8HoverAt(t *testing.T, tr *ui.Tester, r ui.Rect, px, py int) (quiet, washed [3]int) {
	t.Helper()
	tr.Move(2, 2)
	tr.Advance(300 * time.Millisecond)
	pump(tr, 4)
	quiet = dPixel(tr.Image(), px, py)
	tr.Move(r.X+r.W/2, r.Y+r.H/2)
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
	baseCol := ui.RGBA(base.R, base.G, base.B, 1)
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
func r8Exact(t *testing.T, name string, got [3]int, want ui.Color) {
	t.Helper()
	if !pxIs(colorAt(got), want) {
		t.Errorf("R8 %s: pixel %v is not the standing token %v byte-exact", name, got, want)
	}
}

// ---- doc-N2 + doc-N4: the settings catalog's rows ----

func TestFixR8SettingsRows(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := dThemeName(dark)
		t.Run(name, func(t *testing.T) {
			resetAppState()
			names := ThemeNames()
			if len(names) < 2 {
				t.Fatalf("catalog too small: %v", names)
			}
			app.settingsPane = 1
			tr := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWindowBook())
			tr.SetDark(dark)
			pump(tr, 8)
			inactive := ""
			for _, n := range names {
				if n != app.termTheme {
					if _, ok := tr.Find("Theme " + n); ok {
						inactive = n
						break
					}
				}
			}
			if inactive == "" {
				t.Fatalf("%s: no inactive visible row in %v (active %q)", name, names, app.termTheme)
			}
			tk := tokens(dark)
			row, ok := tr.Find("Theme " + inactive)
			if !ok {
				t.Fatalf("%s: the inactive row missing", name)
			}
			midY := int(row.Y + row.H/2)
			quiet, washed := r8HoverAt(t, tr, row, int(row.X)+3, midY)
			r8WashSpeaks(t, "settings row "+name, dark, quiet, washed)
			t.Logf("R8 settings row %s: quiet=%v washed=%v", name, quiet, washed)
			tr.Move(2, 2)
			tr.Advance(300 * time.Millisecond)
			pump(tr, 4)

			// The selected row keeps the shelf and 2px ink bar.
			act, ok := tr.Find("Theme " + app.termTheme)
			if !ok {
				t.Fatalf("%s: the active row missing", name)
			}
			tr.Move(act.X+act.W/2, act.Y+act.H/2)
			tr.Advance(300 * time.Millisecond)
			pump(tr, 4)
			r8Exact(t, "settings active row face "+name, dPixel(tr.Image(), int(act.X)+3, int(act.Y+act.H/2)), tk.Sunken)
			r8Exact(t, "settings active row bar "+name, dPixel(tr.Image(), int(act.X)+1, int(act.Y+act.H/2)), tk.Ink)
			tr.Move(2, 2)
			tr.Advance(300 * time.Millisecond)
			pump(tr, 4)

			// doc-N4: the row's horizontal insets mirror. The leading
			// text's box shares the left inset (the padding's gap); the
			// trailing swatch's right edge closes the same gap off the
			// row's right edge. Face-level scan at the row's mid line —
			// the radius corners live at the ends and never touch it.
			img := tr.Image()
			bg := dPixel(img, int(row.X)+2, midY)
			lastInk := -1
			for x := int(row.X+row.W) - 1; x >= int(row.X); x-- {
				if dPixel(img, x, midY) != bg {
					lastInk = x
					break
				}
			}
			if lastInk < 0 {
				t.Fatalf("%s: the row's trailing ink never found", name)
			}
			// The row shows the asset's human label (the accessible name
			// keeps the config stem, "Theme "+stem).
			label := ThemeByName(inactive).Label
			if label == "" {
				label = inactive
			}
			txt, ok := tr.Find(label)
			if !ok {
				t.Fatalf("%s: the row's name text %q missing", name, label)
			}
			left := txt.X - row.X
			right := row.X + row.W - float32(lastInk+1)
			if d := left - right; d > 2 || d < -2 {
				t.Errorf("%s: the row's insets read left=%.1f right=%.1f — the 8/0 booking must stay retired", name, left, right)
			}
			t.Logf("R8 settings row %s: left=%.1f right=%.1f", name, left, right)
			resetAppState()
		})
	}
}

// ---- doc-N3: the doctor ghost family ----

func TestFixR8DoctorGhostHover(t *testing.T) {
	// doctorMapReport gives the stage a map root so the crumb band
	// mounts (the fallback face — no map — takes the stage whole, and
	// the crumb's seat never appears); the verbs report's checkups ride
	// along with the map.
	tr, tab, fake := openDoctorFlow(t, doctorMapReport(), nil, nil)
	_ = fake
	waitDoctor(t, tab)
	tr.Advance(800 * time.Millisecond)
	// The map's presence flips the panel's 双 tab default to 最大的 —
	// the findings body (the verb's seat) only mounts on 体检.
	tab.mu.Lock()
	tab.doctorPanelTab = doctorTabCheckup
	tab.mu.Unlock()
	pump(tr, 6)
	type seat struct {
		name string
		rect ui.Rect
	}
	seats := []seat{}
	for _, s := range []string{"Re-run the health checks", "Doctor Clean up"} {
		if a, ok := tr.Access(s); ok && a.Bounds.W > 0 {
			seats = append(seats, seat{s, a.Bounds})
		} else {
			t.Fatalf("doctor ghost %q missing", s)
		}
	}
	// The crumb band only mounts off the root (G5): drill first.
	tab.mu.Lock()
	tab.doctorFocusPath = "assets"
	tab.mu.Unlock()
	pump(tr, 6)
	if a, ok := tr.Access("Doctor focus assets"); ok && a.Bounds.W > 0 {
		seats = append(seats, seat{"crumb assets", a.Bounds})
	} else {
		t.Fatalf("the breadcrumb segment missing: %v", tr.Texts())
	}
	for _, s := range seats {
		// The seat's own left edge, mid-line: the chase paints the
		// button's full box, the radius corners live at the ends.
		px, py := int(s.rect.X)+1, int(s.rect.Y+s.rect.H/2)
		quiet, washed := r8HoverAt(t, tr, s.rect, px, py)
		r8WashSpeaks(t, "doctor ghost "+s.name, true, quiet, washed)
		t.Logf("R8 doctor ghost %-28s left-edge %v -> %v", s.name, quiet, washed)
	}
	// The pin rides openDoctorFlow's t.Cleanup(resetAppState).
}

// ---- float-4: the three floats' rows ----

func TestFixR8RecentsRows(t *testing.T) {
	dir := flt2Repo(t, 0)
	other := filepath.Join(t.TempDir(), "second-repo")
	resetAppState()
	app.mu.Lock()
	app.recentRepos = []string{dir, other}
	app.mu.Unlock()
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 4)
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	pump(tr, 6)
	if err := tr.Click("Switch repository"); err != nil {
		t.Fatalf("repo item missing")
	}
	pump(tr, 6)
	rrowEl, okR := tr.Access("Recent " + other)
	rrow := rrowEl.Bounds
	chooser, okC := tr.Find("Choose directory…")
	if !okR || !okC {
		t.Fatalf("recents rows missing (row %v chooser %v): %v", okR, okC, tr.Texts())
	}
	for _, s := range []struct {
		name string
		rect ui.Rect
	}{{"recents row", rrow}, {"chooser row", chooser}} {
		px, py := int(s.rect.X)+3, int(s.rect.Y+s.rect.H/2)
		quiet, washed := r8HoverAt(t, tr, s.rect, px, py)
		r8WashSpeaks(t, s.name, true, quiet, washed)
		t.Logf("R8 %s: quiet=%v washed=%v", s.name, quiet, washed)
	}
	resetAppState()
}

func TestFixR8PickerRows(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	if err := app.openTab(fx3Repo(t, 3)); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 4)
	_, scroll, _, list := fx3OpenPicker(t, tr)
	if len(list) != 5 {
		t.Fatalf("branch list = %d rows, want 5", len(list))
	}
	tk := tokens(true)
	cx := int(scroll.X + scroll.W/2)

	// (1) A plain row (not the current branch, not the pick — the
	// reopen reset bpSel to 0, the current-first ordering): the hover
	// speaks the hairline dose.
	plain, okP := tr.Find("b01")
	if !okP {
		t.Fatalf("the plain row's text missing: %v", tr.Texts())
	}
	quiet, washed := r8HoverAt(t, tr, plain, cx, int(plain.Y+plain.H/2))
	r8WashSpeaks(t, "picker plain row", true, quiet, washed)
	t.Logf("R8 picker plain row: quiet=%v washed=%v", quiet, washed)

	// (2) The standing voices outrank the hover. Two Down lands the
	// pick on b02 (current main stays row 0); hovering the PICKED row
	// must read sunken2 byte-exact — hover never out-voices the pick.
	tr.Move(2, 2)
	tr.Advance(300 * time.Millisecond)
	pump(tr, 4)
	tr.TypeKey(ui.Modifiers(0), ui.KeyDown, "")
	tr.TypeKey(ui.Modifiers(0), ui.KeyDown, "")
	tr.Frame()
	pump(tr, 4)
	if app.bpSel != 2 || list[2] != "b02" {
		t.Fatalf("bpSel = %d after two Down (list[2]=%q), want 2 b02", app.bpSel, list[2])
	}
	pickRow, ok := tr.Find("b02")
	if !ok {
		t.Fatalf("the picked row's text missing")
	}
	tr.Move(float32(cx), pickRow.Y+pickRow.H/2)
	tr.Advance(300 * time.Millisecond)
	pump(tr, 4)
	r8Exact(t, "picker picked row under hover", dPixel(tr.Image(), cx, int(pickRow.Y+pickRow.H/2)), tk.Sunken)
	// And the pick's wash is exactly one row tall — no hover dish
	// broadening the standing voice.
	img := tr.Image()
	sunken := func(p color.RGBA) bool { return pxIs(p, tk.Sunken) }
	runs := fx3Runs(img, cx, int(scroll.Y), int(scroll.Y+scroll.H), sunken)
	if len(runs) != 2 {
		t.Fatalf("sunken2 runs %v in the viewport column — want exactly 2 (current standing + pick)", runs)
	}
	for i, r := range runs {
		if h := r[1] - r[0] + 1; h != int(szRowH()) {
			t.Errorf("sunken2 run %d [%d,%d] is %dpx tall — want one %vDIP row, no hover bleed", i, r[0], r[1], h, szRowH())
		}
	}
	// (3) The CURRENT branch's row: park the pick at the tail clamp —
	// ↑ to the head lands bpSel 0 back on the current row — then hover
	// the standing wash: still sunken2 byte-exact, one row tall.
	for range 60 {
		tr.TypeKey(ui.Modifiers(0), ui.KeyUp, "")
	}
	tr.Frame()
	pump(tr, 4)
	if app.bpSel != 0 {
		t.Fatalf("bpSel = %d at the head clamp, want 0 (current row)", app.bpSel)
	}
	img = tr.Image()
	runs = fx3Runs(img, cx, int(scroll.Y), int(scroll.Y+scroll.H), sunken)
	if len(runs) < 1 {
		t.Fatalf("the current row's standing wash missing: %v", runs)
	}
	curY := (runs[0][0] + runs[0][1]) / 2
	if runs[0][1]-runs[0][0]+1 != int(szRowH()) {
		t.Errorf("the current row's wash [%d,%d] is %dpx tall — want one %vDIP row", runs[0][0], runs[0][1], runs[0][1]-runs[0][0]+1, szRowH())
	}
	tr.Move(float32(cx), float32(curY))
	tr.Advance(300 * time.Millisecond)
	pump(tr, 4)
	r8Exact(t, "picker current row under hover", dPixel(tr.Image(), cx, curY), tk.Sunken)
	resetAppState()
}

// The fixture rows use the 36px float pitch.
func szRowH() float32 { return sizes().FloatRowH }

func TestFixR8CCRow(t *testing.T) {
	dir := flt2Repo(t, 0)
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	wt := app.tab()
	wt.mu.Lock()
	wt.viewSel = viewStashes
	wt.mu.Unlock()
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 4)
	app.ccToggle()
	pump(tr, 2)
	rowDone := false
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && !rowDone {
		pump(tr, 2)
		_, rowDone = tr.Find("feature.go")
	}
	if !rowDone {
		t.Fatalf("CC walk never landed rows")
	}
	// The reopen reset the pick to ccSel 0 — code.go IS the pick, and a
	// pick's standing sunken2 would rightly read identical under hover.
	// The wash seat is the PLAIN row beside it. (The view behind is the
	// stashes tab face: the files tree carries the same file texts and
	// a tree row behind the plate once stole both the label match and
	// the hover's pointer.)
	crow, ok := tr.Find("feature.go")
	if !ok {
		t.Fatalf("CC plain row missing")
	}
	px, py := int(crow.X)+3, int(crow.Y+crow.H/2)
	quiet, washed := r8HoverAt(t, tr, crow, px, py)
	r8WashSpeaks(t, "CC plain row", true, quiet, washed)
	t.Logf("R8 CC plain row: quiet=%v washed=%v", quiet, washed)
	// The pick keeps its standing shelf (the same hover ≤ pick
	// rule the picker pins): park the pointer, find the pick's one
	// sunken run BELOW the search frame (the field's inset face shares
	// the token), hover it — the pixel stays shelf byte-exact, one row
	// tall, and the 2px ink mark holds.
	tr.Move(2, 2)
	tr.Advance(300 * time.Millisecond)
	pump(tr, 4)
	panel, okP := tr.Find("Command center")
	if !okP {
		t.Fatalf("the CC plate missing: %v", tr.Texts())
	}
	tk := tokens(true)
	sz := sizes()
	sunken := func(p color.RGBA) bool { return pxIs(p, tk.Sunken) }
	cx := int(panel.X + panel.W/2)
	img := tr.Image()
	scanTop := int(panel.Y) + int(sz.Mid) + int(sz.FloatRowH) + 1
	runs := fx3Runs(img, cx, scanTop, int(panel.Y+panel.H), sunken)
	if len(runs) != 1 {
		t.Fatalf("sunken2 runs %v in the CC column — want exactly 1 (the pick)", runs)
	}
	if h := runs[0][1] - runs[0][0] + 1; h != int(szRowH()) {
		t.Errorf("the pick's run [%d,%d] is %dpx tall — want one %vDIP row", runs[0][0], runs[0][1], h, szRowH())
	}
	pickY := (runs[0][0] + runs[0][1]) / 2
	tr.Move(float32(cx), float32(pickY))
	tr.Advance(300 * time.Millisecond)
	pump(tr, 4)
	r8Exact(t, "CC picked row under hover", dPixel(tr.Image(), cx, pickY), tk.Sunken)
	app.ccReset()
	resetAppState()
}

// TestRecentsFilterMatchesNameAndPath pins the picker's filter: the
// name leads the row, but the visible parent path must match too.
func TestRecentsFilterMatchesNameAndPath(t *testing.T) {
	rows := []string{
		filepath.Join(t.TempDir(), "very", "deeply", "zeta"),
		filepath.Join(t.TempDir(), "work", "other"),
	}
	if got := filterRecents(rows, "deeply"); len(got) != 1 || got[0] != rows[0] {
		t.Errorf("path filter = %v, want the deeply row", got)
	}
	if got := filterRecents(rows, "zeta"); len(got) != 1 || got[0] != rows[0] {
		t.Errorf("name filter = %v, want the zeta row", got)
	}
	if got := filterRecents(rows, "no-such-repo"); len(got) != 0 {
		t.Errorf("no-match filter = %v, want empty", got)
	}
}

// TestTildeParent pins the meta voice: home abbreviates to ~, the
// repository's own name never repeats, and outside-home paths keep
// their parent.
func TestTildeParent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if got := tildeParent(filepath.Join(home, "dev", "zeta")); got != "~/dev" {
		t.Errorf("home child = %q, want ~/dev", got)
	}
	if got := tildeParent(filepath.Join(home, "zeta")); got != "~" {
		t.Errorf("home root = %q, want ~", got)
	}
	outside := filepath.Join(t.TempDir(), "repos", "zeta")
	if got, want := tildeParent(outside), filepath.Dir(outside); got != want {
		t.Errorf("outside = %q, want %q", got, want)
	}
}
