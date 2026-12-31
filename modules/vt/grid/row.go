package grid

import (
	"log/slog"
	"slices"
)

// SemanticPrompt is the OSC 133 prompt mark carried by a row.
type SemanticPrompt uint8

const (
	SemanticPromptNone SemanticPrompt = iota
	SemanticPromptPrompt
	SemanticPromptContinuation
)

// Combine returns the mark for a row holding cells from rows marked p and other; a prompt start wins because a wrong continuation would skip a prompt.
func (p SemanticPrompt) Combine(other SemanticPrompt) SemanticPrompt {
	if p == SemanticPromptPrompt || other == SemanticPromptPrompt {
		return SemanticPromptPrompt
	}
	if p == SemanticPromptContinuation || other == SemanticPromptContinuation {
		return SemanticPromptContinuation
	}
	return SemanticPromptNone
}

const (
	maxColumns      = 0xffff
	rowOccMask      = uint64(0xffff)
	rowLoShift      = 16
	rowLoMask       = uint64(0xffff) << rowLoShift
	rowDirtyBit     = uint64(1) << 32
	rowBlankBit     = uint64(1) << 33
	rowTailZeroBit  = uint64(1) << 34
	rowHasExtrasBit = uint64(1) << 35
	rowStyledBit    = uint64(1) << 36
	rowPromptShift  = 37
	rowPromptMask   = uint64(0x3) << rowPromptShift
	rowLocShift     = 39
	rowLocMask      = uint64((1<<rowLocBits)-1) << rowLocShift
	loSaturated     = uint16(0xffff)
	blankRowBits    = uint64(loSaturated)<<rowLoShift | rowDirtyBit | rowTailZeroBit | rowBlankBit
)

// Row is the 8-byte row header stored in the ring; cells live in cellPages slots at its loc.
type Row struct {
	bits uint64
}

// Occ reports the occupancy watermark (exclusive last-written index).
func (r *Row) Occ() int { return int(r.bits & rowOccMask) }

func (r *Row) setOcc(occ int) {
	r.bits = r.bits&^rowOccMask | uint64(uint16(occ))
}

// TailZero reports whether cells [occ, len) are provably zero.
func (r *Row) TailZero() bool { return r.bits&rowTailZeroBit != 0 }

func (r *Row) setTailZero(on bool) {
	if on {
		r.bits |= rowTailZeroBit
	} else {
		r.bits &^= rowTailZeroBit
	}
}

// Blank: all-cells-zero memo; false says nothing (a lost memo is allowed).
func (r *Row) Blank() bool { return r.bits&rowBlankBit != 0 }

func (r *Row) setBlank(on bool) {
	if on {
		r.bits |= rowBlankBit
	} else {
		r.bits &^= rowBlankBit
	}
}

// Dirty gates renderer snapshot copy; true on New/Recycle forces copy.
func (r *Row) Dirty() bool { return r.bits&rowDirtyBit != 0 }

// SetDirty sets the snapshot-copy dirty bit.
func (r *Row) SetDirty(on bool) {
	if on {
		r.bits |= rowDirtyBit
	} else {
		r.bits &^= rowDirtyBit
	}
}

// HasExtras: may-reference bit mark sweep trusts; Reset/Recycle clear.
func (r *Row) HasExtras() bool { return r.bits&rowHasExtrasBit != 0 }

// SetHasExtras sets the may-reference-extras bit.
func (r *Row) SetHasExtras(on bool) {
	if on {
		r.bits |= rowHasExtrasBit
	} else {
		r.bits &^= rowHasExtrasBit
	}
}

// Styled: may-reference-style bit; a missing true frees a live style slot.
func (r *Row) Styled() bool { return r.bits&rowStyledBit != 0 }

// SetStyled sets the may-reference-style bit.
func (r *Row) SetStyled(on bool) {
	if on {
		r.bits |= rowStyledBit
	} else {
		r.bits &^= rowStyledBit
	}
}

