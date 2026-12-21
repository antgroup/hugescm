package crosswords

// Selection data layer: host drives anchor, reads via SelectionRange.

import (
	"github.com/antgroup/hugescm/modules/vt/grid"
)

// Side is a Pos side — grid.Direction alias; Left/Right double as
// SideLeft/SideRight.
type Side = grid.Direction

const (
	SideLeft  = grid.DirectionLeft
	SideRight = grid.DirectionRight
)

// Anchor is a Pos and a side within that point.
type Anchor struct {
	Point Pos
	Side  Side
}

// newAnchor builds an Anchor.
func newAnchor(point Pos, side Side) Anchor { return Anchor{Point: point, Side: side} }

// SelectionRange: grid-ordered range; Start top-left, End bottom-right.
type SelectionRange struct {
	Start   Pos
	End     Pos
	IsBlock bool
}

// SelectionType is the drag-selection semantics kind.
type SelectionType uint8

const (
	SelectionSimple SelectionType = iota
	SelectionBlock
	SelectionSemantic
	SelectionLines
)

// Selection is live drag state: type + region anchors; resolve via toRange.
type Selection struct {
	Ty SelectionType
	// Named fields over a [2]Anchor: start==end, Rotate swap, IsEmpty cleaner.
	regionStart Anchor
	regionEnd   Anchor
}

// NewSelection starts a degenerate single-cell region.
func NewSelection(ty SelectionType, location Pos, side Side) *Selection {
	return &Selection{
		Ty:          ty,
		regionStart: newAnchor(location, side),
		regionEnd:   newAnchor(location, side),
	}
}

// Update moves the region's end anchor.
func (s *Selection) Update(point Pos, side Side) {
	s.regionEnd = newAnchor(point, side)
}

// Rotate shifts region by scroll delta (positive = down); nil=deleted.
func (s *Selection) Rotate(d grid.Dimensions, rangeStart, rangeEnd grid.Line, delta int32) *Selection {
	bottommost := d.BottommostLine()
	rangeTop := rangeStart
	rangeBottom := rangeEnd

	// Work on locals: Go cannot swap field pointers; write back at the end.
	start, end := s.regionStart, s.regionEnd
	if start.Point.Compare(end.Point) > 0 {
		start, end = end, start
	}

	// Rotate start of selection.
	if (start.Point.Row >= rangeTop || rangeTop == 0) && start.Point.Row < rangeBottom {
		start.Point.Row = minLine(start.Point.Row-line(delta), bottommost)

		// If end is in the same region and start rotated out, drop selection.
		if start.Point.Row >= rangeBottom && end.Point.Row < rangeBottom {
			return nil
		}

		// Clamp selection to start of region.
		if start.Point.Row < rangeTop && rangeTop != 0 {
			if s.Ty != SelectionBlock {
				start.Point.Col = 0
				start.Side = SideLeft
			}
			start.Point.Row = rangeTop
		}
	}

	// Rotate end of selection.
	if (end.Point.Row >= rangeTop || rangeTop == 0) && end.Point.Row < rangeBottom {
		end.Point.Row = minLine(end.Point.Row-line(delta), bottommost)

		// Delete selection if end has overtaken start.
		if end.Point.Row < start.Point.Row {
			return nil
		}

		// Clamp selection to end of region.
		if end.Point.Row >= rangeBottom {
			if s.Ty != SelectionBlock {
				end.Point.Col = d.LastColumn()
				end.Side = SideRight
			}
			end.Point.Row = rangeBottom - 1
		}
	}

	s.regionStart = start
	s.regionEnd = end
	return s
}

// IsEmpty reports whether the selection covers nothing.
func (s *Selection) IsEmpty() bool {
	switch s.Ty {
	case SelectionSimple:
		start, end := s.regionStart, s.regionEnd
		if start.Point.Compare(end.Point) > 0 {
			start, end = end, start
		}
		// Empty when points identical or adjacent cells have sides right→left.
		return start == end ||
			(start.Side == SideRight && end.Side == SideLeft &&
				start.Point.Row == end.Point.Row &&
				int(start.Point.Col)+1 == int(end.Point.Col))
	case SelectionBlock:
		start, end := s.regionStart, s.regionEnd
		return (start.Point.Col == end.Point.Col && start.Side == end.Side) ||
			(int(start.Point.Col)+1 == int(end.Point.Col) && start.Side == SideRight && end.Side == SideLeft) ||
			(int(end.Point.Col)+1 == int(start.Point.Col) && start.Side == SideLeft && end.Side == SideRight)
	case SelectionSemantic, SelectionLines:
		return false
	}
	return false
}

