package crosswords

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// Selection-model parity tests over a bare EMPTY Crosswords: the empty cell (C == 0) sits in the hard-coded semanticEscapeChars, so semantic search treats an empty adjacent cell as a boundary; `(rows, cols)` probes use basco's New convention.

// selTerm is a bare empty Crosswords (rows, cols order is basco's). Scrollback 0 because none of the 16 tests exercise scrollback content.
func selTerm(rows, cols int) *Crosswords {
	return New(rows, cols, 0, CursorShapeBlock)
}

func selPos(l int32, c int) Pos { return grid.NewPos(grid.Line(l), grid.Column(c)) }

// single_cell_left_to_right (selection.rs:469): [ ] → [B ] → [BE].
func TestSelectionSingleCellLeftToRight(t *testing.T) {
	loc := selPos(0, 0)
	s := NewSelection(SelectionSimple, loc, SideLeft)
	s.Update(loc, SideRight)
	got := s.toRange(selTerm(1, 2))
	if got == nil {
		t.Fatal("to_range nil, want {0,0..0,0}")
	}
	if got.IsBlock || got.Start != loc || got.End != loc {
		t.Fatalf("got=%+v want {start=(0,0) end=(0,0) is_block=false}", got)
	}
}

// single_cell_right_to_left (selection.rs:490).
func TestSelectionSingleCellRightToLeft(t *testing.T) {
	loc := selPos(0, 0)
	s := NewSelection(SelectionSimple, loc, SideRight)
	s.Update(loc, SideLeft)
	got := s.toRange(selTerm(1, 2))
	if got == nil {
		t.Fatal("to_range nil")
	}
	if got.IsBlock || got.Start != loc || got.End != loc {
		t.Fatalf("got=%+v want {start=(0,0) end=(0,0)}", got)
	}
}

// between_adjacent_cells_left_to_right (selection.rs:511): empty (nil).
func TestSelectionBetweenAdjacentCellsLeftToRight(t *testing.T) {
	s := NewSelection(SelectionSimple, selPos(0, 0), SideRight)
	s.Update(selPos(0, 1), SideLeft)
	if got := s.toRange(selTerm(1, 2)); got != nil {
		t.Fatalf("got=%+v want nil (adjacent R→L is empty)", got)
	}
}

// between_adjacent_cells_right_to_left (selection.rs:528).
func TestSelectionBetweenAdjacentCellsRightToLeft(t *testing.T) {
	s := NewSelection(SelectionSimple, selPos(0, 1), SideLeft)
	s.Update(selPos(0, 0), SideRight)
	if got := s.toRange(selTerm(1, 2)); got != nil {
		t.Fatalf("got=%+v want nil (adjacent L→R is empty)", got)
	}
}

// across_adjacent_lines_upward_final_cell_exclusive (selection.rs:548).
func TestSelectionAcrossLinesUpwardFinalExclusive(t *testing.T) {
	s := NewSelection(SelectionSimple, selPos(0, 1), SideRight)
	s.Update(selPos(1, 1), SideRight)
	got := s.toRange(selTerm(2, 5))
	if got == nil {
		t.Fatal("to_range nil")
	}
	wantStart, wantEnd := selPos(0, 2), selPos(1, 1)
	if got.IsBlock || got.Start != wantStart || got.End != wantEnd {
		t.Fatalf("got=%+v want {start=(0,2) end=(1,1)}", got)
	}
}

// selection_bigger_then_smaller (selection.rs:577).
func TestSelectionBiggerThenSmaller(t *testing.T) {
	s := NewSelection(SelectionSimple, selPos(1, 1), SideRight)
	s.Update(selPos(0, 1), SideRight)
	s.Update(selPos(0, 0), SideRight)
	got := s.toRange(selTerm(2, 5))
	if got == nil {
		t.Fatal("to_range nil")
	}
	wantStart, wantEnd := selPos(0, 1), selPos(1, 1)
	if got.IsBlock || got.Start != wantStart || got.End != wantEnd {
		t.Fatalf("got=%+v want {start=(0,1) end=(1,1)}", got)
	}
}

