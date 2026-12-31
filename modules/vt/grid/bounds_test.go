package grid

import (
	"math"
	"testing"
)

// TestGridOutOfRangeLinesFailClosed pins the storage bounds guard: stray logical lines return invalid rows / zero cells instead of indexing outside the ring.
func TestGridOutOfRangeLinesFailClosed(t *testing.T) {
	g := New(3, 4, 10)
	for _, l := range []Line{-1, 3, 4, math.MaxInt32, math.MinInt32} {
		if row := g.Row(l); row.Valid() {
			t.Fatalf("Row(%d) valid, want invalid", l)
		}
		if dirty, n := g.TakeRowDirty(l); dirty || n != 0 {
			t.Fatalf("TakeRowDirty(%d) = %v,%d, want false,0", l, dirty, n)
		}
		if c := g.Cell(NewPos(l, 0)); c != 0 {
			t.Fatalf("Cell(%d,0) = %#x, want 0", l, c)
		}
	}
	if c := g.Cell(NewPos(0, Column(99))); c != 0 {
		t.Fatalf("Cell(0,99) = %#x, want 0", c)
	}

	g.ScrollUp(0, Line(3), 1)
	if row := g.Row(-1); !row.Valid() || row.Len() != 4 {
		t.Fatalf("valid history Row(-1) = valid %v len %d", row.Valid(), row.Len())
	}
	if row := g.Row(-2); row.Valid() {
		t.Fatal("Row(-2) beyond history valid")
	}
}

// TestGridRowMutationBoundsFailClosed pins row mutator guards: invalid views and ranges are no-ops/nil instead of panicking or corrupting metadata.
func TestGridRowMutationBoundsFailClosed(t *testing.T) {
	var zero RowRef
	if zero.Mut(0) != nil || zero.Range(0, 0) != nil || zero.MutRange(0, 0) != nil || zero.MutAll() != nil {
		t.Fatal("zero RowRef mutation returned a slice/pointer")
	}
	zero.Put(0, 1)
	zero.ClearTail(0)

	g := New(3, 4, 10)
	row := g.Row(0)
	if row.Mut(-1) != nil || row.Mut(4) != nil || row.Mut(1<<30) != nil {
		t.Fatal("out-of-range Mut returned a pointer")
	}
	row.Put(-1, 1)
	row.Put(4, 1)
	row.Put(1<<30, 1)
	if got := row.Range(3, 1); got != nil {
		t.Fatalf("Range(3,1) = %v, want nil", got)
	}
	if got := row.Range(-1, 2); got != nil {
		t.Fatalf("Range(-1,2) = %v, want nil", got)
	}
	if got := row.MutRange(3, 1); got != nil {
		t.Fatalf("MutRange(3,1) = %v, want nil", got)
	}
	if got := row.MutRange(0, 5); got != nil {
		t.Fatalf("MutRange(0,5) = %v, want nil", got)
	}
	row.ClearTail(-1)
	row.ClearTail(5)
	if g.CellMut(NewPos(Line(-1), Column(99))) != nil {
		t.Fatal("CellMut invalid returned non-nil")
	}
	g.SetCursorPos(NewPos(Line(-1), Column(99)))
	if g.CursorCell() != nil {
		t.Fatal("CursorCell invalid returned non-nil")
	}
	g.NoteExtras(Line(99))
	if g.RegionIsDefBlank(Line(-1), Line(2)) || g.RegionIsDefBlank(Line(2), Line(1)) {
		t.Fatal("invalid RegionIsDefBlank reported true")
	}

	var rb RowBuf
	if rb.At(0) != 0 || rb.Range(0, 1) != nil {
		t.Fatal("zero RowBuf bounds not fail-closed")
	}
}

// TestGridScrollBoundsClamped pins scroll validation: invalid regions/positions no-op and huge counts terminate without indexing outside the viewport.
func TestGridScrollBoundsClamped(t *testing.T) {
	g := New(4, 4, 10)
	gen := g.RowMoveGen()
	g.ScrollUp(Line(-1), Line(2), 1)
	g.ScrollUp(Line(0), Line(5), 1)
	g.ScrollUp(Line(2), Line(2), 1)
	g.ScrollUp(Line(0), Line(4), 0)
	g.ScrollDown(Line(-1), Line(2), 1)
	g.ScrollDown(Line(0), Line(5), 1)
	g.ScrollUpInPlace(Line(3), Line(1), 1)
	if g.RowMoveGen() != gen {
		t.Fatal("invalid scroll changed RowMoveGen")
	}
	g.ScrollUp(Line(0), Line(4), math.MaxInt)
	g.ScrollDown(Line(0), Line(4), math.MaxInt)
	g.ScrollUpInPlace(Line(0), Line(4), math.MaxInt)
	g.ScrollDown(Line(0), Line(4), -1)
	g.ScrollUp(Line(0), Line(4), -1)

	g.ScrollDisplayDelta(math.MaxInt)
	if got := g.DisplayOffset(); got != g.HistorySize() {
		t.Fatalf("MaxInt scroll offset=%d want %d", got, g.HistorySize())
	}
	g.ScrollDisplayDelta(math.MinInt)
	if got := g.DisplayOffset(); got != 0 {
		t.Fatalf("MinInt scroll offset=%d want 0", got)
	}
	g.UpdateHistory(-5)
	if g.MaxScrollLimit() != 0 {
		t.Fatalf("negative UpdateHistory cap=%d want 0", g.MaxScrollLimit())
	}
}

// TestStorageBoundsGuards pins storage mutator normalization: rotate normalization, non-negative shrinkage, and bounded dirty/reset loops.
func TestStorageBoundsGuards(t *testing.T) {
	s := NewStorage(3, 4)
	s.Rotate(math.MaxInt)
	s.Rotate(math.MinInt)
	s.RotateDown(-1)
	if int(s.bottom) >= len(s.rows) {
		t.Fatalf("rotate bottom=%d rows=%d", s.bottom, len(s.rows))
	}
	s.ShrinkLines(math.MaxInt)
	if s.Len() != 0 || s.VisibleLines() != 3 {
		t.Fatalf("over-shrink len=%d visible=%d", s.Len(), s.VisibleLines())
	}
	s.ShrinkLines(-5)
	s.MarkLinesDirty(0, math.MaxInt)
	s.ResetBottomRows(math.MaxInt, 0)
	s2 := NewStorage(3, 4)
	s2.ShrinkVisibleLines(-2)
	if s2.VisibleLines() != 0 {
		t.Fatalf("negative ShrinkVisibleLines visible=%d", s2.VisibleLines())
	}
	s2.GrowVisibleLines(-1)
	if s2.VisibleLines() != 0 {
		t.Fatalf("GrowVisibleLines accepted negative target: %d", s2.VisibleLines())
	}
}
