package grid

import "testing"

// TestMoveRectKeepsCellsLossless pins the copy: styles and extras ids move with the cells, and the fill covers the source.
func TestMoveRectKeepsCellsLossless(t *testing.T) {
	g := New(2, 6, 0)
	row := g.Row(0)
	style := g.StyleAlloc(Style{FG: Color{Kind: ColorIndexed, Index: 1}})
	extras := g.ExtrasAlloc(CellExtra{Zerowidth: []rune{0x0301}})
	a := MakeCell('a', style, 0, 0, WideNarrow)
	b := MakeCell('e', 0, extras, FlagGrapheme, WideNarrow)
	row.Put(0, a)
	row.Put(1, b)
	fill := MakeCell(' ', g.StyleAlloc(Style{BG: Color{Kind: ColorIndexed, Index: 4}}), 0, 0, WideNarrow)

	g.MoveRect(Rect{Left: 0, Top: 0, Right: 1, Bottom: 0}, Rect{Left: 3, Top: 0, Right: 4, Bottom: 0}, Rect{Left: 0, Top: 0, Right: 1, Bottom: 0}, fill)

	if row.At(0) != fill || row.At(1) != fill {
		t.Fatalf("source not filled: %+v / %+v", row.At(0), row.At(1))
	}
	if row.At(3) != a {
		t.Fatalf("cell(3) = %+v, want the original styled cell", row.At(3))
	}
	if row.At(4) != b {
		t.Fatalf("cell(4) = %+v, want the original cluster cell", row.At(4))
	}
	if ex := g.ExtrasContent(row.At(4).ExtrasID()); ex == nil || len(ex.Zerowidth) != 1 || ex.Zerowidth[0] != 0x0301 {
		t.Fatalf("cluster extras lost: %+v", ex)
	}
	if fg := g.StyleContent(row.At(3).StyleID()).FG; fg.Kind != ColorIndexed || fg.Index != 1 {
		t.Fatalf("style lost: %+v", fg)
	}
}

// TestMoveRectClipsToGrid pins that a destination straddling the edge keeps the in-bounds half.
func TestMoveRectClipsToGrid(t *testing.T) {
	g := New(1, 4, 0)
	g.Row(0).Put(0, MakeCell('x', 0, 0, 0, WideNarrow))
	g.Row(0).Put(1, MakeCell('y', 0, 0, 0, WideNarrow))
	g.MoveRect(Rect{Left: 0, Top: 0, Right: 1, Bottom: 0}, Rect{Left: 3, Top: 0, Right: 4, Bottom: 0}, Rect{Left: 0, Top: 0, Right: 1, Bottom: 0}, MakeCell(0, 0, 0, 0, WideNarrow))
	if got := g.Row(0).At(3).Char(); got != 'x' {
		t.Fatalf("cell(3) = %q, want x", got)
	}
}

// TestMoveRectFillsWithoutSource pins that an out-of-grid source still applies the fill.
func TestMoveRectFillsWithoutSource(t *testing.T) {
	g := New(1, 4, 0)
	fill := MakeCell('z', 0, 0, 0, WideNarrow)
	g.MoveRect(Rect{Left: 9, Top: 9, Right: 10, Bottom: 10}, Rect{Left: 0, Top: 0, Right: 1, Bottom: 0}, Rect{Left: 0, Top: 0, Right: 1, Bottom: 0}, fill)
	if g.Row(0).At(0) != fill || g.Row(0).At(1) != fill {
		t.Fatalf("fill not applied: %+v / %+v", g.Row(0).At(0), g.Row(0).At(1))
	}
}

// TestSetStyleRectKeepsContent pins the attribute fill: glyphs, extras, and wide pairing survive.
func TestSetStyleRectKeepsContent(t *testing.T) {
	g := New(1, 3, 0)
	row := g.Row(0)
	extras := g.ExtrasAlloc(CellExtra{Zerowidth: []rune{0x0301}})
	row.Put(0, MakeCell('e', 0, extras, FlagGrapheme, WideNarrow))
	row.Put(1, MakeCell('中', 0, 0, 0, WideWide))
	row.Put(2, MakeCell('中', 0, 0, 0, WideSpacer))

	g.SetStyleRect(Rect{Left: 0, Top: 0, Right: 2, Bottom: 0}, Style{FG: Color{Kind: ColorIndexed, Index: 1}})
	if row.At(0).Char() != 'e' || row.At(0).ExtrasID() == 0 || row.At(0).Marks()&FlagGrapheme == 0 {
		t.Fatalf("cluster cell lost content: %+v", row.At(0))
	}
	if row.At(1).Wide() != WideWide || row.At(2).Wide() != WideSpacer || row.At(1).Char() != '中' {
		t.Fatalf("wide pair lost: %+v / %+v", row.At(1), row.At(2))
	}
	if fg := g.StyleContent(row.At(0).StyleID()).FG; fg.Kind != ColorIndexed || fg.Index != 1 {
		t.Fatalf("style not applied: %+v", fg)
	}
}

