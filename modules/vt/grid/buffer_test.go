package grid

import "testing"

// TestScrollCountTracksConsoleOrigins pins the opt-in counter: terminal-only grids skip the bookkeeping.
func TestScrollCountTracksConsoleOrigins(t *testing.T) {
	g := New(3, 6, 100)
	g.ScrollUp(0, Line(g.ScreenLines()), 2)
	if got := g.ScrollCount(); got != 0 {
		t.Fatalf("untracked scrollCount = %d, want 0", got)
	}
	g.TrackScrollOrigin()
	g.ScrollUp(0, Line(g.ScreenLines()), 3)
	if got := g.ScrollCount(); got != 3 {
		t.Fatalf("tracked scrollCount = %d, want 3", got)
	}
}

// TestBufferViewBelowPromotes pins the console buffer>viewport mapping: sparse below rows surface
// at the viewport bottom as the window scrolls, and buffer coordinates stay fixed.
func TestBufferViewBelowPromotes(t *testing.T) {
	g := New(3, 6, 100)
	v := g.Buffer(0, 8)
	v.WriteChars(0, 4, []rune("xy"), []uint8{1, 1})

	if c, ok := v.Cell(0, 4); !ok || c.Char() != 'x' {
		t.Fatalf("below cell = %q, %v; want x", c.Char(), ok)
	}

	g.ScrollUp(0, Line(g.ScreenLines()), 2)
	v = g.Buffer(2, 8)
	if c, ok := v.Cell(0, 4); !ok || c.Char() != 'x' {
		t.Fatalf("buffer row 4 after 2 scrolls = %q, %v; want x", c.Char(), ok)
	}
	if c := g.Row(Line(g.ScreenLines() - 1)).At(0); c.Char() != 'x' {
		t.Fatalf("promoted viewport bottom = %q, want x", c.Char())
	}
	if len(g.below) != 0 {
		t.Fatalf("promoted below row still stored: %d entries", len(g.below))
	}
}

// TestBufferViewHistoryWrite pins writes above the window: they land on history lines and stay
// addressable by buffer coordinates once the window reaches the buffer bottom.
func TestBufferViewHistoryWrite(t *testing.T) {
	g := New(3, 6, 100)
	for range 5 { // origin reaches the buffer bottom (8-3)
		g.ScrollUp(0, Line(g.ScreenLines()), 1)
	}
	v := g.Buffer(5, 8)
	v.WriteChars(0, 0, []rune("top"), []uint8{1, 1, 1})
	if c := g.Row(-5).At(0); c.Char() != 't' {
		t.Fatalf("history top row = %q, want t", c.Char())
	}
	if c, ok := v.Cell(0, 0); !ok || c.Char() != 't' {
		t.Fatalf("buffer row 0 = %q, %v; want t", c.Char(), ok)
	}
}

// TestBufferViewDropBelow pins buffer shrink: only the kept below rows survive, including their
// sparse right columns.
func TestBufferViewDropBelow(t *testing.T) {
	g := New(3, 6, 100)
	v := g.Buffer(0, 8)
	for y := 3; y < 8; y++ {
		v.FillChars(0, y, rune('a'+y), 1, 1)
	}
	v.BufferWidth(8).FillChars(6, 4, 'r', 1, 1)
	g.DropBelow(1)
	v = g.Buffer(0, 8)
	if c, ok := v.Cell(0, 3); !ok || c.Char() != 'd' {
		t.Fatalf("kept below row = %q, %v; want d", c.Char(), ok)
	}
	if _, ok := v.Cell(0, 4); ok {
		t.Fatal("dropped below row still readable")
	}
	if _, ok := v.BufferWidth(8).Cell(6, 4); ok {
		t.Fatal("dropped below row kept a sparse right cell")
	}
}

