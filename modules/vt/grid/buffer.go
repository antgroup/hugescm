package grid

// BufferView addresses a console screen buffer larger than the viewport: buffer row y maps to
// line y-origin (history is negative, the viewport is 0..ScreenLines-1, below-viewport rows live
// in the grid's sparse below store) and columns beyond the viewport live in the sparse right
// store. Rows/columns outside the stored content read blank.
type BufferView struct {
	g      *Grid
	origin int // buffer row shown at viewport line 0
	lines  int // buffer height
	cols   int // buffer width
}

// rightKey names one console buffer cell beyond the viewport width.
type rightKey struct {
	line Line
	col  Column
}

// Buffer returns a view of a console screen buffer: origin is the buffer row at the viewport top,
// lines is the buffer height (>= the viewport height in use).
func (g *Grid) Buffer(origin, lines int) BufferView {
	return BufferView{g: g, origin: origin, lines: lines, cols: g.Columns()}
}

// BufferWidth widens the view to cols buffer columns (never below the viewport width).
func (v BufferView) BufferWidth(cols int) BufferView {
	v.cols = max(cols, v.g.Columns())
	return v
}

// Columns is the buffer width.
func (v BufferView) Columns() int { return v.cols }

// Lines is the buffer height.
func (v BufferView) Lines() int { return v.lines }

// StyleAlloc interns style into the backing grid's table.
func (v BufferView) StyleAlloc(s Style) uint32 { return v.g.StyleAlloc(s) }

// Row returns buffer row y; an unwritten below-viewport row is invalid unless create allocates it.
func (v BufferView) Row(y int, create bool) RowRef {
	if y < 0 || y >= v.lines {
		return RowRef{}
	}
	return v.g.bufferRow(Line(int32(y-v.origin)), create)
}

// Cell returns the cell at buffer (x,y); out-of-range or unwritten rows return ok=false.
func (v BufferView) Cell(x, y int) (Cell, bool) {
	if y < 0 || y >= v.lines || x < 0 || x >= v.cols {
		return 0, false
	}
	return v.g.bufferCell(Line(int32(y-v.origin)), x)
}

// PutCell writes c at buffer (x,y), creating below rows and right cells on demand.
func (v BufferView) PutCell(x, y int, c Cell) bool { return v.put(x, y, c) }

// put writes c at buffer (x,y), creating below rows and right cells on demand.
func (v BufferView) put(x, y int, c Cell) bool {
	if y < 0 || y >= v.lines || x < 0 || x >= v.cols {
		return false
	}
	v.g.putBufferCell(Line(int32(y-v.origin)), x, c)
	return true
}

// detachCell clears orphaned halves of a wide pair around buffer (x,y), storing only the narrow bit.
func (v BufferView) detachCell(x, y int) {
	if c, ok := v.Cell(x, y); ok {
		switch c.Wide() {
		case WideSpacer:
			if x > 0 {
				if lead, ok := v.Cell(x-1, y); ok {
					v.put(x-1, y, MakeCell(0, lead.StyleID(), 0, lead.RebuildMarks(), WideNarrow))
				}
			}
		case WideWide:
			if x+1 < v.cols {
				if tail, ok := v.Cell(x+1, y); ok {
					v.put(x+1, y, MakeCell(0, tail.StyleID(), 0, tail.RebuildMarks(), WideNarrow))
				}
			}
		}
	}
}

// boundsBuffer clips r to the buffer, returning buffer row bounds.
func (v BufferView) boundsBuffer(r Rect) (x0, y0, x1, y1 int, ok bool) {
	if r.Left > r.Right || r.Top > r.Bottom {
		return 0, 0, 0, 0, false
	}
	x0, y0 = max(int(r.Left), 0), max(int(r.Top), 0)
	x1, y1 = min(int(r.Right), v.cols-1), min(int(r.Bottom), v.lines-1)
	if x0 > x1 || y0 > y1 {
		return 0, 0, 0, 0, false
	}
	return x0, y0, x1, y1, true
}

