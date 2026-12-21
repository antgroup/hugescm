package serow

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// openFloatForm boots the terminal form under a Tester with one shell.
func openFloatForm(t *testing.T, w, h float32) *ui.Tester {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.boot(bootPlan{form: surfaceTerminal, path: t.TempDir()}); err != nil {
		t.Fatalf("boot: %v", err)
	}
	tr := ui.NewTester(app.view, w, h)
	tr.SetDark(true)
	pump(tr, 8)
	t.Cleanup(func() {
		for _, tv := range app.termTabs {
			tv.Close()
		}
	})
	return tr
}

func floatShots(t *testing.T, tr *ui.Tester, name string) {
	t.Helper()
	if out := "../../bin/serow"; os.MkdirAll(out, 0o755) == nil {
		writeShot(t, filepath.Join(out, name), tr)
	}
}

// TestTerminalFloatPaneLifecycle pins the float flow: a focused tiled
// pane lifts into a centered card, splits inside the card, closes one
// pane, and docks back into the tiled tree.
func TestTerminalFloatPaneLifecycle(t *testing.T) {
	tr := openFloatForm(t, 1000, 700)
	app.splitFocusedPane(termAxisCols)
	pump(tr, 8)
	if got := len(termLeaves(app.termRoot)); got != 2 {
		t.Fatalf("setup leaves = %d, want 2", got)
	}
	if _, ok := tr.Find("Float Pane"); !ok {
		t.Fatalf("no float verb on the split pane head: %v", tr.Texts())
	}
	floatButton := app.focusedTermPane()
	app.floatFocusedPane()
	pump(tr, 8)
	if len(app.termFloats) == 0 {
		t.Fatal("the pane did not float")
	}
	f := app.termFloats[0]
	if got := len(termLeaves(app.termRoot)); got != 1 {
		t.Fatalf("tiled leaves after float = %d, want 1", got)
	}
	if got := len(termLeaves(f.root)); got != 1 {
		t.Fatalf("float leaves = %d, want 1", got)
	}
	if f.root != floatButton || app.termFocus != floatButton {
		t.Fatalf("the floated pane is not the one that owned focus")
	}
	for _, label := range []string{"Floated terminal pane", "Dock Pane", "Maximize Pane"} {
		if _, ok := tr.Find(label); !ok {
			t.Fatalf("float card lacks %q: %v", label, tr.Texts())
		}
	}
	floatShots(t, tr, "terminal-float-dark.png")
	tr.SetDark(false)
	pump(tr, 4)
	floatShots(t, tr, "terminal-float-light.png")
	tr.SetDark(true)
	pump(tr, 4)

	// Split inside the float: the new pane lives in the float tree and
	// the tiled tree stays untouched.
	app.splitFocusedPane(termAxisCols)
	pump(tr, 8)
	if got := len(termLeaves(f.root)); got != 2 {
		t.Fatalf("float leaves after split = %d, want 2", got)
	}
	if got := len(termLeaves(app.termRoot)); got != 1 {
		t.Fatalf("tiled leaves after float split = %d, want 1", got)
	}
	if got := len(app.tabTermLeaves()); got != 3 {
		t.Fatalf("tab leaves = %d, want 3", got)
	}
	floatShots(t, tr, "terminal-float-split-dark.png")
	tr.SetDark(false)
	pump(tr, 4)
	floatShots(t, tr, "terminal-float-split-light.png")
	tr.SetDark(true)
	pump(tr, 4)

	// Close the focused float pane: the float group stays and keeps the
	// remaining leaf focused.
	app.closeFocusedPane()
	pump(tr, 8)
	if len(app.termFloats) != 1 || len(termLeaves(f.root)) != 1 {
		t.Fatalf("float after closing one pane = %v", app.termFloats)
	}
	if app.termFocus == nil || !paneInTree(f.root, app.termFocus) {
		t.Fatalf("focus left the float after closing a sibling")
	}

	// Dock: the float folds back into the tiled tree.
	if err := tr.Click("Dock Pane"); err != nil {
		t.Fatalf("dock click: %v", err)
	}
	pump(tr, 8)
	if len(app.termFloats) != 0 {
		t.Fatal("float still set after dock")
	}
	if got := len(termLeaves(app.termRoot)); got != 2 {
		t.Fatalf("tiled leaves after dock = %d, want 2", got)
	}
	if _, ok := tr.Find("Floated terminal pane"); ok {
		t.Fatalf("the float card survived the dock: %v", tr.Texts())
	}
}

