package grid

import "testing"

// Storage ring tests over the concrete Cell (filledRow stands in for a fully filled row); the should_panic debug_assert test is omitted — Go deliberately drops that invariant from the hot-path computeIndex.

func filledRow(content rune) RowBuf {
	r := NewRow(1)
	cell := r.Mut(Column(0))
	*cell = cell.WithChar(content)
	return r
}

func rowCellsEqual(a, b []Cell) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func storageCellsEqual(s *Storage, want []RowBuf) bool {
	if len(s.rows) != len(want) {
		return false
	}
	for i := range want {
		if !rowCellsEqual(s.rowAtPhysical(i).All(), want[i].Cells) {
			return false
		}
	}
	return true
}

func testStorage(rows []RowBuf, zero uint, visibleLines, length int) *Storage {
	width := 1
	if len(rows) > 0 {
		width = max(width, len(rows[0].Cells))
	}
	s := NewStorage(0, width)
	s.ReplaceInner(rows)
	s.bottom = zero
	s.visibleLines = visibleLines
	s.lines = length
	return s
}

func TestStorageNewStorage(t *testing.T) {
	s := NewStorage(3, 1)
	if len(s.rows) != 3 || s.lines != 3 || s.bottom != 0 || s.visibleLines != 3 {
		t.Fatalf("inner=%d len=%d zero=%d vis=%d want 3/3/0/3",
			len(s.rows), s.lines, s.bottom, s.visibleLines)
	}
	if got := s.rowAtPhysical(0).Len(); got != 1 {
		t.Fatalf("row width=%d want 1", got)
	}
}

func TestStorageIndexing(t *testing.T) {
	s := NewStorage(3, 1)
	s.setRowFromBuf(Line(0), filledRow('0'))
	s.setRowFromBuf(Line(1), filledRow('1'))
	s.setRowFromBuf(Line(2), filledRow('2'))
	s.bottom += 1
	if got := s.Row(Line(0)); !rowCellsEqual(got.All(), filledRow('2').Cells) {
		t.Errorf("Line(0)=%v want '2'", got.All())
	}
	if got := s.Row(Line(1)); !rowCellsEqual(got.All(), filledRow('0').Cells) {
		t.Errorf("Line(1)=%v want '0'", got.All())
	}
	if got := s.Row(Line(2)); !rowCellsEqual(got.All(), filledRow('1').Cells) {
		t.Errorf("Line(2)=%v want '1'", got.All())
	}
}

func TestStorageRotate(t *testing.T) {
	s := NewStorage(3, 1)
	s.Rotate(2)
	if s.bottom != 2 {
		t.Fatalf("zero=%d want 2", s.bottom)
	}
	s.ShrinkLines(2)
	if s.lines != 1 || len(s.rows) != 3 || s.bottom != 2 {
		t.Fatalf("after shrink: len=%d inner=%d zero=%d want 1/3/2", s.lines, len(s.rows), s.bottom)
	}
}

func TestStorageGrowShrinkAroundZero(t *testing.T) {
	four := []RowBuf{filledRow('0'), filledRow('1'), filledRow('-'), filledRow(0)}
	cases := []struct {
		name   string
		s      *Storage
		grow   int
		shrink int
		want   *Storage
	}{
		{"grow_after_zero", testStorage([]RowBuf{filledRow('0'), filledRow('1'), filledRow('-')}, 0, 3, 3), 4, 0,
			testStorage(four, 0, 4, 4)},
		{"grow_before_zero", testStorage([]RowBuf{filledRow('-'), filledRow('0'), filledRow('1')}, 1, 3, 3), 4, 0,
			testStorage(four, 0, 4, 4)},
		{"shrink_before_zero", testStorage([]RowBuf{filledRow('2'), filledRow('0'), filledRow('1')}, 1, 3, 3), 0, 2,
			testStorage([]RowBuf{filledRow('2'), filledRow('0'), filledRow('1')}, 1, 2, 2)},
		{"shrink_after_zero", testStorage([]RowBuf{filledRow('0'), filledRow('1'), filledRow('2')}, 0, 3, 3), 0, 2,
			testStorage([]RowBuf{filledRow('0'), filledRow('1'), filledRow('2')}, 0, 2, 2)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.grow != 0 {
				tc.s.GrowVisibleLines(tc.grow)
			}
			if tc.shrink != 0 {
				tc.s.ShrinkVisibleLines(tc.shrink)
			}
			if tc.s.visibleLines != tc.want.visibleLines || tc.s.bottom != tc.want.bottom || tc.s.lines != tc.want.lines ||
				!storageCellsEqual(tc.s, tc.want.sliceInner()) {
				t.Fatalf("vis=%d zero=%d len=%d inner=%d want %d/%d/%d/%d", tc.s.visibleLines, tc.s.bottom, tc.s.lines, len(tc.s.rows), tc.want.visibleLines, tc.want.bottom, tc.want.lines, len(tc.want.rows))
			}
		})
	}
}