// SetStyleRect replaces every addressed cell's style, preserving chars, extras, wide pairing, and marks.
// The returned rect is the clipped buffer region touched.
func (v BufferView) SetStyleRect(r Rect, style Style) Rect {
	x0, y0, x1, y1, ok := v.boundsBuffer(r)
	if !ok {
		return Rect{}
	}
	id := v.g.StyleAlloc(style)
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			c, _ := v.Cell(x, y)
			v.put(x, y, MakeCell(c.Char(), id, c.ExtrasID(), c.Marks(), c.Wide()))
		}
	}
	return Rect{Left: int16(x0), Top: int16(y0), Right: int16(x1), Bottom: int16(y1)}
}

// WriteChars writes chars row-major from buffer (x,y), wrapping at the buffer width and preserving
// each destination cell's style; widths are 1 or 2. It returns the touched buffer rect and the
// number of elements written.
func (v BufferView) WriteChars(x, y int, chars []rune, widths []uint8) (Rect, int) {
	cols := v.cols
	if x < 0 || x >= cols || y < 0 || y >= v.lines {
		return Rect{}, 0
	}
	written := 0
	minX, maxX, minY, maxY := cols, -1, v.lines, -1
	touch := func(x, y int) {
		minX, maxX = min(minX, x), max(maxX, x)
		minY, maxY = min(minY, y), max(maxY, y)
	}
	for i, ch := range chars {
		w := 1
		if i < len(widths) && widths[i] == 2 {
			w = 2
		}
		if x >= cols {
			x, y = 0, y+1
		}
		if y >= v.lines {
			break
		}
		old, _ := v.Cell(x, y)
		switch {
		case w == 2 && x == cols-1:
			// A wide glyph has no pair at the margin: one space, matching the console model.
			v.put(x, y, MakeCell(' ', old.StyleID(), 0, old.RebuildMarks(), WideNarrow))
			touch(x, y)
			x++
			written++
		case w == 2:
			v.detachCell(x, y)
			v.detachCell(x+1, y)
			v.put(x, y, MakeCell(ch, old.StyleID(), 0, old.RebuildMarks(), WideWide))
			v.put(x+1, y, MakeCell(ch, old.StyleID(), 0, old.RebuildMarks(), WideSpacer))
			touch(x, y)
			touch(x+1, y)
			x += 2
			written++
		default:
			v.detachCell(x, y)
			v.put(x, y, MakeCell(ch, old.StyleID(), 0, old.RebuildMarks(), WideNarrow))
			touch(x, y)
			x++
			written++
		}
	}
	if written == 0 {
		return Rect{}, 0
	}
	return Rect{Left: int16(minX), Top: int16(minY), Right: int16(maxX), Bottom: int16(maxY)}, written
}

// FillChars writes ch n times from buffer (x,y), wrapping rows and preserving each destination
// cell's style; width 2 fills a wide pair (a margin-wide glyph becomes one space). It returns the
// touched buffer rect and the number of elements written.
func (v BufferView) FillChars(x, y int, ch rune, width, n int) (Rect, int) {
	cols := v.cols
	if x < 0 || x >= cols || y < 0 || y >= v.lines || n <= 0 {
		return Rect{}, 0
	}
	if width != 2 {
		width = 1
	}
	written := 0
	minX, maxX, minY, maxY := cols, -1, v.lines, -1
	touch := func(x, y int) {
		minX, maxX = min(minX, x), max(maxX, x)
		minY, maxY = min(minY, y), max(maxY, y)
	}
	for written < n && y < v.lines {
		if x >= cols {
			x, y = 0, y+1
			continue
		}
		old, _ := v.Cell(x, y)
		switch {
		case width == 2 && x+1 >= cols:
			v.put(x, y, MakeCell(' ', old.StyleID(), 0, old.RebuildMarks(), WideNarrow))
			touch(x, y)
			written++
			x++
		case width == 2:
			v.detachCell(x, y)
			v.detachCell(x+1, y)
			v.put(x, y, MakeCell(ch, old.StyleID(), 0, old.RebuildMarks(), WideWide))
			v.put(x+1, y, MakeCell(ch, old.StyleID(), 0, old.RebuildMarks(), WideSpacer))
			touch(x, y)
			touch(x+1, y)
			written++
			x += 2
		default:
			v.detachCell(x, y)
			v.put(x, y, MakeCell(ch, old.StyleID(), 0, old.RebuildMarks(), WideNarrow))
			touch(x, y)
			written++
			x++
		}
	}
	if written == 0 {
		return Rect{}, 0
	}
	return Rect{Left: int16(minX), Top: int16(minY), Right: int16(maxX), Bottom: int16(maxY)}, written
}

