package grid

import "testing"

// Storage ring tests over the concrete Cell (filledRow stands in for a fully filled row); the should_panic debug_assert test is omitted — Go deliberately drops that invariant from the hot-path computeIndex.

func filledRow(content rune) Row {
	r := NewRow(1)
	cell := r.Mut(Column(0))
	*cell = cell.WithChar(content)
	return r
}

func rowInnerEqual(a, b Row) bool {
	if len(a.Inner) != len(b.Inner) {
		return false
	}
	for i := range a.Inner {
		if a.Inner[i] != b.Inner[i] {
			return false
		}
	}
	return true
}

// rowsInnerEqual compares two ring slices by row content (occ/dirty ignored).
func rowsInnerEqual(a, b []Row) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !rowInnerEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

func TestStorageWithCapacity(t *testing.T) {
	s := WithCapacity(3, 1)
	if len(s.inner) != 3 || s.len != 3 || s.zero != 0 || s.visibleLines != 3 {
		t.Fatalf("inner=%d len=%d zero=%d vis=%d want 3/3/0/3",
			len(s.inner), s.len, s.zero, s.visibleLines)
	}
}

func TestStorageIndexing(t *testing.T) {
	s := WithCapacity(3, 1)
	*s.Row(Line(0)) = filledRow('0')
	*s.Row(Line(1)) = filledRow('1')
	*s.Row(Line(2)) = filledRow('2')
	s.zero += 1
	if got := s.Row(Line(0)); !rowInnerEqual(*got, filledRow('2')) {
		t.Errorf("Line(0)=%+v want '2'", got.Inner)
	}
	if got := s.Row(Line(1)); !rowInnerEqual(*got, filledRow('0')) {
		t.Errorf("Line(1)=%+v want '0'", got.Inner)
	}
	if got := s.Row(Line(2)); !rowInnerEqual(*got, filledRow('1')) {
		t.Errorf("Line(2)=%+v want '1'", got.Inner)
	}
}

func TestStorageRotate(t *testing.T) {
	s := WithCapacity(3, 1)
	s.Rotate(2)
	if s.zero != 2 {
		t.Fatalf("zero=%d want 2", s.zero)
	}
	s.ShrinkLines(2)
	if s.len != 1 || len(s.inner) != 3 || s.zero != 2 {
		t.Fatalf("after shrink: len=%d inner=%d zero=%d want 1/3/2", s.len, len(s.inner), s.zero)
	}
}

func TestStorageGrowShrinkAroundZero(t *testing.T) {
	four := []Row{filledRow('0'), filledRow('1'), filledRow('-'), filledRow(0)}
	cases := []struct {
		name   string
		s      *Storage
		grow   int
		shrink int
		want   *Storage
	}{
		{"grow_after_zero", &Storage{inner: []Row{filledRow('0'), filledRow('1'), filledRow('-')}, zero: 0, visibleLines: 3, len: 3}, 4, 0,
			&Storage{inner: four, zero: 0, visibleLines: 4, len: 4}},
		{"grow_before_zero", &Storage{inner: []Row{filledRow('-'), filledRow('0'), filledRow('1')}, zero: 1, visibleLines: 3, len: 3}, 4, 0,
			&Storage{inner: four, zero: 0, visibleLines: 4, len: 4}},
		{"shrink_before_zero", &Storage{inner: []Row{filledRow('2'), filledRow('0'), filledRow('1')}, zero: 1, visibleLines: 3, len: 3}, 0, 2,
			&Storage{inner: []Row{filledRow('2'), filledRow('0'), filledRow('1')}, zero: 1, visibleLines: 2, len: 2}},
		{"shrink_after_zero", &Storage{inner: []Row{filledRow('0'), filledRow('1'), filledRow('2')}, zero: 0, visibleLines: 3, len: 3}, 0, 2,
			&Storage{inner: []Row{filledRow('0'), filledRow('1'), filledRow('2')}, zero: 0, visibleLines: 2, len: 2}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.grow != 0 {
				tc.s.GrowVisibleLines(tc.grow)
			}
			if tc.shrink != 0 {
				tc.s.ShrinkVisibleLines(tc.shrink)
			}
			if tc.s.visibleLines != tc.want.visibleLines || tc.s.zero != tc.want.zero || tc.s.len != tc.want.len ||
				!rowsInnerEqual(tc.s.inner, tc.want.inner) {
				t.Fatalf("vis=%d zero=%d len=%d inner=%v want %v", tc.s.visibleLines, tc.s.zero, tc.s.len, tc.s.inner, tc.want.inner)
			}
		})
	}
}

func TestStorageShrinkBeforeAndAfterZero(t *testing.T) {
	inner := []Row{filledRow('4'), filledRow('5'), filledRow('0'), filledRow('1'), filledRow('2'), filledRow('3')}
	s := &Storage{inner: inner, zero: 2, visibleLines: 6, len: 6}
	s.ShrinkVisibleLines(2)
	if s.visibleLines != 2 || s.zero != 2 || s.len != 2 || !rowsInnerEqual(s.inner, inner) {
		t.Fatalf("shrink_before_and_after: vis=%d zero=%d len=%d want 2/2/2", s.visibleLines, s.zero, s.len)
	}
}

func TestStorageTruncateInvisibleLines(t *testing.T) {
	s := &Storage{
		inner:        []Row{filledRow('4'), filledRow('5'), filledRow('0'), filledRow('1'), filledRow('2'), filledRow('3')},
		zero:         2,
		visibleLines: 1,
		len:          2,
	}
	s.Truncate()
	exp := &Storage{inner: []Row{filledRow('0'), filledRow('1')}, zero: 0, visibleLines: 1, len: 2}
	if s.visibleLines != exp.visibleLines || s.zero != exp.zero || s.len != exp.len ||
		!rowsInnerEqual(s.inner, exp.inner) {
		t.Fatalf("truncate_invisible: vis=%d zero=%d len=%d inner=%v want %v",
			s.visibleLines, s.zero, s.len, s.inner, exp.inner)
	}
}

