package crosswords

import (
	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// OSC 66 edit controls erase whole every block an edit would tear (kitty text-sizing spec, "Interaction with other terminal controls"); kept divergence: IRM insert does not shift blocks right.

// blockKill decides whether a block owning a touched cell must be erased whole; lead is the anchor, w/h the on-grid extent.
type blockKill func(lead grid.Pos, w, h int) bool

// eraseBlocksTouching blanks every block owning a touched cell in [top,end) x [left,right) that kill accepts (nil = all); skipped cells (FlagProtected) are not touches, so guarded blocks survive.
func (t *Crosswords) eraseBlocksTouching(top, end grid.Line, left, right int, blank grid.Cell, skipped func(grid.Cell) bool, kill blockKill) {
	if !t.anyTextBlocks {
		return
	}
	screen := t.grid.ScreenLines()
	cols := t.grid.Columns()
	for r := int(top); r < int(end) && r < screen; r++ {
		if r < 0 {
			continue
		}
		l := grid.Line(int32(r))
		row := t.grid.Row(l)
		for c := left; c < right && c < cols; c++ {
			cell := row.At(grid.Column(c))
			if skipped != nil && skipped(cell) {
				continue
			}
			if !cell.HasTextBlockRow() && !cell.HasTextBlockBelow() && cell.ExtrasID() == 0 {
				continue
			}
			lead, tb, ok := textBlockLeadOf(t.grid, grid.NewPos(l, grid.Column(c)))
			if !ok {
				continue
			}
			w, h := t.TextBlockExtent(tb)
			if kill != nil && !kill(lead, w, h) {
				continue
			}
			t.eraseTextBlockAt(t.grid, lead, blank)
		}
	}
}

// keepUnprotected is the selective-erase touch filter: guarded cells survive the pending fill, so they must not count as block touches.
func keepUnprotected(c grid.Cell) bool { return c.HasProtected() }

// eraseBlocksForResize blanks every block on g the pending reflow can tear (spec "Wrapping and overwriting behavior": resizing may lose blocks): width past the new columns or multi-row astride surgery rows and viewport/history cuts.
func (t *Crosswords) eraseBlocksForResize(g *grid.Grid, oldCols, newCols, newRows int) {
	if !t.anyTextBlocks {
		return
	}
	oldRows := g.ScreenLines()
	push := 0
	if oldRows > newRows {
		if r := int(g.CursorPos().Row) + 1; r > newRows {
			push = r - newRows
		}
	}
	grow, shrink := newCols > oldCols, newCols < oldCols
	blank := grid.MakeCell(0, g.CursorTemplate().StyleID(), 0, 0, grid.WideNarrow)
	for r := range oldRows {
		l := grid.Line(int32(r))
		row := g.Row(l)
		for c := range oldCols {
			cell := row.At(grid.Column(c))
			if !cell.HasTextBlockRow() && !cell.HasTextBlockBelow() && cell.ExtrasID() == 0 {
				continue
			}
			lead, tb, ok := textBlockLeadOf(g, grid.NewPos(l, grid.Column(c)))
			if !ok {
				continue
			}
			w, h := t.TextBlockExtent(tb)
			bottom := int(lead.Row) + h - 1
			kill := (newCols != oldCols && int(lead.Col)+w > newCols) ||
				(shrink && h > 1 && rowOverflowBelow(g, int(lead.Row), bottom, newCols)) ||
				(grow && h > 1 && rowWrapAbove(g, int(lead.Row)-1, bottom-1, newCols)) ||
				(oldRows > newRows && ((int(lead.Row) < push && bottom >= push) ||
					(int(lead.Row) < push+newRows && bottom >= push+newRows)))
			if kill {
				t.eraseTextBlockAt(g, lead, blank)
			}
		}
	}
}

// rowOverflowBelow reports any row in [top, bottom] holding cells past newCols: shrink reflow wraps them onto inserted rows that split multi-row blocks.
func rowOverflowBelow(g *grid.Grid, top, bottom, newCols int) bool {
	for k := max(top, 0); k <= bottom && k < g.ScreenLines(); k++ {
		if g.Row(grid.Line(int32(k))).Occ() > newCols {
			return true
		}
	}
	return false
}

// rowWrapAbove reports any row in [top, bottom] whose tail soft-wraps into its successor (grow reflow merges downward, tearing multi-row blocks); length compares against the NEW width (shouldReflowRow semantics).
func rowWrapAbove(g *grid.Grid, top, bottom, newCols int) bool {
	for k := max(top, 0); k <= bottom && k < g.ScreenLines(); k++ {
		row := g.Row(grid.Line(int32(k)))
		if n := row.Len(); n > 0 && n < newCols && row.At(grid.Column(n-1)).WrapLine() {
			return true
		}
	}
	return false
}