// MoveRect copies src's cells to dst (top-left aligned) and fills fill with fillCell, all in
// buffer coordinates; absent source rows contribute blank cells. It returns the touched region.
func (v BufferView) MoveRect(src, dst, fill Rect, fillCell Cell) Rect {
	minX, maxX, minY, maxY := v.cols, -1, v.lines, -1
	touch := func(x, y int) {
		minX, maxX = min(minX, x), max(maxX, x)
		minY, maxY = min(minY, y), max(maxY, y)
	}
	var cells []Cell
	var w, h int
	if x0, y0, x1, y1, ok := v.boundsBuffer(src); ok {
		w, h = x1-x0+1, y1-y0+1
		cells = make([]Cell, 0, w*h)
		for y := y0; y <= y1; y++ {
			for x := x0; x <= x1; x++ {
				c, _ := v.Cell(x, y)
				cells = append(cells, c)
			}
		}
	}
	if fx0, fy0, fx1, fy1, ok := v.boundsBuffer(fill); ok {
		for y := fy0; y <= fy1; y++ {
			for x := fx0; x <= fx1; x++ {
				v.put(x, y, fillCell)
				touch(x, y)
			}
		}
	}
	if len(cells) > 0 {
		dx, dy := int(dst.Left), int(dst.Top)
		for y := 0; y < h; y++ {
			ty := dy + y
			if ty < 0 || ty >= v.lines {
				continue
			}
			for x := 0; x < w; x++ {
				tx := dx + x
				if tx < 0 || tx >= v.cols {
					continue
				}
				v.put(tx, ty, cells[y*w+x])
				touch(tx, ty)
			}
		}
	}
	if maxX < minX {
		return Rect{}
	}
	return Rect{Left: int16(minX), Top: int16(minY), Right: int16(maxX), Bottom: int16(maxY)}
}

// rightCell resolves a buffer cell beyond the viewport width.
func (g *Grid) rightCell(line Line, col int) (Cell, bool) {
	c, ok := g.right[rightKey{line: line, col: Column(col)}]
	return c, ok
}

// setRightCell stores a buffer cell beyond the viewport width.
func (g *Grid) setRightCell(line Line, col int, c Cell) {
	if g.right == nil {
		g.right = make(map[rightKey]Cell)
	}
	g.right[rightKey{line: line, col: Column(col)}] = c
}

// ClearRight drops every sparse right cell (RIS).
func (g *Grid) ClearRight() { g.right = nil }

// HasRightOverflow reports sparse buffer cells beyond the viewport width.
func (g *Grid) HasRightOverflow() bool { return len(g.right) > 0 }

// rekeyRight rebuilds the sparse right store through fn; fn returns the new line and whether to keep it.
func (g *Grid) rekeyRight(fn func(line Line) (Line, bool)) {
	if len(g.right) == 0 {
		return
	}
	out := make(map[rightKey]Cell, len(g.right))
	for k, c := range g.right {
		line, ok := fn(k.line)
		if !ok {
			continue
		}
		k.line = line
		out[k] = c
	}
	g.right = out
}

// dropRightWhere removes sparse right cells whose line matches drop.
func (g *Grid) dropRightWhere(drop func(line Line) bool) {
	for k := range g.right {
		if drop(k.line) {
			delete(g.right, k)
		}
	}
}