// TestWriteCharsKeepsStylesAndPairs pins the linear char write: per-cell styles survive,
// clusters clear, old wide pairs repair, and a wide glyph at the margin becomes a space.
func TestWriteCharsKeepsStylesAndPairs(t *testing.T) {
	g := New(2, 4, 0)
	row := g.Row(0)
	red := g.StyleAlloc(Style{FG: Color{Kind: ColorIndexed, Index: 1}})
	extras := g.ExtrasAlloc(CellExtra{Zerowidth: []rune{0x0301}})
	row.Put(0, MakeCell('e', red, extras, FlagGrapheme, WideNarrow))
	row.Put(1, MakeCell('b', 0, 0, 0, WideNarrow))
	row.Put(2, MakeCell('中', 0, 0, 0, WideWide))
	row.Put(3, MakeCell('中', 0, 0, 0, WideSpacer))

	if n := g.WriteChars(0, 0, []rune{'X', 'Y', 'Z', 'W'}, []uint8{1, 1, 1, 1}); n != 4 {
		t.Fatalf("written = %d, want 4", n)
	}
	if c := row.At(0); c.Char() != 'X' || c.StyleID() != red || c.ExtrasID() != 0 || c.Marks()&FlagGrapheme != 0 {
		t.Fatalf("cell(0) = %+v, want X with the old style and no cluster", c)
	}
	if row.At(1).Char() != 'Y' || row.At(2).Char() != 'Z' || row.At(3).Char() != 'W' {
		t.Fatalf("row = %c %c %c %c", row.At(0).Char(), row.At(1).Char(), row.At(2).Char(), row.At(3).Char())
	}

	// A wide glyph takes a pair and keeps each half's style.
	g2 := New(1, 4, 0)
	r2 := g2.Row(0)
	r2.Put(0, MakeCell('a', red, 0, 0, WideNarrow))
	if n := g2.WriteChars(0, 0, []rune{'中'}, []uint8{2}); n != 1 {
		t.Fatalf("wide written = %d, want 1", n)
	}
	if r2.At(0).Wide() != WideWide || r2.At(0).StyleID() != red || r2.At(1).Wide() != WideSpacer || r2.At(1).Char() != '中' {
		t.Fatalf("wide pair = %+v / %+v", r2.At(0), r2.At(1))
	}

	// At the last column a wide glyph degrades to one space.
	g3 := New(1, 3, 0)
	if n := g3.WriteChars(2, 0, []rune{'中'}, []uint8{2}); n != 1 {
		t.Fatalf("margin written = %d, want 1", n)
	}
	if c := g3.Row(0).At(2); c.Char() != ' ' || c.Wide() != WideNarrow {
		t.Fatalf("margin cell = %+v, want a space", c)
	}

	// Narrow writes wrap onto the next row.
	g4 := New(2, 3, 0)
	if n := g4.WriteChars(2, 0, []rune{'a', 'b'}, []uint8{1, 1}); n != 2 {
		t.Fatalf("wrap written = %d, want 2", n)
	}
	if g4.Row(0).At(2).Char() != 'a' || g4.Row(1).At(0).Char() != 'b' {
		t.Fatalf("wrap = %c / %c", g4.Row(0).At(2).Char(), g4.Row(1).At(0).Char())
	}
}

// TestFillCharsPreservesStyles pins the character fill: per-cell styles survive, old clusters clear,
// wide fills take pairs, and a wide glyph at the margin becomes one space.
func TestFillCharsPreservesStyles(t *testing.T) {
	g := New(2, 5, 0)
	row := g.Row(0)
	red := g.StyleAlloc(Style{FG: Color{Kind: ColorIndexed, Index: 1}})
	extras := g.ExtrasAlloc(CellExtra{Zerowidth: []rune{0x0301}})
	row.Put(0, MakeCell('e', red, extras, FlagGrapheme, WideNarrow))
	row.Put(1, MakeCell('b', 0, 0, 0, WideNarrow))
	row.Put(2, MakeCell('c', red, 0, 0, WideNarrow))
	if n := g.FillChars(0, 0, 'X', 1, 3); n != 3 {
		t.Fatalf("written = %d, want 3", n)
	}
	if c := row.At(0); c.Char() != 'X' || c.StyleID() != red || c.ExtrasID() != 0 || c.Marks()&FlagGrapheme != 0 {
		t.Fatalf("cell(0) = %+v, want X with the red style and no cluster", c)
	}
	if row.At(1).Char() != 'X' || row.At(2).Char() != 'X' || row.At(2).StyleID() != red {
		t.Fatalf("fill row = %+v / %+v", row.At(1), row.At(2))
	}

	// Wide fill: two pairs from column 0.
	g2 := New(1, 5, 0)
	if n := g2.FillChars(0, 0, '中', 2, 2); n != 2 {
		t.Fatalf("wide written = %d, want 2", n)
	}
	r2 := g2.Row(0)
	if r2.At(0).Wide() != WideWide || r2.At(1).Wide() != WideSpacer || r2.At(2).Wide() != WideWide || r2.At(3).Wide() != WideSpacer {
		t.Fatalf("wide pairs = %+v %+v %+v %+v", r2.At(0), r2.At(1), r2.At(2), r2.At(3))
	}

	// A wide fill at the last column degrades to one space.
	g3 := New(1, 4, 0)
	if n := g3.FillChars(3, 0, '中', 2, 1); n != 1 {
		t.Fatalf("margin written = %d, want 1", n)
	}
	if c := g3.Row(0).At(3); c.Char() != ' ' || c.Wide() != WideNarrow {
		t.Fatalf("margin cell = %+v, want a space", c)
	}
}
