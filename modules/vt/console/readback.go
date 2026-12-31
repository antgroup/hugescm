package console

import "github.com/antgroup/hugescm/modules/vt/grid"

// readback.go projects the shared terminal model onto the Win32 console read face:
// CHAR_INFO cells (UTF-16 unit + legacy attribute word) and buffer/viewport info.

// Coord is a signed console coordinate.
type Coord struct{ X, Y int16 }

// Rect is an inclusive cell rectangle in buffer coordinates.
type Rect = grid.Rect

// Cell is the CHAR_INFO projection of one cell: a UTF-16 unit plus the legacy attribute word.
// Wide pairs carry CommonLvbLeadingByte/CommonLvbTrailingByte in Attr and repeat the lead glyph.
type Cell struct {
	Rune uint16
	Attr Attr
}

// Info is the console buffer/viewport read face.
type Info struct {
	Size         Coord
	Cursor       Coord
	WindowOrigin Coord
	WindowSize   Coord
	Attributes   Attr
	Alt          bool
}

// Page names one of the two screen buffers a terminal model keeps.
type Page = grid.Page

const (
	// PageMain is the primary screen buffer.
	PageMain = grid.PageMain
	// PageAlt is the alternate screen buffer.
	PageAlt = grid.PageAlt
)

// HistoryRow is one scrolled-off console line.
type HistoryRow struct {
	Cells    []Cell
	Flags    grid.LineFlag
	ExitCode int
}

// Reader projects the terminal model into the Win32 read face.
type Reader interface {
	ReadCells(r Rect) []Cell
	BufferInfo() Info
	// AltActive reports whether a non-primary page is visible.
	AltActive() bool
	// ActivePage names the visible page (main, the VT alternate, or an API buffer).
	ActivePage() Page
	// ReadCellsFrom projects the addressed page even while it is not visible.
	ReadCellsFrom(page Page, r Rect) []Cell
	// BufferInfoFor projects the addressed page even while it is not visible.
	BufferInfoFor(page Page) Info
	// HistoryRows projects the active page's scrollback, oldest first; limit <= 0 means all.
	HistoryRows(limit int) []HistoryRow
	// HistorySize reports the active page's scrollback depth.
	HistorySize() int
}

// ReadCellsBuffer projects an inclusive buffer-coordinate rect over a console page: rows above
// the viewport come from history, rows below it from the sparse below store, columns beyond the
// viewport from the sparse right store, and unwritten cells read blank. origin is the buffer row
// at the viewport top; lines and cols are the buffer extent.
func ReadCellsBuffer(g *grid.Grid, origin, lines, cols int, r Rect, defaultAttr Attr) []Cell {
	return readCells(g, g.Buffer(origin, lines).BufferWidth(cols), r, defaultAttr)
}

// ReadCells projects an inclusive viewport rect row-major, clipping it to the grid.
// Cells the model cannot express as one UTF-16 unit (grapheme clusters, non-BMP
// runes) project to U+FFFD, matching the console model's CHAR_INFO behavior.
func ReadCells(g *grid.Grid, r Rect, defaultAttr Attr) []Cell {
	return readCells(g, g.Buffer(0, g.ScreenLines()), r, defaultAttr)
}

// maxReadCells caps one console projection against absurd buffer rects.
const maxReadCells = 16 << 20

// styleKey separates bg-only cells (which store color bits) from table style ids in the run cache.
type styleKey struct {
	id       uint32
	bgOnly   bool
	bgPacked uint64
}

// readCells projects r through v, reusing the last attribute across a run of identical styles.
func readCells(g *grid.Grid, v grid.BufferView, r Rect, defaultAttr Attr) []Cell {
	x0, y0, x1, y1 := int(r.Left), int(r.Top), int(r.Right), int(r.Bottom)
	x0, y0 = max(x0, 0), max(y0, 0)
	x1, y1 = min(x1, v.Columns()-1), min(y1, v.Lines()-1)
	if x0 > x1 || y0 > y1 {
		return nil
	}
	area := (x1 - x0 + 1) * (y1 - y0 + 1)
	if area <= 0 || area > maxReadCells {
		return nil
	}
	blank := Cell{Rune: ' ', Attr: ProjectAttr(grid.Style{}, defaultAttr)}
	out := make([]Cell, 0, area)
	var lastKey styleKey
	var lastAttr Attr
	haveAttr := false
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			c, ok := v.Cell(x, y)
			if !ok {
				out = append(out, blank)
				continue
			}
			key := styleKey{id: c.StyleID(), bgOnly: c.IsBGOnly()}
			if key.bgOnly {
				key.id = 0
				key.bgPacked = uint64(c)
			}
			attr := lastAttr
			if !haveAttr || key != lastKey {
				attr = ProjectAttr(gridStyle(g, c), defaultAttr)
				lastKey, lastAttr, haveAttr = key, attr, true
			}
			unit := glyphOf(g, c)
			switch c.Wide() {
			case grid.WideWide:
				attr |= CommonLvbLeadingByte
			case grid.WideSpacer:
				attr |= CommonLvbTrailingByte
				if x > 0 {
					// The console stores the glyph in both halves of a wide pair.
					if lead, ok := v.Cell(x-1, y); ok {
						unit = glyphOf(g, lead)
					}
				}
			}
			out = append(out, Cell{Rune: unit, Attr: attr})
		}
	}
	return out
}

// gridStyle resolves a cell's style, including the background-only fill form.
func gridStyle(g *grid.Grid, c grid.Cell) grid.Style {
	if c.IsBGOnly() {
		return grid.Style{BG: c.BGOnlyColor()}
	}
	return g.StyleContent(c.StyleID())
}

// glyphOf projects one cell's glyph to a single UTF-16 unit (U+FFFD when it needs more).
func glyphOf(g *grid.Grid, c grid.Cell) uint16 {
	if c.HasGrapheme() {
		return 0xFFFD
	}
	if ex := g.ExtrasContent(c.ExtrasID()); ex != nil && len(ex.ZeroWidth) > 0 {
		return 0xFFFD
	}
	r := c.Char()
	if r > 0xFFFF {
		return 0xFFFD
	}
	return uint16(r)
}

// ReadHistoryRow projects one buffer line, including scrollback lines (negative line numbers).
func ReadHistoryRow(g *grid.Grid, line grid.Line, defaultAttr Attr) []Cell {
	cols := g.Columns()
	row := g.Row(line)
	out := make([]Cell, 0, cols)
	for x := range cols {
		out = append(out, projectCell(g, row, x, defaultAttr))
	}
	return out
}

// projectCell projects one row cell, resolving its style and wide-pair glyph.
func projectCell(g *grid.Grid, row grid.RowRef, x int, defaultAttr Attr) Cell {
	c := row.At(grid.Column(x))
	attr := ProjectAttr(gridStyle(g, c), defaultAttr)
	unit := glyphOf(g, c)
	switch c.Wide() {
	case grid.WideWide:
		attr |= CommonLvbLeadingByte
	case grid.WideSpacer:
		attr |= CommonLvbTrailingByte
		if x > 0 {
			unit = glyphOf(g, row.At(grid.Column(x-1)))
		}
	}
	return Cell{Rune: unit, Attr: attr}
}
