package grid

import (
	"slices"
	"sort"
)

// maxCacheSize bounds how many spare rows the ring keeps allocated past the active window.
const maxCacheSize = 1_000

// ColdPage is an encoded history page whose rows materialize on first access; Start/Count are
// physical ring indexes and each page decodes independently.
type ColdPage struct {
	Start  int
	Count  int
	Decode func() []RowBuf
}

// Storage is the ring buffer backing the grid: a modular zero makes Rotate O(1), Row resolves a logical Line via computeIndex, and rows' cells live in page slots addressed by each header's loc.
type Storage struct {
	rows []Row

	// bottom is the physical index of the bottommost (newest) line; Rotate moves it modularly, computeIndex adds it back.
	bottom uint

	visibleLines int

	// lines is the active line count (scrollback + visible); shrinking lowers it without truncating rows, growing raises it reusing freed slots.
	lines int

	pages     cellPages
	rowExtras rowExtrasTable

	// memo caches the last row lookup so repeated writes to one line skip the page walk.
	memoIdx   int
	memoLoc   uint32
	memoWidth int
	memoCells []Cell

	// cold holds encoded history pages, sorted by Start; only Row materializes them one at a time.
	cold []ColdPage

	// reflowOrig/reflowUsed track slots detached by takeAllReflow for replacement.
	reflowOrig []uint32
	reflowUsed map[uint32]struct{}
	// reflowVec/reflowOut/reflowRows recycle the detached row buffers and header array across resize reflows.
	reflowVec   []RowBuf
	reflowOut   []RowBuf
	reflowRows  []Row
	reflowSpare []Row
}

func newBlankHeader(loc uint32) Row {
	hdr := Row{bits: blankRowBits}
	hdr.setLoc(loc)
	return hdr
}

// NewStorage builds a Storage holding visibleLines blank rows of columns cells each; scrollback rows grow dynamically.
func NewStorage(visibleLines, columns int) *Storage {
	visibleLines = max(visibleLines, 0)
	s := &Storage{
		visibleLines: visibleLines,
		lines:        visibleLines,
		memoIdx:      -1,
	}
	s.pages.init(columns)
	if visibleLines > 0 {
		s.pages.reserve(visibleLines)
		s.rows = make([]Row, visibleLines)
		for i := range s.rows {
			s.rows[i] = newBlankHeader(s.pages.allocBlank())
		}
	}
	return s
}

// Len returns the active line count (scrollback + visible).
func (s *Storage) Len() int { return s.lines }

// IsEmpty reports whether no lines are active.
func (s *Storage) IsEmpty() bool { return s.lines == 0 }

// VisibleLines returns the viewport height.
func (s *Storage) VisibleLines() int { return s.visibleLines }

// Row resolves a logical Line to its borrowed row view, materializing its cold page.
func (s *Storage) Row(requested Line) RowRef {
	index := s.computeIndex(requested)
	if index < 0 {
		return RowRef{}
	}
	if len(s.cold) != 0 {
		s.materializeAt(index)
	}
	hdr := &s.rows[index]
	loc := hdr.loc()
	if s.memoIdx == index && s.memoLoc == loc && s.memoWidth == s.pages.width {
		return RowRef{Row: hdr, cells: s.memoCells, extras: &s.rowExtras}
	}
	var cells []Cell
	if loc != noRowLoc {
		pi := int(loc >> pageSlotShift)
		slot := int(loc & pageSlotMask)
		s.pages.materializePage(pi)
		pg := &s.pages.pages[pi]
		base := slot * s.pages.stride
		cells = pg.cells[base : base+s.pages.width : base+s.pages.width]
	}
	s.memoIdx, s.memoLoc, s.memoWidth, s.memoCells = index, loc, s.pages.width, cells
	return RowRef{Row: hdr, cells: cells, extras: &s.rowExtras}
}

// takeRowDirty reads and clears a row's dirty bit and returns its cell length without building the view.
func (s *Storage) takeRowDirty(requested Line) (dirty bool, length int) {
	index := s.computeIndex(requested)
	if index < 0 {
		return false, 0
	}
	if len(s.cold) != 0 {
		s.materializeAt(index)
	}
	return s.takeRowDirtyAt(index)
}