// TestBufferViewDropRightDemotesWideLead pins buffer width shrink across a wide pair: the spacer
// is dropped and the lead at the new edge becomes a narrow blank.
func TestBufferViewDropRightDemotesWideLead(t *testing.T) {
	g := New(2, 6, 100)
	v := g.Buffer(0, 2).BufferWidth(9)
	v.FillChars(7, 0, '世', 2, 1)
	g.DropRightFrom(8)
	if c, ok := v.Cell(7, 0); !ok || c.Wide() != WideNarrow || c.Char() == '世' {
		t.Fatalf("lead at the new edge = %q wide=%v ok=%v, want a narrow blank", c.Char(), c.Wide(), ok)
	}
	if _, ok := v.Cell(8, 0); ok {
		t.Fatal("dropped spacer still readable")
	}

	// A lead inside the viewport row is demoted there too.
	g = New(2, 6, 100)
	v = g.Buffer(0, 2).BufferWidth(7)
	v.FillChars(5, 0, '世', 2, 1)
	g.DropRightFrom(6)
	if c := g.Row(0).At(5); c.Wide() != WideNarrow || c.Char() == '世' {
		t.Fatalf("row lead after shrink = %q wide=%v, want a narrow blank", c.Char(), c.Wide())
	}
}

// TestBufferViewResizeColumns pins column surgery reaching sparse below rows.
func TestBufferViewResizeColumns(t *testing.T) {
	g := New(3, 6, 100)
	g.Buffer(0, 8).FillChars(0, 4, 'z', 1, 1)
	g.Resize(false, 3, 8, PromptRedrawOff)
	v := g.Buffer(0, 8)
	row := v.Row(4, false)
	if !row.Valid() || row.Len() != 8 {
		t.Fatalf("below row after resize = %v len, want 8", row)
	}
	if c, ok := v.Cell(0, 4); !ok || c.Char() != 'z' {
		t.Fatalf("below cell after resize = %q, %v; want z", c.Char(), ok)
	}
}

// TestBufferViewRightColumns pins buffer widths beyond the viewport: sparse cells read/write,
// survive moves into the viewport, and stay addressable when the window column boundary moves.
func TestBufferViewRightColumns(t *testing.T) {
	g := New(3, 6, 100)
	v := g.Buffer(0, 3).BufferWidth(9)
	v.WriteChars(7, 0, []rune("xy"), []uint8{1, 1})
	if c, ok := v.Cell(7, 0); !ok || c.Char() != 'x' {
		t.Fatalf("right cell = %q, %v; want x", c.Char(), ok)
	}
	v.FillChars(5, 1, 'q', 1, 3)
	for x := 5; x <= 7; x++ {
		if c, ok := v.Cell(x, 1); !ok || c.Char() != 'q' {
			t.Fatalf("cell(%d,1) = %q, %v; want q", x, c.Char(), ok)
		}
	}
	v.MoveRect(Rect{Left: 7, Top: 0, Right: 8, Bottom: 0}, Rect{Left: 0, Top: 0, Right: 1, Bottom: 0}, Rect{}, Cell(0))
	if c := g.Row(0).At(0); c.Char() != 'x' {
		t.Fatalf("viewport after move = %q, want x", c.Char())
	}

	g.Resize(false, 3, 5, PromptRedrawOff)
	if c, ok := g.Buffer(0, 3).BufferWidth(9).Cell(7, 0); !ok || c.Char() != 'x' {
		t.Fatalf("right cell after a window shrink = %q, %v; want x", c.Char(), ok)
	}
}

// TestBufferViewRightColumnsWindowGrow pins that a window grow moves parked columns back into
// their rows at the same buffer coordinates.
func TestBufferViewRightColumnsWindowGrow(t *testing.T) {
	g := New(3, 6, 100)
	v := g.Buffer(0, 3).BufferWidth(9)
	v.WriteChars(7, 0, []rune("xy"), []uint8{1, 1})

	g.Resize(false, 3, 8, PromptRedrawOff)
	if c := g.Row(0).At(7); c.Char() != 'x' {
		t.Fatalf("row col 7 after grow = %q, want x", c.Char())
	}
	if c, ok := g.Buffer(0, 3).BufferWidth(9).Cell(8, 0); !ok || c.Char() != 'y' {
		t.Fatalf("parked col 8 after grow = %q, %v; want y", c.Char(), ok)
	}

	g.Resize(false, 3, 9, PromptRedrawOff)
	if c := g.Row(0).At(8); c.Char() != 'y' {
		t.Fatalf("row col 8 after second grow = %q, want y", c.Char())
	}
	if len(g.right) != 0 {
		t.Fatalf("right store still holds %d cells", len(g.right))
	}
}