// SemanticPrompt returns the row's OSC 133 mark.
func (r *Row) SemanticPrompt() SemanticPrompt {
	return SemanticPrompt((r.bits >> rowPromptShift) & 0x3)
}

// SetSemanticPrompt sets the row's OSC 133 mark.
func (r *Row) SetSemanticPrompt(p SemanticPrompt) {
	r.bits = r.bits&^rowPromptMask | uint64(p&0x3)<<rowPromptShift
}

func (r *Row) loc() uint32 {
	stored := uint32((r.bits & rowLocMask) >> rowLocShift)
	if stored == 0 {
		return noRowLoc
	}
	return stored - 1
}

func (r *Row) setLoc(loc uint32) {
	if loc == noRowLoc {
		r.clearLoc()
		return
	}
	r.bits = r.bits&^rowLocMask | uint64(loc+1)<<rowLocShift
}

func (r *Row) clearLoc() { r.bits &^= rowLocMask }

func (r *Row) loVal() uint16 { return uint16((r.bits & rowLoMask) >> rowLoShift) }

func (r *Row) setLo(lo uint16) {
	r.bits = r.bits&^rowLoMask | uint64(lo)<<rowLoShift
}

// lowerLo records a written column for Reset's sparse clear.
func (r *Row) lowerLo(col int) {
	c := min(uint32(col), uint32(loSaturated))
	if old := uint32(r.loVal()); c < old {
		r.bits -= uint64(old-c) << rowLoShift
	}
}

// touch is the pointer funnels' occ-tracking helper; marks Styled/dirty.
func (r *Row) touch(col int) {
	bits := r.bits
	if occ := col + 1; occ > int(bits&rowOccMask) {
		bits += uint64(uint16(occ) - uint16(bits))
	}
	c := min(uint32(col), uint32(loSaturated))
	if old := uint32(uint16((bits & rowLoMask) >> rowLoShift)); c < old {
		bits -= uint64(old-c) << rowLoShift
	}
	r.bits = (bits | rowStyledBit | rowDirtyBit) &^ rowBlankBit
}

type rowExtra struct {
	lineFlags    LineFlag
	exitCode     int
	commandStart bool
	commandLine  string
}

type rowExtrasTable struct {
	entries map[uint32]rowExtra
}

func (t *rowExtrasTable) get(loc uint32) rowExtra {
	if t == nil || t.entries == nil {
		return rowExtra{}
	}
	return t.entries[loc]
}

func (t *rowExtrasTable) set(loc uint32, e rowExtra) {
	if e.lineFlags == 0 && e.exitCode == 0 && !e.commandStart && e.commandLine == "" {
		if t != nil && t.entries != nil {
			delete(t.entries, loc)
		}
		return
	}
	if t.entries == nil {
		t.entries = make(map[uint32]rowExtra)
	}
	t.entries[loc] = e
}

func (t *rowExtrasTable) del(loc uint32) {
	if t != nil && t.entries != nil {
		delete(t.entries, loc)
	}
}

func (t *rowExtrasTable) clear() {
	if t != nil && t.entries != nil {
		clear(t.entries)
	}
}

// RowRef is a borrowed view of a storage row and its cell slot.
type RowRef struct {
	*Row
	cells  []Cell
	extras *rowExtrasTable
}

// Valid reports whether the view refers to a row.
func (r RowRef) Valid() bool { return r.Row != nil }

// rowMeta returns the row's side metadata from the grid extras table.
func (r RowRef) rowMeta() rowExtra {
	if r.Row == nil || r.extras == nil || r.loc() == noRowLoc {
		return rowExtra{}
	}
	return r.extras.get(r.loc())
}

func (r RowRef) updateRowMeta(mut func(*rowExtra)) {
	if r.Row == nil || r.extras == nil || r.loc() == noRowLoc {
		return
	}
	loc := r.loc()
	ext := r.extras.get(loc)
	mut(&ext)
	r.extras.set(loc, ext)
}

