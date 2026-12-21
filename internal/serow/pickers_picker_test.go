package serow

import (
	"fmt"
	"image/color"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestPickerScrollReveal(t *testing.T) {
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
				tr := ui.NewTester(app.view, float32(1100), float32(720))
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
				tr.Key(ui.Modifiers(0), ui.KeyDown)
			}
			tr.Frame()
			pump(tr, 4)
			if app.branchPicker.sel.Peek() != 25 {
				t.Fatalf("%s: bpSel = %d after 25×Down, want 25", name, app.branchPicker.sel.Peek())
			}
			if got := list[app.branchPicker.sel.Peek()]; got != "b25" {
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
			// small list in TestPickerCurrentPickWashes). One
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
			app.branchPicker.listScroll.ScrollTo(app.branchPicker.listScroll.X(), 2*sz.FloatRowH)
			tr.Frame()
			pump(tr, 4)
			if app.branchPicker.listScroll.Y() != 2*sz.FloatRowH {
				t.Errorf("%s: the user's scroll drifted to %.1f with no pick change — the reveal did not stand down", name, app.branchPicker.listScroll.Y())
			}
			tr.Key(ui.Modifiers(0), ui.KeyDown)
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
				tr.Key(ui.Modifiers(0), ui.KeyDown)
			}
			tr.Frame()
			if app.branchPicker.sel.Peek() != len(list)-1 {
				t.Errorf("%s: bpSel = %d at the tail clamp, want %d", name, app.branchPicker.sel.Peek(), len(list)-1)
			}
			for range 60 {
				tr.Key(ui.Modifiers(0), ui.KeyUp)
			}
			tr.Frame()
			if app.branchPicker.sel.Peek() != 0 {
				t.Errorf("%s: bpSel = %d at the head clamp, want 0", name, app.branchPicker.sel.Peek())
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

// TestPickerCurrentPickWashes pins the current-vs-pick double
// ink account (float-1's acceptance, the small-list half): with the
// whole list inside the viewport and the pick moved AWAY from the
// current branch (not to the adjacent row — two adjacent washes kiss
// and read as one run on a center-column scan), the picker paints
// exactly TWO sunken2 runs — the current branch's standing wash on the
// list's top row (main, the loader's current-first ordering) and the
// pick's moving one on b02 — each exactly one row tall, one row of
// transparent-between apart.
func TestPickerCurrentPickWashes(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	sz := sizes()
	resetAppState()
	if err := app.openTab(fx3Repo(t, 3)); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 4)
	_, scroll, _, list := fx3OpenPicker(t, tr)
	if len(list) != 5 {
		t.Fatalf("branch list = %d rows, want 5", len(list))
	}
	tr.Key(ui.Modifiers(0), ui.KeyDown)
	tr.Key(ui.Modifiers(0), ui.KeyDown)
	tr.Frame()
	pump(tr, 4)
	if app.branchPicker.sel.Peek() != 2 {
		t.Fatalf("bpSel = %d after two Down, want 2", app.branchPicker.sel.Peek())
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

// TestPickerEnterActivates pins the Enter leg of the picker's
// keyboard chain (float-7's vocabulary, one panel at a time): Enter on
// a CLEAN tree walks pickBranch's gate and switches to the picked
// branch — the branch chip's own name follows, and the popover stands
// down.
func TestPickerEnterActivates(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	if err := app.openTab(fx3Repo(t, 3)); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 4)
	_, _, _, list := fx3OpenPicker(t, tr)
	// The pick rides the field's HandleInput (the filter keeps its
	// AutoFocus, so the arrows land on the list without a click): one
	// Down puts the pick on b01.
	tr.Key(ui.Modifiers(0), ui.KeyDown)
	tr.Frame()
	if app.branchPicker.sel.Peek() != 1 {
		t.Fatalf("bpSel = %d after one Down, want 1", app.branchPicker.sel.Peek())
	}
	want := list[app.branchPicker.sel.Peek()]
	if want != "b01" {
		t.Fatalf("the pick is %q, want b01", want)
	}
	tr.Key(ui.Modifiers(0), ui.KeyEnter)
	landed := false
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && !landed {
		pump(tr, 2)
		landed = app.tab().branchName() == want && !app.branchPicker.open.Peek()
	}
	if !landed {
		t.Fatalf("Enter never activated the picked branch %q (branch %q, picker open %v, texts %v)", want, app.tab().branchName(), app.branchPicker.open.Peek(), tr.Texts())
	}
	if app.tab().branchName() != want {
		t.Fatalf("branch = %q, want %q", app.tab().branchName(), want)
	}
	if fmt.Sprintf("%v", app.branchPicker.switchOpen.Peek()) == "true" {
		t.Fatalf("the clean tree raised the dirty confirm — the gate misread the fixture")
	}
	resetAppState()
}

func TestSwitchRepoHoverWash(t *testing.T) {
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 10)
	before := cloneFrame(tr.Image())

	r, ok := tr.Find("Switch repository")
	if !ok {
		t.Fatalf("the switch control never showed: %v", tr.Texts())
	}
	tr.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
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

// ---- the branch picker's row budget ----

func TestPickerOverflow(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	dir := flt2Repo(t, 40)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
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
		tr.Key(ui.Modifiers(0), ui.KeyDown)
	}
	pump(tr, 4)
	img = tr.Image()
	runs = flt2ScanRuns(img, int(panel.X+panel.W/2), 0, 719, sunken2)
	t.Logf("after 25x Down: sunken2 runs %v (run count %d)", runs, len(runs))
	t.Logf("app.branchPicker.sel.Peek()=%d rows=%d", app.branchPicker.sel.Peek(), 40+2)
	resetAppState()
}

// TestCloseTabSwitchState closes and switches with real clicks.
func TestCloseTabSwitchState(t *testing.T) {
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
	app.invalidate()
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

// TestRestoreReveal checks the restored active seat stays in view.
func TestRestoreReveal(t *testing.T) {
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
				name, strip, seat, wt.stripSc.X(), wt.stripSc.MaxX(), wt.stripRevealed)
			if seat.X < strip.X-0.5 || seat.X+seat.W > strip.X+strip.W+0.5 {
				t.Errorf("%s F1 CONFIRMED: the restored active seat %v rides outside the strip viewport %v (X=%.1f MaxX=%.1f) — the first-frame reveal read a fresh MaxX and never re-fires",
					name, seat, strip, wt.stripSc.X(), wt.stripSc.MaxX())
			}
		})
	}
}

