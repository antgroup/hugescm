package grid

// Rect is an inclusive cell rectangle in screen-buffer coordinates.
type Rect struct{ Left, Top, Right, Bottom int16 }

// bounds clips an inclusive rect to the grid.
func (g *Grid) bounds(r Rect) (x0, y0, x1, y1 int, ok bool) {
	if r.Left > r.Right || r.Top > r.Bottom {
		return 0, 0, 0, 0, false
	}
	x0, y0 = max(int(r.Left), 0), max(int(r.Top), 0)
	x1, y1 = min(int(r.Right), g.Columns()-1), min(int(r.Bottom), g.ScreenLines()-1)
	if x0 > x1 || y0 > y1 {
		return 0, 0, 0, 0, false
	}
	return x0, y0, x1, y1, true
}

// SetStyleRect replaces every cell's style in r, preserving chars, extras, wide pairing, and marks.
func (g *Grid) SetStyleRect(r Rect, style Style) {
	x0, y0, x1, y1, ok := g.bounds(r)
	if !ok {
		return
	}
	id := g.StyleAlloc(style)
	for y := y0; y <= y1; y++ {
		row := g.Row(Line(int32(y)))
		for x := x0; x <= x1; x++ {
			c := row.At(Column(x))
			row.Put(Column(x), MakeCell(c.Char(), id, c.ExtrasID(), c.Marks(), c.Wide()))
		}
	}
}

// WriteChars writes chars row-major from (x,y), preserving each destination cell's style and
// clearing old clusters; widths are 1 or 2. It returns the number of elements written.
func (g *Grid) WriteChars(x, y int, chars []rune, widths []uint8) int {
	cols, rows := g.Columns(), g.ScreenLines()
	if x < 0 || x >= cols || y < 0 || y >= rows {
		return 0
	}
	written := 0
	for i, ch := range chars {
		w := 1
		if i < len(widths) && widths[i] == 2 {
			w = 2
		}
		if x >= cols {
			x, y = 0, y+1
		}
		if y >= rows {
			break
		}
		row := g.Row(Line(int32(y)))
		if w == 2 && x == cols-1 {
			// A wide glyph has no pair at the margin: one space, matching the console model.
			row.Put(Column(x), g.styledCell(row.At(Column(x)), ' ', WideNarrow))
			x++
			written++
			continue
		}
		g.detachAt(row, x, cols)
		wide := WideNarrow
		if w == 2 {
			wide = WideWide
			g.detachAt(row, x+1, cols)
		}
		row.Put(Column(x), g.styledCell(row.At(Column(x)), ch, wide))
		if w == 2 {
			row.Put(Column(x+1), g.styledCell(row.At(Column(x+1)), ch, WideSpacer))
			x += 2
		} else {
			x++
		}
		written++
	}
	return written
}

// FillChars writes ch n times from (x,y), wrapping rows and preserving each destination
// cell's style; width 2 fills a wide pair (a margin-wide glyph becomes one space).
func (g *Grid) FillChars(x, y int, ch rune, width, n int) int {
	cols, rows := g.Columns(), g.ScreenLines()
	if x < 0 || x >= cols || y < 0 || y >= rows || n <= 0 {
		return 0
	}
	if width != 2 {
		width = 1
	}
	written := 0
	for written < n && y < rows {
		if x >= cols {
			x, y = 0, y+1
			continue
		}
		row := g.Row(Line(int32(y)))
		g.detachAt(row, x, cols)
		if width == 2 {
			if x+1 >= cols {
				row.Put(Column(x), g.styledCell(row.At(Column(x)), ' ', WideNarrow))
				written++
				x++
				continue
			}
			g.detachAt(row, x+1, cols)
			row.Put(Column(x), g.styledCell(row.At(Column(x)), ch, WideWide))
			row.Put(Column(x+1), g.styledCell(row.At(Column(x+1)), ch, WideSpacer))
			written++
			x += 2
			continue
		}
		row.Put(Column(x), g.styledCell(row.At(Column(x)), ch, WideNarrow))
		written++
		x++
	}
	return written
}

// detachAt clears orphaned halves of a wide pair around column x, preserving each cell's style.
func (g *Grid) detachAt(row RowRef, x, cols int) {
	if row.At(Column(x)).Wide() == WideSpacer && x > 0 {
		row.Put(Column(x-1), g.styledCell(row.At(Column(x-1)), 0, WideNarrow))
	}
	if row.At(Column(x)).Wide() == WideWide && x+1 < cols {
		row.Put(Column(x+1), g.styledCell(row.At(Column(x+1)), 0, WideNarrow))
	}
}

// styledCell replaces one cell's glyph and width, keeping its style and wrap marker.
func (g *Grid) styledCell(old Cell, ch rune, wide Wide) Cell {
	return MakeCell(ch, old.StyleID(), 0, old.RebuildMarks(), wide)
}

// MoveRect copies src's cells to dst (top-left aligned) and fills fill with fillCell.
// Cells move within one grid, so style and extras ids stay valid and clusters survive.
func (g *Grid) MoveRect(src, dst, fill Rect, fillCell Cell) {
	var cells []Cell
	var w, h int
	if x0, y0, x1, y1, ok := g.bounds(src); ok {
		w, h = x1-x0+1, y1-y0+1
		cells = make([]Cell, 0, w*h)
		for y := y0; y <= y1; y++ {
			row := g.Row(Line(int32(y)))
			for x := x0; x <= x1; x++ {
				cells = append(cells, row.At(Column(x)))
			}
		}
	}
	if fx0, fy0, fx1, fy1, ok := g.bounds(fill); ok {
		for y := fy0; y <= fy1; y++ {
			row := g.Row(Line(int32(y)))
			for x := fx0; x <= fx1; x++ {
				row.Put(Column(x), fillCell)
			}
		}
	}
	if len(cells) == 0 {
		return
	}
	dx, dy := int(dst.Left), int(dst.Top)
	for y := 0; y < h; y++ {
		ty := dy + y
		if ty < 0 || ty >= g.ScreenLines() {
			continue
		}
		row := g.Row(Line(int32(ty)))
		for x := 0; x < w; x++ {
			tx := dx + x
			if tx < 0 || tx >= g.Columns() {
				continue
			}
			row.Put(Column(tx), cells[y*w+x])
		}
	}
}