// CommandLine returns the shell-integration command line stamped on the row.
func (r RowRef) CommandLine() string { return r.rowMeta().commandLine }

// SetCommandLine sets the shell-integration command line stamped on the row.
func (r RowRef) SetCommandLine(line string) {
	r.updateRowMeta(func(e *rowExtra) { e.commandLine = line })
}

// CommandExitCode returns the OSC 133;D exit code carried by the row.
func (r RowRef) CommandExitCode() int { return r.rowMeta().exitCode }

// SetCommandExitCode sets the OSC 133;D exit code carried by the row.
func (r RowRef) SetCommandExitCode(code int) {
	r.updateRowMeta(func(e *rowExtra) { e.exitCode = code })
}

// hasCommandMeta reports whether the row carries command-line or exit metadata.
func (r RowRef) hasCommandMeta() bool {
	e := r.rowMeta()
	return e.commandLine != "" || e.exitCode != 0
}

// Len returns the number of cells in the row.
func (r RowRef) Len() int { return len(r.cells) }

// At returns a copy of the cell at column c (read-only); out-of-range columns return the zero cell.
func (r RowRef) At(c Column) Cell {
	if uint(c) < uint(len(r.cells)) {
		return r.cells[int(c)]
	}
	return 0
}

// Last returns last cell, nil if empty; writers sync tailZero/blank.
func (r RowRef) Last() *Cell {
	if len(r.cells) == 0 {
		return nil
	}
	return &r.cells[len(r.cells)-1]
}

// Mut returns a cell pointer for in-place mutation; advances occ, dirty; out-of-range returns nil.
func (r RowRef) Mut(c Column) *Cell {
	i := int(c)
	if r.Row == nil || uint(i) >= uint(len(r.cells)) {
		return nil
	}
	r.touch(i)
	return &r.cells[i]
}

// Put writes cell to column c; extras/style auto-mark may-reference bits; out-of-range is a no-op.
func (r RowRef) Put(c Column, cell Cell) {
	i := int(c)
	if r.Row == nil || uint(i) >= uint(len(r.cells)) {
		return
	}
	wasBlank, wasDirty := r.Blank(), r.Dirty()
	r.touch(i)
	if cell.ExtrasID() != 0 {
		r.SetHasExtras(true)
	}
	if cell.StyleID() != 0 {
		r.SetStyled(true)
	}
	r.cells[i] = cell
	// touch cleared memo; re-derive - a zero store changes nothing.
	if wasBlank {
		r.setBlank(cell == 0)
		if cell == 0 {
			r.SetDirty(wasDirty)
		}
	}
}

// noteWrite records a column written without touch (wrap-flag and spacer repairs).
func (r RowRef) noteWrite(col int) { r.lowerLo(col) }

// Range returns the read-only sub-slice [from, to); invalid ranges return nil.
func (r RowRef) Range(from, to Column) []Cell {
	lo, hi := int(from), int(to)
	if uint(hi) > uint(len(r.cells)) || uint(lo) > uint(hi) {
		return nil
	}
	return r.cells[lo:hi]
}

// All returns the read-only whole-row slice.
func (r RowRef) All() []Cell { return r.cells }

// MutRange: [from, to) in-place edits; marks occ/Styled/Dirty like Mut; invalid ranges return nil.
func (r RowRef) MutRange(from, to Column) []Cell {
	lo, hi := int(from), int(to)
	if r.Row == nil || uint(hi) > uint(len(r.cells)) || uint(lo) > uint(hi) {
		return nil
	}
	return r.mutRange(lo, hi)
}

// mutRange marks [lo, hi) for a caller that has validated the bounds.
func (r RowRef) mutRange(lo, hi int) []Cell {
	bits := r.bits
	if hi > int(uint16(bits)) {
		bits += uint64(uint16(hi) - uint16(bits))
	}
	c := min(uint32(lo), uint32(loSaturated))
	if old := uint32(uint16((bits & rowLoMask) >> rowLoShift)); c < old {
		bits -= uint64(old-c) << rowLoShift
	}
	r.bits = (bits | rowStyledBit | rowDirtyBit) &^ rowBlankBit
	return r.cells[lo:hi]
}

