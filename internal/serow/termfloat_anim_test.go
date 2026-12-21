package serow

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestTerminalFloatClampResizeAndTinyWindow pins the clamp writeback: a
// shrinking window pulls the stored rect and size inside it, a window
// below the 360x220 floor lets the card shrink to fit, and growing back
// restores the floor without old overshoot.
func TestTerminalFloatClampResizeAndTinyWindow(t *testing.T) {
	tr := openFloatForm(t, 1000, 700)
	app.splitFocusedPane(termAxisCols)
	pump(tr, 10)
	app.floatFocusedPane()
	tr.Advance(300 * time.Millisecond)
	if len(app.termFloats) != 1 {
		t.Fatalf("floats = %d, want 1", len(app.termFloats))
	}
	f := app.termFloats[0]
	// Put the stored rect at the old window's bottom-right corner.
	f.size.Set(ui.Point{X: termFloatMinW, Y: termFloatMinH})
	f.pos.Set(ui.Point{X: 1000 - termFloatMinW, Y: 700 - termFloatMinH})
	pump(tr, 4)

	tr.Resize(700, 500)
	pump(tr, 4)
	pos, size := f.pos.Peek(), f.size.Peek()
	if size.X != termFloatMinW || size.Y != termFloatMinH {
		t.Errorf("size in 700x500 = %+v, want the floor %vx%v", size, termFloatMinW, termFloatMinH)
	}
	if pos.X > 700-termFloatMinW || pos.Y > 500-termFloatMinH {
		t.Errorf("pos in 700x500 = %+v, want clamped inside the window", pos)
	}

	// Below the floor: the card shrinks to the window instead of
	// overflowing it.
	tr.Resize(300, 180)
	pump(tr, 4)
	pos, size = f.pos.Peek(), f.size.Peek()
	if size.X != 300 || size.Y != 180 {
		t.Errorf("size in 300x180 = %+v, want 300x180", size)
	}
	if pos.X != 0 || pos.Y != 0 {
		t.Errorf("pos in 300x180 = %+v, want 0,0", pos)
	}
	card, ok := tr.Find("Floated terminal pane")
	if !ok || card.W > 300 || card.H > 180 {
		t.Errorf("tiny-window card rect = %+v (ok %v), want inside 300x180", card, ok)
	}

	// Growing back restores the floor size and keeps the card inside.
	tr.Resize(1000, 700)
	pump(tr, 4)
	pos, size = f.pos.Peek(), f.size.Peek()
	if size.X != termFloatMinW || size.Y != termFloatMinH {
		t.Errorf("size after growing = %+v, want the floor", size)
	}
	if pos.X < 0 || pos.Y < 0 || pos.X+size.X > 1000 || pos.Y+size.Y > 700 {
		t.Errorf("pos after growing = %+v size = %+v, want inside 1000x700", pos, size)
	}
}

