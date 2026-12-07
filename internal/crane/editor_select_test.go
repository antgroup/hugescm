package crane

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/term"
	"github.com/antgroup/hugescm/modules/vt"
)

// TestTerminalDragSelectRealPath rides the REAL input gate: press on a
// cell, hold-move, release — the moves carry Button 0 (the PRIMARY
// held, mygo handler.go "Button held, or -1"). The retired gate
// demanded 1 (the SECONDARY) on moves, so a left-button drag never
// extended past its anchor: the machine's "drag select is completely
// broken".
func TestTerminalDragSelectRealPath(t *testing.T) {
	e := vt.NewEngine(vt.DefaultSurfaceDelegate{})
	surf, err := e.CreateSurface(&vt.SurfaceDesc{Cols: 40, Rows: 4, Scrollback: 50})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	surf.Inject([]byte("alpha beta gamma delta\r\n"))
	tv := &term.View{Surf: surf, RS: surf.NewRenderState()}
	tv.CellDipW, tv.CellDipH = 8, 17.5 // the harness's own cell geometry: cellAt divides by it
	tv.RS.Update()
	cw, ch := float32(8), float32(17.5)
	move := func(col float32) ui.InputEvent {
		return ui.InputEvent{Kind: ui.InputPointerMove, X: col * cw, Y: 0.5 * ch, Button: 0}
	}
	if !tv.Input(ui.InputEvent{Kind: ui.InputPointerDown, X: 1.5 * cw, Y: 0.5 * ch, Button: 0}) {
		t.Fatal("the press did not start a drag")
	}
	// Pointer moves with the primary held: the selection must extend.
	for i, col := range []float32{5, 12, 19} {
		if !tv.Input(move(col)) {
			t.Errorf("move %d (col %v) was not consumed by the drag", i, col)
		}
		rs := surf.NewRenderState()
		rs.Update()
		s := rs.Selection()
		if s == nil {
			t.Fatalf("move %d: no live selection", i)
		}
		if s.EndCol == s.StartCol {
			t.Fatalf("move %d: the selection never extended (span = single cell, StartCol %d)", i, s.StartCol)
		}
	}
	tv.Input(ui.InputEvent{Kind: ui.InputPointerUp, X: 19 * cw, Y: 0.5 * ch, Button: 0})
	rs := surf.NewRenderState()
	rs.Update()
	if s := rs.Selection(); s == nil || s.EndCol < 15 {
		t.Fatalf("the released selection lost the span: %+v", s)
	}
}

// TestTerminalDragSelectEdgesClamp keeps out-of-canvas drags from panicking.
func TestTerminalDragSelectEdgesClamp(t *testing.T) {
	e := vt.NewEngine(vt.DefaultSurfaceDelegate{})
	surf, err := e.CreateSurface(&vt.SurfaceDesc{Cols: 40, Rows: 4, Scrollback: 50})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	surf.Inject([]byte("alpha beta gamma delta\r\ntwo\r\nthree\r\n"))
	tv := &term.View{Surf: surf, RS: surf.NewRenderState()}
	tv.CellDipW, tv.CellDipH = 8, 17.5
	tv.RS.Update()
	cw, ch := float32(8), float32(17.5)
	// The press inside, every move OUTSIDE one edge, release outside.
	if !tv.Input(ui.InputEvent{Kind: ui.InputPointerDown, X: 5 * cw, Y: ch / 2, Button: 0}) {
		t.Fatal("the press did not start a drag")
	}
	for i, ev := range []ui.InputEvent{
		{Kind: ui.InputPointerMove, X: -30, Y: ch, Button: 0},
		{Kind: ui.InputPointerMove, X: 40 * cw, Y: -20, Button: 0},
		{Kind: ui.InputPointerMove, X: 5 * cw, Y: 40 * ch, Button: 0},
	} {
		if !tv.Input(ev) {
			t.Errorf("edge move %d was not consumed", i)
		}
	}
	tv.Input(ui.InputEvent{Kind: ui.InputPointerUp, X: -30, Y: 40 * ch, Button: 0})
	rs := surf.NewRenderState()
	rs.Update()
	s := rs.Selection()
	if s == nil {
		t.Fatal("the edge drag left no selection")
	}
	if int(s.StartCol) < 0 || int(s.EndCol) >= 40 || int(s.StartLine) < 0 || int(s.EndLine) >= 4 {
		t.Errorf("the selection escaped the grid: %+v", *s)
	}
}