// MutAll: row for in-place edits, sets occ=len/Styled/dirty; see MutRange.
func (r RowRef) MutAll() []Cell {
	if r.Row == nil {
		return nil
	}
	r.setOcc(len(r.cells))
	r.setLo(0)
	r.bits = (r.bits | rowStyledBit | rowDirtyBit) &^ rowBlankBit
	return r.cells
}

// IsClear reports whether every cell in the row is empty.
func (r RowRef) IsClear() bool {
	for i := range r.cells {
		if !r.cells[i].IsEmpty() {
			return false
		}
	}
	return true
}

// Reset clears cells to pre-encoded FILL, dropping content/extras/wide.
func (r RowRef) Reset(fill Cell) {
	if len(r.cells) == 0 {
		slog.Error("serow: grid: reset on empty row; ignored")
		return
	}
	if r.Row != nil && r.extras != nil {
		r.extras.del(r.loc())
	}
	if fill == 0 {
		r.resetZero(r.cells)
	} else {
		r.resetFill(r.cells, fill)
	}
}

// resetCells resets a row with its cells, skipping empty-row bookkeeping for ring callers.
func (r *Row) resetCells(cells []Cell, fill Cell) {
	if fill == 0 {
		r.resetZero(cells)
		return
	}
	r.resetFill(cells, fill)
}

// resetZero clears a non-empty row to zero fill.
func (r *Row) resetZero(cells []Cell) {
	locBits := r.bits & rowLocMask
	bits := r.bits
	// def erase of zero row is bit-identical: skip memset + dirty mark.
	if bits&rowBlankBit != 0 && (bits>>rowPromptShift)&0x3 == 0 {
		bits &^= rowOccMask | rowLoMask | rowHasExtrasBit | rowStyledBit | rowPromptMask
		r.bits = bits | uint64(loSaturated)<<rowLoShift | rowTailZeroBit
		return
	}
	length := len(cells)
	occ := int(bits & rowOccMask)
	tailZero := bits&rowTailZeroBit != 0
	// tailZero is the only sound proof that [occ, len) already holds zero.
	if occ < length && !tailZero {
		occ = length
	}
	lo := min(int(uint16((bits&rowLoMask)>>rowLoShift)), length)
	if lo < occ {
		clear(cells[lo:occ])
	}
	newBits := locBits | uint64(loSaturated)<<rowLoShift | rowDirtyBit | rowBlankBit
	if occ == length || tailZero {
		newBits |= rowTailZeroBit
	}
	r.bits = newBits
}

// resetFill fills a non-empty row with a nonzero cell.
func (r *Row) resetFill(cells []Cell, fill Cell) {
	for i := range cells {
		cells[i] = fill
	}
	r.bits = r.bits&rowLocMask | rowDirtyBit | rowStyledBit
}

// scanRange returns the columns that can hold nonzero cells.
func (r RowRef) scanRange() (int, int) {
	lo := min(int(r.loVal()), len(r.cells))
	hi := len(r.cells)
	if r.TailZero() && r.Occ() < hi {
		hi = r.Occ()
	}
	if hi < lo {
		return lo, lo
	}
	return lo, hi
}

// ClearTail zeroes [from, len) and pulls the occupancy watermark back; out-of-range is a no-op.
func (r RowRef) ClearTail(from Column) {
	lo := int(from)
	if r.Row == nil || lo < 0 || lo > len(r.cells) {
		return
	}
	clear(r.cells[lo:])
	if lo <= r.Occ() {
		r.setOcc(lo)
		r.setTailZero(true)
	}
	// Past the watermark the tail marker cannot be established from this write.
	r.bits = (r.bits | rowStyledBit | rowDirtyBit) &^ rowBlankBit
}

