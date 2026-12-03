// VT420 rectangle operations: DECCRA (`$v`, copy), DECERA (`$z`, erase), DECFRA (`$x`, fill) and DECSERA (`${`, selective erase). Coordinates are 1-based inclusive, clamp to the screen, ignore the margins and never move the cursor; DECOM offsets a request by the scrolling region's top-left. DECSERA skips cells carrying the guard flag while the remembered class is DEC (xterm's answer: ISO-SPA cells erase, DECSCA cells do not).
package crosswords

import (
	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// rectRegion resolves a `$`-rect request: params default to the screen edges (0 or absent = edge), DECOM folds in the region origin, and the final clamp is absolute — 0-based inclusive bounds, false when the request is invalid (top>bottom / left>right).
func (t *Crosswords) rectRegion(top, left, bottom, right int) (r0, c0, r1, c1 int, ok bool) {
	rows := int(t.grid.ScreenLines())
	cols := t.grid.Columns()
	tm := 0
	lm := 0
	if t.mode.Has(ModeOrigin) {
		tm = int(t.scrollStart)
		lm = int(t.marginLeft)
	}
	r0 = rectLimit(top, 1, tm, rows)
	c0 = rectLimit(left, 1, lm, cols)
	r1 = rectLimit(bottom, rows, tm, rows)
	c1 = rectLimit(right, cols, lm, cols)
	if r0 > r1 || c0 > c1 {
		return 0, 0, 0, 0, false
	}
	return r0 - 1, c0 - 1, r1 - 1, c1 - 1, true
}

// rectLimit mirrors xtChecksumLimit: 0 = the screen-edge default, then the DECOM margin folds in and it clamps into [1, max].
func rectLimit(v, def, margin, maxv int) int {
	n := v
	if n == 0 {
		n = def
	}
	return max(1, min(n+margin, maxv))
}

// rectDamage records the dirty marks, seam splits, selection loss and atlas drops a rect write shares.
func (t *Crosswords) rectDamage(r0, r1, c0, c1 int, blank grid.Cell) {
	for l := r0; l <= r1; l++ {
		t.splitWideSeam(grid.Line(l), c0, blank)
		t.splitWideSeam(grid.Line(l), c1+1, blank)
		t.markLineDirty(l)
	}
	if s := t.selection; s != nil && s.IntersectsRange(rngIncl(grid.Line(r0), grid.Line(r1))) {
		t.ClearSelection()
	}
	t.dropAtlasGraphicsRows(r0, r1+1)
}

// copyRectArea writes the source rect over the destination clipped to the screen (snapshot first, so an overlapping copy reads originals throughout).
func (t *Crosswords) copyRectArea(sTop, sLeft, sBot, sRight, dTop, dLeft int) {
	r0, c0, r1, c1, ok := t.rectRegion(sTop, sLeft, sBot, sRight)
	if !ok {
		return
	}
	rows := int(t.grid.ScreenLines())
	cols := t.grid.Columns()
	tm := 0
	lm := 0
	if t.mode.Has(ModeOrigin) {
		tm = int(t.scrollStart)
		lm = int(t.marginLeft)
	}
	dRow := rectLimit(dTop, 1, tm, rows)
	dCol := rectLimit(dLeft, 1, lm, cols)
	dR0, dC0 := dRow-1, dCol-1
	height := r1 - r0 + 1
	width := c1 - c0 + 1
	blank := t.blankWithBg(t.templateBG())
	// The whole source snapshots first: an overlapping copy must read originals throughout.
	src := make([][]grid.Cell, height)
	for i := range src {
		src[i] = append([]grid.Cell(nil), t.grid.Row(grid.Line(r0+i)).Range(grid.Column(c0), grid.Column(c1)+1)...)
	}
	// Clip: only the sub-rect landing on the screen copies.
	for i := range height {
		l := dR0 + i
		if l < 0 || l >= rows {
			continue
		}
		dst := t.grid.Row(grid.Line(l)).MutRange(grid.Column(max(dC0, 0)), grid.Column(min(cols, dC0+width)))
		for j := range dst {
			dst[j] = src[i][max(dC0, 0)-dC0+j]
		}
	}
	t.rectDamage(max(dR0, 0), min(rows-1, dR0+height-1), max(dC0, 0), min(cols-1, dC0+width-1), blank)
}

// eraseRectArea is DECERA: wipe the rect to the erase template regardless of protection.
func (t *Crosswords) eraseRectArea(top, left, bottom, right int) {
	r0, c0, r1, c1, ok := t.rectRegion(top, left, bottom, right)
	if !ok {
		return
	}
	t.writeRectArea(r0, c0, r1, c1, t.blankWithBg(t.templateBG()), false)
}

// fillRectArea is DECFRA: stamp Pch into every cell of the rect (0 = blank), current rendition.
func (t *Crosswords) fillRectArea(top, left, bottom, right int, ch rune) {
	r0, c0, r1, c1, ok := t.rectRegion(top, left, bottom, right)
	if !ok {
		return
	}
	c := t.cellTemplate()
	if ch == 0 {
		c = t.blankWithBg(t.templateBG())
	} else {
		c = c.WithChar(ch).WithWide(grid.WideNarrow)
	}
	t.writeRectArea(r0, c0, r1, c1, c, false)
}

// selectRectArea is DECSERA: wipe the rect but skip guarded cells while the DEC class is remembered.
func (t *Crosswords) selectRectArea(top, left, bottom, right int) {
	r0, c0, r1, c1, ok := t.rectRegion(top, left, bottom, right)
	if !ok {
		return
	}
	t.writeRectArea(r0, c0, r1, c1, t.blankWithBg(t.templateBG()), t.protectedMode == protectedModeDEC)
}

// writeRectArea stamps the fill into every rect cell (skipping protected cells when asked).
func (t *Crosswords) writeRectArea(r0, c0, r1, c1 int, fill grid.Cell, skipProtected bool) {
	for l := r0; l <= r1; l++ {
		t.fillCells(grid.Line(l), c0, c1+1, fill, skipProtected)
	}
	t.rectDamage(r0, r1, c0, c1, t.blankWithBg(t.templateBG()))
}

// rectFinal dispatches the four `$`-final rect sequences; page parameters (DECCRA's fifth and eighth) are ignored — one page.
func (t *Crosswords) rectFinal(action rune, w *csiCursor) {
	switch action {
	case 'v': // DECCRA Pt;Pl;Pb;Pr;Pps;Ptd;Pld;Ppd.
		st, sl, sb, sr := w.nextParamOr(0), w.nextParamOr(0), w.nextParamOr(0), w.nextParamOr(0)
		w.nextParamOr(0) // source page
		dt, dl := w.nextParamOr(0), w.nextParamOr(0)
		w.nextParamOr(0) // destination page
		t.copyRectArea(st, sl, sb, sr, dt, dl)
	case 'x': // DECFRA Pch;Pt;Pl;Pb;Pr.
		ch := w.nextParamOr(0)
		pt, pl, pb, pr := w.nextParamOr(0), w.nextParamOr(0), w.nextParamOr(0), w.nextParamOr(0)
		t.fillRectArea(pt, pl, pb, pr, rune(ch))
	case 'z': // DECERA Pt;Pl;Pb;Pr.
		pt, pl, pb, pr := w.nextParamOr(0), w.nextParamOr(0), w.nextParamOr(0), w.nextParamOr(0)
		t.eraseRectArea(pt, pl, pb, pr)
	case '{': // DECSERA Pt;Pl;Pb;Pr.
		pt, pl, pb, pr := w.nextParamOr(0), w.nextParamOr(0), w.nextParamOr(0), w.nextParamOr(0)
		t.selectRectArea(pt, pl, pb, pr)
	}
	w.drain()
}