// TestTerminalFloatMoveResizeMaximize drives the pointer grips: dragging
// the head moves the card, dragging the SE corner resizes it, and the
// maximize verb fills the terminal content area then restores.
func TestTerminalFloatMoveResizeMaximize(t *testing.T) {
	tr := openFloatForm(t, 1000, 700)
	app.splitFocusedPane(termAxisCols)
	pump(tr, 8)
	app.floatFocusedPane()
	pump(tr, 8)
	f := app.termFloats[0]
	if f == nil {
		t.Fatal("the pane did not float")
	}
	card, ok := tr.Find("Floated terminal pane")
	if !ok || card.W < 300 || card.H < 200 {
		t.Fatalf("float card rect = %+v (ok %v)", card, ok)
	}

	// Drag the head by its empty identity area.
	basePos := f.pos.Peek()
	from := ui.Point{X: card.X + card.W*0.35, Y: card.Y + 10}
	tr.Drag(from, ui.Point{X: from.X + 40, Y: from.Y + 24})
	pump(tr, 6)
	got := f.pos.Peek()
	if dx, dy := got.X-basePos.X, got.Y-basePos.Y; dx < 36 || dx > 44 || dy < 20 || dy > 28 {
		t.Fatalf("head drag moved the float by %.1f,%.1f, want ~40,24", dx, dy)
	}

	// Drag the SE corner to resize.
	card, _ = tr.Find("Floated terminal pane")
	baseSize := f.size.Peek()
	corner := ui.Point{X: card.X + card.W - 3, Y: card.Y + card.H - 3}
	tr.Drag(corner, ui.Point{X: corner.X + 26, Y: corner.Y + 18})
	pump(tr, 6)
	gotSize := f.size.Peek()
	if dx, dy := gotSize.X-baseSize.X, gotSize.Y-baseSize.Y; dx < 22 || dx > 30 || dy < 14 || dy > 22 {
		t.Fatalf("corner resize changed the float by %.1f,%.1f, want ~26,18", dx, dy)
	}

	// Maximize fills the content area below the tab band; restore returns
	// to the dragged rect.
	if err := tr.Click("Maximize Pane"); err != nil {
		t.Fatalf("maximize click: %v", err)
	}
	pump(tr, 8)
	if !f.maximized {
		t.Fatal("the float did not maximize")
	}
	if _, ok := tr.Find("Restore Pane"); !ok {
		t.Fatalf("maximize did not become restore: %v", tr.Texts())
	}
	maxRect, ok := tr.Find("Floated terminal pane")
	if !ok || maxRect.W < 900 || maxRect.H < 600 {
		t.Fatalf("maximized float rect = %+v (ok %v)", maxRect, ok)
	}
	floatShots(t, tr, "terminal-float-max-dark.png")
	if err := tr.Click("Restore Pane"); err != nil {
		t.Fatalf("restore click: %v", err)
	}
	pump(tr, 8)
	if f.maximized {
		t.Fatal("the float did not restore")
	}
	restored, _ := tr.Find("Floated terminal pane")
	if d := restored.W - gotSize.X; d < -1 || d > 1 {
		t.Fatalf("restore width = %.1f, want %.1f", restored.W, gotSize.X)
	}
}

// TestTerminalSinglePaneHasNoFloat keeps the lone shell unfloatable: no
// float verb in its head, and the chord is a no-op.
func TestTerminalSinglePaneHasNoFloat(t *testing.T) {
	tr := openFloatForm(t, 1000, 700)
	if _, ok := tr.Find("Float Pane"); ok {
		t.Fatalf("the single pane head carries a float verb: %v", tr.Texts())
	}
	tr.ClickAt(ui.Point{X: 300, Y: 300})
	pump(tr, 4)
	tr.Key(ui.Cmd|ui.Ctrl, ui.KeyEnter)
	pump(tr, 8)
	if len(app.termFloats) != 0 {
		t.Fatal("the float chord floated a lone pane")
	}
	if _, ok := tr.Find("Floated terminal pane"); ok {
		t.Fatalf("a float card showed for a lone pane: %v", tr.Texts())
	}
	if got := len(termLeaves(app.termRoot)); got != 1 {
		t.Fatalf("lone pane tree changed: leaves = %d", got)
	}
}

