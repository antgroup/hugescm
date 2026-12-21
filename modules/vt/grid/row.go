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

// Row: one grid row; occ/dirty bits feed Reset tail-skips, snapshots.
type Row struct {
	Inner []Cell
	occ   int
	// HasExtras: may-reference bit mark sweep trusts; Reset/Recycle clear.
	HasExtras bool
	// Styled: may-reference-style bit; a missing true frees a live style slot.
	Styled         bool
	SemanticPrompt SemanticPrompt
	// LineFlags is ingress-specific row metadata (console prompt/command bits).
	LineFlags LineFlag
	// CommandLine is the shell-integration command line attached to a
	// prompt row (OSC 133;C cmdline or OSC 633;E).
	CommandLine string
	// CommandExitCode is the OSC 133;D exit code of the command started
	// at this prompt row (0 when clean or unknown).
	CommandExitCode int
	// Dirty gates renderer snapshot copy; true on New/Recycle forces copy.
	Dirty bool
	// tailZero: cells [occ, len) zero; writers past occ must clear it.
	tailZero bool
	// blank: all-cells-zero memo; true implies tailZero, false means nothing.
	blank bool
}

// NewRow creates a blank terminal row of columns cells. Columns >= 1.
func NewRow(columns int) Row {
	if columns < 1 {
		slog.Error("serow: grid: row columns must be >= 1; clamping to 1", "columns", columns)
		columns = 1
	}
	return Row{Inner: make([]Cell, columns), Dirty: true, tailZero: true, blank: true}
}

// newRows builds count blank rows over one cell arena; each row is capped at columns so growth reallocates instead of spilling into its neighbour.
func newRows(columns, count int) []Row {
	if count <= 0 {
		return nil
	}
	columns = max(columns, 1)
	cells := make([]Cell, columns*count)
	rows := make([]Row, count)
	for i := range rows {
		start := i * columns
		rows[i] = Row{Inner: cells[start : start+columns : start+columns], Dirty: true, tailZero: true, blank: true}
	}
	return rows
}

// Len returns the number of cells in the row.
func (r *Row) Len() int { return len(r.Inner) }

// At returns a copy of the cell at column c (read-only).
func (r *Row) At(c Column) Cell { return r.Inner[int(c)] }

// Last returns last cell, nil if empty; writers sync tailZero/blank.
func (r *Row) Last() *Cell {
	if len(r.Inner) == 0 {
		return nil
	}
	return &r.Inner[len(r.Inner)-1]
}

// touch is the pointer funnels' occ-tracking helper; marks Styled/dirty.
func (r *Row) touch(col int) {
	if col+1 > r.occ {
		r.occ = col + 1
	}
	r.Styled = true
	r.Dirty = true
	r.blank = false
}

// Mut returns a cell pointer for in-place mutation; advances occ, dirty.
func (r *Row) Mut(c Column) *Cell {
	i := int(c)
	r.touch(i)
	return &r.Inner[i]
}

// Put writes cell to column c; extras/style auto-mark may-reference bits.
func (r *Row) Put(c Column, cell Cell) {
	i := int(c)
	wasBlank, wasDirty := r.blank, r.Dirty
	r.touch(i)
	if cell.ExtrasID() != 0 {
		r.HasExtras = true
	}
	if cell.StyleID() != 0 {
		r.Styled = true
	}
	r.Inner[i] = cell
	// touch cleared memo; re-derive - a zero store changes nothing.
	if wasBlank {
		r.blank = cell == 0
		if cell == 0 {
			r.Dirty = wasDirty
		}
	}
}

// Range returns the read-only sub-slice [from, to).
func (r *Row) Range(from, to Column) []Cell { return r.Inner[int(from):int(to)] }

// All returns the read-only whole-row slice.
func (r *Row) All() []Cell { return r.Inner }