func TestStorageTruncateInvisibleLinesBeginning(t *testing.T) {
	s := &Storage{inner: []Row{filledRow('1'), filledRow('2'), filledRow('0')}, zero: 2, visibleLines: 1, len: 2}
	s.Truncate()
	exp := &Storage{inner: []Row{filledRow('0'), filledRow('1')}, zero: 0, visibleLines: 1, len: 2}
	if s.visibleLines != exp.visibleLines || s.zero != exp.zero || s.len != exp.len ||
		!rowsInnerEqual(s.inner, exp.inner) {
		t.Fatalf("truncate_beginning: vis=%d zero=%d len=%d inner=%v want %v",
			s.visibleLines, s.zero, s.len, s.inner, exp.inner)
	}
}

// Truncate must zero dropped slots so the backing array does not keep their cell arrays alive.
func TestStorageTruncateClearsDroppedRows(t *testing.T) {
	s := &Storage{
		inner:        []Row{filledRow('0'), filledRow('1'), filledRow('2'), filledRow('3')},
		visibleLines: 1,
		len:          2,
	}
	s.Truncate()
	backing := s.inner[:cap(s.inner)]
	if len(backing) <= s.len {
		t.Fatalf("truncate reallocated; cannot observe dropped slots (cap=%d len=%d)", cap(s.inner), s.len)
	}
	for i := s.len; i < len(backing); i++ {
		if backing[i].Inner != nil {
			t.Fatalf("dropped row %d still holds %d cells", i, len(backing[i].Inner))
		}
	}
}

func TestStorageShrinkThenGrow(t *testing.T) {
	s := &Storage{
		inner:        []Row{filledRow('4'), filledRow('5'), filledRow('0'), filledRow('1'), filledRow('2'), filledRow('3')},
		zero:         2,
		visibleLines: 0,
		len:          6,
	}
	s.ShrinkLines(3)
	if s.len != 3 || s.zero != 2 {
		t.Fatalf("after shrink: len=%d zero=%d want 3/2", s.len, s.zero)
	}
	s.Initialize(1, 1)
	// Previously-freed rows are reused: inner content unchanged, len grows.
	if s.len != 4 || s.zero != 2 || !rowsInnerEqual(s.inner, []Row{filledRow('4'), filledRow('5'), filledRow('0'), filledRow('1'), filledRow('2'), filledRow('3')}) {
		t.Fatalf("after grow: len=%d zero=%d inner=%v want len=4 zero=2 inner unchanged", s.len, s.zero, s.inner)
	}
}

func TestStorageInitialize(t *testing.T) {
	s := &Storage{
		inner:        []Row{filledRow('4'), filledRow('5'), filledRow('0'), filledRow('1'), filledRow('2'), filledRow('3')},
		zero:         2,
		visibleLines: 0,
		len:          6,
	}
	s.Initialize(3, 1)
	// rezero rotates [4,5,0,1,2,3] → [0,1,2,3,4,5]; refill_to appends maxCacheSize blank rows and len grows by the requested lines (not the over-allocation).
	if s.len != 9 || s.zero != 0 {
		t.Fatalf("after initialize: len=%d zero=%d want 9/0", s.len, s.zero)
	}
	if len(s.inner) != 6+maxCacheSize {
		t.Fatalf("inner len=%d want %d (realloc headroom)", len(s.inner), 6+maxCacheSize)
	}
	expectHead := []Row{filledRow('0'), filledRow('1'), filledRow('2'), filledRow('3'), filledRow('4'), filledRow('5')}
	if !rowsInnerEqual(s.inner[:6], expectHead) {
		t.Fatalf("reordered head=%v want %v", s.inner[:6], expectHead)
	}
}

func TestStorageInitializeWithCell(t *testing.T) {
	// Only len/visibleLines/zero are asserted (not inner — the over-allocation appends blanks the test deliberately doesn't pin).
	s := &Storage{
		inner:        []Row{{}, {}, {}, {}, {}, {}},
		zero:         2,
		visibleLines: 25,
		len:          6,
	}
	s.Initialize(5, 1)
	if s.len != 11 {
		t.Fatalf("len=%d want 11", s.len)
	}
	if s.visibleLines != 25 {
		t.Fatalf("visibleLines=%d want 25", s.visibleLines)
	}
	if s.zero != 0 {
		t.Fatalf("zero=%d want 0", s.zero)
	}
}

func TestStorageRotateWrapZero(t *testing.T) {
	s := &Storage{inner: []Row{filledRow('-'), filledRow('-'), filledRow('-')}, zero: 2, visibleLines: 0, len: 3}
	s.Rotate(2)
	if s.zero >= uint(len(s.inner)) {
		t.Fatalf("zero=%d not < inner.len=%d", s.zero, len(s.inner))
	}
}

// TestNewRowsNeighbourIsolation pins the arena's capped slice: a row that grows past columns reallocates instead of writing into the next row.
func TestNewRowsNeighbourIsolation(t *testing.T) {
	rows := newRows(2, 3)
	rows[0].Append([]Cell{1, 2, 3})
	if rows[1].Inner[0] != 0 || rows[1].Inner[1] != 0 {
		t.Fatalf("append spilled into the neighbour: %v", rows[1].Inner)
	}
	rows[0].TruncateColumns(1)
	rows[0].Append([]Cell{4, 5})
	if rows[1].Inner[0] != 0 || rows[1].Inner[1] != 0 {
		t.Fatalf("refill spilled into the neighbour: %v", rows[1].Inner)
	}
}