func (s *Storage) sliceInner() []RowBuf {
	rows := make([]RowBuf, len(s.rows))
	for i := range s.rows {
		rows[i] = RowBuf{Cells: append([]Cell(nil), s.rowAtPhysical(i).All()...)}
	}
	return rows
}

func TestStorageShrinkBeforeAndAfterZero(t *testing.T) {
	inner := []RowBuf{filledRow('4'), filledRow('5'), filledRow('0'), filledRow('1'), filledRow('2'), filledRow('3')}
	s := testStorage(inner, 2, 6, 6)
	s.ShrinkVisibleLines(2)
	if s.visibleLines != 2 || s.bottom != 2 || s.lines != 2 || !storageCellsEqual(s, inner) {
		t.Fatalf("shrink_before_and_after: vis=%d zero=%d len=%d want 2/2/2", s.visibleLines, s.bottom, s.lines)
	}
}

func TestStorageTruncateInvisibleLines(t *testing.T) {
	s := testStorage([]RowBuf{filledRow('4'), filledRow('5'), filledRow('0'), filledRow('1'), filledRow('2'), filledRow('3')}, 2, 1, 2)
	s.Truncate()
	exp := testStorage([]RowBuf{filledRow('0'), filledRow('1')}, 0, 1, 2)
	if s.visibleLines != exp.visibleLines || s.bottom != exp.bottom || s.lines != exp.lines ||
		!storageCellsEqual(s, exp.sliceInner()) {
		t.Fatalf("truncate_invisible: vis=%d zero=%d len=%d inner=%d want %d/%d/%d/%d",
			s.visibleLines, s.bottom, s.lines, len(s.rows), exp.visibleLines, exp.bottom, exp.lines, len(exp.rows))
	}
}

func TestStorageTruncateInvisibleLinesBeginning(t *testing.T) {
	s := testStorage([]RowBuf{filledRow('1'), filledRow('2'), filledRow('0')}, 2, 1, 2)
	s.Truncate()
	exp := testStorage([]RowBuf{filledRow('0'), filledRow('1')}, 0, 1, 2)
	if s.visibleLines != exp.visibleLines || s.bottom != exp.bottom || s.lines != exp.lines ||
		!storageCellsEqual(s, exp.sliceInner()) {
		t.Fatalf("truncate_beginning: vis=%d zero=%d len=%d inner=%d want %d/%d/%d/%d",
			s.visibleLines, s.bottom, s.lines, len(s.rows), exp.visibleLines, exp.bottom, exp.lines, len(exp.rows))
	}
}

// Truncate must clear dropped headers so the backing array does not keep their page locations alive.
func TestStorageTruncateClearsDroppedRows(t *testing.T) {
	s := testStorage([]RowBuf{filledRow('0'), filledRow('1'), filledRow('2'), filledRow('3')}, 0, 1, 2)
	s.Truncate()
	backing := s.rows[:cap(s.rows)]
	if len(backing) <= s.lines {
		t.Fatalf("truncate reallocated; cannot observe dropped slots (cap=%d len=%d)", cap(s.rows), s.lines)
	}
	for i := s.lines; i < len(backing); i++ {
		if backing[i].loc() != noRowLoc {
			t.Fatalf("dropped row %d still holds loc %#x", i, backing[i].loc())
		}
	}
}