// shiftRightLines rekeys every sparse right cell by delta logical lines, dropping evicted history.
func (g *Grid) shiftRightLines(delta int) {
	if delta == 0 {
		return
	}
	g.rekeyRight(func(line Line) (Line, bool) {
		line += Line(int32(delta))
		return line, line >= g.TopmostLine()
	})
}

// shiftRightRange rekeys sparse right cells in [start, end) by delta lines.
func (g *Grid) shiftRightRange(start, end Line, delta int) {
	if delta == 0 || start >= end {
		return
	}
	g.rekeyRight(func(line Line) (Line, bool) {
		if line >= start && line < end {
			line += Line(int32(delta))
		}
		return line, true
	})
}

// dropRightRange removes sparse right cells in [start, end).
func (g *Grid) dropRightRange(start, end Line) {
	g.dropRightWhere(func(line Line) bool { return line >= start && line < end })
}

// DropRightFrom drops sparse cells at or beyond column col (buffer width shrink); a wide lead
// that loses its spacer at the new edge is demoted to a narrow blank.
func (g *Grid) DropRightFrom(col int) {
	var cut []Line
	for k, c := range g.right {
		if int(k.col) >= col {
			if int(k.col) == col && c.Wide() == WideSpacer {
				cut = append(cut, k.line)
			}
			delete(g.right, k)
		}
	}
	for _, line := range cut {
		if c, ok := g.bufferCell(line, col-1); ok && c.Wide() == WideWide {
			g.putBufferCell(line, col-1, MakeCell(0, c.StyleID(), c.ExtrasID(), c.RebuildMarks(), WideNarrow))
		}
	}
}

// bufferRow resolves a logical line to its row without implicit creation unless asked.
func (g *Grid) bufferRow(line Line, create bool) RowRef {
	if line >= Line(int32(g.ScreenLines())) {
		return g.belowRow(line, create)
	}
	if line < g.TopmostLine() {
		return RowRef{}
	}
	return g.raw.Row(line)
}

// bufferCell reads one buffer cell from the right store, a viewport row, or a below row.
func (g *Grid) bufferCell(line Line, x int) (Cell, bool) {
	if x < 0 {
		return 0, false
	}
	if x >= g.Columns() {
		return g.rightCell(line, x)
	}
	row := g.bufferRow(line, false)
	if !row.Valid() || x >= row.Len() {
		return 0, false
	}
	return row.At(Column(x)), true
}

// putBufferCell writes one buffer cell through the same right/row split as BufferView.
func (g *Grid) putBufferCell(line Line, x int, c Cell) {
	if x < 0 {
		return
	}
	if x >= g.Columns() {
		g.setRightCell(line, x, c)
		return
	}
	if row := g.bufferRow(line, true); row.Valid() && x < row.Len() {
		row.Put(Column(x), c)
	}
}

// shiftRightArchiveRegion shifts right cells below end up by positions (top-region archive scroll).
func (g *Grid) shiftRightArchiveRegion(end Line, positions int) {
	if positions <= 0 {
		return
	}
	top := g.TopmostLine()
	g.rekeyRight(func(line Line) (Line, bool) {
		if line < end {
			line -= Line(int32(positions))
			return line, line >= top
		}
		return line, true
	})
}

// preserveOverflowColumns parks row cells at or beyond columns so a non-reflowing window
// shrink keeps buffer coordinates intact.
func (g *Grid) preserveOverflowColumns(columns int) {
	for line := g.TopmostLine(); line < Line(int32(g.ScreenLines())); line++ {
		g.parkOverflow(g.raw.Row(line), int(line), columns)
	}
	for key, row := range g.below {
		g.parkOverflow(row.ref(), key-g.belowShift, columns)
	}
}