// TestTerminalFloatFocusAndTabs clicks between the tiled floor and the
// float card, then cycles tabs to prove each tab keeps its own float.
func TestTerminalFloatFocusAndTabs(t *testing.T) {
	tr := openFloatForm(t, 1000, 700)
	app.splitFocusedPane(termAxisCols)
	pump(tr, 8)
	app.floatFocusedPane()
	pump(tr, 8)
	f := app.termFloats[0]
	if f == nil {
		t.Fatal("the pane did not float")
	}
	tiled := firstTermLeaf(app.termRoot)
	if tiled == nil || tiled == f.root {
		t.Fatalf("tiled tree = %v", tiled)
	}
	card, ok := tr.Find("Floated terminal pane")
	if !ok {
		t.Fatalf("float card missing: %v", tr.Texts())
	}
	// A click on the tiled floor hands the keyboard back to the tiled leaf.
	tr.ClickAt(ui.Point{X: 120, Y: 320})
	pump(tr, 6)
	if app.termFocus != tiled || app.termView != tiled.tv {
		t.Fatalf("tiled click left focus at %v", app.termFocus)
	}
	// A click inside the float card hands it back to the floated leaf.
	tr.ClickAt(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H*0.6})
	pump(tr, 6)
	if app.termFocus != f.root || app.termView != f.root.tv {
		t.Fatalf("card click left focus at %v, want %v", app.termFocus, f.root)
	}

	// A second tab starts with no float; switching back restores it.
	app.newTermTab()
	pump(tr, 8)
	if len(app.termFloats) != 0 {
		t.Fatal("the new tab inherited a float")
	}
	if _, ok := tr.Find("Floated terminal pane"); ok {
		t.Fatal("the float card showed on the new tab")
	}
	app.activateTermTab(0)
	pump(tr, 8)
	if len(app.termFloats) != 1 || app.termFloats[0] != f {
		t.Fatalf("switching back lost the float: %v", app.termFloats)
	}
	if _, ok := tr.Find("Floated terminal pane"); !ok {
		t.Fatalf("the float card did not come back: %v", tr.Texts())
	}
}

// TestTerminalFloatShortcut drives the float chord while a pane owns
// the keyboard: first press floats, second press docks.
func TestTerminalFloatShortcut(t *testing.T) {
	tr := openFloatForm(t, 1000, 700)
	app.splitFocusedPane(termAxisCols)
	pump(tr, 8)
	tr.ClickAt(ui.Point{X: 700, Y: 300})
	pump(tr, 4)
	tr.Key(ui.Cmd|ui.Ctrl, ui.KeyEnter)
	pump(tr, 8)
	if len(app.termFloats) == 0 {
		t.Fatal("the float chord did not float the focused pane")
	}
	tr.Key(ui.Cmd|ui.Ctrl, ui.KeyEnter)
	pump(tr, 8)
	if len(app.termFloats) != 0 {
		t.Fatal("a second float chord did not dock the float")
	}
}

// TestTermFloatDockRestoresPlacement keeps the docked split's axis and
// ratio when the tiled tree has not changed around the floated leaf.
func TestTermFloatDockRestoresPlacement(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	app.surface = surfaceTerminal
	aLeaf, bLeaf := &termPane{}, &termPane{}
	app.termRoot = &termPane{
		axis: termAxisCols, ratio: ui.NewSignal[float32](42),
		first: aLeaf, second: bLeaf,
	}
	axis, first, ratio, ok := termLeafPlacement(app.termRoot, bLeaf)
	if !ok || axis != termAxisCols || first || ratio != 42 {
		t.Fatalf("placement = %v,%v,%v,%v; want cols,second,42", axis, first, ratio, ok)
	}
	app.termRoot = aLeaf
	f := app.newTermFloat(bLeaf, axis, first, ratio)
	app.termFloats = []*termFloat{f}
	app.dockTermFloat(f)
	if app.termRoot == nil || app.termRoot.axis != termAxisCols || app.termRoot.ratio.Peek() != 42 {
		t.Fatalf("docked root = %+v", app.termRoot)
	}
	if app.termRoot.first != aLeaf || app.termRoot.second != bLeaf {
		t.Fatalf("docked leaves out of order")
	}
}
