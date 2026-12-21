package serow

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestTerminalFloatResizeEdges pins every edge and corner grip: each
// drag moves the edge it grabbed while the opposite edge stays put, the
// 360x220 floor holds, and the card stays inside the window.
func TestTerminalFloatResizeEdges(t *testing.T) {
	tr := openFloatForm(t, 1000, 700)
	app.splitFocusedPane(termAxisCols)
	pump(tr, 10)
	app.floatFocusedPane()
	tr.Advance(300 * time.Millisecond)
	if len(app.termFloats) != 1 {
		t.Fatalf("floats = %d, want 1", len(app.termFloats))
	}
	f := app.termFloats[0]
	near := func(a, b float32, what string) {
		t.Helper()
		if math.Abs(float64(a-b)) > 1.5 {
			t.Errorf("%s = %.1f, want %.1f", what, a, b)
		}
	}
	// reset places the card at a known seat inside the window.
	reset := func() ui.Rect {
		t.Helper()
		f.animating = false
		f.minimized, f.maximized = false, false
		f.pos.Set(ui.Point{X: 200, Y: 140})
		f.size.Set(ui.Point{X: 400, Y: 300})
		pump(tr, 4)
		r, ok := tr.Find("Floated terminal pane")
		if !ok {
			t.Fatalf("float card missing: %v", tr.Texts())
		}
		return r
	}
	type edgeCase struct {
		name     string
		from, to func(r ui.Rect) ui.Point
		wantPos  ui.Point
		wantSize ui.Point
	}
	right, bottom := func(r ui.Rect) float32 { return r.X + r.W }, func(r ui.Rect) float32 { return r.Y + r.H }
	cases := []edgeCase{
		{"east", func(r ui.Rect) ui.Point { return ui.Point{X: right(r) - 3, Y: r.Y + r.H/2} },
			func(r ui.Rect) ui.Point { return ui.Point{X: right(r) - 3 + 40, Y: r.Y + r.H/2} },
			ui.Point{X: 200, Y: 140}, ui.Point{X: 440, Y: 300}},
		{"west", func(r ui.Rect) ui.Point { return ui.Point{X: r.X + 3, Y: r.Y + r.H/2} },
			func(r ui.Rect) ui.Point { return ui.Point{X: r.X + 3 + 40, Y: r.Y + r.H/2} },
			ui.Point{X: 240, Y: 140}, ui.Point{X: 360, Y: 300}},
		{"west out", func(r ui.Rect) ui.Point { return ui.Point{X: r.X + 3, Y: r.Y + r.H/2} },
			func(r ui.Rect) ui.Point { return ui.Point{X: r.X + 3 - 100, Y: r.Y + r.H/2} },
			ui.Point{X: 100, Y: 140}, ui.Point{X: 500, Y: 300}},
		{"south", func(r ui.Rect) ui.Point { return ui.Point{X: r.X + r.W/2, Y: bottom(r) - 3} },
			func(r ui.Rect) ui.Point { return ui.Point{X: r.X + r.W/2, Y: bottom(r) - 3 + 20} },
			ui.Point{X: 200, Y: 140}, ui.Point{X: 400, Y: 320}},
		{"north", func(r ui.Rect) ui.Point { return ui.Point{X: r.X + r.W/2, Y: r.Y + 3} },
			func(r ui.Rect) ui.Point { return ui.Point{X: r.X + r.W/2, Y: r.Y + 3 + 30} },
			ui.Point{X: 200, Y: 170}, ui.Point{X: 400, Y: 270}},
		{"northwest", func(r ui.Rect) ui.Point { return ui.Point{X: r.X + 3, Y: r.Y + 3} },
			func(r ui.Rect) ui.Point { return ui.Point{X: r.X + 3 + 25, Y: r.Y + 3 + 15} },
			ui.Point{X: 225, Y: 155}, ui.Point{X: 375, Y: 285}},
		{"northeast", func(r ui.Rect) ui.Point { return ui.Point{X: right(r) - 3, Y: r.Y + 3} },
			func(r ui.Rect) ui.Point { return ui.Point{X: right(r) - 3 + 30, Y: r.Y + 3 + 20} },
			ui.Point{X: 200, Y: 160}, ui.Point{X: 430, Y: 280}},
		{"southwest", func(r ui.Rect) ui.Point { return ui.Point{X: r.X + 3, Y: bottom(r) - 3} },
			func(r ui.Rect) ui.Point { return ui.Point{X: r.X + 3 - 30, Y: bottom(r) - 3 + 20} },
			ui.Point{X: 170, Y: 140}, ui.Point{X: 430, Y: 320}},
		{"southeast", func(r ui.Rect) ui.Point { return ui.Point{X: right(r) - 3, Y: bottom(r) - 3} },
			func(r ui.Rect) ui.Point { return ui.Point{X: right(r) - 3 + 25, Y: bottom(r) - 3 + 15} },
			ui.Point{X: 200, Y: 140}, ui.Point{X: 425, Y: 315}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := reset()
			tr.Drag(tc.from(r), tc.to(r))
			pump(tr, 4)
			pos, size := f.pos.Peek(), f.size.Peek()
			near(pos.X, tc.wantPos.X, tc.name+" pos.X")
			near(pos.Y, tc.wantPos.Y, tc.name+" pos.Y")
			near(size.X, tc.wantSize.X, tc.name+" size.X")
			near(size.Y, tc.wantSize.Y, tc.name+" size.Y")
		})
	}

	// Minimum floors hold on every edge.
	minCases := []struct {
		name              string
		from, to          func(r ui.Rect) ui.Point
		wantPos, wantSize ui.Point
	}{
		{"east min", func(r ui.Rect) ui.Point { return ui.Point{X: right(r) - 3, Y: r.Y + r.H/2} },
			func(r ui.Rect) ui.Point { return ui.Point{X: right(r) - 3 - 500, Y: r.Y + r.H/2} },
			ui.Point{X: 200, Y: 140}, ui.Point{X: termFloatMinW, Y: 300}},
		{"west min", func(r ui.Rect) ui.Point { return ui.Point{X: r.X + 3, Y: r.Y + r.H/2} },
			func(r ui.Rect) ui.Point { return ui.Point{X: r.X + 3 + 500, Y: r.Y + r.H/2} },
			ui.Point{X: 600 - termFloatMinW, Y: 140}, ui.Point{X: termFloatMinW, Y: 300}},
		{"south min", func(r ui.Rect) ui.Point { return ui.Point{X: r.X + r.W/2, Y: bottom(r) - 3} },
			func(r ui.Rect) ui.Point { return ui.Point{X: r.X + r.W/2, Y: bottom(r) - 3 - 500} },
			ui.Point{X: 200, Y: 140}, ui.Point{X: 400, Y: termFloatMinH}},
		{"north min", func(r ui.Rect) ui.Point { return ui.Point{X: r.X + r.W/2, Y: r.Y + 3} },
			func(r ui.Rect) ui.Point { return ui.Point{X: r.X + r.W/2, Y: r.Y + 3 + 500} },
			ui.Point{X: 200, Y: 440 - termFloatMinH}, ui.Point{X: 400, Y: termFloatMinH}},
		{"northwest min", func(r ui.Rect) ui.Point { return ui.Point{X: r.X + 3, Y: r.Y + 3} },
			func(r ui.Rect) ui.Point { return ui.Point{X: r.X + 3 + 500, Y: r.Y + 3 + 500} },
			ui.Point{X: 600 - termFloatMinW, Y: 440 - termFloatMinH}, ui.Point{X: termFloatMinW, Y: termFloatMinH}},
	}
	for _, tc := range minCases {
		t.Run(tc.name, func(t *testing.T) {
			r := reset()
			tr.Drag(tc.from(r), tc.to(r))
			pump(tr, 4)
			pos, size := f.pos.Peek(), f.size.Peek()
			near(pos.X, tc.wantPos.X, tc.name+" pos.X")
			near(pos.Y, tc.wantPos.Y, tc.name+" pos.Y")
			near(size.X, tc.wantSize.X, tc.name+" size.X")
			near(size.Y, tc.wantSize.Y, tc.name+" size.Y")
		})
	}

	// The window bounds hold when an edge is dragged past them.
	winCases := []struct {
		name              string
		from, to          func(r ui.Rect) ui.Point
		wantPos, wantSize ui.Point
	}{
		{"east window", func(r ui.Rect) ui.Point { return ui.Point{X: right(r) - 3, Y: r.Y + r.H/2} },
			func(r ui.Rect) ui.Point { return ui.Point{X: right(r) - 3 + 1000, Y: r.Y + r.H/2} },
			ui.Point{X: 200, Y: 140}, ui.Point{X: 800, Y: 300}},
		{"south window", func(r ui.Rect) ui.Point { return ui.Point{X: r.X + r.W/2, Y: bottom(r) - 3} },
			func(r ui.Rect) ui.Point { return ui.Point{X: r.X + r.W/2, Y: bottom(r) - 3 + 1000} },
			ui.Point{X: 200, Y: 140}, ui.Point{X: 400, Y: 560}},
		{"west window", func(r ui.Rect) ui.Point { return ui.Point{X: r.X + 3, Y: r.Y + r.H/2} },
			func(r ui.Rect) ui.Point { return ui.Point{X: r.X + 3 - 1000, Y: r.Y + r.H/2} },
			ui.Point{X: 0, Y: 140}, ui.Point{X: 600, Y: 300}},
		{"north window", func(r ui.Rect) ui.Point { return ui.Point{X: r.X + r.W/2, Y: r.Y + 3} },
			func(r ui.Rect) ui.Point { return ui.Point{X: r.X + r.W/2, Y: r.Y + 3 - 1000} },
			ui.Point{X: 200, Y: 0}, ui.Point{X: 400, Y: 440}},
	}
	for _, tc := range winCases {
		t.Run(tc.name, func(t *testing.T) {
			r := reset()
			tr.Drag(tc.from(r), tc.to(r))
			pump(tr, 4)
			pos, size := f.pos.Peek(), f.size.Peek()
			near(pos.X, tc.wantPos.X, tc.name+" pos.X")
			near(pos.Y, tc.wantPos.Y, tc.name+" pos.Y")
			near(size.X, tc.wantSize.X, tc.name+" size.X")
			near(size.Y, tc.wantSize.Y, tc.name+" size.Y")
		})
	}

	// Multi-step drags of the west and north edges keep the opposite
	// edge fixed at every step (no jitter from pos/size recomputation).
	r := reset()
	rightEdge, bottomEdge := r.X+r.W, r.Y+r.H
	fromW := ui.Point{X: r.X + 3, Y: r.Y + r.H/2}
	tr.PressButton(fromW, 0, 1)
	for i := 1; i <= 5; i++ {
		tr.MoveTo(ui.Point{X: fromW.X + float32(i)*10, Y: fromW.Y})
		got, _ := tr.Find("Floated terminal pane")
		near(got.X+got.W, rightEdge, "west jitter right edge")
		if prev := 200 + float32(i-1)*10; got.X < prev-1 || got.X <= 200 {
			t.Errorf("west step %d x=%.1f, want > previous %.1f", i, got.X, prev)
		}
	}
	tr.ReleaseButton(ui.Point{X: fromW.X + 50, Y: fromW.Y}, 0)

	r = reset()
	fromN := ui.Point{X: r.X + r.W/2, Y: r.Y + 3}
	tr.PressButton(fromN, 0, 1)
	for i := 1; i <= 5; i++ {
		tr.MoveTo(ui.Point{X: fromN.X, Y: fromN.Y + float32(i)*10})
		got, _ := tr.Find("Floated terminal pane")
		near(got.Y+got.H, bottomEdge, "north jitter bottom edge")
	}
	tr.ReleaseButton(ui.Point{X: fromN.X, Y: fromN.Y + 50}, 0)
}