// TestInactiveDirtyDot pins the dirty dot's voice across the set:
// the unsaved marker takes the ×'s slot while the pointer is away, and
// its ink rides the ×-slot's ink switch — the ACTIVE seat's ink, an
// inactive seat's TRANSPARENT unless hovered. The pin asks the marker to
// speak on both seats (the marker's verb "this face holds text you have
// not written" does not name hover).
func TestInactiveDirtyDot(t *testing.T) {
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
			tr.MoveTo(ui.Point{X: 5, Y: 5})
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

// TestRecentsMenuTakesTyping pins the recents filter's keyboard: its
// dialog is placed over the status item, and the filter must take the
// keys rather than have its AutoFocus cleared by the dialog scope.
func TestRecentsMenuTakesTyping(t *testing.T) {
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 10)
	if err := tr.Click("Switch repository"); err != nil {
		t.Fatalf("open recents: %v", err)
	}
	pump(tr, 6)
	tr.Type("ze")
	pump(tr, 4)
	if app.recents.query.Peek() != "ze" {
		t.Fatalf("the recents filter missed the typing: query=%q", app.recents.query.Peek())
	}
}

func TestPickerRows(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	if err := app.openTab(fx3Repo(t, 3)); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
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
	tr.MoveTo(ui.Point{X: 2, Y: 2})
	tr.Advance(300 * time.Millisecond)
	pump(tr, 4)
	tr.Key(ui.Modifiers(0), ui.KeyDown)
	tr.Key(ui.Modifiers(0), ui.KeyDown)
	tr.Frame()
	pump(tr, 4)
	if app.branchPicker.sel.Peek() != 2 || list[2] != "b02" {
		t.Fatalf("bpSel = %d after two Down (list[2]=%q), want 2 b02", app.branchPicker.sel.Peek(), list[2])
	}
	pickRow, ok := tr.Find("b02")
	if !ok {
		t.Fatalf("the picked row's text missing")
	}
	tr.MoveTo(ui.Point{X: float32(cx), Y: pickRow.Y + pickRow.H/2})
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
		tr.Key(ui.Modifiers(0), ui.KeyUp)
	}
	tr.Frame()
	pump(tr, 4)
	if app.branchPicker.sel.Peek() != 0 {
		t.Fatalf("bpSel = %d at the head clamp, want 0 (current row)", app.branchPicker.sel.Peek())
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
	tr.MoveTo(ui.Point{X: float32(cx), Y: float32(curY)})
	tr.Advance(300 * time.Millisecond)
	pump(tr, 4)
	r8Exact(t, "picker current row under hover", dPixel(tr.Image(), cx, curY), tk.Sunken)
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