// MutRange: [from, to) in-place edits; marks occ/Styled/Dirty like Mut.
func (r *Row) MutRange(from, to Column) []Cell {
	if int(to) > r.occ {
		r.occ = int(to)
	}
	r.Styled = true
	r.Dirty = true
	r.blank = false
	return r.Inner[int(from):int(to)]
}

// MutAll: row for in-place edits, sets occ=len/Styled/dirty; see MutRange.
func (r *Row) MutAll() []Cell {
	r.occ = len(r.Inner)
	r.Styled = true
	r.Dirty = true
	r.blank = false
	return r.Inner
}

// CopyFrom copies src into self, reusing Inner; does not touch Dirty.
func (r *Row) CopyFrom(src *Row) {
	r.Inner = append(r.Inner[:0], src.Inner...)
	r.occ = src.occ
	r.HasExtras = src.HasExtras
	r.Styled = src.Styled
	r.SemanticPrompt = src.SemanticPrompt
	r.LineFlags = src.LineFlags
	r.CommandLine = src.CommandLine
	r.CommandExitCode = src.CommandExitCode
	r.tailZero = src.tailZero // same occ, same tail events
	r.blank = src.blank
}

// Recycle resets a pooled row to a blank columns-wide row, reusing Inner.
func (r *Row) Recycle(columns int) {
	if columns < 1 {
		slog.Error("serow: grid: row columns must be >= 1; clamping to 1", "columns", columns)
		columns = 1
	}
	blank := Cell(0)
	r.Inner = r.Inner[:0]
	for len(r.Inner) < columns {
		r.Inner = append(r.Inner, blank)
	}
	r.occ = 0
	r.HasExtras = false
	r.Styled = false
	r.SemanticPrompt = SemanticPromptNone
	r.LineFlags = 0
	r.CommandLine = ""
	r.CommandExitCode = 0
	r.Dirty = true
	r.tailZero = true
	r.blank = true
}

// Grow appends blank cells up to columns; a real growth must mark Dirty.
func (r *Row) Grow(columns int) {
	if len(r.Inner) >= columns {
		return
	}
	blank := Cell(0)
	for len(r.Inner) < columns {
		r.Inner = append(r.Inner, blank)
	}
	r.Dirty = true
}

// TruncateColumns drops cells beyond columns; no occ content beyond.
func (r *Row) TruncateColumns(columns int) {
	if len(r.Inner) > columns {
		r.Inner = r.Inner[:columns]
		if r.occ > columns {
			r.occ = columns
		}
		r.Dirty = true
	}
}

// Shrink truncates and returns the detached trailing cells (reflow).
func (r *Row) Shrink(columns int) []Cell {
	if len(r.Inner) <= columns {
		return nil
	}
	newRow := slices.Clone(r.Inner[columns:])
	r.Inner = r.Inner[:columns]
	idx := 0
	for i, n := range slices.Backward(newRow) {
		if !n.IsEmpty() {
			idx = i + 1
			break
		}
	}
	newRow = newRow[:idx]
	if r.occ > columns {
		r.occ = columns
	}
	r.Dirty = true
	if len(newRow) == 0 {
		return nil
	}
	return newRow
}

// Append appends cells to the row, marking occ/dirty/hasExtras.
func (r *Row) Append(vec []Cell) {
	r.occ += len(vec)
	r.Dirty = true
	r.HasExtras = true
	r.Styled = true
	r.Inner = append(r.Inner, vec...)
	// Cells above old occ ride inside new occ; tailZero region unchanged.
	if r.blank {
		for i := range vec {
			if vec[i] != 0 {
				r.blank = false
				break
			}
		}
	}
}

// AppendFrontOf moves the first count cells of src onto self's end.
func (r *Row) AppendFrontOf(src *Row, count int) {
	r.Inner = append(r.Inner, src.Inner[:count]...)
	r.occ += count
	r.Dirty = true
	r.HasExtras = true
	r.Styled = true
	r.tailZero = false
	r.blank = false
	src.Inner = src.Inner[count:]
	if src.occ > count {
		src.occ -= count
	} else {
		src.occ = 0
	}
	src.Dirty = true
}

