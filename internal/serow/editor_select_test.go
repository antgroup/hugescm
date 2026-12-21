package serow

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/term"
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
	move := func(col float32) ui.PointerEvent {
		return ui.PointerEvent{Kind: ui.PointerMove, X: col * cw, Y: 0.5 * ch, Button: 0}
	}
	if !tv.HandlePointer(ui.PointerEvent{Kind: ui.PointerPress, X: 1.5 * cw, Y: 0.5 * ch, Button: 0}) {
		t.Fatal("the press did not start a drag")
	}
	// Pointer moves with the primary held: the selection must extend.
	for i, col := range []float32{5, 12, 19} {
		if !tv.HandlePointer(move(col)) {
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
	tv.HandlePointer(ui.PointerEvent{Kind: ui.PointerRelease, X: 19 * cw, Y: 0.5 * ch, Button: 0})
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
	if !tv.HandlePointer(ui.PointerEvent{Kind: ui.PointerPress, X: 5 * cw, Y: ch / 2, Button: 0}) {
		t.Fatal("the press did not start a drag")
	}
	for i, ev := range []ui.PointerEvent{
		{Kind: ui.PointerMove, X: -30, Y: ch, Button: 0},
		{Kind: ui.PointerMove, X: 40 * cw, Y: -20, Button: 0},
		{Kind: ui.PointerMove, X: 5 * cw, Y: 40 * ch, Button: 0},
	} {
		if !tv.HandlePointer(ev) {
			t.Errorf("edge move %d was not consumed", i)
		}
	}
	tv.HandlePointer(ui.PointerEvent{Kind: ui.PointerRelease, X: -30, Y: 40 * ch, Button: 0})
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

// TestTerminalStaleDragEndsOnHoverMove pins the lost-release guard: when
// a press's release never reaches the canvas (the page remounted under
// the drag, or mouse reporting took the pointer), a later hover move —
// which only arrives with no button down — must end the stale drag
// instead of selecting text as the pointer crosses the grid.
func TestTerminalStaleDragEndsOnHoverMove(t *testing.T) {
	e := vt.NewEngine(vt.DefaultSurfaceDelegate{})
	surf, err := e.CreateSurface(&vt.SurfaceDesc{Cols: 40, Rows: 4, Scrollback: 50})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	surf.Inject([]byte("alpha beta gamma delta\r\n"))
	tv := &term.View{Surf: surf, RS: surf.NewRenderState()}
	tv.CellDipW, tv.CellDipH = 8, 17.5
	tv.RS.Update()
	cw, ch := float32(8), float32(17.5)
	if !tv.HandlePointer(ui.PointerEvent{Kind: ui.PointerPress, X: 1.5 * cw, Y: 0.5 * ch, Button: 0}) {
		t.Fatal("the press did not start a drag")
	}
	// The release is lost; the next move is a hover move (no button held).
	tv.HandlePointerMove(12*cw, 0.5*ch, 0)
	rs := surf.NewRenderState()
	rs.Update()
	if s := rs.Selection(); s != nil && (s.EndCol > 5 || s.EndCol-s.StartCol > 4) {
		t.Fatalf("the stale drag extended the selection to col %d", s.EndCol)
	}
	// Further hover moves must not select anything either.
	tv.HandlePointerMove(20*cw, 0.5*ch, 0)
	rs = surf.NewRenderState()
	rs.Update()
	if s := rs.Selection(); s != nil && (s.EndCol > 5 || s.EndCol-s.StartCol > 4) {
		t.Fatalf("a later hover move selected text to col %d", s.EndCol)
	}
}

// TestTerminalReleaseEndsDragAfterMouseReporting pins the other release
// loss: a program arming mouse reporting mid-drag must not swallow the
// primary release and leave the drag stuck.
func TestTerminalReleaseEndsDragAfterMouseReporting(t *testing.T) {
	e := vt.NewEngine(vt.DefaultSurfaceDelegate{})
	surf, err := e.CreateSurface(&vt.SurfaceDesc{Cols: 40, Rows: 4, Scrollback: 50})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	surf.Inject([]byte("alpha beta gamma delta\r\n"))
	tv := &term.View{Surf: surf, RS: surf.NewRenderState()}
	tv.CellDipW, tv.CellDipH = 8, 17.5
	tv.RS.Update()
	cw, ch := float32(8), float32(17.5)
	if !tv.HandlePointer(ui.PointerEvent{Kind: ui.PointerPress, X: 1.5 * cw, Y: 0.5 * ch, Button: 0}) {
		t.Fatal("the press did not start a drag")
	}
	// The program turns on mouse reporting while the button is held.
	surf.Inject([]byte("\x1b[?1000h"))
	if !surf.MouseReporting() {
		t.Skip("mouse reporting did not arm in this engine")
	}
	tv.HandlePointer(ui.PointerEvent{Kind: ui.PointerRelease, X: 1.5 * cw, Y: 0.5 * ch, Button: 0})
	// A hover move after the release must not extend a drag that was
	// already ended.
	tv.HandlePointerMove(20*cw, 0.5*ch, 0)
	rs := surf.NewRenderState()
	rs.Update()
	if s := rs.Selection(); s != nil && (s.EndCol > 5 || s.EndCol-s.StartCol > 4) {
		t.Fatalf("the release was lost after mouse reporting armed (end col %d)", s.EndCol)
	}
}
