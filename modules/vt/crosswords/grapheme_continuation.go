// grapheme_continuation.go — cross-frame cluster continuation: a codepoint that arrives at the head of a
// new inject joins the cell left of the cursor and applies ghostty's width effect (VS15 narrows,
// VS16/skin tone widen, invalid selectors drop, visible tails widen).

package crosswords

import (
	"unicode/utf8"

	"github.com/antgroup/hugescm/modules/displaywidth"
	"github.com/antgroup/hugescm/modules/graphemes"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// continueCluster handles a run-head codepoint that continues the previous cell's grapheme.
func (t *Crosswords) continueCluster(next rune) bool {
	if next <= 0xFF || !t.mode.Has(ModeGraphemeCluster) || t.suppressJoin {
		return false
	}
	target, cell, ok := t.graphemePrevTarget()
	if !ok || cell.Char() == 0 {
		return false
	}
	if isEmojiModifier(next) {
		// An orphan modifier breaks off and prints as its own wide cell (ghostty's Emoji_Modifier break).
		if !displaywidth.EmojiModifierBase(cell.Char()) {
			return false
		}
	}
	lead := cell.Char()
	tail := cellClusterTail(t, cell)
	last := lead
	if tail != "" {
		last, _ = utf8.DecodeLastRuneInString(tail)
	}
	if !graphemes.GlueAfter(last, next) || !t.clusterJoinsNext(lead, tail, next) {
		return false
	}
	effect := graphemeWidthEffect(last, next)
	if isEmojiModifier(next) {
		effect = effectWide
	}
	switch effect {
	case effectIgnore:
		t.printCharset()
		return true
	case effectNarrow:
		t.narrowClusterCell(target)
	case effectWide:
		nextTarget, ok := t.widenClusterCell(target)
		if !ok {
			if !t.mode.Has(ModeLineWrap) {
				t.printCharset() // ghostty drops the tail when the row cannot widen and wrap is off
				return true
			}
			return false
		}
		target = nextTarget
	}
	t.appendClusterRune(target, next)
	t.printCharset()
	return true
}

// graphemePrevTarget is the cell a continuing codepoint attaches to, including the parked pending-wrap
// posture (cursor on the cell it just wrote).
func (t *Crosswords) graphemePrevTarget() (grid.Pos, grid.Cell, bool) {
	pos := t.grid.CursorPos()
	if t.grid.CursorShouldWrap() {
		cell := t.grid.Cell(pos)
		if cell.Wide() == grid.WideSpacer && pos.Col > 0 {
			target := grid.NewPos(pos.Row, pos.Col-1)
			return target, t.grid.Cell(target), true
		}
		if cell.Char() != 0 || cell.Wide() == grid.WideWide {
			return pos, cell, true
		}
	}
	if pos.Col == 0 {
		return grid.Pos{}, 0, false
	}
	target := grid.NewPos(pos.Row, pos.Col-1)
	cell := t.grid.Cell(target)
	if cell.Wide() == grid.WideSpacer {
		if pos.Col < 2 {
			return grid.Pos{}, 0, false
		}
		target = grid.NewPos(pos.Row, pos.Col-2)
		cell = t.grid.Cell(target)
	}
	return target, cell, true
}

// cellClusterTail returns the cell's zero-width tail.
func cellClusterTail(t *Crosswords, cell grid.Cell) string {
	if ex := t.grid.ExtrasContent(cell.ExtrasID()); ex != nil {
		return ex.ZeroWidth
	}
	return ""
}

// clusterJoinsNext re-segments lead+tail+next and reports whether next stays in the first cluster.
func (t *Crosswords) clusterJoinsNext(lead rune, tail string, next rune) bool {
	t.clusterJoinBuffer = t.clusterJoinBuffer[:0]
	t.clusterJoinBuffer = utf8.AppendRune(t.clusterJoinBuffer, lead)
	for _, mark := range tail {
		t.clusterJoinBuffer = utf8.AppendRune(t.clusterJoinBuffer, mark)
	}
	t.clusterJoinBuffer = utf8.AppendRune(t.clusterJoinBuffer, next)
	encoded := t.clusterJoinBuffer
	clusters := graphemes.FromBytes(encoded)
	if !clusters.Next() {
		return false
	}
	return len(clusters.Value()) == len(encoded)
}

// appendClusterRune appends one codepoint to the cell's grapheme tail.
func (t *Crosswords) appendClusterRune(target grid.Pos, c rune) {
	cell := t.grid.CellMut(target)
	ext := grid.CellExtra{}
	if old := t.grid.ExtrasContent(cell.ExtrasID()); old != nil {
		if utf8.RuneCountInString(old.ZeroWidth) >= maxZeroWidthPerCell {
			return
		}
		ext = grid.CloneCellExtra(*old)
	}
	ext.ZeroWidth += string(c)
	if id := t.grid.ExtrasAlloc(ext); id != 0 {
		*cell = cell.WithExtrasID(id)
		*cell = cell.AddMarks(grid.FlagGrapheme)
		t.grid.NoteExtras(target.Row)
		t.markLineDirty(int(target.Row))
	}
}

// clusterRightLimit mirrors Print's margin-aware right edge for the cursor's row.
func (t *Crosswords) clusterRightLimit() int {
	cols := t.grid.Columns()
	if int(t.grid.CursorPos().Col) < int(t.marginRightEx) {
		return int(t.marginRightEx)
	}
	return cols
}

// narrowClusterCell turns a wide lead (and its spacer tail) narrow and re-seats the cursor one cell
// after the base, ghostty's VS15 transfer.
func (t *Crosswords) narrowClusterCell(target grid.Pos) {
	cell := t.grid.Cell(target)
	if cell.Wide() != grid.WideWide {
		return
	}
	*t.grid.CellMut(target) = cell.WithWide(grid.WideNarrow)
	if int(target.Col)+1 < t.grid.Columns() {
		tailPos := grid.NewPos(target.Row, target.Col+1)
		tail := t.grid.CellMut(tailPos)
		if tail.Wide() == grid.WideSpacer {
			*tail = grid.MakeCell(0, tail.StyleID(), 0, tail.RebuildMarks(), grid.WideNarrow)
		}
	}
	if target.Col == 0 && target.Row != t.grid.TopmostLine() {
		prev := t.grid.CellMut(grid.NewPos(target.Row-1, t.grid.LastColumn()))
		if prev.Wide() == grid.WideLeadingSpacer {
			*prev = prev.WithWide(grid.WideNarrow)
			t.markLineDirty(int(target.Row) - 1)
		}
	}
	right := t.clusterRightLimit()
	x := min(int(target.Col)+1, max(right-1, 0))
	t.grid.SetCursorShouldWrap(false)
	t.grid.SetCursorPos(grid.NewPos(target.Row, grid.Column(x)))
	t.markLineDirty(int(target.Row))
}

// widenClusterCell turns a narrow lead wide and installs a spacer tail; false when wrap is off and the
// row has no room.
func (t *Crosswords) widenClusterCell(target grid.Pos) (grid.Pos, bool) {
	cell := t.grid.Cell(target)
	if cell.Wide() == grid.WideWide {
		return target, true
	}
	right := t.clusterRightLimit()
	if int(target.Col)+1 >= right {
		return t.widenClusterCellWrap(target)
	}
	*t.grid.CellMut(target) = cell.WithWide(grid.WideWide)
	tailPos := grid.NewPos(target.Row, target.Col+1)
	tail := t.grid.CellMut(tailPos)
	*tail = grid.MakeCell(' ', tail.StyleID(), 0, tail.RebuildMarks(), grid.WideSpacer)
	t.grid.SetCursorShouldWrap(false)
	x := int(target.Col) + 2
	if x < right {
		t.grid.SetCursorPos(grid.NewPos(target.Row, grid.Column(x)))
	} else {
		t.grid.SetCursorPos(grid.NewPos(target.Row, (target.Col + 1)))
		t.grid.SetCursorShouldWrap(true)
	}
	t.markLineDirty(int(target.Row))
	return target, true
}

// widenClusterCellWrap is the last-column widening transfer: blank/spacer-head the old cell, wrap,
// re-print the base wide with its extras on the new row, then install the spacer.
func (t *Crosswords) widenClusterCellWrap(target grid.Pos) (grid.Pos, bool) {
	if !t.mode.Has(ModeLineWrap) {
		return target, false
	}
	cols := t.grid.Columns()
	lead := t.grid.Cell(target)
	base := lead.Char()
	if base == 0 {
		return target, false
	}
	style := lead.StyleID()
	marks := lead.Marks()
	var ext *grid.CellExtra
	if id := lead.ExtrasID(); id != 0 {
		if e := t.grid.ExtrasContent(id); e != nil {
			cp := grid.CloneCellExtra(*e)
			ext = &cp
		}
	}
	oldRow := int(target.Row)
	// Re-seat the cursor on the base and blank it into a spacer head (screen edge) or a narrow blank.
	t.grid.SetCursorPos(target)
	t.grid.SetCursorShouldWrap(false)
	old := t.grid.CellMut(target)
	*old = grid.MakeCell(' ', style, 0, marks&grid.FlagWrapLine, grid.WideNarrow)
	if int(target.Col)+1 >= cols {
		*old = old.WithWide(grid.WideLeadingSpacer)
	}
	t.damageCursor()
	t.wrapline()
	pos := t.grid.CursorPos()
	newLead := t.grid.CellMut(pos)
	*newLead = grid.MakeCell(base, style, 0, (marks&^grid.FlagWrapLine)|grid.FlagGrapheme, grid.WideWide)
	if ext != nil {
		if id := t.grid.ExtrasAlloc(*ext); id != 0 {
			*newLead = newLead.WithExtrasID(id)
			t.grid.NoteExtras(pos.Row)
		}
	}
	tailPos := grid.NewPos(pos.Row, pos.Col+1)
	tail := t.grid.CellMut(tailPos)
	*tail = grid.MakeCell(' ', style, 0, tail.RebuildMarks(), grid.WideSpacer)
	right := cols
	if int(pos.Col) < int(t.marginRightEx) {
		right = int(t.marginRightEx)
	}
	if int(pos.Col)+2 < right {
		t.grid.SetCursorPos(grid.NewPos(pos.Row, pos.Col+2))
	} else {
		t.grid.SetCursorPos(tailPos)
		t.grid.SetCursorShouldWrap(true)
	}
	t.markLineDirty(oldRow)
	t.markLineDirty(int(pos.Row))
	t.damageCursor()
	return pos, true
}