func (s *Storage) takeRowDirtyAt(index int) (dirty bool, length int) {
	hdr := &s.rows[index]
	bits := hdr.bits
	dirty = bits&rowDirtyBit != 0
	if dirty {
		hdr.bits = bits &^ rowDirtyBit
	}
	if bits&rowLocMask == 0 {
		return dirty, 0
	}
	return dirty, s.pages.width
}

func (s *Storage) rowAtPhysical(index int) RowRef {
	hdr := &s.rows[index]
	loc := hdr.loc()
	var cells []Cell
	if loc != noRowLoc {
		cells = s.pages.cells(loc)
	}
	return RowRef{Row: hdr, cells: cells, extras: &s.rowExtras}
}

// installRow replaces one physical header and its cell slot from an owned row.
func (s *Storage) installRow(index int, row RowBuf) {
	if old := s.rows[index].loc(); old != noRowLoc {
		s.pages.free(old)
		s.rowExtras.del(old)
	}
	hdr := row.Row
	hdr.clearLoc()
	loc := s.pages.allocCells(row.Cells)
	hdr.setLoc(loc)
	s.rows[index] = hdr
	if loc != noRowLoc && (row.lineFlags&^lineCommandStart != 0 || row.exitCode != 0 || row.CommandStart() || row.commandLine != "") {
		s.rowExtras.set(loc, rowExtra{lineFlags: row.lineFlags &^ lineCommandStart, exitCode: row.exitCode, commandStart: row.CommandStart(), commandLine: row.commandLine})
	}
}

// setRowFromBuf replaces one logical row from an owned row (below-row promotion).
func (s *Storage) setRowFromBuf(line Line, row RowBuf) {
	idx := s.computeIndex(line)
	if idx < 0 {
		return
	}
	if len(s.cold) != 0 {
		s.materializeAt(idx)
	}
	s.installRow(idx, row)
}

// SetColdPages installs encoded pages, sorted by ascending Start; ReplaceInner must have run first.
func (s *Storage) SetColdPages(pages []ColdPage) { s.cold = pages }

// deleteColdAt removes one cold page and releases its closure reference from the backing tail.
func deleteColdAt(cold []ColdPage, i int) []ColdPage {
	last := len(cold) - 1
	copy(cold[i:], cold[i+1:])
	cold[last] = ColdPage{}
	return cold[:last]
}