// AppendFront prepends vec in place.
func (r *Row) AppendFront(vec []Cell) {
	r.occ += len(vec)
	r.Dirty = true
	r.HasExtras = true
	r.Styled = true
	vec = append(vec, r.Inner...)
	r.Inner = vec
	r.tailZero = false
	r.blank = false
}

// Blank: all-cells-zero memo; false says nothing (a lost memo is allowed).
func (r *Row) Blank() bool { return r.blank }

// IsClear reports whether every cell in the row is empty.
func (r *Row) IsClear() bool {
	for i := range r.Inner {
		if !r.Inner[i].IsEmpty() {
			return false
		}
	}
	return true
}

// FromVec builds a Row from a pre-built slice; tailZero/blank stay false.
func FromVec(vec []Cell, occ int) Row {
	return Row{Inner: vec, occ: occ, HasExtras: true, Styled: true, Dirty: true}
}

// Reset clears cells to pre-encoded FILL, dropping content/extras/wide.
func (r *Row) Reset(fill Cell) {
	if len(r.Inner) == 0 {
		slog.Error("serow: grid: reset on empty row; ignored")
		return
	}
	def := fill == 0
	// def erase of zero row is bit-identical: skip memset + dirty mark.
	if def && r.blank && r.SemanticPrompt == SemanticPromptNone && r.CommandLine == "" && r.CommandExitCode == 0 {
		r.occ = 0
		r.HasExtras = false
		r.Styled = false
		r.LineFlags = 0
		r.CommandLine = ""
		r.CommandExitCode = 0
		r.tailZero = true
		return
	}
	length := len(r.Inner)
	occ := r.occ
	// tailZero is the only sound proof that [occ, len) already holds fill.
	if occ < length && (!r.tailZero || !def) {
		occ = length
	}
	if occ == length {
		if def {
			// Def-fill whole-row: memclr beats the per-cell 8B store loop.
			clear(r.Inner)
		} else {
			for i := range r.Inner {
				r.Inner[i] = fill
			}
		}
	} else if def {
		clear(r.Inner[:occ])
	} else {
		for i := 0; i < occ; i++ {
			r.Inner[i] = fill
		}
	}
	r.occ = 0
	r.HasExtras = false
	r.Styled = !def
	r.SemanticPrompt = SemanticPromptNone
	r.LineFlags = 0
	r.CommandLine = ""
	r.CommandExitCode = 0
	r.Dirty = true
	// cells [occ, len) written or tail already zero; tailZero contract holds.
	r.tailZero = def && (occ == length || r.tailZero)
	// def fill leaves zero Cell; erase with bg is not blank (ghostty rule).
	r.blank = def
}

// Occ reports the occupancy watermark (exclusive last-written index).
func (r *Row) Occ() int { return r.occ }

// TailZero reports whether cells [occ, len) are provably zero.
func (r *Row) TailZero() bool { return r.tailZero }

// ClearTail zeroes [from, len) and pulls the occupancy watermark back so the tail skip holds.
func (r *Row) ClearTail(from Column) {
	lo := int(from)
	clear(r.Inner[lo:])
	if lo <= r.occ {
		r.occ = lo
		r.tailZero = true
	}
	// Past the watermark the tail marker cannot be established from this write.
	r.Styled = true
	r.Dirty = true
	r.blank = false
}

// LineLength reports the occupied column length, scanning from the right.
func (r *Row) LineLength() Column {
	if len(r.Inner) == 0 {
		return 0
	}
	if r.Inner[len(r.Inner)-1].WrapLine() {
		return Column(len(r.Inner))
	}
	for index, cell := range slices.Backward(r.Inner) {

		if cell.Char() != 0 || cell.HasExtra() {
			return Column(index + 1)
		}
	}
	return 0
}