// boundKind: Bound variant of the range param; unbounded ignores it.
type boundKind uint8

const (
	boundUnbounded boundKind = iota
	boundIncluded
	boundExcluded
)

// lineRange: bound-pair param of IntersectsRange (unbounded/incl/excl).
type lineRange struct {
	startBound, endBound boundKind
	start, end           grid.Line
}

func rngTo(end grid.Line) lineRange {
	return lineRange{startBound: boundUnbounded, endBound: boundExcluded, end: end}
}
func rng(start, end grid.Line) lineRange {
	return lineRange{startBound: boundIncluded, endBound: boundExcluded, start: start, end: end}
}
func rngIncl(start, end grid.Line) lineRange {
	return lineRange{startBound: boundIncluded, endBound: boundIncluded, start: start, end: end}
}

// IntersectsRange: whether the row span meets r; excluded ends use end-1.
func (s *Selection) IntersectsRange(r lineRange) bool {
	start := s.regionStart.Point.Row
	end := s.regionEnd.Point.Row
	if start > end {
		start, end = end, start
	}

	var rangeTop grid.Line
	switch r.startBound {
	case boundIncluded:
		rangeTop = r.start
	case boundExcluded:
		rangeTop = r.start + 1
	case boundUnbounded:
		rangeTop = lineMinInt32()
	}

	var rangeBottom grid.Line
	switch r.endBound {
	case boundIncluded:
		rangeBottom = r.end
	case boundExcluded:
		rangeBottom = r.end - 1
	case boundUnbounded:
		rangeBottom = lineMaxInt32()
	}

	return rangeBottom >= start && rangeTop <= end
}

// IncludeAll expands sides to whole squares, top-left→bottom-right.
func (s *Selection) IncludeAll() {
	start := s.regionStart.Point
	end := s.regionEnd.Point
	var startSide, endSide Side
	switch {
	case s.Ty == SelectionBlock && (start.Col > end.Col || (start.Col == end.Col && start.Row > end.Row)):
		startSide, endSide = SideRight, SideLeft
	case s.Ty == SelectionBlock:
		startSide, endSide = SideLeft, SideRight
	case start.Compare(end) > 0:
		startSide, endSide = SideRight, SideLeft
	default:
		startSide, endSide = SideLeft, SideRight
	}
	s.regionStart.Side = startSide
	s.regionEnd.Side = endSide
}

// toRange resolves the drag region to a grid-ordered range, nil if empty.
func (s *Selection) toRange(t *Crosswords) *SelectionRange {
	columns := t.grid.Columns()

	// Order start above the end.
	start, end := s.regionStart, s.regionEnd
	if start.Point.Compare(end.Point) > 0 {
		start, end = end, start
	}

	if s.Ty == SelectionBlock && start.Side == SideRight && end.Side == SideLeft && start.Point.Col == end.Point.Col {
		return nil
	}

	// Clamp selection to within grid boundaries.
	if end.Point.Row < t.grid.TopmostLine() {
		return nil
	}
	start.Point = start.Point.GridClamp(t.grid, grid.BoundaryGrid)
	// Clamp out-of-grid END: stale SideLeft shaves last cell, panics Cell.
	if end.Point.Row > t.grid.BottommostLine() {
		end.Point = grid.NewPos(t.grid.BottommostLine(), t.grid.LastColumn())
		end.Side = SideRight
	} else if end.Point.Col > t.grid.LastColumn() {
		end.Point.Col = t.grid.LastColumn()
	}

	var r *SelectionRange
	switch s.Ty {
	case SelectionSimple:
		r = s.rangeSimple(start, end, columns)
	case SelectionBlock:
		r = s.rangeBlock(start, end)
	case SelectionLines:
		rr := s.rangeLines(t, start.Point, end.Point)
		r = &rr
	case SelectionSemantic:
		rr := s.rangeSemantic(t, start.Point, end.Point)
		r = &rr
	}
	if r == nil {
		return nil
	}
	// Glyph-atomic: snap a LEFT boundary off a spacer onto its lead,
	// a RIGHT boundary off a lead onto its spacer.
	top, bot := t.grid.TopmostLine(), t.grid.BottommostLine()
	inRange := func(p grid.Pos) bool { return p.Row >= top && p.Row <= bot }
	if inRange(r.Start) {
		if c := t.grid.Cell(r.Start); c.IsSpacer() {
			r.Start.Col-- // include the lead (the glyph's left half)
		}
	}
	if inRange(r.End) {
		if c := t.grid.Cell(r.End); c.IsWide() {
			r.End.Col++ // include the spacer (the glyph's right half)
		}
	}
	return r
}

