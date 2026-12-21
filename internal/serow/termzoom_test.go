package serow

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// countLabel counts the elements labeled label in the current frame.
func countLabel(tr *ui.Tester, label string) int {
	n := 0
	for _, s := range tr.Texts() {
		if s == label {
			n++
		}
	}
	return n
}

// TestTerminalDockedPaneZoom pins the docked pane maximize: the focused
// pane fills the tiled area alone, the restore brings the split back,
// tabs keep their own zoom, and splitting while zoomed leaves the zoom.
func TestTerminalDockedPaneZoom(t *testing.T) {
	tr := openFloatForm(t, 1000, 700)
	app.splitFocusedPane(termAxisCols)
	pump(tr, 10)
	leaves := termLeaves(app.termRoot)
	if len(leaves) != 2 {
		t.Fatalf("leaves = %d, want 2", len(leaves))
	}
	left, right := leaves[0], leaves[1]
	if app.termFocus != right {
		t.Fatalf("focus = %v, want the new right pane", app.termFocus)
	}
	before := right.tv.LastRect
	// The zoom chord zooms the focused pane.
	tr.ClickAt(ui.Point{X: before.X + before.W/2, Y: before.Y + before.H/2})
	pump(tr, 6)
	tr.Key(ui.Cmd|ui.Shift, ui.KeyEnter)
	pump(tr, 10)
	if app.zoomedTermPane() != right {
		t.Fatalf("zoomed pane = %v, want the focused pane", app.zoomedTermPane())
	}
	if _, ok := tr.Find("Restore Pane"); !ok {
		t.Fatalf("zoom did not flip to restore: %v", tr.Texts())
	}
	if _, ok := tr.Find("Split pane right"); ok {
		t.Errorf("a zoomed pane still offers split verbs")
	}
	if n := countLabel(tr, "Close terminal pane"); n != 1 {
		t.Errorf("zoomed frame carries %d pane heads, want the zoomed one only", n)
	}
	after := right.tv.LastRect
	if after.W <= before.W+100 || after.X+after.W > 1000 {
		t.Errorf("zoomed rect = %+v, want a full-width seat over %+v", after, before)
	}
	floatShots(t, tr, "terminal-pane-zoom-dark.png")

	// The restore verb toggles the same zoom off.
	if err := tr.Click("Restore Pane"); err != nil {
		t.Fatalf("restore click: %v", err)
	}
	pump(tr, 10)
	if app.zoomedTermPane() != nil {
		t.Fatalf("the restore verb did not restore the split")
	}
	if n := countLabel(tr, "Close terminal pane"); n != 2 {
		t.Errorf("restored frame carries %d pane heads, want 2", n)
	}
	if got := right.tv.LastRect; got.W > before.W+2 || got.W < before.W-2 {
		t.Errorf("restored rect = %+v, want %+v", got, before)
	}

	// The unfocused pane's maximize verb zooms that pane once clicked.
	lb := left.tv.LastRect
	tr.ClickAt(ui.Point{X: lb.X + lb.W/2, Y: lb.Y + lb.H/2})
	pump(tr, 8)
	if app.termFocus != left {
		t.Fatalf("left click left focus at %v", app.termFocus)
	}
	if err := tr.Click("Maximize Pane"); err != nil {
		t.Fatalf("left maximize click: %v", err)
	}
	pump(tr, 10)
	if app.zoomedTermPane() != left {
		t.Fatalf("zoomed pane = %v, want the clicked left pane", app.zoomedTermPane())
	}
	app.zoomFocusedPane()
	pump(tr, 10)
	if app.zoomedTermPane() != nil {
		t.Fatal("the zoom shortcut did not restore the split")
	}

	// Zoom follows the tab it belongs to.
	app.zoomFocusedPane()
	pump(tr, 8)
	if app.zoomedTermPane() != left {
		t.Fatal("setup zoom failed")
	}
	app.newTermTab()
	pump(tr, 8)
	if app.zoomedTermPane() != nil {
		t.Error("a new tab inherited a zoom")
	}
	app.activateTermTab(0)
	pump(tr, 8)
	if app.zoomedTermPane() != left {
		t.Fatalf("switching back lost the zoom: %v", app.zoomedTermPane())
	}

	// Splitting while zoomed leaves the zoom and shows both fresh panes.
	app.splitFocusedPane(termAxisCols)
	pump(tr, 10)
	if app.zoomedTermPane() != nil {
		t.Error("splitting kept the zoom")
	}
	if got := len(termLeaves(app.termRoot)); got != 3 {
		t.Errorf("leaves after the zoomed split = %d, want 3", got)
	}
	if n := countLabel(tr, "Close terminal pane"); n != 3 {
		t.Errorf("split frame carries %d pane heads, want 3", n)
	}
}