// TestTerminalFloatAnimations pins the short frame-clock transitions:
// lifting grows from the pane's old seat, maximize and minimize glide
// between rests, and docking shrinks back to the seat before the tiled
// tree folds in.
func TestTerminalFloatAnimations(t *testing.T) {
	tr := openFloatForm(t, 1000, 700)
	app.splitFocusedPane(termAxisCols)
	pump(tr, 10)
	pane := app.focusedTermPane()
	seat := termPaneSeatRect(pane, sizes())
	if seat.W <= 0 || seat.H <= 0 {
		t.Fatalf("source pane has no seat: %+v", seat)
	}
	app.floatFocusedPane()
	if len(app.termFloats) != 1 {
		t.Fatalf("floats = %d, want 1", len(app.termFloats))
	}
	f := app.termFloats[0]
	resting := app.termFloatTargetRect(f)
	tr.Frame()
	pump(tr, 1)
	mid, ok := tr.Find("Floated terminal pane")
	if !ok {
		t.Fatalf("float card missing mid-raise: %v", tr.Texts())
	}
	if !(mid.W > seat.W && mid.W < resting.W) {
		t.Errorf("raise width = %.1f, want between seat %.1f and rest %.1f", mid.W, seat.W, resting.W)
	}
	tr.Advance(300 * time.Millisecond)
	if f.animating {
		t.Error("raise animation never settled")
	}
	settled, _ := tr.Find("Floated terminal pane")
	if d := settled.W - resting.W; d < -1 || d > 1 {
		t.Errorf("settled card = %+v, want %+v", settled, resting)
	}

	// Maximize glides up to the content area, then restore glides back.
	winW, winH, bandH := app.termFloatMetrics()
	wantMaxH := winH - bandH - 2*sizes().Gap
	app.toggleTermFloatMaximize(f)
	tr.Frame()
	pump(tr, 2)
	maxMid, _ := tr.Find("Floated terminal pane")
	if !(maxMid.H > settled.H && maxMid.H < wantMaxH) {
		t.Errorf("maximize mid height = %.1f, want between %.1f and %.1f", maxMid.H, settled.H, wantMaxH)
	}
	tr.Advance(300 * time.Millisecond)
	maxRect, _ := tr.Find("Floated terminal pane")
	if d := maxRect.H - wantMaxH; d < -2 || d > 2 {
		t.Errorf("maximized height = %.1f, want ~%.1f", maxRect.H, wantMaxH)
	}
	_ = winW
	app.toggleTermFloatMaximize(f)
	tr.Frame()
	pump(tr, 2)
	restoreMid, _ := tr.Find("Floated terminal pane")
	if !(restoreMid.H < maxRect.H && restoreMid.H > settled.H) {
		t.Errorf("restore mid height = %.1f, want between %.1f and %.1f", restoreMid.H, settled.H, maxRect.H)
	}
	tr.Advance(300 * time.Millisecond)

	// Minimize folds down to the head bar through a glide.
	app.toggleTermFloatMinimize(f)
	tr.Frame()
	pump(tr, 2)
	minMid, _ := tr.Find("Floated terminal pane")
	wantFoldH := sizes().HeadBtn + 2*sizes().HairlineW
	if !(minMid.H < settled.H && minMid.H > wantFoldH) {
		t.Errorf("minimize mid height = %.1f, want between %.1f and %.1f", minMid.H, wantFoldH, settled.H)
	}
	tr.Advance(300 * time.Millisecond)
	folded, _ := tr.Find("Floated terminal pane")
	if d := folded.H - wantFoldH; d < -2 || d > 2 {
		t.Errorf("folded height = %.1f, want %.1f", folded.H, wantFoldH)
	}
	// Restore back out of the fold before the dock.
	app.toggleTermFloatMinimize(f)
	tr.Advance(300 * time.Millisecond)

	// Dock glides the card back toward its seat, then folds the tree.
	cardBefore, _ := tr.Find("Floated terminal pane")
	app.dockTermFloat(f)
	if !f.docking {
		t.Fatalf("dock did not start a glide: float=%v", f)
	}
	tr.Frame()
	pump(tr, 2)
	dockMid, ok := tr.Find("Floated terminal pane")
	if !ok {
		t.Fatalf("card vanished before the dock glide ended")
	}
	if !(dockMid.W < cardBefore.W && dockMid.W > seat.W) {
		t.Errorf("dock mid width = %.1f, want between seat %.1f and card %.1f", dockMid.W, seat.W, cardBefore.W)
	}
	if len(termLeaves(app.termRoot)) != 1 {
		t.Errorf("tiled tree changed before the dock glide ended")
	}
	tr.Advance(300 * time.Millisecond)
	if len(app.termFloats) != 0 {
		t.Error("dock glide never landed")
	}
	if got := len(termLeaves(app.termRoot)); got != 2 {
		t.Errorf("tiled leaves after dock = %d, want 2", got)
	}
}