// rangeSemantic: bracket-matched bounds for one point, else word bounds.
func (s *Selection) rangeSemantic(t *Crosswords, start, end Pos) SelectionRange {
	if start == end {
		if matching := t.bracketSearch(start); matching != nil {
			if (matching.Row == start.Row && matching.Col < start.Col) || matching.Row < start.Row {
				start = *matching
			} else {
				end = *matching
			}
			return SelectionRange{Start: start, End: end, IsBlock: false}
		}
	}
	start = t.semanticSearchLeft(start)
	end = t.semanticSearchRight(end)
	return SelectionRange{Start: start, End: end, IsBlock: false}
}

// rangeLines expands to the whole wrapped-line boundaries.
func (s *Selection) rangeLines(t *Crosswords, start, end Pos) SelectionRange {
	start = t.rowSearchLeft(start)
	end = t.rowSearchRight(end)
	return SelectionRange{Start: start, End: end, IsBlock: false}
}

// rangeSimple resolves a non-block range, dropping cells per anchor side.
func (s *Selection) rangeSimple(start, end Anchor, columns int) *SelectionRange {
	if s.IsEmpty() {
		return nil
	}
	// Remove last cell if selection ends to the left of a cell.
	if end.Side == SideLeft && start.Point != end.Point {
		if end.Point.Col == 0 {
			end.Point.Col = grid.Column(columns - 1)
			end.Point.Row--
		} else {
			end.Point.Col--
		}
	}
	// Remove first cell if selection starts at the right of a cell.
	if start.Side == SideRight && start.Point != end.Point {
		start.Point.Col++
		if start.Point.Col == grid.Column(columns) {
			start.Point.Col = 0
			start.Point.Row++
		}
	}
	return &SelectionRange{Start: start.Point, End: end.Point, IsBlock: false}
}

// rangeBlock resolves a rectangular range, dropping cells per anchor side.
func (s *Selection) rangeBlock(start, end Anchor) *SelectionRange {
	if s.IsEmpty() {
		return nil
	}
	// Always go top-left → bottom-right.
	if start.Point.Col > end.Point.Col {
		start.Side, end.Side = end.Side, start.Side
		start.Point.Col, end.Point.Col = end.Point.Col, start.Point.Col
	}
	// Remove last cell if selection ends to the left of a cell.
	if end.Side == SideLeft && start.Point != end.Point && end.Point.Col > 0 {
		end.Point.Col--
	}
	// Remove first cell if selection starts at the right of a cell.
	if start.Side == SideRight && start.Point != end.Point {
		start.Point.Col++
	}
	return &SelectionRange{Start: start.Point, End: end.Point, IsBlock: true}
}

// Pos is grid.Pos, re-exported for the navigation path's signatures.
type Pos = grid.Pos

// line is grid.Line (int32); alias keeps Rotate signatures readable.
type line = grid.Line

func minLine(a, b line) line {
	if a < b {
		return a
	}
	return b
}

func lineMinInt32() grid.Line { return -1 << 31 }
func lineMaxInt32() grid.Line { return 1<<31 - 1 }