func TestStorageShrinkThenGrow(t *testing.T) {
	inner := []RowBuf{filledRow('4'), filledRow('5'), filledRow('0'), filledRow('1'), filledRow('2'), filledRow('3')}
	s := testStorage(inner, 2, 0, 6)
	s.ShrinkLines(3)
	if s.lines != 3 || s.bottom != 2 {
		t.Fatalf("after shrink: len=%d zero=%d want 3/2", s.lines, s.bottom)
	}
	s.Initialize(1, 1)
	// Previously-freed rows are reused: inner content unchanged, len grows.
	if s.lines != 4 || s.bottom != 2 || !storageCellsEqual(s, inner) {
		t.Fatalf("after grow: len=%d zero=%d inner=%d want len=4 zero=2 inner unchanged", s.lines, s.bottom, len(s.rows))
	}
}

func TestStorageInitialize(t *testing.T) {
	inner := []RowBuf{filledRow('4'), filledRow('5'), filledRow('0'), filledRow('1'), filledRow('2'), filledRow('3')}
	s := testStorage(inner, 2, 0, 6)
	s.Initialize(3, 1)
	// rezero rotates [4,5,0,1,2,3] → [0,1,2,3,4,5]; refillTo appends maxCacheSize blank rows and len grows by the requested lines (not the over-allocation).
	if s.lines != 9 || s.bottom != 0 {
		t.Fatalf("after initialize: len=%d zero=%d want 9/0", s.lines, s.bottom)
	}
	if len(s.rows) != 6+maxCacheSize {
		t.Fatalf("inner len=%d want %d (realloc headroom)", len(s.rows), 6+maxCacheSize)
	}
	expectHead := []RowBuf{filledRow('0'), filledRow('1'), filledRow('2'), filledRow('3'), filledRow('4'), filledRow('5')}
	if !storageCellsEqual(&Storage{rows: s.rows[:6], pages: s.pages}, expectHead) {
		t.Fatalf("reordered head differs from %v", expectHead)
	}
}

func TestStorageInitializeWithCell(t *testing.T) {
	// Only len/visibleLines/zero are asserted (not inner — the over-allocation appends blanks the test deliberately doesn't pin).
	s := testStorage([]RowBuf{{}, {}, {}, {}, {}, {}}, 2, 25, 6)
	s.Initialize(5, 1)
	if s.lines != 11 {
		t.Fatalf("len=%d want 11", s.lines)
	}
	if s.visibleLines != 25 {
		t.Fatalf("visibleLines=%d want 25", s.visibleLines)
	}
	if s.bottom != 0 {
		t.Fatalf("zero=%d want 0", s.bottom)
	}
}

func TestStorageRotateWrapZero(t *testing.T) {
	s := testStorage([]RowBuf{filledRow('-'), filledRow('-'), filledRow('-')}, 2, 0, 3)
	s.Rotate(2)
	if s.bottom >= uint(len(s.rows)) {
		t.Fatalf("zero=%d not < inner.lines=%d", s.bottom, len(s.rows))
	}
}

// TestNewRowsNeighbourIsolation pins the page slot cap: appending to one row's slice reallocates instead of writing into the next slot.
func TestNewRowsNeighbourIsolation(t *testing.T) {
	var p cellPages
	p.init(2)
	p.reserve(2)
	a := p.allocBlank()
	b := p.allocBlank()
	cells := p.cells(a)
	if cap(cells) != 2 {
		t.Fatalf("slot cap=%d want 2", cap(cells))
	}
	_ = append(cells, 1)
	p.cells(a)[0] = 7
	if got := p.cells(b); got[0] != 0 || got[1] != 0 {
		t.Fatalf("write spilled into the neighbour: %v", got)
	}
}

