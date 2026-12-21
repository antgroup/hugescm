package serow

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// settleFloat advances past the card transition clock.
func settleFloat(tr *ui.Tester) {
	tr.Advance(300 * time.Millisecond)
	tr.Frame()
}

// TestTerminalFloatFindBar pins the find bar inside a float card: the
// float head's search verb opens the bar anchored inside the card, and
// closing it removes the bar.
func TestTerminalFloatFindBar(t *testing.T) {
	tr := openFloatForm(t, 1000, 700)
	app.splitFocusedPane(termAxisCols)
	pump(tr, 8)
	app.floatFocusedPane()
	settleFloat(tr)
	f := app.termFloats[0]
	if err := tr.Click("Find in this pane"); err != nil {
		t.Fatalf("float find click: %v", err)
	}
	pump(tr, 6)
	bar, ok := tr.Find("Terminal search")
	if !ok {
		t.Fatalf("the float find bar never opened: %v", tr.Texts())
	}
	card, _ := tr.Find("Floated terminal pane")
	if bar.X < card.X || bar.X+bar.W > card.X+card.W+1 || bar.Y < card.Y || bar.Y+bar.H > card.Y+card.H+1 {
		t.Errorf("float find bar %+v escapes its card %+v", bar, card)
	}
	if tv := f.root.tv; !tv.SearchOpenNow() {
		t.Errorf("the float pane search state stayed closed")
	}
	if err := tr.Click("Close search bar"); err != nil {
		t.Fatalf("close float find bar: %v", err)
	}
	pump(tr, 6)
	if _, ok := tr.Find("Terminal search"); ok {
		t.Errorf("the float find bar stayed after close")
	}
}

// TestTerminalFloatDeadShell pins the dead shell inside a float card:
// the head reads EXITED, its exit voice carries the code, and the
// restart verb replaces the dead shell in place.
func TestTerminalFloatDeadShell(t *testing.T) {
	tr := openFloatForm(t, 1000, 700)
	app.splitFocusedPane(termAxisCols)
	pump(tr, 8)
	app.floatFocusedPane()
	settleFloat(tr)
	f := app.termFloats[0]
	tv := f.root.tv
	if tv == nil || tv.Surf == nil {
		t.Fatal("the float pane has no shell")
	}
	tv.Surf.Inject([]byte("\x1b]133;D;7\x07"))
	pump(tr, 4)
	if n := countLabel(tr, "exit 7"); n != 1 {
		t.Errorf("float head carries 'exit 7' %d times, want 1", n)
	}
	tv.Exited.Store(true)
	app.invalidate()
	pump(tr, 8)
	if !tr.HasText("EXITED") {
		t.Errorf("dead float shell lacks EXITED: %v", tr.Texts())
	}
	if _, ok := tr.Find("Restart shell"); !ok {
		t.Fatalf("dead float shell lacks Restart shell: %v", tr.Texts())
	}
	if err := tr.Click("Restart shell"); err != nil {
		t.Fatalf("restart click: %v", err)
	}
	pump(tr, 8)
	if f.root.tv == tv || f.root.tv == nil || f.root.tv.Exited.Load() {
		t.Errorf("restart did not replace the dead float shell")
	}
}