// TestRightColumnsFollowRegionScroll pins sparse right cells riding an in-window scroll up and
// down with their rows.
func TestRightColumnsFollowRegionScroll(t *testing.T) {
	g := New(4, 6, 0)
	for i, ch := range []rune{'a', 'b', 'c', 'd'} {
		g.Buffer(0, 4).BufferWidth(8).WriteChars(6, i, []rune{ch}, []uint8{1})
	}
	cell := func(y int) rune { c, _ := g.Buffer(0, 4).BufferWidth(8).Cell(6, y); return c.Char() }

	g.ScrollUpInPlace(0, 4, 1)
	for y, want := range map[int]rune{0: 'b', 1: 'c', 2: 'd'} {
		if got := cell(y); got != want {
			t.Fatalf("after scroll up, row %d = %q, want %q", y, got, want)
		}
	}
	if got := cell(3); got != 0 {
		t.Fatalf("scroll up left row 3 = %q, want blank", got)
	}

	g.ScrollDown(0, 4, 1)
	for y, want := range map[int]rune{1: 'b', 2: 'c', 3: 'd'} {
		if got := cell(y); got != want {
			t.Fatalf("after scroll down, row %d = %q, want %q", y, got, want)
		}
	}
	if got := cell(0); got != 0 {
		t.Fatalf("scroll down left row 0 = %q, want blank", got)
	}
}

// TestRightColumnsFollowArchiveRegionScroll pins the top-region archive scroll: archived rows
// move into history with their right cells, region cells shift, the freed tail drops, and fixed
// rows below the region stay put.
func TestRightColumnsFollowArchiveRegionScroll(t *testing.T) {
	g := New(4, 6, 4)
	v := g.Buffer(0, 4).BufferWidth(8)
	for i, ch := range []rune{'a', 'b', 'c', 'd'} {
		v.WriteChars(6, i, []rune{ch}, []uint8{1})
	}
	g.ScrollUp(0, Line(3), 1)

	if c, ok := g.right[rightKey{line: -1, col: 6}]; !ok || c.Char() != 'a' {
		t.Fatalf("archived right cell = %q, %v; want a at history line -1", c.Char(), ok)
	}
	cell := func(y int) rune { c, _ := g.Buffer(0, 4).BufferWidth(8).Cell(6, y); return c.Char() }
	for y, want := range map[int]rune{0: 'b', 1: 'c', 2: 0, 3: 'd'} {
		if got := cell(y); got != want {
			t.Fatalf("row %d after archive scroll = %q, want %q", y, got, want)
		}
	}
}

// TestBufferViewWidePairCrossesWindowBoundary pins a wide pair split by the window edge: both
// halves keep buffer coordinates through a shrink and reunite in the row after a grow.
func TestBufferViewWidePairCrossesWindowBoundary(t *testing.T) {
	g := New(2, 6, 100)
	v := g.Buffer(0, 2).BufferWidth(8)
	v.FillChars(5, 0, '世', 2, 1)
	if c := g.Row(0).At(5); c.Wide() != WideWide {
		t.Fatalf("lead at row col 5 = %v, want WideWide", c.Wide())
	}
	if c, ok := v.Cell(6, 0); !ok || c.Wide() != WideSpacer {
		t.Fatalf("parked spacer at col 6 = %v, %v", c.Wide(), ok)
	}

	g.Resize(false, 2, 8, PromptRedrawOff)
	if c := g.Row(0).At(6); c.Wide() != WideSpacer {
		t.Fatalf("spacer after grow = %v, want WideSpacer in the row", c.Wide())
	}

	g.Resize(false, 2, 5, PromptRedrawOff)
	v = g.Buffer(0, 2).BufferWidth(8)
	if c, ok := v.Cell(5, 0); !ok || c.Wide() != WideWide {
		t.Fatalf("lead after shrink = %v, %v; want WideWide", c.Wide(), ok)
	}
	if c, ok := v.Cell(6, 0); !ok || c.Wide() != WideSpacer {
		t.Fatalf("spacer after shrink = %v, %v; want WideSpacer", c.Wide(), ok)
	}
}