// line_selection (selection.rs:597).
func TestSelectionLine(t *testing.T) {
	rows, cols := 10, 5
	s := NewSelection(SelectionLines, selPos(9, 1), SideLeft)
	s.Update(selPos(4, 1), SideRight)
	s = s.Rotate(selTerm(rows, cols).Grid(), 0, grid.Line(int32(rows)), 4)
	if s == nil {
		t.Fatal("rotate nil")
	}
	got := s.toRange(selTerm(rows, cols))
	if got == nil {
		t.Fatal("to_range nil")
	}
	wantStart, wantEnd := selPos(0, 0), selPos(5, 4)
	if got.IsBlock || got.Start != wantStart || got.End != wantEnd {
		t.Fatalf("got=%+v want {start=(0,0) end=(5,4)}", got)
	}
}

// simple_selection (selection.rs:620).
func TestSelectionSimple(t *testing.T) {
	rows, cols := 10, 5
	s := NewSelection(SelectionSimple, selPos(9, 3), SideRight)
	s.Update(selPos(4, 1), SideRight)
	s = s.Rotate(selTerm(rows, cols).Grid(), 0, grid.Line(int32(rows)), 4)
	if s == nil {
		t.Fatal("rotate nil")
	}
	got := s.toRange(selTerm(rows, cols))
	if got == nil {
		t.Fatal("to_range nil")
	}
	wantStart, wantEnd := selPos(0, 2), selPos(5, 3)
	if got.IsBlock || got.Start != wantStart || got.End != wantEnd {
		t.Fatalf("got=%+v want {start=(0,2) end=(5,3)}", got)
	}
}

// semantic_selection (selection.rs:643).
func TestSelectionSemantic(t *testing.T) {
	rows, cols := 10, 5
	s := NewSelection(SelectionSemantic, selPos(9, 3), SideLeft)
	s.Update(selPos(4, 1), SideRight)
	s = s.Rotate(selTerm(rows, cols).Grid(), 0, grid.Line(int32(rows)), 4)
	if s == nil {
		t.Fatal("rotate nil")
	}
	got := s.toRange(selTerm(rows, cols))
	if got == nil {
		t.Fatal("to_range nil")
	}
	wantStart, wantEnd := selPos(0, 1), selPos(5, 3)
	if got.IsBlock || got.Start != wantStart || got.End != wantEnd {
		t.Fatalf("got=%+v want {start=(0,1) end=(5,3)}", got)
	}
}

// block_selection (selection.rs:666).
func TestSelectionBlock(t *testing.T) {
	rows, cols := 10, 5
	s := NewSelection(SelectionBlock, selPos(9, 3), SideRight)
	s.Update(selPos(4, 1), SideRight)
	s = s.Rotate(selTerm(rows, cols).Grid(), 0, grid.Line(int32(rows)), 4)
	if s == nil {
		t.Fatal("rotate nil")
	}
	got := s.toRange(selTerm(rows, cols))
	if got == nil {
		t.Fatal("to_range nil")
	}
	wantStart, wantEnd := selPos(0, 2), selPos(5, 3)
	if !got.IsBlock || got.Start != wantStart || got.End != wantEnd {
		t.Fatalf("got=%+v want {start=(0,2) end=(5,3) is_block}", got)
	}
}

// block_selection_last_column_zero_width: a right-to-left block anchored on the last column covers nothing.
func TestSelectionBlockLastColumnZeroWidth(t *testing.T) {
	s := NewSelection(SelectionBlock, selPos(4, 9), SideLeft)
	s.Update(selPos(1, 9), SideRight)
	if got := s.toRange(selTerm(10, 10)); got != nil {
		t.Fatalf("got=%+v want nil (zero-width block at the last column)", got)
	}
}

// simple_is_empty (selection.rs:689).
func TestSelectionSimpleIsEmpty(t *testing.T) {
	s := NewSelection(SelectionSimple, selPos(1, 0), SideRight)
	if !s.IsEmpty() {
		t.Fatal("initial simple selection should be empty")
	}
	s.Update(selPos(1, 1), SideLeft)
	if !s.IsEmpty() {
		t.Fatal("adjacent R→L simple should be empty")
	}
	s.Update(selPos(0, 0), SideRight)
	if s.IsEmpty() {
		t.Fatal("non-adjacent simple should NOT be empty")
	}
}

