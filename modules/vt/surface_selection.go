// Selection entry points over the crosswords selection model.

package vt

import (
	"github.com/antgroup/hugescm/modules/vt/crosswords"
	"github.com/antgroup/hugescm/modules/vt/grid"
)

// SelectionAll selects the whole buffer; with no history it keeps the viewport-only form.
func (s *Surface) SelectionAll() {
	if s.reent.detect("SelectionAll") {
		return
	}
	func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		g := s.term.Grid()
		start := grid.NewPos(g.TopmostLine(), grid.Column(0))
		end := grid.NewPos(grid.Line(int32(g.ScreenLines()-1)), grid.Column(g.Columns()-1))
		if g.HistorySize() == 0 {
			start = grid.NewPos(grid.Line(0), grid.Column(0)) // no history: keep the viewport-only form
		}
		sel := crosswords.NewSelection(crosswords.SelectionSimple, start, crosswords.SideLeft)
		sel.Update(end, crosswords.SideRight)
		sel.IncludeAll()
		s.term.SetSelection(sel)
	}()
	s.delegate.Wakeup(s.id) // schedule-only, outside the lock
}

// SelectionBegin starts a drag selection at viewport (col, viewportLine).
func (s *Surface) SelectionBegin(viewportLine, col int, kind SelectionKind, side Side) {
	if s.reent.detect("SelectionBegin") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	offset := s.term.Grid().DisplayOffset()
	gl := grid.Line(int32(viewportLine - offset))
	gc := grid.Column(col)
	pos := grid.NewPos(gl, gc)
	s.term.SetSelection(crosswords.NewSelection(kind.toSelectionType(), pos, side))
}

// SelectionUpdate moves the drag's end to (viewportLine, col) on `side`; no-op when no selection is active.
func (s *Surface) SelectionUpdate(viewportLine, col int, side Side) {
	if s.reent.detect("SelectionUpdate") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sel := s.term.Selection()
	if sel == nil {
		return
	}
	offset := s.term.Grid().DisplayOffset()
	gl := grid.Line(int32(viewportLine - offset))
	gc := grid.Column(col)
	pos := grid.NewPos(gl, gc)
	sel.Update(pos, side)
	// IncludeAll makes every simple selection cover both endpoint cells (no cell-half aiming).
	if sel.Ty == crosswords.SelectionSimple {
		sel.IncludeAll()
	}
}

// Wide-glyph selection atomicity (spacer snapping, end clamping) lives in crosswords.Selection.toRange.

// SelectionClear drops the current selection; no-op (and no damage) when none is active.
func (s *Surface) SelectionClear() {
	if s.reent.detect("SelectionClear") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.term.Selection() == nil {
		return
	}
	s.term.ClearSelection()
}