// TestTerminalDockedPaneZoomDoubleClick pins the split pane head's
// double-click: a click on the head's blank area zooms that pane, and a
// second double-click on the zoomed head restores the split.
func TestTerminalDockedPaneZoomDoubleClick(t *testing.T) {
	tr := openFloatForm(t, 1000, 700)
	app.splitFocusedPane(termAxisCols)
	pump(tr, 10)
	leaves := termLeaves(app.termRoot)
	if len(leaves) != 2 {
		t.Fatalf("leaves = %d, want 2", len(leaves))
	}
	left, right := leaves[0], leaves[1]
	if app.termFocus != right {
		t.Fatalf("focus = %v, want the new right pane", app.termFocus)
	}
	// A double click is two presses: the first starts a new click count
	// on the rebuilt head, the second carries 2.
	doubleClick := func(p ui.Point) {
		tr.ClickCount(p, 1)
		tr.ClickCount(p, 2)
	}
	lr := left.tv.LastRect
	doubleClick(ui.Point{X: lr.X + lr.W*0.5, Y: lr.Y - 12})
	pump(tr, 10)
	if app.zoomedTermPane() != left {
		t.Fatalf("zoomed pane = %v, want the double-clicked left pane", app.zoomedTermPane())
	}
	if app.termFocus != left {
		t.Errorf("focus = %v, want the zoomed left pane", app.termFocus)
	}
	if n := countLabel(tr, "Close terminal pane"); n != 1 {
		t.Errorf("zoomed frame carries %d pane heads, want the zoomed one only", n)
	}
	zr := left.tv.LastRect
	doubleClick(ui.Point{X: zr.X + zr.W*0.5, Y: zr.Y - 12})
	pump(tr, 10)
	if app.zoomedTermPane() != nil {
		t.Fatalf("the second double-click did not restore the split")
	}
	if n := countLabel(tr, "Close terminal pane"); n != 2 {
		t.Errorf("restored frame carries %d pane heads, want 2", n)
	}
}

// TestTerminalFloatMinimizeAndMaximize pins the float card's collapse:
// minimize folds the card to its head bar, maximize lifts the fold and
// fills the content area with only the restore/minimize/close rail, and
// restore returns the remembered rect.
func TestTerminalFloatMinimizeAndMaximize(t *testing.T) {
	tr := openFloatForm(t, 1000, 700)
	app.splitFocusedPane(termAxisCols)
	pump(tr, 10)
	app.floatFocusedPane()
	pump(tr, 10)
	f := app.termFloats[0]
	card, ok := tr.Find("Floated terminal pane")
	if !ok || card.H < 200 {
		t.Fatalf("float card rect = %+v (ok %v)", card, ok)
	}
	if err := tr.Click("Minimize Pane"); err != nil {
		t.Fatalf("minimize click: %v", err)
	}
	pump(tr, 10)
	if !f.minimized || f.maximized {
		t.Fatalf("minimized state maximized=%v minimized=%v", f.maximized, f.minimized)
	}
	small, ok := tr.Find("Floated terminal pane")
	wantH := sizes().HeadBtn + 2*sizes().HairlineW
	if !ok || small.H > wantH+2 || small.H < wantH-2 {
		t.Fatalf("folded card rect = %+v, want height %v", small, wantH)
	}
	if _, ok := tr.Find("Restore Pane"); !ok {
		t.Errorf("the folded card lost its restore verb: %v", tr.Texts())
	}
	floatShots(t, tr, "terminal-float-min-dark.png")

	// Maximize lifts the fold and fills the content area.
	if err := tr.Click("Maximize Pane"); err != nil {
		t.Fatalf("maximize click: %v", err)
	}
	pump(tr, 10)
	if !f.maximized || f.minimized {
		t.Fatalf("maximize from folded: maximized=%v minimized=%v", f.maximized, f.minimized)
	}
	maxRect, ok := tr.Find("Floated terminal pane")
	if !ok || maxRect.H < 500 {
		t.Fatalf("maximized float rect = %+v (ok %v)", maxRect, ok)
	}
	// A maximized float keeps only restore, minimize and close (plus
	// the pane's find verb): no split and no dock verbs. The lone tiled
	// panel head behind it still carries its own split pair.
	if n := countLabel(tr, "Split pane right"); n != 1 {
		t.Errorf("maximized float still offers a split pair: %d verbs", n)
	}
	if _, ok := tr.Find("Dock Pane"); ok {
		t.Errorf("maximized float still offers Dock Pane: %v", tr.Texts())
	}
	for _, want := range []string{"Restore Pane", "Minimize Pane"} {
		if _, ok := tr.Find(want); !ok {
			t.Errorf("maximized float lost %q: %v", want, tr.Texts())
		}
	}
	if err := tr.Click("Restore Pane"); err != nil {
		t.Fatalf("restore click: %v", err)
	}
	pump(tr, 10)
	if f.maximized || f.minimized {
		t.Fatalf("restore left maximized=%v minimized=%v", f.maximized, f.minimized)
	}
	restored, _ := tr.Find("Floated terminal pane")
	if d := restored.H - card.H; d < -1 || d > 1 {
		t.Errorf("restored height = %.1f, want %.1f", restored.H, card.H)
	}

	// Minimize and minimize-restore round-trip keeps the remembered rect.
	if err := tr.Click("Minimize Pane"); err != nil {
		t.Fatalf("second minimize: %v", err)
	}
	pump(tr, 8)
	if err := tr.Click("Restore Pane"); err != nil {
		t.Fatalf("folded restore: %v", err)
	}
	pump(tr, 8)
	if f.minimized || f.maximized {
		t.Fatalf("folded restore left minimized=%v maximized=%v", f.minimized, f.maximized)
	}
	again, _ := tr.Find("Floated terminal pane")
	if d := again.H - card.H; d < -1 || d > 1 {
		t.Errorf("folded restore height = %.1f, want %.1f", again.H, card.H)
	}

	// A split float folds to its active leaf's head only.
	app.splitFocusedPane(termAxisCols)
	pump(tr, 10)
	if got := len(termLeaves(f.root)); got != 2 {
		t.Fatalf("float leaves after split = %d, want 2", got)
	}
	app.toggleTermFloatMinimize(f)
	pump(tr, 8)
	if n := countLabel(tr, "Close terminal pane"); n != 1 {
		t.Errorf("folded split float carries %d pane heads, want its active leaf only", n)
	}
	app.toggleTermFloatMinimize(f)
	pump(tr, 8)
	if n := countLabel(tr, "Close terminal pane"); n != 2 {
		t.Errorf("restored split float carries %d pane heads, want 2", n)
	}
}
