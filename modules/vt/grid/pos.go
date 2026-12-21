// Package grid is the terminal's row/ring storage plus
// the index types (Line/Column/Pos) and the Dimensions contract, concrete over [Cell] (a terminal needs exactly one cell type) with Pos/Line/Column here so the parent crosswords avoids a child→parent import cycle.
package grid

import "cmp"

// Line is a 1-based-from-the-bottom row index: negative values index scrollback, 0 is the topmost visible line, screen_lines-1 the bottommost (i32 because history lines are negative).
type Line int32

// Column is a 0-based column index (rust Column(usize)).
type Column int

// Pos is a (row, col) position in the grid's stable absolute row space.
type Pos struct {
	Row Line
	Col Column
}

// NewPos returns a new position.
func NewPos(row Line, col Column) Pos { return Pos{Row: row, Col: col} }

// Compare orders positions top-to-bottom, left-to-right (row major); returns -1, 0, +1.
func (p Pos) Compare(o Pos) int {
	if c := cmp.Compare(p.Row, o.Row); c != 0 {
		return c
	}
	return cmp.Compare(int(p.Col), int(o.Col))
}

// Boundary restricts cursor/position clamping to a region of the grid.
type Boundary uint8

const (
	// BoundaryCursor clamps to the viewport (the cursor's range of motion):
	// rows 0..bottommost_line.
	BoundaryCursor Boundary = iota
	// BoundaryGrid clamps to the full grid (history topmost..bottommost).
	BoundaryGrid
	// BoundaryNone wraps modulo the total grid (used by backward cursor moves
	// at the history/viewport seam).
	BoundaryNone
)

// Direction is Left / Right (also reused as Side).
type Direction uint8

const (
	DirectionLeft Direction = iota
	DirectionRight
)

// Opposite returns the reverse direction.
func (d Direction) Opposite() Direction {
	if d == DirectionRight {
		return DirectionLeft
	}
	return DirectionRight
}

// Dimensions is the read-only geometry contract a Pos/Grid clamp consults; implementations: *Grid and, in tests, a bare (total, columns) pair.
type Dimensions interface {
	// TotalLines is the full buffer length: scrollback + visible.
	TotalLines() int
	// ScreenLines is the viewport height.
	ScreenLines() int
	// Columns is the viewport width.
	Columns() int

	// LastColumn is Columns()-1.
	LastColumn() Column
	// TopmostLine is the oldest history line (-(history_size)).
	TopmostLine() Line
	// BottommostLine is screen_lines()-1.
	BottommostLine() Line
	// HistorySize is TotalLines()-ScreenLines().
	HistorySize() int
}

// LineGridClamp clamps the line to a boundary within d.
func LineGridClamp(l Line, d Dimensions, b Boundary) Line {
	switch b {
	case BoundaryCursor:
		return clampLine(l, 0, d.BottommostLine())
	case BoundaryGrid:
		return clampLine(l, d.TopmostLine(), d.BottommostLine())
	case BoundaryNone:
		screenLines := Line(int32(d.ScreenLines()))
		totalLines := Line(int32(d.TotalLines()))
		if l >= screenLines {
			topmost := d.TopmostLine()
			extra := (l - screenLines) % totalLines
			return topmost + extra
		}
		bottommost := d.BottommostLine()
		extra := (l - screenLines + 1) % totalLines
		return bottommost + extra
	}
	return l
}

func clampLine(l, lo, hi Line) Line {
	if l < lo {
		return lo
	}
	if l > hi {
		return hi
	}
	return l
}

// GridClamp clamps the position to a boundary within d: Cursor pins negative rows to (0,0), both Cursor and Grid pin over-bottom rows to (bottommost, lastColumn), Grid pins over-top rows to (topmost, 0), None delegates the row to LineGridClamp.
func (p Pos) GridClamp(d Dimensions, b Boundary) Pos {
	lastColumn := d.LastColumn()
	if p.Col > lastColumn {
		p.Col = lastColumn
	}
	topmost := d.TopmostLine()
	bottommost := d.BottommostLine()
	switch b {
	case BoundaryCursor:
		if p.Row < 0 {
			return NewPos(0, 0)
		}
		fallthrough
	case BoundaryGrid:
		if p.Row > bottommost {
			return NewPos(bottommost, lastColumn)
		}
		if b == BoundaryGrid && p.Row < topmost {
			return NewPos(topmost, 0)
		}
		return p
	case BoundaryNone:
		return NewPos(LineGridClamp(p.Row, d, b), p.Col)
	}
	return p
}

// Add moves the position forward by rhs cells, wrapping across columns and advancing the row, clamped by the boundary.
func (p Pos) Add(d Dimensions, b Boundary, rhs int) Pos {
	cols := d.Columns()
	p.Row += Line((rhs + int(p.Col)) / cols)
	p.Col = Column((int(p.Col) + rhs) % cols)
	return p.GridClamp(d, b)
}

// Sub moves the position backward by rhs cells, unwrapping across columns and retreating the row, clamped by the boundary.
func (p Pos) Sub(d Dimensions, b Boundary, rhs int) Pos {
	cols := d.Columns()
	lineChanges := (rhs + cols - 1 - int(p.Col)) / cols
	p.Row -= Line(lineChanges)
	p.Col = Column((cols + int(p.Col) - rhs%cols) % cols)
	return p.GridClamp(d, b)
}
