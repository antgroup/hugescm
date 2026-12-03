package grid

// maxCacheSize bounds the freed-row recycle pool so a churn-heavy session doesn't hoard rows.
const maxCacheSize = 1_000

// Storage is the ring buffer backing the grid (concrete over [Cell]): a modular zero makes Rotate O(1), Row resolves a logical Line via computeIndex, and a bounded free pool recycles Row allocations across shrink/grow so neither re-allocates after the first cycle.
type Storage struct {
	inner []Row

	// zero is the physical index of the bottommost (newest) line; Rotate moves it modularly, computeIndex adds it back.
	zero uint

	visibleLines int

	// len is the active line count (scrollback + visible); shrinking lowers it without truncating inner, growing raises it reusing freed slots.
	len int

	free []Row
}

// WithCapacity builds a Storage holding visibleLines blank rows of columns cells each; scrollback rows grow dynamically.
func WithCapacity(visibleLines, columns int) *Storage {
	inner := make([]Row, visibleLines)
	for i := range inner {
		inner[i] = NewRow(columns)
	}
	return &Storage{
		inner:        inner,
		zero:         0,
		visibleLines: visibleLines,
		len:          visibleLines,
		free:         nil,
	}
}

// Len returns the active line count (scrollback + visible).
func (s *Storage) Len() int { return s.len }

// IsEmpty reports whether no lines are active.
func (s *Storage) IsEmpty() bool { return s.len == 0 }

// VisibleLines returns the viewport height.
func (s *Storage) VisibleLines() int { return s.visibleLines }

// Rows returns the raw ring in storage (not logical) order, for whole-buffer predicates and the in-place column fast paths.
func (s *Storage) Rows() []Row { return s.inner }

// Row resolves a logical Line to its physical *Row in the ring.
func (s *Storage) Row(requested Line) *Row {
	return &s.inner[s.computeIndex(requested)]
}

// computeIndex maps a logical Line to a physical index; requested must be a valid line (bottommost visible maps to physical zero, older lines map progressively above it).
func (s *Storage) computeIndex(requested Line) int {
	positive := s.visibleLines - int(requested) - 1
	zeroed := int(s.zero) + positive
	n := len(s.inner)
	if zeroed >= n {
		zeroed -= n
	}
	return zeroed
}

// Rotate moves all lines up (count>0) or down (count<0) by a modular add on zero; counts stay within ±len(inner) at every call site, so a single add/subtract covers it.
func (s *Storage) Rotate(count int) {
	n := len(s.inner)
	if n == 0 {
		return
	}
	z := int(s.zero) + count
	for z >= n { // ≤2 iterations for in-range counts, still correct beyond
		z -= n
	}
	for z < 0 {
		z += n
	}
	s.zero = uint(z)
}

// RotateDown rotates all lines down by count (a faster rotate_left variant).
func (s *Storage) RotateDown(count int) {
	n := len(s.inner)
	if n == 0 {
		return
	}
	z := s.zero + uint(count) // count is non-negative at every call site
	for z >= uint(n) {
		z -= uint(n)
	}
	s.zero = z
}

// Swap exchanges the rows at logical lines a and b.
func (s *Storage) Swap(a, b Line) {
	ai := s.computeIndex(a)
	bi := s.computeIndex(b)
	s.inner[ai], s.inner[bi] = s.inner[bi], s.inner[ai]
}

// MarkLinesDirty sets the Dirty bit on count consecutive lines starting at start, walking the ring incrementally.
func (s *Storage) MarkLinesDirty(start Line, count int) {
	if count == 0 {
		return
	}
	idx := s.computeIndex(start)
	n := len(s.inner)
	for range count {
		s.inner[idx].Dirty = true
		if idx == 0 {
			idx = n - 1
		} else {
			idx--
		}
	}
}

// GrowVisibleLines grows the buffer by exactly the new lines needed (no scrollback over-allocation — a resize's column reflow take_all discards any spare); pooled rows are reused first.
func (s *Storage) GrowVisibleLines(next int) {
	growage := next - s.visibleLines
	columns := s.Row(0).Len()
	target := s.len + growage
	if target > len(s.inner) {
		s.rezero()
		s.refillTo(target, columns)
	}
	s.len += growage
	s.visibleLines = next
}

// ShrinkVisibleLines shrinks the viewport to next lines.
func (s *Storage) ShrinkVisibleLines(next int) {
	shrinkage := s.visibleLines - next
	s.ShrinkLines(shrinkage)
	s.visibleLines = next
}

// ShrinkLines lowers the active line count by shrinkage, freeing memory only if the raw inner buffer is far larger than needed.
func (s *Storage) ShrinkLines(shrinkage int) {
	s.len -= shrinkage
	if len(s.inner) > s.len+maxCacheSize {
		s.Truncate()
	}
}

// Truncate drops the inactive rows from inner, recycling their allocations into the free pool (bounded by maxCacheSize).
func (s *Storage) Truncate() {
	s.rezero()
	if len(s.inner) <= s.len {
		return
	}
	keep := max(maxCacheSize-len(s.free), 0)
	kept := 0
	for _, row := range s.inner[s.len:] {
		if kept < keep {
			s.free = append(s.free, row)
			kept++
		}
	}
	s.inner = s.inner[:s.len]
}

// Initialize grows the scrollback by additionalRows, reusing freed rows and keeping the over-allocation headroom that amortizes per-line growth.
func (s *Storage) Initialize(additionalRows, columns int) {
	if s.len+additionalRows > len(s.inner) {
		s.rezero()
		reallocSize := len(s.inner) + max(additionalRows, maxCacheSize)
		s.refillTo(reallocSize, columns)
	}
	s.len += additionalRows
}

// refillTo grows inner up to target rows, reusing pooled rows first then bulk-appending fresh NewRows.
func (s *Storage) refillTo(target, columns int) {
	if len(s.inner) >= target {
		return
	}
	// Pull from the recycle pool before allocating fresh rows.
	for len(s.inner) < target && len(s.free) > 0 {
		row := s.free[len(s.free)-1]
		s.free = s.free[:len(s.free)-1]
		row.Recycle(columns)
		s.inner = append(s.inner, row)
	}
	for len(s.inner) < target {
		s.inner = append(s.inner, NewRow(columns))
	}
}

// GrowAllRows grows every stored row to columns in place (no-reflow grow fast path).
func (s *Storage) GrowAllRows(columns int) {
	for i := range s.inner {
		s.inner[i].Grow(columns)
	}
}

// ShrinkAllRows truncates every stored row to columns in place (no-reflow shrink fast path).
func (s *Storage) ShrinkAllRows(columns int) {
	for i := range s.inner {
		s.inner[i].TruncateColumns(columns)
	}
}

// ReplaceInner installs a new ring buffer.
func (s *Storage) ReplaceInner(vec []Row) {
	s.len = len(vec)
	s.inner = vec
	s.zero = 0
}

// TakeAll removes and returns all rows (the column reflow take_all).
func (s *Storage) TakeAll() []Row {
	s.Truncate()
	old := s.inner
	s.inner = nil
	s.len = 0
	return old
}

// rezero rotates inner so the row at physical `zero` moves to index 0, letting refill/replace operate in simple index order.
func (s *Storage) rezero() {
	if s.zero == 0 {
		return
	}
	rotated := make([]Row, 0, len(s.inner))
	rotated = append(rotated, s.inner[s.zero:]...)
	rotated = append(rotated, s.inner[:s.zero]...)
	s.inner = rotated
	s.zero = 0
}
