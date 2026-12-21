package serow

// term_select_ui_test.go drives the terminal canvas through the real
// element tree: a press-drag-release must leave a text selection AND
// paint its wash. mygo 1.0 keeps the painted scene between frames, so a
// selection mutation has to ask for its repaint; without that the drag
// selected the text but the canvas never showed it.

import (
	"bytes"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/term"
	"github.com/antgroup/hugescm/modules/vt"
)

func TestTerminalCanvasDragSelects(t *testing.T) {
	e := vt.NewEngine(vt.DefaultSurfaceDelegate{})
	surf, err := e.CreateSurface(&vt.SurfaceDesc{Cols: 40, Rows: 6, Scrollback: 50})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	surf.Inject([]byte("alpha beta gamma delta\r\n"))
	// A bare canvas, no pty: nothing else may repaint under the drag.
	tv := &term.View{Surf: surf, RS: surf.NewRenderState(), Theme: term.ThemeByName("default"), FontPt: 12}
	tr := ui.NewTester(func() {
		tv.View().Style(style.Width(style.Fill), style.Height(style.Fill))
	}, float32(400), float32(200))
	pump(tr, 3)

	box, ok := tr.Find("Terminal")
	if !ok {
		t.Fatalf("no terminal canvas: %v", tr.Texts())
	}
	before := tr.Image()
	from := ui.Point{X: box.X + 0.5*tv.CellDipW, Y: box.Y + 0.5*tv.CellDipH}
	to := ui.Point{X: from.X + 20*tv.CellDipW, Y: from.Y}
	tr.PressButton(from, 0, 1)
	tr.MoveTo(to)
	tr.ReleaseButton(to, 0)
	pump(tr, 2)

	sel := surf.SelectionText()
	if sel == "" {
		t.Fatal("the drag left no text selection")
	}
	if !bytes.Contains([]byte(sel), []byte("alpha beta gamma")) {
		t.Fatalf("the selection holds %q", sel)
	}
	// The wash is visible: sample the dragged row away from the canvas
	// edge, where only the selection can have changed the pixels.
	after := tr.Image()
	scale := float32(after.Bounds().Dx()) / 400
	washed := false
	for _, c := range []float32{1, 5, 9, 13, 17} {
		x := int((box.X + (c+0.5)*tv.CellDipW) * scale)
		y := int((box.Y + 0.5*tv.CellDipH) * scale)
		if before.RGBAAt(x, y) != after.RGBAAt(x, y) {
			washed = true
			break
		}
	}
	if !washed {
		t.Fatal("the drag selected text but the canvas never repainted its wash")
	}
}