func TestStorageSwapAndSideMeta(t *testing.T) {
	s := NewStorage(2, 4)
	r0 := filledRow('0')
	r0.SetLineFlags(LineWrapped)
	r0.SetCommandExitCode(7)
	s.setRowFromBuf(Line(0), r0)
	s.setRowFromBuf(Line(1), filledRow('1'))
	s.Swap(Line(0), Line(1))
	if got := s.Row(Line(0)); got.Len() != 4 || got.At(0).Char() != '1' {
		t.Fatalf("line 0 cells after swap = %v len=%d", got.All(), got.Len())
	}
	if e := s.rowExtras.get(s.Row(Line(0)).loc()); e.lineFlags != 0 || e.exitCode != 0 {
		t.Fatalf("line 0 meta after swap = %+v", e)
	}
	r1 := s.Row(Line(1))
	if r1.Len() != 4 || r1.At(0).Char() != '0' {
		t.Fatalf("line 1 cells after swap = %v len=%d", r1.All(), r1.Len())
	}
	if e := s.rowExtras.get(r1.loc()); e.lineFlags != LineWrapped || e.exitCode != 7 {
		t.Fatalf("line 1 meta after swap = %+v", e)
	}
	s.resetLine(Line(1), 0)
	if e := s.rowExtras.get(s.Row(Line(1)).loc()); e != (rowExtra{}) {
		t.Fatalf("reset left side meta %+v", e)
	}
	if !s.Row(Line(1)).Blank() {
		t.Fatal("resetLine did not blank the row")
	}
}

func TestStorageTakeAllReplaceRoundTrip(t *testing.T) {
	s := NewStorage(3, 4)
	r := filledRow('z')
	r.SetLineFlags(LineMarked)
	r.SetCommandExitCode(-5)
	s.setRowFromBuf(Line(1), r)
	rows := s.TakeAll()
	if len(rows) != 3 {
		t.Fatalf("TakeAll len=%d want 3", len(rows))
	}
	found := false
	for i := range rows {
		if rows[i].Cells[0] == MakeCell('z', 0, 0, 0, WideNarrow) {
			found = true
			if rows[i].LineFlags() != LineMarked || rows[i].CommandExitCode() != -5 {
				t.Fatalf("TakeAll lost side meta: %+v flags=%v exit=%d", rows[i], rows[i].LineFlags(), rows[i].CommandExitCode())
			}
		}
	}
	if !found {
		t.Fatal("TakeAll lost row content")
	}
	s.ReplaceInner(rows)
	got := 0
	for line := range Line(3) {
		if s.Row(line).At(0).Char() == 'z' {
			got++
			e := s.rowExtras.get(s.Row(line).loc())
			if e.lineFlags != LineMarked || e.exitCode != -5 {
				t.Fatalf("ReplaceInner lost side meta: %+v", e)
			}
		}
	}
	if got != 1 {
		t.Fatalf("round trip row count=%d want 1", got)
	}
}

// TestPagesTrimEmptyTail pins memory release: truncating the scrollback drops fully empty trailing pages and keeps active slots intact.
func TestPagesTrimEmptyTail(t *testing.T) {
	s := NewStorage(2, 4)
	s.Initialize(3000, 4)
	if len(s.pages.pages) < 2 {
		t.Fatalf("setup: pages=%d want >=2", len(s.pages.pages))
	}
	s.ShrinkLines(3000)
	if s.Len() != 2 {
		t.Fatalf("len=%d want 2", s.Len())
	}
	if len(s.pages.pages) != 1 {
		t.Fatalf("empty trailing pages retained: pages=%d want 1", len(s.pages.pages))
	}
	backing := s.pages.pages[:cap(s.pages.pages)]
	for i := range backing {
		if i >= 1 && (backing[i].cells != nil || backing[i].slots != 0 || backing[i].free != nil) {
			t.Fatalf("dropped page %d still referenced from backing: %+v", i, backing[i])
		}
	}
	for i := range 2 {
		if got := s.Row(Line(i)); got.Len() != 4 || !got.Blank() {
			t.Fatalf("row %d broken after trim: len=%d blank=%v", i, got.Len(), got.Blank())
		}
	}
}