// parkOverflow moves one row's cells at or beyond columns into the sparse right store.
func (g *Grid) parkOverflow(row RowRef, line, columns int) {
	if !row.Valid() {
		return
	}
	cells := row.All()
	limit := min(row.Len(), row.Occ())
	if columns >= limit {
		return
	}
	fill := growFillCell(cells, columns)
	for x := columns; x < limit; x++ {
		if cells[x] == fill {
			continue
		}
		g.setRightCell(Line(int32(line)), x, cells[x])
	}
}

// restoreOverflowColumns moves parked cells now inside the widened viewport back into their rows.
func (g *Grid) restoreOverflowColumns(columns int) {
	for key, c := range g.right {
		if int(key.col) >= columns {
			continue
		}
		g.putBufferCell(key.line, int(key.col), c)
		delete(g.right, key)
	}
}

// ReanchorBelow keeps sparse below rows at fixed buffer coordinates across a viewport height
// change of delta (new screen lines minus old).
func (g *Grid) ReanchorBelow(delta int) { g.belowShift -= delta }

// belowRow resolves a line at or below the viewport bottom to the sparse below store; keys are
// line+belowShift so scrolling promotes rows without rekeying the map.
func (g *Grid) belowRow(line Line, create bool) RowRef {
	key := int(line) + g.belowShift
	if r, ok := g.below[key]; ok {
		return r.ref()
	}
	if !create {
		return RowRef{}
	}
	r := NewRow(g.columns)
	r.Reset(g.resetFill())
	if g.below == nil {
		g.below = make(map[int]*RowBuf)
	}
	g.below[key] = &r
	return r.ref()
}

// ScrollCount reports full-window scroll positions since tracking began (the console buffer origin).
func (g *Grid) ScrollCount() int { return g.scrollCount }

// TrackScrollOrigin keeps ScrollCount live for console buffer addressing.
func (g *Grid) TrackScrollOrigin() { g.scrollOrigin = true }

// promoteBelow moves the first rows of the below store into the viewport bottom after a full-screen
// scroll; positions rows were scrolled, so every remaining below line shifts up by positions.
func (g *Grid) promoteBelow(positions int) {
	if g.scrollOrigin {
		g.scrollCount += positions
	}
	if len(g.below) == 0 && len(g.right) == 0 {
		g.belowShift += positions
		return
	}
	screen := g.ScreenLines()
	n := min(positions, screen)
	promoted := 0
	for i := range n {
		key := screen + i + g.belowShift
		row, ok := g.below[key]
		if !ok {
			continue
		}
		delete(g.below, key)
		g.raw.setRowFromBuf(Line(int32(screen-n+i)), *row)
		promoted++
	}
	g.belowShift += positions
	minKey := screen + g.belowShift
	for key := range g.below {
		if key < minKey {
			delete(g.below, key)
		}
	}
	g.shiftRightLines(-positions)
	if promoted > 0 {
		g.raw.MarkLinesDirty(Line(int32(screen-n)), n)
	}
}

// DropBelow keeps only the first keep rows of the below store, dropping deeper buffer rows.
func (g *Grid) DropBelow(keep int) {
	if keep < 0 {
		keep = 0
	}
	minKey := g.ScreenLines() + g.belowShift
	maxKey := minKey + keep
	for key := range g.below {
		if key < minKey || key >= maxKey {
			delete(g.below, key)
		}
	}
	g.dropRightFromLine(Line(int32(g.ScreenLines() + keep)))
}

// dropRightFromLine removes sparse right cells at or beyond a logical line.
func (g *Grid) dropRightFromLine(line Line) {
	g.dropRightWhere(func(k Line) bool { return k >= line })
}

// ClearBelow drops every sparse below row (RIS).
func (g *Grid) ClearBelow() {
	g.below = nil
	g.belowShift = 0
	g.dropRightFromLine(Line(int32(g.ScreenLines())))
}

// resizeBelowColumns grows or truncates stored below rows to columns.
func (g *Grid) resizeBelowColumns(columns int) {
	for _, row := range g.below {
		if len(row.Cells) < columns {
			row.Grow(columns)
		} else {
			row.TruncateColumns(columns)
		}
	}
}
