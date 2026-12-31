// Printing, wide seams, and cursor write primitives.

package crosswords

import (
	"unicode/utf8"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// writeAtCursor overwrites the cell under the cursor with c (advancing occ/dirty).
func (t *Crosswords) writeAtCursor(c grid.Cell) {
	*t.grid.CellMut(t.grid.CursorPos()) = c
}

// writeCursorCharWith is the per-cell write primitive; wide-pair halves repair here, and the OSC 66 overwrite rules gate every write at this seam.
func (t *Crosswords) writeCursorCharWith(cs StandardCharset, c rune) {
	t.gateBlocksForPrint(1)
	t.cleanWideSeam()
	cell := t.cellTemplate().WithChar(cs.Map(c))
	// No clone: the Extras id is interned content; note the row for the sweep walk.
	t.writeAtCursor(cell)
	if cell.ExtrasID() != 0 {
		t.grid.NoteExtras(t.grid.CursorPos().Row)
	}
}

// zeroWidthTarget resolves the attach cell; deferred wrap or col 0 gives ok=false.
func (t *Crosswords) zeroWidthTarget() (grid.Pos, bool) {
	if t.grid.CursorShouldWrap() {
		return grid.Pos{}, false
	}
	pos := t.grid.CursorPos()
	if pos.Col == 0 {
		return grid.Pos{}, false
	}
	target := grid.NewPos(pos.Row, pos.Col-1)
	if t.grid.Cell(target).Wide() == grid.WideSpacer {
		if pos.Col < 2 {
			return grid.Pos{}, false
		}
		target = grid.NewPos(pos.Row, pos.Col-2)
	}
	return target, true
}

// maxZeroWidthPerCell caps combining marks per cell; later marks drop (rio #2041).
const maxZeroWidthPerCell = 64

// attachCombining appends a zero-width mark to the preceding glyph; the cursor stays.
func (t *Crosswords) attachCombining(c rune) {
	target, ok := t.zeroWidthTarget()
	if !ok && t.grid.CursorShouldWrap() && !t.mode.Has(ModeGraphemeCluster) {
		// Ghostty attaches a lone combining mark to the parked cursor cell itself.
		target, ok = t.grid.CursorPos(), true
	}
	if !ok {
		return
	}
	// Overwrite rule ①: a mark joins the preceding multicell — Row and body-row followers both resolve to the block lead, or the mark would vanish off-lead.
	if cell := t.grid.Cell(target); cell.HasTextBlockRow() || cell.HasTextBlockBelow() {
		if lead, _, ok := textBlockLeadOf(t.grid, target); ok {
			target = lead
		}
	}
	cell := t.grid.CellMut(target)
	// COW: append to a clone of the interned slot; slots are shared across equal-content cells.
	ext := grid.CellExtra{}
	if old := t.grid.ExtrasContent(cell.ExtrasID()); old != nil {
		if utf8.RuneCountInString(old.ZeroWidth) >= maxZeroWidthPerCell {
			return // cap reached: drop the mark, keep the cell's existing extras.
		}
		ext = grid.CloneCellExtra(*old)
	}
	ext.ZeroWidth += string(c)
	if id := t.grid.ExtrasAlloc(ext); id != 0 {
		*cell = cell.WithExtrasID(id)
		*cell = cell.AddMarks(grid.FlagGrapheme)
		t.grid.NoteExtras(target.Row)
		// The attach bypasses write-path damage bookkeeping — mark the row or it never repaints.
		t.markLineDirty(int(target.Row))
	}
	// id == 0: the extras table is exhausted; only the new mark is lost.
}

// cleanWideSeam clears the orphaned wide half before an overwrite (write side of the seam).
func (t *Crosswords) cleanWideSeam() {
	cur := t.grid.CursorCell()
	switch cur.Wide() {
	case grid.WideWide:
		// Overwriting the lead makes its spacer at col+1 an orphaned narrow blank.
		pos := t.grid.CursorPos()
		if pos.Col < t.grid.LastColumn() {
			p := t.grid.CellMut(grid.NewPos(pos.Row, pos.Col+1))
			*p = p.WithWide(grid.WideNarrow)
		}
	case grid.WideSpacer:
		// Overwriting the spacer: clear the lead's cell, keep WRAPLINE.
		pos := t.grid.CursorPos()
		if pos.Col > 0 {
			lead := t.grid.CellMut(grid.NewPos(pos.Row, pos.Col-1))
			*lead = grid.MakeCell(0, 0, 0, lead.RebuildMarks(), grid.WideNarrow)
		}
	default:
		return // fast path: cursor cell isn't a wide half.
	}
	// A write at col 0/1 may sever the cross-row LeadingSpacer closing the previous row — clear it.
	pos := t.grid.CursorPos()
	if pos.Col <= 1 && pos.Row != t.grid.TopmostLine() {
		prev := t.grid.CellMut(grid.NewPos(pos.Row-1, t.grid.LastColumn()))
		if prev.Wide() == grid.WideLeadingSpacer {
			*prev = prev.WithWide(grid.WideNarrow)
		}
	}
}

// splitWideSeam clears wide pairs a boundary mutation would split (erase side of the seam).
func (t *Crosswords) splitWideSeam(row grid.Line, col int, blank grid.Cell) {
	cols := t.grid.Columns()
	// Boundary right of the final cell: retrim stale pre-wrap padding.
	if col >= cols {
		last := t.grid.LastColumn()
		if c := t.grid.CellMut(grid.NewPos(row, last)); c.Wide() == grid.WideLeadingSpacer {
			*c = c.WithWide(grid.WideNarrow)
		}
		return
	}
	// A wide char at col 0 pairs with a LeadingSpacer on the previous row.
	if col <= 1 && row != t.grid.TopmostLine() &&
		t.grid.Cell(grid.NewPos(row, 0)).Wide() == grid.WideWide {
		prev := t.grid.CellMut(grid.NewPos(row-1, t.grid.LastColumn()))
		if prev.Wide() == grid.WideLeadingSpacer {
			*prev = prev.WithWide(grid.WideNarrow)
			if prevRow := int(row) - 1; prevRow >= 0 {
				t.markLineDirty(prevRow)
			}
		}
	}
	if col == 0 {
		return
	}
	// Interior boundary: erase the whole pair whose lead sits at col-1.
	if t.grid.Cell(grid.NewPos(row, grid.Column(col-1))).Wide() == grid.WideWide {
		t.clearPairPreservingWrapline(row, col-1, blank)
	}
}

// clearPairPreservingWrapline blanks both halves, keeping each cell's WRAPLINE bit.
func (t *Crosswords) clearPairPreservingWrapline(row grid.Line, col int, blank grid.Cell) {
	cols := t.grid.Columns()
	for c := col; c < min(col+2, cols); c++ {
		cell := t.grid.CellMut(grid.NewPos(row, grid.Column(c)))
		wrap := cell.Marks().Has(grid.FlagWrapLine)
		*cell = blank
		if wrap {
			*cell = cell.AddMarks(grid.FlagWrapLine)
		}
	}
}

// shiftRowRight shifts [col, cols) right by n so an IRM print of width n writes into freed room.
func (t *Crosswords) shiftRowRight(pos grid.Pos, n int) {
	if int(pos.Col) >= t.grid.Columns() {
		return
	}
	row := t.grid.Row(pos.Row)
	slc := row.MutRange(pos.Col, grid.Column(t.grid.Columns()))
	for i := len(slc) - 1; i >= n; i-- {
		slc[i] = slc[i-n]
	}
}
