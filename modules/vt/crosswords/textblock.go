package crosswords

import (
	"github.com/antgroup/hugescm/modules/displaywidth"
	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// OSC 66 text-sizing placement (kitty "How it works"); the lead carries the TextBlock extras, followers only marker bits, so walks fail closed.

// placeOSC66 lands one parsed text-sizing frame; s=1 w=0 frames ride the plain print path.
func (t *Crosswords) placeOSC66(f osc66Frame) {
	if f.Scale == 1 && f.Width == 0 {
		t.PrintCodepoints([]rune(f.Text))
		return
	}
	if f.Width > 0 {
		t.placeTextBlock(textBlockFromFrame(f), int(f.Scale)*int(f.Width), int(f.Scale))
		return
	}
	t.placeOSC66Split(f)
}

// placeOSC66Split upgrades each grapheme of a w=0 frame into its own scaled block (spec "How it works": normal-cell split, each cell an s by s block).
func (t *Crosswords) placeOSC66Split(f osc66Frame) {
	s := int(f.Scale)
	g := t.widthOptions().BytesGraphemes([]byte(f.Text))
	for g.Next() {
		text := g.Value()
		w := g.Width()
		if w == 0 {
			// Overwrite rule ①: a combining-only cluster joins the preceding multicell.
			for _, c := range string(text) {
				t.attachCombining(c)
			}
			continue
		}
		// Each block stores its own cluster; the frame text rides only w>0 blocks.
		tb := textBlockFromFrame(f)
		tb.Text = string(text)
		t.placeTextBlock(tb, w*s, s)
	}
}

// textBlockFromFrame projects a parsed frame onto the stored extras form.
func textBlockFromFrame(f osc66Frame) grid.TextBlock {
	return grid.TextBlock{
		Text:        f.Text,
		Scale:       f.Scale,
		Width:       f.Width,
		Numerator:   f.Numerator,
		Denominator: f.Denominator,
		VAlign:      f.VAlign,
		HAlign:      f.HAlign,
	}
}

// placeTextBlock anchors one block at the cursor: vertical fit (scroll to free lines), wrap or move back to fit, the overwrite rules, lead+follower write, cursor advance.
func (t *Crosswords) placeTextBlock(tb grid.TextBlock, w, h int) {
	cols := t.grid.Columns()
	regionBottom := int(t.scrollEnd)
	// Oversize discard: wider than the screen or taller than the scroll region (kitty screen.c:1777 gates height on the margin region too).
	if w > cols || h > int(t.scrollEnd)-int(t.scrollStart) {
		return
	}
	bg := t.templateBG()
	blank := t.blankWithBg(bg)
	// crane parks at the last column with shouldWrap where kitty parks at x == columns; both mean "start on the next row", so burn the parked wrap first.
	if t.grid.CursorShouldWrap() && t.mode.Has(ModeLineWrap) {
		t.wrapline()
	}
	// kitty screen.c:1756 move_cursor_past_multicell runs first: rule ④ hops past continuation cells, DECAWM-independent within a row, wrapping at the row tail.
	t.gateBlocksForPrint(w)
	// kitty screen.c:1779-1797 vertical fit: scroll free lines, lift the cursor onto the block's top row; the lift may land on body rows the footprint clears.
	if row := int(t.grid.CursorPos().Row); row+h > regionBottom {
		if row < regionBottom {
			// kitty screen_scroll is a full-width region move and knows no DECSLRM slice, so a block's freed-row scroll spans whole-row geometry.
			t.scrollUpRelative(t.scrollStart, row+h-regionBottom, true)
		}
		t.grid.SetCursorPos(grid.NewPos(grid.Line(int32(regionBottom-h)), t.grid.CursorPos().Col))
	}
	pos := t.grid.CursorPos()
	col, row := int(pos.Col), int(pos.Row)
	// kitty's draw path knows no left/right margins, so the fit gate stays full-width and the write defers to this terminal's print limit (slice edge = row edge).
	rightEx := cols
	if col < int(t.marginRightEx) {
		rightEx = int(t.marginRightEx)
	}
	if col+w > rightEx {
		if t.mode.Has(ModeLineWrap) {
			t.wrapline()
			// Re-secure both axes: the wrapped head may sit on body cells (kitty's skip loop re-checks after each continue_to_next_line), and the wrap can scroll.
			t.gateBlocksForPrint(w)
			if row := int(t.grid.CursorPos().Row); row+h > regionBottom {
				if row < regionBottom {
					t.scrollUpRelative(t.scrollStart, row+h-regionBottom, true)
				}
				t.grid.SetCursorPos(grid.NewPos(grid.Line(int32(regionBottom-h)), t.grid.CursorPos().Col))
			}
			pos = t.grid.CursorPos()
			col, row = int(pos.Col), int(pos.Row)
			if col < int(t.marginRightEx) {
				rightEx = int(t.marginRightEx)
			}
			if col+w > rightEx {
				// The block cannot fit inside the DECSLRM slice on any row; kitty has no margins, so fail closed like the oversize discard.
				return
			}
		} else {
			if w > rightEx-int(t.marginLeft) {
				// A block wider than the DECSLRM slice cannot back up far enough without crossing a margin edge; fail closed like the wrap-on arm (kitty knows no margins).
				return
			}
			// DECAWM off: move back as far as needed to fit s*w cells, clear the span, then draw (kitty nukes it after the same back-up, screen.c:1337).
			col = rightEx - w
			t.grid.SetCursorPos(grid.NewPos(pos.Row, grid.Column(col)))
			t.grid.SetCursorShouldWrap(false)
			t.eraseBlocksInSpan(pos.Row, col, w, blank)
		}
	}
	t.anyTextBlocks = true
	t.eraseBlocksUnderFootprint(grid.NewPos(grid.Line(int32(row)), grid.Column(col)), w, h, blank)
	// Wide pairs at the footprint edges repair per touched row, mirroring the bulk print.
	for r := row; r < row+h; r++ {
		t.printCpBulkSeams(t.grid.Row(grid.Line(int32(r))), grid.Line(int32(r)), col, col+w)
	}
	if !t.writeTextBlock(tb, grid.NewPos(grid.Line(int32(row)), grid.Column(col)), w, h) {
		return // extras table full: the block is abandoned whole, the cursor holds
	}
	// Cursor advance: s*w right in the same row, parking like Print at the row edge.
	if end := col + w; end >= rightEx {
		t.grid.SetCursorPos(grid.NewPos(grid.Line(int32(row)), grid.Column(rightEx-1)))
		t.grid.SetCursorShouldWrap(true)
	} else {
		t.grid.SetCursorPos(grid.NewPos(grid.Line(int32(row)), grid.Column(end)))
	}
}

// gateBlocksForPrint applies overwrite rules ②③④ at the cursor for a pending w-cell print: ④ skips continuation cells, ②③ erase whole blocks under the span.
func (t *Crosswords) gateBlocksForPrint(w int) {
	if !t.anyTextBlocks {
		return
	}
	cols := t.grid.Columns()
	blank := t.blankWithBg(t.templateBG())
	// kitty move_cursor_past_multicell (screen.c:1329): hop until the span holds no continuation-row cell, wrapping at the row tail while DECAWM is on.
	for hop := 0; hop <= 2*cols+2; hop++ {
		p := t.grid.CursorPos()
		col := int(p.Col)
		if col+w <= cols {
			below := false
			for dc := range w {
				if t.grid.Cell(grid.NewPos(p.Row, grid.Column(col+dc))).HasTextBlockBelow() {
					below = true
					break
				}
			}
			if !below {
				t.eraseBlocksInSpan(p.Row, col, w, blank)
				return
			}
			if col+1 < cols {
				t.grid.SetCursorPos(grid.NewPos(p.Row, grid.Column(col+1)))
				continue
			}
			// The last row cell is a body cell: fall through to the wrap arm.
		}
		if t.mode.Has(ModeLineWrap) {
			t.wrapline()
			if t.grid.CursorShouldWrap() {
				break
			}
			continue
		}
		// DECAWM off: kitty backs up to columns-width and nukes in the span (screen.c:1337); with margins that tail is the print limit edge.
		tail := cols - w
		t.grid.SetCursorPos(grid.NewPos(p.Row, grid.Column(tail)))
		t.eraseBlocksInSpan(p.Row, tail, w, blank)
		return
	}
	// Hop bound spent (block-crowded screen): nuke under the cursor and write so a print always makes progress where kitty would skip unboundedly.
	p := t.grid.CursorPos()
	col := int(p.Col)
	if col+w > cols {
		col = cols - w
		t.grid.SetCursorPos(grid.NewPos(p.Row, grid.Column(col)))
	}
	t.eraseBlocksInSpan(p.Row, col, w, blank)
}

// writeTextBlock lays the block cells: the lead carries the TextBlock extras and payload's first rune, followers are payload-zero markers; a refused lead slot abandons the block whole.
func (t *Crosswords) writeTextBlock(tb grid.TextBlock, lead grid.Pos, w, h int) bool {
	tmpl := t.cellTemplate()
	base := tmpl.WithoutChar()
	leadExt := grid.CellExtra{TextBlock: tb}
	if old := t.grid.ExtrasContent(tmpl.ExtrasID()); old != nil {
		leadExt = grid.CloneCellExtra(*old)
		leadExt.TextBlock = tb
	}
	var leadRune rune
	for _, r := range tb.Text {
		leadRune = r
		break
	}
	leadID := t.grid.ExtrasAlloc(leadExt)
	if leadID == 0 {
		return false
	}
	leadCell := tmpl.WithChar(leadRune).WithExtrasID(leadID)
	rowFollow := base.AddMarks(grid.FlagTextBlockRow)
	belowFollow := base.AddMarks(grid.FlagTextBlockBelow)
	for dr := range h {
		r := int(lead.Row) + dr
		rowRef := t.grid.Row(grid.Line(int32(r)))
		for dc := range w {
			var cell grid.Cell
			switch {
			case dr == 0 && dc == 0:
				cell = leadCell
			case dr == 0:
				cell = rowFollow
			default:
				cell = belowFollow
			}
			*rowRef.Mut(grid.Column(int(lead.Col) + dc)) = cell
		}
		// Mut bypasses Put's auto-mark: note the rows whose cells reference extras slots.
		if leadID != 0 || tmpl.ExtrasID() != 0 {
			t.grid.NoteExtras(grid.Line(int32(r)))
		}
		t.markLineDirty(r)
	}
	return true
}

// eraseBlocksUnderFootprint blanks every block the footprint touches, body rows included, mirroring kitty's placement-span nuke (screen.c:1800-1806).
func (t *Crosswords) eraseBlocksUnderFootprint(topLeft grid.Pos, w, h int, blank grid.Cell) {
	for dr := range h {
		t.eraseBlocksInSpan(grid.Line(int32(int(topLeft.Row)+dr)), int(topLeft.Col), w, blank)
	}
}

// eraseBlocksInSpan blanks whole every block owning a cell in row l's span [col, col+n): rule ② lead, rule ③ row follower, body-row cell the span nuke (kitty fills spaces pre-write).
func (t *Crosswords) eraseBlocksInSpan(l grid.Line, col, n int, blank grid.Cell) {
	cols := t.grid.Columns()
	end := min(col+n, cols)
	for c := col; c < end; c++ {
		p := grid.NewPos(l, grid.Column(c))
		if lead, _, ok := textBlockLeadOf(t.grid, p); ok {
			t.eraseTextBlockAt(t.grid, lead, blank)
		}
	}
}

// eraseTextBlockAt blanks the complete block anchored at lead, keeping each cleared cell's WRAPLINE bit; every editing control reuses this for the whole-block erase.
func (t *Crosswords) eraseTextBlockAt(g *grid.Grid, lead grid.Pos, blank grid.Cell) bool {
	tb, ok := textBlockAt(g, lead)
	if !ok {
		return false
	}
	w, h := t.TextBlockExtent(tb)
	cols := g.Columns()
	for r := int(lead.Row); r < int(lead.Row)+h && r < g.ScreenLines(); r++ {
		for c := int(lead.Col); c < int(lead.Col)+w && c < cols; c++ {
			p := grid.NewPos(grid.Line(int32(r)), grid.Column(c))
			cell := g.CellMut(p)
			wrap := cell.Marks().Has(grid.FlagWrapLine)
			*cell = blank
			if wrap {
				*cell = cell.AddMarks(grid.FlagWrapLine)
			}
		}
		g.Row(grid.Line(int32(r))).Dirty = true
	}
	return true
}

// textBlockAt resolves the TextBlock a cell leads; bg-only cells never carry extras.
func textBlockAt(g *grid.Grid, p grid.Pos) (grid.TextBlock, bool) {
	c := g.Cell(p)
	if c.IsBGOnly() {
		return grid.TextBlock{}, false
	}
	id := c.ExtrasID()
	if id == 0 {
		return grid.TextBlock{}, false
	}
	e := g.ExtrasContent(id)
	if e == nil || e.TextBlock.Scale == 0 {
		return grid.TextBlock{}, false
	}
	return e.TextBlock, true
}

// TextBlockExtent resolves a block's on-grid column width and row height.
func (t *Crosswords) TextBlockExtent(tb grid.TextBlock) (int, int) {
	return TextBlockExtentOf(tb)
}

// TextBlockExtentOf is the pure form of TextBlockExtent for extras-only consumers (pkg/render/terminal); the constant width funnel needs no terminal state.
func TextBlockExtentOf(tb grid.TextBlock) (int, int) {
	h := int(tb.Scale)
	if tb.Width > 0 {
		return int(tb.Scale) * int(tb.Width), h
	}
	// A w=0 block spans one grapheme scaled: re-derive the width from the stored cluster.
	w := 1
	if g := (displaywidth.Options{}).BytesGraphemes([]byte(tb.Text)); g.Next() && g.Width() == 2 {
		w = 2
	}
	return w * h, h
}

// textBlockLeadOf resolves the lead position and TextBlock of the block owning cell p.
func textBlockLeadOf(g *grid.Grid, p grid.Pos) (grid.Pos, grid.TextBlock, bool) {
	if tb, ok := textBlockAt(g, p); ok {
		return p, tb, true
	}
	cell := g.Cell(p)
	switch {
	case cell.HasTextBlockRow():
		if lead, ok := textBlockLeadLeft(g, p.Row, int(p.Col)); ok {
			tb, ok := textBlockAt(g, lead)
			return lead, tb, ok
		}
	case cell.HasTextBlockBelow():
		// Walk up while the cells are continuation rows; the first row lacks the marker.
		r := int(p.Row)
		for r > 0 && g.Cell(grid.NewPos(grid.Line(int32(r)), p.Col)).HasTextBlockBelow() {
			r--
		}
		top := grid.NewPos(grid.Line(int32(r)), p.Col)
		if tb, ok := textBlockAt(g, top); ok {
			return top, tb, true
		}
		if g.Cell(top).HasTextBlockRow() {
			if lead, ok := textBlockLeadLeft(g, top.Row, int(top.Col)); ok {
				tb, ok := textBlockAt(g, lead)
				return lead, tb, ok
			}
		}
	}
	return grid.Pos{}, grid.TextBlock{}, false
}

// textBlockLeadLeft walks left over same-row followers to the block's lead.
func textBlockLeadLeft(g *grid.Grid, l grid.Line, col int) (grid.Pos, bool) {
	for c := col - 1; c >= 0; c-- {
		p := grid.NewPos(l, grid.Column(c))
		if g.Cell(p).HasTextBlockRow() {
			continue
		}
		if _, ok := textBlockAt(g, p); ok {
			return p, true
		}
		return grid.Pos{}, false
	}
	return grid.Pos{}, false
}