// TestTerminalFloatLastTiledClosed pins the empty tiled floor: closing
// the last tiled pane leaves the float card standing and focused, and
// docking restores the tiled tree.
func TestTerminalFloatLastTiledClosed(t *testing.T) {
	tr := openFloatForm(t, 1000, 700)
	app.splitFocusedPane(termAxisCols)
	pump(tr, 8)
	app.floatFocusedPane()
	settleFloat(tr)
	f := app.termFloats[0]
	tiled := firstTermLeaf(app.termRoot)
	if tiled == nil {
		t.Fatal("setup has no tiled pane")
	}
	app.setTermFocus(tiled)
	pump(tr, 6)
	app.closeFocusedPane()
	pump(tr, 8)
	if len(termLeaves(app.termRoot)) != 0 {
		t.Fatalf("tiled leaves = %d, want the floor empty", len(termLeaves(app.termRoot)))
	}
	if len(app.termFloats) != 1 || app.termFloats[0] != f {
		t.Fatalf("floats = %v, want the float card standing", app.termFloats)
	}
	if app.termFocus != f.root {
		t.Errorf("focus = %v, want the float leaf", app.termFocus)
	}
	if _, ok := tr.Find("Floated terminal pane"); !ok {
		t.Fatalf("the float card vanished on the empty tiled floor: %v", tr.Texts())
	}
	if err := tr.Click("Dock Pane"); err != nil {
		t.Fatalf("dock from empty floor: %v", err)
	}
	settleFloat(tr)
	if len(app.termFloats) != 0 {
		t.Fatalf("floats after dock = %d, want 0", len(app.termFloats))
	}
	if got := len(termLeaves(app.termRoot)); got != 1 {
		t.Errorf("tiled leaves after dock = %d, want 1", got)
	}
	if _, ok := tr.Find("Floated terminal pane"); ok {
		t.Errorf("the float card survived the dock from the empty floor")
	}
}

// TestTerminalFloatArrowFocus pins direction focus across the tiled
// floor and float cards: arrows reach cards on that side, focus raises
// the card, and the reverse arrow returns to the tiled pane.
func TestTerminalFloatArrowFocus(t *testing.T) {
	tr := openFloatForm(t, 1000, 700)
	app.splitFocusedPane(termAxisCols)
	pump(tr, 8)
	app.splitFocusedPane(termAxisRows)
	pump(tr, 8)
	app.floatFocusedPane()
	pump(tr, 6)
	tiled := termLeaves(app.termRoot)
	if len(tiled) != 2 {
		t.Fatalf("tiled leaves after first float = %d, want 2", len(tiled))
	}
	app.setTermFocus(tiled[0])
	pump(tr, 4)
	app.floatFocusedPane()
	settleFloat(tr)
	if len(app.termFloats) != 2 {
		t.Fatalf("floats = %d, want 2 cards", len(app.termFloats))
	}
	f1, f2 := app.termFloats[0], app.termFloats[1]
	f1.pos.Set(ui.Point{X: 100, Y: 250})
	f1.size.Set(ui.Point{X: 300, Y: 250})
	f2.pos.Set(ui.Point{X: 600, Y: 250})
	f2.size.Set(ui.Point{X: 300, Y: 250})
	pump(tr, 6)
	rest := firstTermLeaf(app.termRoot)
	if rest == nil {
		t.Fatal("no tiled pane left")
	}
	app.setTermFocus(rest)
	pump(tr, 4)
	app.moveTermFocus(-1, 0)
	pump(tr, 4)
	if app.termFocus != f1.root {
		t.Fatalf("left arrow from tiled = %v, want the left float card", app.termFocus)
	}
	if app.termFloats[len(app.termFloats)-1] != f1 {
		t.Errorf("arrow focus did not raise the left card")
	}
	app.setTermFocus(rest)
	pump(tr, 4)
	app.moveTermFocus(1, 0)
	pump(tr, 4)
	if app.termFocus != f2.root {
		t.Fatalf("right arrow from tiled = %v, want the right float card", app.termFocus)
	}
	if app.termFloats[len(app.termFloats)-1] != f2 {
		t.Errorf("arrow focus did not raise the right card")
	}
	app.moveTermFocus(-1, 0)
	pump(tr, 4)
	if app.termFocus != rest {
		t.Errorf("left arrow from the right card = %v, want the tiled pane", app.termFocus)
	}
}

