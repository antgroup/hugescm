package grid

import (
	"testing"
)

// Grid-level scroll + iterator tests (column-reflow tests live in the resize tests); occ assertions read Row.Occ() because a written-but-zero cell diverges from a content scan (LineLength).

func fillCol0(g *Grid, lines int) {
	for i := range lines {
		cellp := g.Row(Line(i)).Mut(Column(0))
		*cellp = cellp.WithChar(rune(i))
	}
}

// scroll up moves lines upward.
func TestGridScrollUp(t *testing.T) {
	g := New(10, 1, 0)
	fillCol0(g, 10)

	g.ScrollUp(Line(0), Line(10), 2)

	for l := range 8 {
		row := g.Row(Line(l))
		if got := row.At(Column(0)).Char(); got != rune(l+2) {
			t.Errorf("row %d col0 C=%q want %d", l, got, l+2)
		}
		if row.Occ() != 1 {
			t.Errorf("row %d occ=%d want 1", l, row.Occ())
		}
	}
	for l := 8; l < 10; l++ {
		row := g.Row(Line(l))
		if got := row.At(Column(0)).Char(); got != 0 {
			t.Errorf("row %d col0 C=%q want 0 (cleared)", l, got)
		}
		if row.Occ() != 0 {
			t.Errorf("row %d occ=%d want 0 (cleared)", l, row.Occ())
		}
	}
}

// scroll down moves lines downward.
func TestGridScrollDown(t *testing.T) {
	g := New(10, 1, 0)
	fillCol0(g, 10)

	g.ScrollDown(Line(0), Line(10), 2)

	// top 2 rows cleared (occ 0); rows 2..9 hold old values 0..7.
	for l := range 2 {
		row := g.Row(Line(l))
		if got := row.At(Column(0)).Char(); got != 0 {
			t.Errorf("row %d col0 C=%q want 0 (cleared)", l, got)
		}
		if row.Occ() != 0 {
			t.Errorf("row %d occ=%d want 0 (cleared)", l, row.Occ())
		}
	}
	for l := 2; l < 10; l++ {
		row := g.Row(Line(l))
		// row 2 holds old row 0 (value 0): written but zero → occ 1.
		if got := row.At(Column(0)).Char(); got != rune(l-2) {
			t.Errorf("row %d col0 C=%q want %d", l, got, l-2)
		}
		if row.Occ() != 1 {
			t.Errorf("row %d occ=%d want 1", l, row.Occ())
		}
	}
}

// scroll down with history present keeps the visible region's content-shift semantics.
func TestGridScrollDownWithHistory(t *testing.T) {
	g := New(10, 1, 1)
	g.increaseScrollLimit(1)
	fillCol0(g, 10)

	g.ScrollDown(Line(0), Line(10), 2)

	// Identical end-state to TestGridScrollDown.
	for l := range 2 {
		row := g.Row(Line(l))
		if got := row.At(Column(0)).Char(); got != 0 {
			t.Errorf("row %d col0 C=%q want 0 (cleared)", l, got)
		}
		if row.Occ() != 0 {
			t.Errorf("row %d occ=%d want 0 (cleared)", l, row.Occ())
		}
	}
	for l := 2; l < 10; l++ {
		row := g.Row(Line(l))
		if got := row.At(Column(0)).Char(); got != rune(l-2) {
			t.Errorf("row %d col0 C=%q want %d", l, got, l-2)
		}
		if row.Occ() != 1 {
			t.Errorf("row %d occ=%d want 1", l, row.Occ())
		}
	}
}

// indexed assert helper for the iterator test; nextOk guarantees ok, so this only checks the returned cell's value.
func assertIndexed(t *testing.T, want int, ic IndexedCell) {
	t.Helper()
	if ic.Cell.Char() != rune(want) {
		t.Fatalf("iterator Next() cell C=%q want %d", ic.Cell.Char(), want)
	}
}

