package crosswords

import (
	"github.com/antgroup/hugescm/modules/displaywidth"
	"github.com/antgroup/hugescm/modules/graphemes"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// widthOptions is the single width funnel; cpWidth and segmenter agree.
func (t *Crosswords) widthOptions() displaywidth.Options {
	return displaywidth.Options{}
}

// cpWidth: 0 combining, 1 narrow, 2 wide; Ambiguous lands 1.
func (t *Crosswords) cpWidth(r rune) int {
	return t.widthOptions().Rune(r)
}

// isVariationSelector: U+FE00..FE0F; legacy print gates VS15/VS16 only.
func isVariationSelector(r rune) bool {
	return r >= 0xFE00 && r <= 0xFE0F
}

// extPictographicTarget gates VS15/VS16; same target as attachCombining.
func (t *Crosswords) extPictographicTarget() bool {
	target, ok := t.zeroWidthTarget()
	if !ok {
		return false
	}
	return graphemes.ExtendedPictographic(t.grid.Cell(target).Char())
}

// printCluster writes one grapheme cluster; parity-oracle string form.
func (t *Crosswords) printCluster(cluster string, width int) {
	runes := []rune(cluster)
	t.printClusterUnits(runes[0], runes[1:], width)
}

// printClusterUnits writes one cluster; width-0 cancels pending SS2/SS3.
func (t *Crosswords) printClusterUnits(first rune, tail []rune, width int) {
	if width == 0 {
		t.printCharset() // canceled: non-graphic cluster ignores the shift
		// Pure combining cluster (lone marks): attach all to preceding glyph.
		t.attachCombining(first)
		for _, c := range tail {
			t.attachCombining(c)
		}
		return
	}
	// Single codepoint with matching width: route through Print for fast path.
	if len(tail) == 0 && t.cpWidth(first) == width {
		t.Print(first)
		return
	}
	// Multi-codepoint or mismatch: first rune visible, tail = Zerowidth.
	cs := t.printCharset()
	t.printWideCluster(cs, first, tail, width)
}

// printWideCluster lays Print's wide path for a cluster; lead is visible.
func (t *Crosswords) printWideCluster(cs StandardCharset, first rune, tail []rune, width int) {
	if t.grid.CursorShouldWrap() {
		t.wrapline()
	}
	cols := t.grid.Columns()
	// DECSLRM: cluster print shares Print's margin limit and narrow degrade.
	rightEx := cols
	if int(t.grid.CursorPos().Col) < int(t.marginRightEx) {
		rightEx = int(t.marginRightEx)
	}
	marginWidth := int(t.marginRightEx) - int(t.marginLeft)
	if width == 2 && (cols < 2 || marginWidth < 2) {
		first, width = ' ', 1
	}
	if width == 2 {
		pos := t.grid.CursorPos()
		if int(pos.Col)+1 >= rightEx {
			if t.mode.Has(ModeLineWrap) {
				t.writeCursorCharWith(StdAscii, ' ')
				// Spacer head only at real screen edge; margin-edge wrap = plain blank.
				if rightEx >= cols {
					cc := t.grid.CursorCell()
					*cc = cc.WithWide(grid.WideLeadingSpacer)
				}
				t.wrapline()
			} else {
				t.grid.SetCursorShouldWrap(true)
				t.precedingChar = first
				return
			}
		}
		if t.mode.Has(ModeInsert) {
			t.shiftRowRight(t.grid.CursorPos(), 2)
		}
		// Clear the pair window whole first, or the spacer-half gate would skip and tear the pair.
		t.gateBlocksForPrint(2)
		t.writeCursorCharWith(cs, first)
		cc2 := t.grid.CursorCell()
		*cc2 = cc2.WithWide(grid.WideWide)
		t.attachClusterTail(tail)
		t.grid.SetCursorPos(grid.NewPos(t.grid.CursorPos().Row, t.grid.CursorPos().Col+1))
		t.writeCursorCharWith(StdAscii, ' ')
		cc3 := t.grid.CursorCell()
		*cc3 = cc3.WithWide(grid.WideSpacer)
	} else {
		if t.mode.Has(ModeInsert) {
			t.shiftRowRight(t.grid.CursorPos(), 1)
		}
		t.writeCursorCharWith(cs, first)
		t.attachClusterTail(tail)
	}
	t.precedingChar = first
	pos := t.grid.CursorPos()
	if int(pos.Col)+1 < rightEx {
		t.grid.SetCursorPos(grid.NewPos(pos.Row, pos.Col+1))
	} else {
		t.grid.SetCursorShouldWrap(true)
	}
	t.damageCursor()
}

// attachClusterTail appends cluster tail to lead cell; drops past cap.
func (t *Crosswords) attachClusterTail(tail []rune) {
	if len(tail) == 0 {
		return
	}
	cell := t.grid.CursorCell()
	ext := grid.CellExtra{}
	if old := t.grid.ExtrasContent(cell.ExtrasID()); old != nil {
		ext = grid.CloneCellExtra(*old) // COW: fresh backing, never touch the slot
	}
	// room ≥ 0: attachCombining and this are the only Zerowidth writers both cap here.
	room := maxZerowidthPerCell - len(ext.Zerowidth)
	if len(tail) > room {
		tail = tail[:room]
	}
	ext.Zerowidth = append(ext.Zerowidth, tail...)
	*cell = cell.WithExtrasID(t.grid.ExtrasAlloc(ext))
	*cell = cell.AddMarks(grid.FlagGrapheme)
	t.grid.NoteExtras(t.grid.CursorPos().Row)
}
