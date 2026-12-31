package console

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// TestReadCellsProjectsGlyphs pins the CHAR_INFO projection: wide pairs keep the lead glyph and the LVB bits,
// clusters and non-BMP runes become U+FFFD, and blanks stay zero.
func TestReadCellsProjectsGlyphs(t *testing.T) {
	g := grid.New(2, 8, 0)
	row := g.Row(0)
	row.Put(0, grid.MakeCell('a', 0, 0, 0, grid.WideNarrow))
	row.Put(1, grid.MakeCell('中', 0, 0, 0, grid.WideWide))
	row.Put(2, grid.MakeCell(' ', 0, 0, 0, grid.WideSpacer))
	cluster := g.ExtrasAlloc(grid.CellExtra{ZeroWidth: string([]rune{0x0301})})
	row.Put(3, grid.MakeCell('e', 0, cluster, grid.FlagGrapheme, grid.WideNarrow))
	row.Put(4, grid.MakeCell('🦀', 0, 0, 0, grid.WideWide))
	row.Put(5, grid.MakeCell(' ', 0, 0, 0, grid.WideSpacer))

	cells := ReadCells(g, Rect{Left: 0, Top: 0, Right: 7, Bottom: 1}, 0x07)
	if len(cells) != 16 {
		t.Fatalf("cells = %d, want 16", len(cells))
	}
	want := []Cell{
		{Rune: 'a', Attr: 0x07},
		{Rune: '中', Attr: 0x0107},
		{Rune: '中', Attr: 0x0207},
		{Rune: 0xFFFD, Attr: 0x07},
		{Rune: 0xFFFD, Attr: 0x0107},
		{Rune: 0xFFFD, Attr: 0x0207},
		{Rune: 0, Attr: 0x07},
		{Rune: 0, Attr: 0x07},
	}
	for i, w := range want {
		if cells[i] != w {
			t.Fatalf("cell %d = %+v, want %+v", i, cells[i], w)
		}
	}
	if cells[8] != (Cell{Rune: 0, Attr: 0x07}) {
		t.Fatalf("second row = %+v, want a blank", cells[8])
	}
}

// TestReadCellsProjectsStyles pins Style→legacy Attr through the shared projector.
func TestReadCellsProjectsStyles(t *testing.T) {
	g := grid.New(1, 4, 0)
	red := g.StyleAlloc(grid.Style{FG: grid.IndexedColor(1)})
	brightBG := g.StyleAlloc(grid.Style{BG: grid.IndexedColor(12)})
	reverse := g.StyleAlloc(grid.Style{Flags: grid.FlagInverse})
	under := g.StyleAlloc(grid.Style{Flags: grid.FlagUnderline})
	row := g.Row(0)
	row.Put(0, grid.MakeCell('R', red, 0, 0, grid.WideNarrow))
	row.Put(1, grid.MakeCell('B', brightBG, 0, 0, grid.WideNarrow))
	row.Put(2, grid.MakeCell('V', reverse, 0, 0, grid.WideNarrow))
	row.Put(3, grid.MakeCell('U', under, 0, 0, grid.WideNarrow))

	cells := ReadCells(g, Rect{Left: 0, Top: 0, Right: 3, Bottom: 0}, 0x07)
	want := []Attr{0x04, 0x97, 0x4007, 0x8007}
	for i, w := range want {
		if cells[i].Attr != w {
			t.Fatalf("cell %d attr = %#04x, want %#04x", i, cells[i].Attr, w)
		}
	}
}

// TestReadCellsBackgroundOnly pins the bg-only fill projection and its cache key against table styles.
func TestReadCellsBackgroundOnly(t *testing.T) {
	g := grid.New(1, 3, 0)
	style := g.StyleAlloc(grid.Style{FG: grid.IndexedColor(1)})
	row := g.Row(0)
	row.Put(0, grid.MakeCell('a', style, 0, 0, grid.WideNarrow))
	row.Put(1, grid.BackgroundCell(grid.IndexedColor(4)))
	row.Put(2, grid.MakeCell('b', style, 0, 0, grid.WideNarrow))

	cells := ReadCells(g, Rect{Left: 0, Top: 0, Right: 2, Bottom: 0}, 0x07)
	want := []Attr{0x04, 0x17, 0x04}
	for i, w := range want {
		if cells[i].Attr != w {
			t.Fatalf("cell %d attr = %#04x, want %#04x", i, cells[i].Attr, w)
		}
	}
}

// TestReadCellsClipsRect pins that a rect straddling the grid edge is clipped, not padded.
func TestReadCellsClipsRect(t *testing.T) {
	g := grid.New(2, 4, 0)
	g.Row(0).Put(0, grid.MakeCell('x', 0, 0, 0, grid.WideNarrow))

	cells := ReadCells(g, Rect{Left: -2, Top: -1, Right: 1, Bottom: 0}, 0x07)
	if len(cells) != 2 {
		t.Fatalf("cells = %d, want 2", len(cells))
	}
	if cells[0].Rune != 'x' || cells[1].Rune != 0 {
		t.Fatalf("clipped row = %+v", cells)
	}
	if got := ReadCells(g, Rect{Left: 2, Top: 5, Right: 3, Bottom: 6}, 0x07); got != nil {
		t.Fatalf("fully outside rect = %+v, want nil", got)
	}
}

// BenchmarkReadCells measures the rect-only projection at a full 200x50 screen and a small read.
func BenchmarkReadCells(b *testing.B) {
	g := grid.New(50, 200, 0)
	style := g.StyleAlloc(grid.Style{FG: grid.IndexedColor(1)})
	for y := range 50 {
		row := g.Row(grid.Line(int32(y)))
		for x := range 200 {
			row.Put(grid.Column(x), grid.MakeCell('a', style, 0, 0, grid.WideNarrow))
		}
	}
	full := Rect{Left: 0, Top: 0, Right: 199, Bottom: 49}
	small := Rect{Left: 10, Top: 5, Right: 19, Bottom: 9}
	b.Run("full", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			_ = ReadCells(g, full, 0x07)
		}
	})
	b.Run("rect", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			_ = ReadCells(g, small, 0x07)
		}
	})
}

func TestReadCellsBackgroundOnlyRGBCacheKey(t *testing.T) {
	g := grid.New(1, 2, 0)
	c1 := grid.RGBColor(10, 20, 30)
	c2 := grid.RGBColor(10, 20, 40)
	row := g.Row(0)
	row.Put(0, grid.BackgroundCell(c1))
	row.Put(1, grid.BackgroundCell(c2))

	single := func(c grid.Color) Attr {
		sg := grid.New(1, 1, 0)
		sg.Row(0).Put(0, grid.BackgroundCell(c))
		return ReadCells(sg, Rect{Left: 0, Top: 0, Right: 0, Bottom: 0}, 0x07)[0].Attr
	}
	cells := ReadCells(g, Rect{Left: 0, Top: 0, Right: 1, Bottom: 0}, 0x07)
	if want := single(c1); cells[0].Attr != want {
		t.Fatalf("cell 0 attr = %#04x, want %#04x", cells[0].Attr, want)
	}
	if want := single(c2); cells[1].Attr != want {
		t.Fatalf("cell 1 attr = %#04x, want %#04x (blue-only background change must miss the run cache)", cells[1].Attr, want)
	}
}