// TestGridIter: Next returns the cell it advanced to, Pos returns the current position (basco exposes no current-cell accessor, so that assertion reads Grid.Cell(it.Pos())).
func TestGridIter(t *testing.T) {
	g := New(5, 5, 0)
	for i := range 5 {
		for j := range 5 {
			cellp := g.CellMut(NewPos(Line(i), Column(j)))
			*cellp = cellp.WithChar(rune(i*5 + j))
		}
	}

	it := g.IterFrom(NewPos(Line(0), Column(0)))

	if _, ok := it.Prev(); ok {
		t.Fatal("Prev() at top-left should return false, got a cell")
	}

	assertIndexed(t, 1, nextOk(t, it))
	if got := it.Pos(); got.Col != 1 || got.Row != 0 {
		t.Fatalf("after first Next, pos=%v want (row0,col1)", got)
	}

	assertIndexed(t, 2, nextOk(t, it))
	assertIndexed(t, 3, nextOk(t, it))
	assertIndexed(t, 4, nextOk(t, it))

	// Test line-wrapping: from (0,4) one more Next yields value 5 at (1,0).
	assertIndexed(t, 5, nextOk(t, it))
	if got := it.Pos(); got.Col != 0 || got.Row != 1 {
		t.Fatalf("after wrap Next, pos=%v want (row1,col0)", got)
	}

	// Prev retreats to (0,4) and returns value 4.
	ic, ok := it.Prev()
	if !ok || ic.Cell.Char() != 4 {
		t.Fatalf("Prev() got cell C=%q ok=%v want value 4", ic.Cell.Char(), ok)
	}
	if got := it.Pos(); got.Col != 4 || got.Row != 0 {
		t.Fatalf("after Prev, pos=%v want (row0,col4)", got)
	}

	// iter.square() reads the current iterator position.
	if got := g.Cell(it.Pos()).Char(); got != 4 {
		t.Fatalf("current cell C=%q want 4", got)
	}

	// An iterator built at the bottom-right corner ends the grid.
	final := g.IterFrom(NewPos(Line(4), Column(4)))
	if _, ok := final.Next(); ok {
		t.Fatal("Next() at bottom-right should return false")
	}
	ic, ok = final.Prev()
	if !ok || ic.Cell.Char() != 23 {
		t.Fatalf("final Prev() got cell C=%q ok=%v want value 23", ic.Cell.Char(), ok)
	}
}

func nextOk(t *testing.T, it *GridIterator) IndexedCell {
	t.Helper()
	ic, ok := it.Next()
	if !ok {
		t.Fatal("iterator Next() returned no cell; expected one")
	}
	return ic
}

// SetDisplayOffset clamps an absolute viewport offset to the scrollback range.
func TestGridSetDisplayOffset(t *testing.T) {
	g := New(4, 1, 10)
	for range 6 {
		g.ScrollUp(Line(0), Line(4), 1)
	}
	if got := g.HistorySize(); got != 6 {
		t.Fatalf("HistorySize=%d, want 6", got)
	}
	for _, tc := range []struct{ set, want int }{
		{-3, 0},
		{0, 0},
		{2, 2},
		{6, 6},
		{99, 6},
	} {
		g.SetDisplayOffset(tc.set)
		if got := g.DisplayOffset(); got != tc.want {
			t.Errorf("SetDisplayOffset(%d) = %d, want %d", tc.set, got, tc.want)
		}
	}
	// The delta path shares the same bounds.
	g.SetDisplayOffset(0)
	g.ScrollDisplayDelta(99)
	if got := g.DisplayOffset(); got != 6 {
		t.Fatalf("ScrollDisplayDelta overshoot = %d, want 6", got)
	}
	g.ScrollDisplayDelta(-99)
	if got := g.DisplayOffset(); got != 0 {
		t.Fatalf("ScrollDisplayDelta undershoot = %d, want 0", got)
	}
}