// LineLength reports the occupied column length, scanning from the right.
func (r RowRef) LineLength() Column {
	if len(r.cells) == 0 {
		return 0
	}
	if r.cells[len(r.cells)-1].WrapLine() {
		return Column(len(r.cells))
	}
	for i, cell := range slices.Backward(r.cells) {

		if cell.Char() != 0 || cell.HasExtra() {
			return Column(i + 1)
		}
	}
	return 0
}

// RowBuf is an owned row used outside the ring: reflow, decoding, below rows and tests.
type RowBuf struct {
	Cells []Cell
	Row
	lineFlags   LineFlag
	exitCode    int
	commandLine string
}

func (b *RowBuf) ref() RowRef {
	return RowRef{Row: &b.Row, cells: b.Cells}
}

// NewRow creates a blank owned row of columns cells. Columns >= 1.
func NewRow(columns int) RowBuf {
	if columns < 1 {
		slog.Error("serow: grid: row columns must be >= 1; clamping to 1", "columns", columns)
		columns = 1
	}
	if columns > maxColumns {
		slog.Error("serow: grid: row columns exceed max; clamping", "columns", columns, "max", maxColumns)
		columns = maxColumns
	}
	return RowBuf{Cells: make([]Cell, columns), bits: blankRowBits}
}

// Len returns the number of cells in the row.
func (b *RowBuf) Len() int { return len(b.Cells) }

// At returns a copy of the cell at column c (read-only); out-of-range columns return the zero cell.
func (b *RowBuf) At(c Column) Cell {
	if uint(c) < uint(len(b.Cells)) {
		return b.Cells[int(c)]
	}
	return 0
}

// Last returns last cell, nil if empty; writers sync tailZero/blank.
func (b *RowBuf) Last() *Cell {
	if len(b.Cells) == 0 {
		return nil
	}
	return &b.Cells[len(b.Cells)-1]
}

// Mut returns a cell pointer for in-place mutation; advances occ, dirty.
func (b *RowBuf) Mut(c Column) *Cell { return b.ref().Mut(c) }

// Put writes cell to column c; extras/style auto-mark may-reference bits.
func (b *RowBuf) Put(c Column, cell Cell) { b.ref().Put(c, cell) }

func (b *RowBuf) noteWrite(col int) { b.ref().noteWrite(col) }

// Range returns the read-only sub-slice [from, to); invalid ranges return nil.
func (b *RowBuf) Range(from, to Column) []Cell {
	lo, hi := int(from), int(to)
	if uint(hi) > uint(len(b.Cells)) || uint(lo) > uint(hi) {
		return nil
	}
	return b.Cells[lo:hi]
}

// All returns the read-only whole-row slice.
func (b *RowBuf) All() []Cell { return b.Cells }

// MutRange: [from, to) in-place edits; marks occ/Styled/Dirty like Mut.
func (b *RowBuf) MutRange(from, to Column) []Cell { return b.ref().MutRange(from, to) }

// MutAll: row for in-place edits, sets occ=len/Styled/dirty; see MutRange.
func (b *RowBuf) MutAll() []Cell { return b.ref().MutAll() }

// CopyFrom copies src into self, reusing Cells; does not touch Dirty.
func (b *RowBuf) CopyFrom(src *RowBuf) {
	b.Cells = append(b.Cells[:0], src.Cells...)
	dirty := b.Dirty()
	hdr := src.Row
	hdr.clearLoc()
	if dirty {
		hdr.bits |= rowDirtyBit
	} else {
		hdr.bits &^= rowDirtyBit
	}
	b.Row = hdr
	b.lineFlags = src.lineFlags
	b.exitCode = src.exitCode
	b.commandLine = src.commandLine
}