// block_is_empty (selection.rs:703).
func TestSelectionBlockIsEmpty(t *testing.T) {
	s := NewSelection(SelectionBlock, selPos(1, 0), SideRight)
	if !s.IsEmpty() {
		t.Fatal("same-cell block should be empty")
	}
	s.Update(selPos(1, 1), SideLeft)
	if !s.IsEmpty() {
		t.Fatal("+1 col R→L block should be empty")
	}
	s.Update(selPos(1, 1), SideRight)
	if s.IsEmpty() {
		t.Fatal("same-row +1 col R→R block should NOT be empty")
	}
	s.Update(selPos(0, 0), SideRight)
	if !s.IsEmpty() {
		t.Fatal("(1,0)R vs (0,0)R — same col + sides → empty")
	}
	s.Update(selPos(0, 1), SideLeft)
	if !s.IsEmpty() {
		t.Fatal("(0,1)L vs (0,0)R adjacent → empty")
	}
	s.Update(selPos(0, 1), SideRight)
	if s.IsEmpty() {
		t.Fatal("(0,1)R vs (0,0)R same col R→R → non-empty")
	}
}

// rotate_in_region_up (selection.rs:722).
func TestSelectionRotateInRegionUp(t *testing.T) {
	rows, cols := 10, 5
	s := NewSelection(SelectionSimple, selPos(7, 3), SideRight)
	s.Update(selPos(4, 1), SideRight)
	s = s.Rotate(selTerm(rows, cols).Grid(), 1, grid.Line(int32(rows-1)), 4)
	if s == nil {
		t.Fatal("rotate nil")
	}
	got := s.toRange(selTerm(rows, cols))
	if got == nil {
		t.Fatal("to_range nil")
	}
	wantStart, wantEnd := selPos(1, 0), selPos(3, 3)
	if got.IsBlock || got.Start != wantStart || got.End != wantEnd {
		t.Fatalf("got=%+v want {start=(1,0) end=(3,3)}", got)
	}
}

// rotate_in_region_down (selection.rs:746).
func TestSelectionRotateInRegionDown(t *testing.T) {
	rows, cols := 10, 5
	s := NewSelection(SelectionSimple, selPos(4, 3), SideRight)
	s.Update(selPos(1, 1), SideLeft)
	s = s.Rotate(selTerm(rows, cols).Grid(), 1, grid.Line(int32(rows-1)), -5)
	if s == nil {
		t.Fatal("rotate nil")
	}
	got := s.toRange(selTerm(rows, cols))
	if got == nil {
		t.Fatal("to_range nil")
	}
	wantStart := selPos(6, 1)
	wantEnd := grid.NewPos(8, selTerm(rows, cols).Grid().LastColumn())
	if got.IsBlock || got.Start != wantStart || got.End != wantEnd {
		t.Fatalf("got=%+v want {start=(6,1) end=(8,lastcol)}", got)
	}
}

// rotate_in_region_up_block (selection.rs:768).
func TestSelectionRotateInRegionUpBlock(t *testing.T) {
	rows, cols := 10, 5
	s := NewSelection(SelectionBlock, selPos(7, 3), SideRight)
	s.Update(selPos(4, 1), SideRight)
	s = s.Rotate(selTerm(rows, cols).Grid(), 1, grid.Line(int32(rows-1)), 4)
	if s == nil {
		t.Fatal("rotate nil")
	}
	got := s.toRange(selTerm(rows, cols))
	if got == nil {
		t.Fatal("to_range nil")
	}
	wantStart, wantEnd := selPos(1, 2), selPos(3, 3)
	if !got.IsBlock || got.Start != wantStart || got.End != wantEnd {
		t.Fatalf("got=%+v want {start=(1,2) end=(3,3) is_block}", got)
	}
}

// range_intersection (selection.rs:792).
func TestSelectionRangeIntersection(t *testing.T) {
	s := NewSelection(SelectionLines, selPos(3, 1), SideLeft)
	s.Update(selPos(6, 1), SideRight)
	if !s.IntersectsRange(rngIncl(3, 3)) {
		t.Error("intersects 3..=3  want true")
	}
	if !s.IntersectsRange(rngIncl(2, 4)) {
		t.Error("intersects 2..=4  want true")
	}
	if !s.IntersectsRange(rngIncl(2, 7)) {
		t.Error("intersects 2..=7  want true")
	}
	if !s.IntersectsRange(rngIncl(4, 5)) {
		t.Error("intersects 4..=5  want true")
	}
	if !s.IntersectsRange(rng(5, 8)) {
		t.Error("intersects 5..8  want true")
	}
	if s.IntersectsRange(rngIncl(7, 8)) {
		t.Error("intersects 7..=8  want false")
	}
}
