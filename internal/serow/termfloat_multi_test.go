package serow

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestTerminalMultipleFloatCards pins independent float cards: a second
// floated pane gets its own card instead of joining the first, cards
// stack in z-order with focus raising the card, minimize and dock act on
// one card only, and tabs keep the whole stack.
func TestTerminalMultipleFloatCards(t *testing.T) {
	tr := openFloatForm(t, 1000, 700)
	app.splitFocusedPane(termAxisCols)
	pump(tr, 8)
	app.splitFocusedPane(termAxisRows)
	pump(tr, 8)
	if got := len(termLeaves(app.termRoot)); got != 3 {
		t.Fatalf("setup leaves = %d, want 3", got)
	}
	// Float the focused pane, then float one of the two tiled panes left.
	app.floatFocusedPane()
	pump(tr, 6)
	tiled := termLeaves(app.termRoot)
	if len(tiled) != 2 {
		t.Fatalf("tiled leaves after first float = %d, want 2", len(tiled))
	}
	app.setTermFocus(tiled[0])
	pump(tr, 4)
	app.floatFocusedPane()
	tr.Advance(300 * time.Millisecond)
	pump(tr, 4)
	if len(app.termFloats) != 2 {
		t.Fatalf("floats = %d, want 2 independent cards", len(app.termFloats))
	}
	f1, f2 := app.termFloats[0], app.termFloats[1]
	if f1 == f2 || len(termLeaves(f1.root)) != 1 || len(termLeaves(f2.root)) != 1 {
		t.Fatalf("cards not independent: f1=%v f2=%v", f1, f2)
	}
	if got := len(termLeaves(app.termRoot)); got != 1 {
		t.Errorf("tiled leaves with two floats = %d, want 1", got)
	}
	if n := countLabel(tr, "Floated terminal pane"); n != 2 {
		t.Errorf("frame shows %d float cards, want 2", n)
	}
	if f1.pos.Peek() == f2.pos.Peek() {
		t.Errorf("both cards seat at the same point %v; want a stagger", f1.pos.Peek())
	}
	if app.termFloats[len(app.termFloats)-1] != f2 {
		t.Errorf("the new card is not on top")
	}
	floatShots(t, tr, "terminal-float-two-dark.png")

	// Clicking the lower card's exposed canvas focuses and raises it.
	c1 := app.termFloatTargetRect(f1)
	tr.ClickAt(ui.Point{X: c1.X + 10, Y: c1.Y + 60})
	pump(tr, 6)
	if app.termFocus != f1.root {
		t.Errorf("lower card click left focus at %v, want %v", app.termFocus, f1.root)
	}
	if app.termFloats[len(app.termFloats)-1] != f1 {
		t.Errorf("lower card click did not raise its card: order %v", app.termFloats)
	}

	// Minimize acts on f1 only; f2 stays open.
	app.toggleTermFloatMinimize(f1)
	tr.Advance(300 * time.Millisecond)
	if !f1.minimized || f2.minimized {
		t.Errorf("minimize leaked across cards: f1=%v f2=%v", f1.minimized, f2.minimized)
	}
	app.toggleTermFloatMinimize(f1)
	tr.Advance(300 * time.Millisecond)
	if f1.minimized {
		t.Fatal("f1 did not restore from its fold")
	}

	// Docking f2 merges only f2's leaf back into the tiled tree.
	app.dockTermFloat(f2)
	tr.Advance(300 * time.Millisecond)
	if len(app.termFloats) != 1 || app.termFloats[0] != f1 {
		t.Fatalf("after docking f2 floats = %v, want [f1]", app.termFloats)
	}
	if got := len(termLeaves(app.termRoot)); got != 2 {
		t.Errorf("tiled leaves after docking f2 = %d, want 2", got)
	}
	if got := len(termLeaves(f1.root)); got != 1 {
		t.Errorf("f1 leaves after docking f2 = %d, want 1", got)
	}

	// The second tab starts empty; switching back restores the stack.
	app.newTermTab()
	pump(tr, 8)
	if len(app.termFloats) != 0 {
		t.Fatalf("new tab inherited floats: %v", app.termFloats)
	}
	app.activateTermTab(0)
	pump(tr, 8)
	if len(app.termFloats) != 1 || app.termFloats[0] != f1 {
		t.Fatalf("switching back lost f1: %v", app.termFloats)
	}
	if n := countLabel(tr, "Floated terminal pane"); n != 1 {
		t.Errorf("restored tab shows %d cards, want 1", n)
	}
}

// TestTerminalFloatLastDockedStays keeps at least one docked pane: once
// only one tiled leaf remains, the float verb is gone and the shortcut
// is a no-op.
func TestTerminalFloatLastDockedStays(t *testing.T) {
	tr := openFloatForm(t, 1000, 700)
	app.splitFocusedPane(termAxisCols)
	pump(tr, 8)
	app.floatFocusedPane()
	tr.Advance(300 * time.Millisecond)
	pump(tr, 4)
	if len(app.termFloats) != 1 {
		t.Fatalf("floats = %d, want 1", len(app.termFloats))
	}
	if got := len(termLeaves(app.termRoot)); got != 1 {
		t.Fatalf("tiled leaves = %d, want 1", got)
	}
	if _, ok := tr.Find("Float Pane"); ok {
		t.Errorf("the lone tiled pane still offers Float Pane: %v", tr.Texts())
	}
	tiled := firstTermLeaf(app.termRoot)
	app.setTermFocus(tiled)
	pump(tr, 4)
	app.floatFocusedPane()
	tr.Advance(200 * time.Millisecond)
	if len(app.termFloats) != 1 {
		t.Errorf("floating the last docked pane made floats = %d", len(app.termFloats))
	}
	if got := len(termLeaves(app.termRoot)); got != 1 {
		t.Errorf("tiled leaves changed to %d", got)
	}
}