// TestPagesDynamicGrowBatchesSlots pins the alloc fallback: one dynamic row reserves a batch page instead of a 1-slot page.
func TestPagesDynamicGrowBatchesSlots(t *testing.T) {
	var p cellPages
	p.init(4)
	if cells := p.allocBlank(); cells == noRowLoc {
		t.Fatal("alloc failed")
	}
	if len(p.pages) != 1 || p.pages[0].slots != pageGrowSlots {
		t.Fatalf("pages=%d slots=%d want 1/%d", len(p.pages), p.pages[0].slots, pageGrowSlots)
	}
	if got := p.cells(0); len(got) != 4 || got[0] != 0 {
		t.Fatalf("slot cells = %v", got)
	}
}

// TestReflowTakeAdoptReusesSlots pins the zero-copy reflow path: unchanged slots adopt in place, dropped slots free.
func TestReflowTakeAdoptReusesSlots(t *testing.T) {
	s := NewStorage(2, 4)
	r0 := NewRow(4)
	r0.Put(Column(0), MakeCell('a', 0, 0, 0, WideNarrow))
	r0.Put(Column(3), MakeCell('b', 0, 0, 0, WideNarrow))
	r0.SetLineFlags(LineMarked)
	r0.SetCommandExitCode(9)
	s.setRowFromBuf(Line(0), r0)
	r1 := NewRow(4)
	r1.Put(Column(0), MakeCell('c', 0, 0, 0, WideNarrow))
	s.setRowFromBuf(Line(1), r1)
	firstLoc, secondLoc := s.Row(Line(0)).loc(), s.Row(Line(1)).loc()

	s.prepareReflow(8)
	rows := s.takeAllReflow()
	if len(rows) != 2 || cap(rows[1].Cells) != s.pages.stride {
		t.Fatalf("takeAllReflow rows=%d cap=%d stride=%d", len(rows), cap(rows[1].Cells), s.pages.stride)
	}
	row0 := rows[1] // physical tail row maps to Line(0)
	row0.Grow(8)
	row0.Cells[4] = MakeCell('x', 0, 0, 0, WideNarrow)
	s.replaceReflow([]RowBuf{row0})
	s.visibleLines = 1

	if got := s.Row(Line(0)).loc(); got != firstLoc {
		t.Fatalf("adopted slot = %d, want %d", got, firstLoc)
	}
	row := s.Row(Line(0))
	if got := string(row.At(4).Char()); got != "x" {
		t.Fatalf("grown cell = %q, want x", got)
	}
	if e := s.rowExtras.get(firstLoc); e.lineFlags != LineMarked || e.exitCode != 9 {
		t.Fatalf("side metadata lost: %+v", e)
	}
	live := 0
	for i := range s.pages.pages {
		live += s.pages.pages[i].live
	}
	if live != 1 {
		t.Fatalf("live slots = %d, want 1 (dropped %d must be freed)", live, secondLoc)
	}
}

// TestReflowNormalizesSpareHeadroom pins spare rows surviving a column reflow as cleared blank slots.
func TestReflowNormalizesSpareHeadroom(t *testing.T) {
	s := NewStorage(2, 4)
	s.Initialize(1, 4)
	if len(s.rows) <= s.lines+1 {
		t.Fatalf("setup: rows=%d lines=%d", len(s.rows), s.lines)
	}
	loc := s.pages.allocCells([]Cell{mkCell('x'), mkCell('y'), mkCell('z'), mkCell('w')})
	s.rows[s.lines] = newBlankHeader(loc)
	s.rows[s.lines].setOcc(4)
	s.prepareReflow(2)
	rows := s.takeAllReflow()
	for i := range rows {
		rows[i].TruncateColumns(2)
	}
	s.replaceReflow(rows)
	if len(s.rows) <= s.lines {
		t.Fatalf("spare headroom lost: rows=%d lines=%d", len(s.rows), s.lines)
	}
	hdr := s.rows[s.lines]
	spareLoc := hdr.loc()
	if spareLoc == noRowLoc || !hdr.Blank() {
		t.Fatalf("spare header not normalized: loc=%d blank=%v", spareLoc, hdr.Blank())
	}
	for i, c := range s.pages.cells(spareLoc) {
		if c != 0 {
			t.Fatalf("spare slot cell %d = %+v, want zero", i, c)
		}
	}
}