// Recycle resets a row to a blank columns-wide row, reusing Inner.
func (b *RowBuf) Recycle(columns int) {
	if columns < 1 {
		slog.Error("serow: grid: row columns must be >= 1; clamping to 1", "columns", columns)
		columns = 1
	}
	if columns > maxColumns {
		columns = maxColumns
	}
	if cap(b.Cells) >= columns {
		b.Cells = b.Cells[:columns]
		clear(b.Cells)
	} else {
		b.Cells = make([]Cell, columns)
	}
	b.Row = Row{bits: blankRowBits}
	b.lineFlags = 0
	b.exitCode = 0
	b.commandLine = ""
}

// growFillCell returns the cell a grow extends into newly exposed columns.
func growFillCell(cells []Cell, columns int) Cell {
	if columns > 0 && columns <= len(cells) {
		if c := cells[columns-1]; c != 0 && c.IsFill() {
			return c
		}
	}
	return 0
}

// Grow appends blank cells up to columns; a real growth must mark Dirty.
func (b *RowBuf) Grow(columns int) {
	if columns > maxColumns {
		slog.Error("serow: grid: row columns exceed max; clamping", "columns", columns, "max", maxColumns)
		columns = maxColumns
	}
	if len(b.Cells) >= columns {
		return
	}
	old := len(b.Cells)
	b.Cells = slices.Grow(b.Cells, columns-old)[:columns]
	clear(b.Cells[old:])
	if fill := growFillCell(b.Cells, old); fill != 0 {
		for i := old; i < len(b.Cells); i++ {
			b.Cells[i] = fill
		}
		b.setTailZero(false)
		b.setBlank(false)
		if !fill.IsBGOnly() && fill.StyleID() != 0 {
			b.SetStyled(true)
		}
	}
	b.SetDirty(true)
}

// TruncateColumns drops cells beyond columns; no occ content beyond.
func (b *RowBuf) TruncateColumns(columns int) {
	if len(b.Cells) > columns {
		b.Cells = b.Cells[:columns]
		if b.Occ() > columns {
			b.setOcc(columns)
		}
		if columns < int(loSaturated) && int(b.loVal()) > columns {
			b.setLo(uint16(columns))
		}
		b.SetDirty(true)
	}
}

// Shrink truncates and returns the detached trailing cells (reflow).
func (b *RowBuf) Shrink(columns int) []Cell {
	if len(b.Cells) <= columns {
		return nil
	}
	oldLen := len(b.Cells)
	newRow := b.Cells[columns:oldLen:oldLen]
	fill := growFillCell(b.Cells, columns)
	b.Cells = b.Cells[:columns]
	if columns < int(loSaturated) && int(b.loVal()) > columns {
		b.setLo(uint16(columns))
	}
	idx := len(newRow)
	for idx > 0 && newRow[idx-1] == fill {
		idx--
	}
	newRow = newRow[:idx]
	if b.Occ() > columns {
		b.setOcc(columns)
	}
	b.SetDirty(true)
	if len(newRow) == 0 {
		return nil
	}
	return newRow
}

// Append appends cells to the row, marking occ/dirty/hasExtras.
func (b *RowBuf) Append(vec []Cell) {
	old := len(b.Cells)
	b.setOcc(b.Occ() + len(vec))
	b.lowerLo(old)
	b.bits |= rowDirtyBit | rowHasExtrasBit | rowStyledBit
	b.Cells = append(b.Cells, vec...)
	if b.TailZero() {
		start := max(b.Occ()-old, 0)
		for i := start; i < len(vec); i++ {
			if vec[i] != 0 {
				b.setTailZero(false)
				break
			}
		}
	}
	if b.Blank() {
		for i := range vec {
			if vec[i] != 0 {
				b.setBlank(false)
				break
			}
		}
	}
}