// TestOverflowParkSkipsMatchingFillTail pins non-reflow shrink skipping fill overflow that grow extends,
// while still parking non-fill and mismatched cells.
func TestOverflowParkSkipsMatchingFillTail(t *testing.T) {
	g := New(3, 6, 10)
	fill := BackgroundCell(NamedColorOf(1))
	other := BackgroundCell(NamedColorOf(2))
	r0 := g.Row(Line(0))
	r0.Put(Column(0), MakeCell('a', 0, 0, 0, WideNarrow))
	for c := 1; c < 6; c++ {
		r0.Put(Column(c), fill)
	}
	r1 := g.Row(Line(1))
	for c := 4; c < 6; c++ {
		r1.Put(Column(c), other)
	}
	r1.Put(Column(4), fill)
	r2 := g.Row(Line(2))
	r2.Put(Column(5), MakeCell('x', 0, 0, 0, WideNarrow))

	g.Resize(false, 3, 5, PromptRedrawOff)
	if len(g.right) != 2 {
		t.Fatalf("right store = %d entries, want 2 (only mismatched/content overflow)", len(g.right))
	}
	g.Resize(false, 3, 6, PromptRedrawOff)
	if len(g.right) != 0 {
		t.Fatalf("right store after grow = %d entries, want 0", len(g.right))
	}
	if got := g.Row(Line(0)).At(Column(5)); got != fill {
		t.Fatalf("row0 fill restore = %+v, want fill", got)
	}
	if got := g.Row(Line(1)).At(Column(5)); got != other {
		t.Fatalf("row1 overflow restore = %+v, want other fill", got)
	}
	if got := g.Row(Line(2)).At(Column(5)); got != MakeCell('x', 0, 0, 0, WideNarrow) {
		t.Fatalf("row2 overflow restore = %+v, want x", got)
	}
}

// TestOverflowParkKeepsZeroGapsBehindFill pins exact non-reflow restore when zeros sit behind a filled boundary.
func TestOverflowParkKeepsZeroGapsBehindFill(t *testing.T) {
	g := New(2, 8, 10)
	fill := BackgroundCell(NamedColorOf(1))
	row := g.Row(Line(0))
	row.Put(Column(0), MakeCell('a', 0, 0, 0, WideNarrow))
	for c := 1; c < 4; c++ {
		row.Put(Column(c), fill)
	}
	row.Put(Column(7), fill)
	g.Resize(false, 2, 4, PromptRedrawOff)
	if len(g.right) != 3 {
		t.Fatalf("right store = %d entries, want 3 (zero gaps parked, matching fill recreated)", len(g.right))
	}
	g.Resize(false, 2, 8, PromptRedrawOff)
	for c := 4; c < 7; c++ {
		if got := g.Row(Line(0)).At(Column(c)); got != 0 {
			t.Fatalf("row0 col %d = %+v, want zero", c, got)
		}
	}
	if got := g.Row(Line(0)).At(Column(7)); got != fill {
		t.Fatalf("row0 col 7 = %+v, want fill", got)
	}
}

// TestWriteCharsShortWidths pins the defensive width guard: a widths slice shorter than chars must not panic; missing entries narrow.
func TestWriteCharsShortWidths(t *testing.T) {
	g := New(2, 4, 0)
	if n := g.WriteChars(0, 0, []rune{'a', 'b'}, nil); n != 2 {
		t.Fatalf("grid write n=%d, want 2", n)
	}
	if c := g.Row(0).At(0); c.Char() != 'a' || c.Wide() != WideNarrow {
		t.Fatalf("grid cell 0 = %+v", c)
	}
	g2 := New(2, 4, 0)
	v := g2.Buffer(0, 2).BufferWidth(4)
	if _, n := v.WriteChars(0, 0, []rune{'a', '中'}, []uint8{1}); n != 2 {
		t.Fatalf("buffer write n=%d, want 2", n)
	}
	if c := g2.Row(0).At(1); c.Char() != '中' || c.Wide() != WideNarrow {
		t.Fatalf("buffer cell 1 = %+v (missing width must narrow)", c)
	}
}
