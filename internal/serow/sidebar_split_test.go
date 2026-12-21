package serow

// sidebar_split_test.go pins the shell's sidebar split after mygo 1.0:
// one divider owns the list column's fold, the size signal is the live
// width, and the session field mirrors it.

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSidebarSplit(t *testing.T) {
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 8)
	wt := app.tab()
	sig := wt.sideW
	if sig == nil {
		t.Fatalf("the sidebar split signal is absent")
	}
	if _, ok := tr.Find("Divider"); !ok {
		t.Fatalf("the sidebar divider is absent")
	}
	start := sig.Peek()
	startCard := mustFind(t, tr, "list column card").W

	// Dragging the seam resizes the card in place: the split lays the
	// pane out and the card grows with it, with no page rebuild asked.
	div := mustFind(t, tr, "Divider")
	from := ui.Point{X: div.X, Y: div.Y + 100}
	tr.Drag(from, ui.Point{X: from.X + 24, Y: from.Y})
	pump(tr, 2)
	if got, want := wt.sidebarW, start+24; math.Abs(float64(got-want)) > 2 {
		t.Errorf("sidebarW = %v after the drag, want about %v", got, want)
	}
	if got, want := mustFind(t, tr, "list column card").W, startCard+24; math.Abs(float64(got-want)) > 2 {
		t.Errorf("list card width = %v after the drag, want about %v", got, want)
	}
	// Put the split back for the signal checks below.
	sig.Set(start)
	app.invalidate()
	pump(tr, 4)

	// The signal is the live width; the card follows it and the session
	// field mirrors it.
	sig.Set(320)
	app.invalidate()
	pump(tr, 4)
	if got := wt.sidebarW; got != 320 {
		t.Errorf("sidebarW = %v, want 320", got)
	}
	if got, want := mustFind(t, tr, "list column card").W, startCard+320-start; math.Abs(float64(got-want)) > 1 {
		t.Errorf("list card width = %v, want %v after the split moved", got, want)
	}

	// A width past the sheet's range snaps back to the bound.
	sig.Set(9999)
	app.invalidate()
	pump(tr, 4)
	if got, want := sig.Peek(), sizes().ListMax; got != want {
		t.Errorf("split width = %v, want the %v ceiling", got, want)
	}
	if got, want := wt.sidebarW, sizes().ListMax; got != want {
		t.Errorf("sidebarW = %v, want the %v ceiling", got, want)
	}

	// Folding hides the list card and the divider; unfolding shows both.
	app.sidebarCollapsed = true
	app.invalidate()
	pump(tr, 6)
	if _, ok := tr.Find("Divider"); ok {
		t.Errorf("the divider still paints over the folded sidebar")
	}
	if _, ok := tr.Find("list column card"); ok {
		t.Errorf("the list card still paints while folded")
	}
	app.sidebarCollapsed = false
	app.invalidate()
	pump(tr, 6)
	if _, ok := tr.Find("Divider"); !ok {
		t.Errorf("the divider did not return with the sidebar")
	}
	if _, ok := tr.Find("list column card"); !ok {
		t.Errorf("the list card did not return with the sidebar")
	}
	if got := wt.sidebarW; got != sizes().ListMax {
		t.Errorf("the fold lost the size: sidebarW = %v", got)
	}
}