// AppendFrontOf moves the first count cells of src onto self's end.
func (b *RowBuf) AppendFrontOf(src *RowBuf, count int) {
	old := len(b.Cells)
	b.Cells = append(b.Cells, src.Cells[:count]...)
	b.setOcc(b.Occ() + count)
	b.lowerLo(old)
	b.bits |= rowDirtyBit | rowHasExtrasBit | rowStyledBit
	b.bits &^= rowTailZeroBit | rowBlankBit
	copy(src.Cells, src.Cells[count:])
	src.Cells = src.Cells[:len(src.Cells)-count]
	if src.Occ() > count {
		src.setOcc(src.Occ() - count)
	} else {
		src.setOcc(0)
	}
	if lo := uint32(src.loVal()); lo > uint32(count) {
		src.setLo(uint16(lo - uint32(count)))
	} else {
		src.setLo(0)
	}
	src.SetDirty(true)
}

// AppendFront prepends vec in place.
func (b *RowBuf) AppendFront(vec []Cell) {
	n := len(vec)
	b.setOcc(b.Occ() + n)
	b.setLo(0)
	b.bits |= rowDirtyBit | rowHasExtrasBit | rowStyledBit
	if cap(b.Cells)-len(b.Cells) >= n {
		oldLen := len(b.Cells)
		b.Cells = b.Cells[:oldLen+n]
		copy(b.Cells[n:], b.Cells[:oldLen])
		copy(b.Cells[:n], vec)
	} else {
		vec = append(vec, b.Cells...)
		b.Cells = vec
	}
	b.bits &^= rowTailZeroBit | rowBlankBit
}

// IsClear reports whether every cell in the row is empty.
func (b *RowBuf) IsClear() bool { return b.ref().IsClear() }

// FromVec builds an owned Row from a pre-built slice; tailZero/blank stay false.
func FromVec(vec []Cell, occ int) RowBuf {
	return RowBuf{
		Cells: vec,
		bits:  uint64(uint16(occ)) | rowDirtyBit | rowHasExtrasBit | rowStyledBit,
	}
}

// SetOcc restores the occupancy watermark without touching cells (snapshot decode).
func (b *RowBuf) SetOcc(occ int) {
	occ = max(0, min(occ, len(b.Cells)))
	b.setOcc(occ)
}

// SetTailZero restores the tail-zero proof flag (snapshot decode).
func (b *RowBuf) SetTailZero(on bool) { b.setTailZero(on) }

// Reset clears cells to pre-encoded FILL, dropping content/extras/wide.
func (b *RowBuf) Reset(fill Cell) {
	b.ref().Reset(fill)
	b.lineFlags = 0
	b.exitCode = 0
	b.commandLine = ""
}

// ClearTail zeroes [from, len) and pulls the occupancy watermark back so the tail skip holds.
func (b *RowBuf) ClearTail(from Column) { b.ref().ClearTail(from) }

// LineLength reports the occupied column length, scanning from the right.
func (b *RowBuf) LineLength() Column { return b.ref().LineLength() }

// LineFlags returns ingress-specific row metadata (console prompt/command bits).
func (b *RowBuf) LineFlags() LineFlag { return b.lineFlags }

// SetLineFlags sets ingress-specific row metadata.
func (b *RowBuf) SetLineFlags(flags LineFlag) { b.lineFlags = flags }

// CommandExitCode returns the console OSC 133;D exit code.
func (b *RowBuf) CommandExitCode() int { return b.exitCode }

// SetCommandExitCode sets the console OSC 133;D exit code.
func (b *RowBuf) SetCommandExitCode(code int) { b.exitCode = code }

// CommandLine returns the shell-integration command line stamped on the row.
func (b *RowBuf) CommandLine() string { return b.commandLine }

// SetCommandLine sets the shell-integration command line stamped on the row.
func (b *RowBuf) SetCommandLine(line string) { b.commandLine = line }

// CommandStart reports whether this row is the prompt that started a command.
func (b *RowBuf) CommandStart() bool { return b.lineFlags&lineCommandStart != 0 }

// SetCommandStart sets the prompt-ran-a-command metadata.
func (b *RowBuf) SetCommandStart(on bool) {
	if on {
		b.lineFlags |= lineCommandStart
	} else {
		b.lineFlags &^= lineCommandStart
	}
}