// TestTerminalFloatCardPaperAndRim pins the float card's chrome: the card
// wears the shell palette's paper behind its panes and a foreground rim
// that reads bolder while the card holds the focus.
func TestTerminalFloatCardPaperAndRim(t *testing.T) {
	tr := openFloatForm(t, 1000, 700)
	app.splitFocusedPane(termAxisCols)
	pump(tr, 8)
	app.floatFocusedPane()
	settleFloat(tr)
	f := app.termFloats[0]
	card, ok := tr.Find("Floated terminal pane")
	if !ok {
		t.Fatalf("the float card never showed: %v", tr.Texts())
	}
	tv := f.root.tv
	if tv == nil {
		t.Fatal("the float pane has no shell")
	}
	img := tr.Image()
	paper := img.RGBAAt(int(card.X)+3, int(card.Y+card.H/2))
	if !pxIs(paper, tv.Theme.BG) {
		t.Errorf("float card paper = %v, want the shell paper %v", paper, tv.Theme.BG)
	}
	rimOn := img.RGBAAt(int(card.X), int(card.Y+card.H/2))
	sum := func(c interface {
		RGBA() (uint32, uint32, uint32, uint32)
	}) uint32 {
		r, g, b, _ := c.RGBA()
		return r + g + b
	}
	if sum(rimOn) <= sum(paper) {
		t.Errorf("focused rim %v does not stand over the paper %v", rimOn, paper)
	}
	tiled := firstTermLeaf(app.termRoot)
	if tiled == nil {
		t.Fatal("no tiled pane left")
	}
	app.setTermFocus(tiled)
	pump(tr, 6)
	rimOff := tr.Image().RGBAAt(int(card.X), int(card.Y+card.H/2))
	if sum(rimOff) >= sum(rimOn) {
		t.Errorf("unfocused rim %v reads no quieter than the focused %v", rimOff, rimOn)
	}
}

// TestTerminalFloatMaximizeDoubleClick pins double-clicking a maximized
// card's head restoring its remembered rect.
func TestTerminalFloatMaximizeDoubleClick(t *testing.T) {
	tr := openFloatForm(t, 1000, 700)
	app.splitFocusedPane(termAxisCols)
	pump(tr, 8)
	app.floatFocusedPane()
	settleFloat(tr)
	f := app.termFloats[0]
	normal, _ := tr.Find("Floated terminal pane")
	app.toggleTermFloatMaximize(f)
	settleFloat(tr)
	maxed, _ := tr.Find("Floated terminal pane")
	if maxed.H <= normal.H+100 {
		t.Fatalf("maximize did not grow the card: normal %+v max %+v", normal, maxed)
	}
	tr.ClickCount(ui.Point{X: maxed.X + maxed.W*0.35, Y: maxed.Y + 10}, 2)
	settleFloat(tr)
	if f.maximized {
		t.Fatal("double-click on the maximized head did not restore")
	}
	restored, _ := tr.Find("Floated terminal pane")
	if d := restored.H - normal.H; d < -1 || d > 1 {
		t.Errorf("restored height = %.1f, want %.1f", restored.H, normal.H)
	}
}

// TestTerminalFloatTabCloseReclaimsShells pins closing a tab that holds
// float cards: every floating shell closes and leaves the roster.
func TestTerminalFloatTabCloseReclaimsShells(t *testing.T) {
	tr := openFloatForm(t, 1000, 700)
	app.splitFocusedPane(termAxisCols)
	pump(tr, 8)
	app.floatFocusedPane()
	settleFloat(tr)
	f := app.termFloats[0]
	tv := f.root.tv
	if tv == nil {
		t.Fatal("the float pane has no shell")
	}
	app.newTermTab()
	pump(tr, 8)
	if len(app.termFloats) != 0 {
		t.Fatalf("new tab inherited floats: %v", app.termFloats)
	}
	app.closeTermTab(0)
	pump(tr, 8)
	for _, tview := range app.termTabs {
		if tview == tv {
			t.Errorf("closing the tab left the float shell in the roster")
		}
	}
	if len(app.termTabSet) != 1 {
		t.Errorf("tab set = %d, want the remaining tab only", len(app.termTabSet))
	}
	if len(app.termFloats) != 0 {
		t.Errorf("active tab inherited floats: %v", app.termFloats)
	}
}
