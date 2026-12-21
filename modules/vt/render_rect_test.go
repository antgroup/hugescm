package vt

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/console"
	"github.com/antgroup/hugescm/modules/vt/grid"
)

// TestRenderRectReproducesModel pins the model→VT serializer: replaying a rect repaint into a
// fresh surface reproduces the projected cells, cursor, and pen (styles, wide pairs, clusters).
func TestRenderRectReproducesModel(t *testing.T) {
	const def = console.Attr(0x07)
	g := grid.New(3, 8, 0)
	red := g.StyleAlloc(grid.Style{FG: grid.Color{Kind: grid.ColorIndexed, Index: 1}})
	rgb := g.StyleAlloc(grid.Style{
		FG:    grid.Color{Kind: grid.ColorSpec, R: 0x10, G: 0x20, B: 0x30},
		Flags: grid.FlagBold | grid.FlagUnderline,
	})
	extras := g.ExtrasAlloc(grid.CellExtra{Zerowidth: []rune{0x0301}})
	row := g.Row(0)
	row.Put(0, grid.MakeCell('a', 0, 0, 0, grid.WideNarrow))
	row.Put(1, grid.MakeCell('b', red, 0, 0, grid.WideNarrow))
	row.Put(2, grid.MakeCell('C', rgb, 0, 0, grid.WideNarrow))
	row.Put(3, grid.MakeCell('中', 0, 0, 0, grid.WideWide))
	row.Put(4, grid.MakeCell('中', 0, 0, 0, grid.WideSpacer))
	row.Put(5, grid.MakeCell('e', 0, extras, grid.FlagGrapheme, grid.WideNarrow))
	row.Put(6, grid.BackgroundCell(grid.Color{Kind: grid.ColorIndexed, Index: 4}))
	row.Put(7, grid.MakeCell(' ', 0, 0, 0, grid.WideNarrow))
	g.SetCursorPos(grid.NewPos(grid.Line(1), grid.Column(2)))
	pen := grid.Style{FG: grid.Color{Kind: grid.ColorIndexed, Index: 2}}
	g.SetPenStyle(pen)

	rect := console.Rect{Left: 0, Top: 0, Right: 7, Bottom: 2}
	seq := console.RenderRect(g, rect, def)

	surf, err := NewEngine(nil).CreateSurface(&SurfaceDesc{Cols: 8, Rows: 3})
	if err != nil {
		t.Fatal(err)
	}
	surf.ApplyVT(seq)
	reader := surf.Reader(def)

	want := console.ReadCells(g, rect, def)
	got := reader.ReadCells(rect)
	if len(got) != len(want) {
		t.Fatalf("cells = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if !sameRectCell(got[i], want[i]) {
			t.Fatalf("cell %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	info := reader.BufferInfo()
	if info.Cursor != (console.Coord{X: 2, Y: 1}) {
		t.Fatalf("cursor = %+v, want (2,1)", info.Cursor)
	}
	if wantAttr := console.ProjectAttr(pen, def); info.Attributes != wantAttr {
		t.Fatalf("pen = %#04x, want %#04x", info.Attributes, wantAttr)
	}
}

// sameRectCell compares CHAR_INFO cells with blank normalization (NUL ≡ space).
func sameRectCell(a, b console.Cell) bool {
	if a.Attr != b.Attr {
		return false
	}
	return a.Rune == b.Rune || (a.Rune == 0 && b.Rune == ' ') || (a.Rune == ' ' && b.Rune == 0)
}
