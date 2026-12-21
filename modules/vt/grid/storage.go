package grid

import "sort"

// maxCacheSize bounds the freed-row recycle pool so a churn-heavy session doesn't hoard rows.
const maxCacheSize = 1_000

// ColdPage is an encoded history page whose rows materialize on first access; Start/Count are
// physical ring indexes and each page decodes independently.
type ColdPage struct {
	Start  int
	Count  int
	Decode func() []Row
}

// Storage is the ring buffer backing the grid (concrete over [Cell]): a modular zero makes Rotate O(1), Row resolves a logical Line via computeIndex, and a bounded free pool recycles Row allocations across shrink/grow so neither re-allocates after the first cycle.
type Storage struct {
	inner []Row

	// zero is the physical index of the bottommost (newest) line; Rotate moves it modularly, computeIndex adds it back.
	zero uint

	visibleLines int

	// len is the active line count (scrollback + visible); shrinking lowers it without truncating inner, growing raises it reusing freed slots.
	len int

	free []Row

	// cold holds encoded history pages, sorted by Start; only Row materializes them one at a time.
	cold []ColdPage
}

// WithCapacity builds a Storage holding visibleLines blank rows of columns cells each; scrollback rows grow dynamically.
func WithCapacity(visibleLines, columns int) *Storage {
	return &Storage{
		inner:        newRows(columns, visibleLines),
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
func (s *Storage) Rows() []Row {
	s.materializeAll()
	return s.inner
}

// Row resolves a logical Line to its physical *Row in the ring, materializing its cold page.
func (s *Storage) Row(requested Line) *Row {
	index := s.computeIndex(requested)
	if len(s.cold) != 0 {
		s.materializeAt(index)
	}
	return &s.inner[index]
}

// SetColdPages installs encoded pages, sorted by ascending Start; ReplaceInner must have run first.
func (s *Storage) SetColdPages(pages []ColdPage) { s.cold = pages }

// materializeAt decodes the cold page holding physical index phys.
func (s *Storage) materializeAt(phys int) {
	for len(s.cold) != 0 {
		i := s.coldIndex(phys)
		if i < 0 {
			return
		}
		page := s.cold[i]
		s.cold = append(s.cold[:i], s.cold[i+1:]...)
		if page.Start < 0 || page.Count <= 0 || page.Start+page.Count > len(s.inner) {
			continue
		}
		rows := page.Decode()
		if len(rows) != page.Count {
			return
		}
		copy(s.inner[page.Start:page.Start+page.Count], rows)
		return
	}
}

// materializeAll decodes every cold page in place.
func (s *Storage) materializeAll() {
	for len(s.cold) != 0 {
		s.materializeAt(s.cold[0].Start)
	}
}

// coldIndex finds the page containing physical index phys, or -1.
func (s *Storage) coldIndex(phys int) int {
	i := sort.Search(len(s.cold), func(i int) bool { return s.cold[i].Start > phys }) - 1
	if i >= 0 && phys < s.cold[i].Start+s.cold[i].Count {
		return i
	}
	return -1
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
	if len(s.cold) != 0 {
		s.materializeAt(ai)
		s.materializeAt(bi)
	}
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
		if len(s.cold) != 0 {
			s.materializeAt(idx)
		}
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
	s.materializeAll()
	s.len -= shrinkage
	if len(s.inner) > s.len+maxCacheSize {
		s.Truncate()
	}
}

// Truncate drops the inactive rows from inner, recycling their allocations into the free pool (bounded by maxCacheSize).
func (s *Storage) Truncate() {
	s.materializeAll()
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
	clear(s.inner[s.len:])
	s.inner = s.inner[:s.len]
}

// Initialize grows the scrollback by additionalRows, reusing freed rows and keeping the over-allocation headroom that amortizes per-line growth.
func (s *Storage) Initialize(additionalRows, columns int) {
	s.materializeAll()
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
	if remaining := target - len(s.inner); remaining > 0 {
		s.inner = append(s.inner, newRows(columns, remaining)...)
	}
}

// GrowAllRows grows every stored row to columns in place (no-reflow grow fast path).
func (s *Storage) GrowAllRows(columns int) {
	s.materializeAll()
	for i := range s.inner {
		s.inner[i].Grow(columns)
	}
}

// ShrinkAllRows truncates every stored row to columns in place (no-reflow shrink fast path).
func (s *Storage) ShrinkAllRows(columns int) {
	s.materializeAll()
	for i := range s.inner {
		s.inner[i].TruncateColumns(columns)
	}
}

// ReplaceInner installs a new ring buffer.
func (s *Storage) ReplaceInner(vec []Row) {
	s.len = len(vec)
	s.inner = vec
	s.zero = 0
	s.cold = nil
}

// TakeAll removes and returns all rows (the column reflow take_all).
func (s *Storage) TakeAll() []Row {
	s.Truncate()
	old := s.inner
	s.inner = nil
	s.len = 0
	s.cold = nil
	return old
}

// rezero rotates inner so the row at physical `zero` moves to index 0, letting refill/replace operate in simple index order.
func (s *Storage) rezero() {
	s.materializeAll()
	if s.zero == 0 {
		return
	}
	rotated := make([]Row, 0, len(s.inner))
	rotated = append(rotated, s.inner[s.zero:]...)
	rotated = append(rotated, s.inner[:s.zero]...)
	s.inner = rotated
	s.zero = 0
}