// materializeAt decodes the cold page holding physical index phys.
func (s *Storage) materializeAt(phys int) {
	for len(s.cold) != 0 {
		i := s.coldIndex(phys)
		if i < 0 {
			return
		}
		page := s.cold[i]
		if page.Start < 0 || page.Count <= 0 || page.Start+page.Count > len(s.rows) {
			s.cold = deleteColdAt(s.cold, i)
			continue
		}
		rows := page.Decode()
		s.cold = deleteColdAt(s.cold, i)
		if len(rows) != page.Count {
			return
		}
		for j := range rows {
			s.installRow(page.Start+j, rows[j])
		}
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

// computeIndex maps a logical Line to a physical index; out-of-range lines return -1 (bottommost visible maps to physical zero, older lines map progressively above it).
func (s *Storage) computeIndex(requested Line) int {
	positive := s.visibleLines - int(requested) - 1
	if uint(positive) >= uint(s.lines) {
		return -1
	}
	zeroed := int(s.bottom) + positive
	n := len(s.rows)
	if zeroed >= n {
		zeroed -= n
	}
	return zeroed
}

// Rotate moves all lines up (count>0) or down (count<0) by a modular add on zero.
func (s *Storage) Rotate(count int) {
	n := len(s.rows)
	if n == 0 {
		return
	}
	if count >= n || count <= -n {
		count %= n
	}
	s.rotateBounded(count)
}

// rotateBounded adds a count already normalized within ±len(rows).
func (s *Storage) rotateBounded(count int) {
	n := len(s.rows)
	if n == 0 {
		return
	}
	z := int(s.bottom) + count
	if z >= n {
		z -= n
	}
	if z < 0 {
		z += n
	}
	s.bottom = uint(z)
}

// RotateDown rotates all lines down by count.
func (s *Storage) RotateDown(count int) { s.Rotate(count) }

// Swap exchanges the headers at logical lines a and b; cells stay in their slots.
func (s *Storage) Swap(a, b Line) {
	ai := s.computeIndex(a)
	bi := s.computeIndex(b)
	if ai < 0 || bi < 0 {
		return
	}
	if len(s.cold) != 0 {
		s.materializeAt(ai)
		s.materializeAt(bi)
	}
	s.rows[ai], s.rows[bi] = s.rows[bi], s.rows[ai]
}

// MarkLinesDirty sets the Dirty bit on count consecutive lines starting at start, walking the ring incrementally.
func (s *Storage) MarkLinesDirty(start Line, count int) {
	if count <= 0 {
		return
	}
	if count > s.lines {
		count = s.lines
	}
	idx := s.computeIndex(start)
	if idx < 0 {
		return
	}
	n := len(s.rows)
	for range count {
		if len(s.cold) != 0 {
			s.materializeAt(idx)
		}
		s.rows[idx].SetDirty(true)
		if idx == 0 {
			idx = n - 1
		} else {
			idx--
		}
	}
}

// GrowVisibleLines grows the buffer by exactly the new lines needed (no scrollback over-allocation — a resize's column reflow take_all discards any spare); pooled slots are reused first.
func (s *Storage) GrowVisibleLines(next int) {
	if next <= s.visibleLines {
		return
	}
	growage := next - s.visibleLines
	columns := s.pages.width
	target := s.lines + growage
	if target > len(s.rows) {
		s.rezero()
		s.refillTo(target, columns)
	}
	s.lines += growage
	s.visibleLines = next
}

// ShrinkVisibleLines shrinks the viewport to next lines.
func (s *Storage) ShrinkVisibleLines(next int) {
	next = max(next, 0)
	if next >= s.visibleLines {
		return
	}
	shrinkage := s.visibleLines - next
	s.ShrinkLines(shrinkage)
	s.visibleLines = next
}

// ShrinkLines lowers the active line count by shrinkage, freeing memory only if the raw inner buffer is far larger than needed.
func (s *Storage) ShrinkLines(shrinkage int) {
	if shrinkage <= 0 {
		return
	}
	s.materializeAll()
	s.lines = max(s.lines-shrinkage, 0)
	if len(s.rows) > s.lines+maxCacheSize {
		s.Truncate()
	}
}

// Truncate drops the inactive rows from inner, freeing their cell slots.
func (s *Storage) Truncate() {
	s.materializeAll()
	s.rezero()
	if len(s.rows) <= s.lines {
		return
	}
	for i := s.lines; i < len(s.rows); i++ {
		if loc := s.rows[i].loc(); loc != noRowLoc {
			s.pages.free(loc)
			s.rowExtras.del(loc)
		}
		s.rows[i] = Row{}
	}
	s.rows = s.rows[:s.lines]
	s.pages.trim(s.lines)
}

// Initialize grows the scrollback by additionalRows, reusing freed slots and keeping the over-allocation headroom that amortizes per-line growth.
func (s *Storage) Initialize(additionalRows, columns int) {
	if additionalRows <= 0 {
		return
	}
	s.materializeAll()
	if s.lines+additionalRows > len(s.rows) {
		s.rezero()
		reallocSize := len(s.rows) + max(additionalRows, maxCacheSize)
		s.refillTo(reallocSize, columns)
	}
	s.lines += additionalRows
}

// refillTo grows inner up to target rows, allocating blank headers and cell slots.
func (s *Storage) refillTo(target, columns int) {
	if len(s.rows) >= target {
		return
	}
	s.memoIdx = -1
	s.pages.setWidth(columns)
	n := target - len(s.rows)
	s.pages.reserve(n)
	s.rows = slices.Grow(s.rows, n)
	for range n {
		s.rows = append(s.rows, newBlankHeader(s.pages.allocBlank()))
	}
}

// anyReflowRow reports whether any stored row (spare included) soft-wraps into the next.
func (s *Storage) anyReflowRow(reflow bool, columns int) bool {
	s.materializeAll()
	oldWidth := s.pages.width
	if !reflow || oldWidth <= 0 || oldWidth >= columns {
		return false
	}
	for i := range s.rows {
		hdr := &s.rows[i]
		if hdr.Occ() < oldWidth {
			continue
		}
		loc := hdr.loc()
		if loc == noRowLoc {
			continue
		}
		if shouldReflowRow(s.pages.cells(loc), reflow, columns) {
			return true
		}
	}
	return false
}

// anyRowOccOver reports whether any stored row (spare included) has non-fill content past columns.
func (s *Storage) anyRowOccOver(columns int) bool {
	s.materializeAll()
	for i := range s.rows {
		occ := s.rows[i].Occ()
		if occ <= columns {
			continue
		}
		cells := s.rowAtPhysical(i).All()
		if len(cells) <= columns {
			continue
		}
		fill := growFillCell(cells, columns)
		end := min(len(cells), occ)
		for _, c := range cells[columns:end] {
			if c != fill {
				return true
			}
		}
	}
	return false
}

// GrowAllRows grows every stored row to columns in place (no-reflow grow fast path).
func (s *Storage) GrowAllRows(columns int) {
	s.materializeAll()
	oldWidth := s.pages.width
	if columns <= oldWidth {
		return
	}
	s.memoIdx = -1
	s.pages.setWidth(columns)
	for i := range s.rows {
		hdr := &s.rows[i]
		if loc := hdr.loc(); loc != noRowLoc && oldWidth > 0 {
			cells := s.pages.cells(loc)
			if fill := growFillCell(cells, oldWidth); fill != 0 {
				for j := oldWidth; j < len(cells); j++ {
					cells[j] = fill
				}
				hdr.setTailZero(false)
				hdr.setBlank(false)
				if !fill.IsBGOnly() && fill.StyleID() != 0 {
					hdr.SetStyled(true)
				}
			}
		}
		hdr.SetDirty(true)
	}
}

// ShrinkAllRows truncates every stored row to columns in place (no-reflow shrink fast path).
func (s *Storage) ShrinkAllRows(columns int) {
	s.materializeAll()
	if columns >= s.pages.width {
		return
	}
	s.memoIdx = -1
	s.pages.setWidth(columns)
	for i := range s.rows {
		hdr := &s.rows[i]
		if hdr.Occ() > columns {
			hdr.setOcc(columns)
		}
		if columns < int(loSaturated) && int(hdr.loVal()) > columns {
			hdr.setLo(uint16(columns))
		}
		hdr.SetDirty(true)
	}
}

// ReplaceInner installs a new ring buffer from owned rows; zero-length rows stay unallocated placeholders.
func (s *Storage) ReplaceInner(vec []RowBuf) {
	width := s.pages.width
	if len(vec) > 0 {
		width = 0
		for i := range vec {
			width = max(width, len(vec[i].Cells))
		}
		if width == 0 {
			width = s.pages.width
		}
	}
	s.pages.releaseAll()
	s.pages.trim(len(vec))
	s.rowExtras.clear()
	s.memoIdx = -1
	s.pages.setWidth(width)
	s.rows = make([]Row, len(vec))
	need := 0
	for i := range vec {
		if len(vec[i].Cells) > 0 || vec[i].lineFlags != 0 || vec[i].exitCode != 0 || vec[i].commandLine != "" {
			need++
		}
	}
	s.pages.reserve(need)
	for i := range vec {
		hdr := vec[i].Row
		hdr.clearLoc()
		if len(vec[i].Cells) > 0 || vec[i].lineFlags != 0 || vec[i].exitCode != 0 || vec[i].commandLine != "" {
			loc := s.pages.allocCells(vec[i].Cells)
			hdr.setLoc(loc)
			if loc != noRowLoc && (vec[i].lineFlags&^lineCommandStart != 0 || vec[i].exitCode != 0 || vec[i].CommandStart() || vec[i].commandLine != "") {
				s.rowExtras.set(loc, rowExtra{lineFlags: vec[i].lineFlags &^ lineCommandStart, exitCode: vec[i].exitCode, commandStart: vec[i].CommandStart(), commandLine: vec[i].commandLine})
			}
		}
		s.rows[i] = hdr
	}
	s.lines = len(vec)
	s.bottom = 0
	s.cold = nil
}

// prepareReflow widens slot slabs for a column reflow target while preserving the old visible width.
func (s *Storage) prepareReflow(columns int) {
	s.pages.ensureStride(max(1, min(columns, maxColumns)))
}

// detachSpare rezeroes the ring and stashes inactive rows past lines for reattach after reflow.
func (s *Storage) detachSpare() {
	s.rezero()
	if len(s.rows) <= s.lines {
		s.rows = s.rows[:s.lines]
		s.reflowSpare = s.reflowSpare[:0]
		return
	}
	spare := s.rows[s.lines:]
	if len(spare) > maxCacheSize {
		for _, hdr := range spare[maxCacheSize:] {
			if loc := hdr.loc(); loc != noRowLoc {
				s.pages.free(loc)
				s.rowExtras.del(loc)
			}
		}
		spare = spare[:maxCacheSize]
	}
	s.reflowSpare = append(s.reflowSpare[:0], spare...)
	for i := s.lines; i < len(s.rows); i++ {
		s.rows[i] = Row{}
	}
	s.rows = s.rows[:s.lines]
}

// takeAllReflow detaches rows as zero-copy slot views for column reflow; replaceReflow must follow.
func (s *Storage) takeAllReflow() []RowBuf {
	s.materializeAll()
	s.detachSpare()
	s.pages.materializeAll()
	oldWidth := s.pages.width
	stride := s.pages.stride
	rows := s.reflowVec
	if cap(rows) < len(s.rows) {
		rows = make([]RowBuf, len(s.rows))
	} else {
		rows = rows[:len(s.rows)]
	}
	s.reflowVec = nil
	s.reflowOrig = s.reflowOrig[:0]
	for i := range s.rows {
		hdr := s.rows[i]
		loc := hdr.loc()
		var cells []Cell
		var ext rowExtra
		if loc != noRowLoc {
			pi, slot := s.pages.split(loc)
			pg := &s.pages.pages[pi]
			base := slot * stride
			cells = pg.cells[base : base+oldWidth : base+stride]
			s.reflowOrig = append(s.reflowOrig, loc)
			ext = s.rowExtras.get(loc)
		}
		rows[i] = RowBuf{Cells: cells, Row: hdr, lineFlags: withCommandStart(ext.lineFlags, ext.commandStart), exitCode: ext.exitCode, commandLine: ext.commandLine}
	}
	s.rowExtras.clear()
	s.memoIdx = -1
	s.reflowRows = s.rows
	s.rows = nil
	s.lines = 0
	s.cold = nil
	return rows
}

// releaseReflowRows returns the detached row buffers for reuse once callers drop row aliases.
func (s *Storage) releaseReflowRows(rows []RowBuf) {
	clear(rows[:cap(rows)])
	s.reflowVec = rows[:0]
}

// reflowOutput borrows the reflow output row buffer, growing it when needed.
func (s *Storage) reflowOutput(minCap int) []RowBuf {
	rows := s.reflowOut
	if cap(rows) < minCap {
		rows = make([]RowBuf, 0, minCap)
	} else {
		rows = rows[:0]
	}
	s.reflowOut = nil
	return rows
}

// releaseReflowOutput returns the reflow output row buffer for reuse.
func (s *Storage) releaseReflowOutput(rows []RowBuf) {
	clear(rows[:cap(rows)])
	s.reflowOut = rows[:0]
}

// replaceReflow installs reflowed rows, adopting unchanged slots in place and freeing the rest.
func (s *Storage) replaceReflow(vec []RowBuf) {
	width := s.pages.width
	if len(vec) > 0 {
		w := 0
		for i := range vec {
			w = max(w, len(vec[i].Cells))
		}
		if w > 0 {
			width = w
		}
	}
	if width > s.pages.stride {
		s.pages.ensureStride(width)
		for _, loc := range s.reflowOrig {
			s.pages.free(loc)
		}
		s.reflowOrig = s.reflowOrig[:0]
		s.pages.width = width
	} else if width != s.pages.width {
		s.pages.width = width
	}
	if s.reflowUsed == nil {
		s.reflowUsed = make(map[uint32]struct{}, len(vec))
	} else {
		clear(s.reflowUsed)
	}
	rows := s.reflowRows
	if cap(rows) < len(vec) {
		rows = make([]Row, len(vec))
	} else {
		rows = rows[:len(vec)]
	}
	s.reflowRows = nil
	s.rowExtras.clear()
	s.memoIdx = -1
	for i := range vec {
		row := &vec[i]
		hdr := row.Row
		cells := row.Cells
		loc := hdr.loc()
		adopt := false
		if loc != noRowLoc && width > 0 && len(cells) == width {
			if _, dup := s.reflowUsed[loc]; !dup {
				pi, slot := s.pages.split(loc)
				if pi >= 0 && pi < len(s.pages.pages) {
					s.pages.materializePage(pi)
					pg := &s.pages.pages[pi]
					if slot < pg.slots {
						base := slot * s.pages.stride
						if base+len(cells) <= len(pg.cells) && &cells[0] == &pg.cells[base] && cap(cells) <= s.pages.stride {
							adopt = true
						}
					}
				}
			}
		}
		if adopt {
			hdr.setLoc(loc)
			s.reflowUsed[loc] = struct{}{}
		} else {
			hdr.clearLoc()
			if len(cells) > 0 || row.lineFlags != 0 || row.exitCode != 0 || row.commandLine != "" {
				loc = s.pages.allocCells(cells)
				hdr.setLoc(loc)
			}
		}
		rows[i] = hdr
		if loc := rows[i].loc(); loc != noRowLoc && (row.lineFlags&^lineCommandStart != 0 || row.exitCode != 0 || row.CommandStart() || row.commandLine != "") {
			s.rowExtras.set(loc, rowExtra{lineFlags: row.lineFlags &^ lineCommandStart, exitCode: row.exitCode, commandStart: row.CommandStart(), commandLine: row.commandLine})
		}
	}
	for _, loc := range s.reflowOrig {
		if _, ok := s.reflowUsed[loc]; !ok {
			s.pages.free(loc)
		}
	}
	s.reflowOrig = s.reflowOrig[:0]
	s.rows = rows
	s.lines = len(vec)
	spare := 0
	for i := range s.reflowSpare {
		loc := s.reflowSpare[i].loc()
		if loc == noRowLoc {
			continue
		}
		clear(s.pages.cells(loc))
		s.rowExtras.del(loc)
		s.reflowSpare[spare] = newBlankHeader(loc)
		spare++
	}
	if spare > 0 {
		s.rows = append(s.rows, s.reflowSpare[:spare]...)
	}
	s.reflowSpare = s.reflowSpare[:0]
	s.bottom = 0
	s.cold = nil
	s.pages.trim(len(vec))
}

// TakeAll removes and returns all active rows as owned copies (the column reflow take_all).
func (s *Storage) TakeAll() []RowBuf {
	s.materializeAll()
	s.Truncate()
	rows := make([]RowBuf, len(s.rows))
	for i := range s.rows {
		hdr := s.rows[i]
		loc := hdr.loc()
		var cells []Cell
		var ext rowExtra
		if loc != noRowLoc {
			cells = append([]Cell(nil), s.pages.cells(loc)...)
			ext = s.rowExtras.get(loc)
		}
		hdr.clearLoc()
		rows[i] = RowBuf{
			Cells:       cells,
			Row:         hdr,
			lineFlags:   withCommandStart(ext.lineFlags, ext.commandStart),
			exitCode:    ext.exitCode,
			commandLine: ext.commandLine,
		}
	}
	s.pages.releaseAll()
	s.rowExtras.clear()
	s.rows = nil
	s.lines = 0
	s.cold = nil
	return rows
}

// rezero rotates rows in place so the row at physical bottom moves to index 0, letting refill/replace operate in simple index order.
func (s *Storage) rezero() {
	s.materializeAll()
	if s.bottom == 0 {
		return
	}
	slices.Reverse(s.rows[:s.bottom])
	slices.Reverse(s.rows[s.bottom:])
	slices.Reverse(s.rows)
	s.bottom = 0
}

// resetLine resets one logical row and drops its side metadata.
func (s *Storage) resetLine(line Line, fill Cell) {
	idx := s.computeIndex(line)
	if idx < 0 {
		return
	}
	if len(s.cold) != 0 {
		s.materializeAt(idx)
	}
	s.resetPhysical(idx, fill)
}

func (s *Storage) resetPhysical(idx int, fill Cell) {
	hdr := &s.rows[idx]
	loc := hdr.loc()
	var cells []Cell
	if loc != noRowLoc {
		pi := int(loc >> pageSlotShift)
		slot := int(loc & pageSlotMask)
		s.pages.materializePage(pi)
		pg := &s.pages.pages[pi]
		base := slot * s.pages.stride
		cells = pg.cells[base : base+s.pages.width : base+s.pages.width]
	}
	hdr.resetCells(cells, fill)
	if s.rowExtras.entries != nil {
		s.rowExtras.del(loc)
	}
}

// ResetBottomRows resets count bottommost visible rows to fill.
func (s *Storage) ResetBottomRows(count int, fill Cell) {
	if count <= 0 || s.visibleLines <= 0 {
		return
	}
	if count > s.visibleLines {
		count = s.visibleLines
	}
	s.resetBottomRows(count, fill)
}

// resetBottomRows resets count rows with count already in [1, visibleLines].
func (s *Storage) resetBottomRows(count int, fill Cell) {
	if len(s.cold) != 0 {
		for i := s.visibleLines - count; i < s.visibleLines; i++ {
			s.resetLine(Line(i), fill)
		}
		return
	}
	hasExtras := s.rowExtras.entries != nil
	if count == 1 {
		s.resetPhysicalIndex(s.bottom, fill, hasExtras)
		return
	}
	n := uint(len(s.rows))
	z := s.bottom
	for k := range count {
		idx := z + uint(k)
		if idx >= n {
			idx -= n
		}
		s.resetPhysicalIndex(idx, fill, hasExtras)
	}
}

func (s *Storage) resetPhysicalIndex(idx uint, fill Cell, hasExtras bool) {
	hdr := &s.rows[idx]
	loc := hdr.loc()
	if fill == 0 && hdr.bits&rowBlankBit != 0 && (hdr.bits>>rowPromptShift)&0x3 == 0 {
		hdr.bits &^= rowOccMask | rowLoMask | rowHasExtrasBit | rowStyledBit | rowPromptMask
		hdr.bits |= uint64(loSaturated)<<rowLoShift | rowTailZeroBit
		if hasExtras {
			s.rowExtras.del(loc)
		}
		return
	}
	var cells []Cell
	if loc != noRowLoc {
		pi := int(loc >> pageSlotShift)
		slot := int(loc & pageSlotMask)
		s.pages.materializePage(pi)
		pg := &s.pages.pages[pi]
		base := slot * s.pages.stride
		cells = pg.cells[base : base+s.pages.width : base+s.pages.width]
	}
	if fill == 0 {
		hdr.resetZero(cells)
	} else {
		hdr.resetFill(cells, fill)
	}
	if hasExtras {
		s.rowExtras.del(loc)
	}
}

func withCommandStart(flags LineFlag, on bool) LineFlag {
	if on {
		return flags | lineCommandStart
	}
	return flags &^ lineCommandStart
}
