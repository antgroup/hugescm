// Scrolling regions, margins, protected modes, and erase/edit operations.

package crosswords

import "github.com/antgroup/hugescm/modules/vt/grid"

// setScrollingRegion is DECSTBM; a degenerate region leaves both untouched.
func (t *Crosswords) setScrollingRegion(top, bottom int) {
	screenLines := t.grid.ScreenLines()
	// VT params are 1-based; 0/absent means default.
	if top < 1 {
		top = 1
	}
	if bottom <= 0 {
		bottom = screenLines
	}
	if top > screenLines {
		top = screenLines
	}
	if bottom > screenLines {
		bottom = screenLines
	}
	// Degenerate (invalid) region: reject with no change.
	if top >= bottom {
		return
	}
	// scrollEnd is exclusive, scrollStart 0-based.
	t.scrollStart = grid.Line(top - 1)
	t.scrollEnd = grid.Line(bottom)
	// DECSTBM moves the cursor to the home position.
	t.cursorTo(0, 0)
}

// decaln is DECALN: fill with E using DEFAULT cells, not the SGR template.
func (t *Crosswords) decaln() {
	screenLines := t.grid.ScreenLines()
	cols := t.grid.Columns()
	// Ghostty also clears origin, resets the scroll region to full screen, and homes the cursor.
	t.mode &^= ModeOrigin
	t.resetLeftRightMargins()
	t.setScrollingRegion(1, 0) // full screen; homes the cursor
	for row := range screenLines {
		for col := range cols {
			*t.grid.CellMut(grid.NewPos(grid.Line(int32(row)), grid.Column(col))) = grid.MakeCell('E', 0, 0, 0, grid.WideNarrow)
		}
	}
	t.markFullyDamaged()
}

func (t *Crosswords) insertBlank(count int) {
	bg := t.templateBG()
	blank := t.blankWithBg(bg)
	cols := t.grid.Columns()
	pos := t.grid.CursorPos()
	// DECSLRM: the insert fills to the right margin and a cursor outside the slice is a no-op.
	if t.marginsActive() {
		t.grid.SetCursorShouldWrap(false)
		if !t.inColumnSlice(pos) {
			return
		}
		cols = int(t.marginRightEx)
	}
	source := int(pos.Col)
	if count > cols-source {
		count = cols - source
	}
	destination := min(source+count, cols)
	numCells := cols - destination
	// ICH (spec): blocks intersecting the shifted span erase whole unless they ride it.
	t.eraseBlocksTouching(pos.Row, pos.Row+1, source, cols, blank, nil,
		func(lead grid.Pos, w, h int) bool {
			return h > 1 || int(lead.Col) < source || int(lead.Col)+w > cols-count
		})
	// The insert splits wide pairs at source and tail; clear the trailing source-wide lead.
	t.splitWideSeam(pos.Row, source, blank)
	t.splitWideSeam(pos.Row, cols, blank)
	if numCells > 0 {
		lastSrc := source + numCells - 1
		if t.grid.Cell(grid.NewPos(pos.Row, grid.Column(lastSrc))).Wide() == grid.WideWide {
			t.clearPairPreservingWrapline(pos.Row, lastSrc, blank)
		}
	}
	row := t.grid.Row(pos.Row)
	slc := row.MutRange(grid.Column(0), grid.Column(cols))
	for off := numCells - 1; off >= 0; off-- {
		slc[destination+off], slc[source+off] = slc[source+off], slc[destination+off]
	}
	for i := source; i < destination; i++ {
		slc[i] = blank
	}
	t.markLineDirty(int(pos.Row))
}

func (t *Crosswords) deleteChars(count int) {
	cols := t.grid.Columns()
	bg := t.templateBG()
	blank := t.blankWithBg(bg)
	pos := t.grid.CursorPos()
	// DECSLRM: the delete shifts within the slice; a cursor outside it is a no-op.
	if t.marginsActive() {
		if !t.inColumnSlice(pos) {
			return
		}
		cols = int(t.marginRightEx)
	}
	if count > cols {
		count = cols
	}
	start := int(pos.Col)
	end := min(start+count, cols-1)
	// A delete splits wide pairs at start, the span end, and the row tail.
	boundary := min(start+count, cols)
	// DCH (spec): blocks astride the cut or the slice edge erase whole; innards ride.
	t.eraseBlocksTouching(pos.Row, pos.Row+1, start, cols, blank, nil,
		func(lead grid.Pos, w, h int) bool {
			return h > 1 || int(lead.Col) < start ||
				(int(lead.Col) < boundary && int(lead.Col)+w > boundary) ||
				int(lead.Col)+w > cols
		})
	t.splitWideSeam(pos.Row, start, blank)
	t.splitWideSeam(pos.Row, boundary, blank)
	t.splitWideSeam(pos.Row, cols, blank)
	numCells := cols - end
	row := t.grid.Row(pos.Row)
	slc := row.MutRange(grid.Column(start), grid.Column(cols))
	relEnd := end - start
	for off := range numCells {
		slc[off], slc[relEnd+off] = slc[relEnd+off], slc[off]
	}
	cut := max(cols-start-count, 0)
	for i := cut; i < cols-start; i++ {
		slc[i] = blank
	}
	// Ghostty resets soft-wrap on the acting path; margin-gated for the baseline.
	if t.marginsActive() {
		t.grid.SetCursorShouldWrap(false)
	}
	t.markLineDirty(int(pos.Row))
}

func (t *Crosswords) eraseChars(count int) {
	bg := t.templateBG()
	blank := t.blankWithBg(bg)
	pos := t.grid.CursorPos()
	start := int(pos.Col)
	cols := t.grid.Columns()
	end := min(start+count, cols)
	// ECH (spec): any block intersecting the erased cells erases whole; guarded cells under a selective erase do not count as touches.
	var keep func(grid.Cell) bool
	if t.skipProtectedCells(false) {
		keep = keepUnprotected
	}
	t.eraseBlocksTouching(pos.Row, pos.Row+1, start, end, blank, keep, nil)
	// An erase across a wide pair splits it at the seams before the fill.
	t.splitWideSeam(pos.Row, start, blank)
	t.splitWideSeam(pos.Row, end, blank)
	// ECH honors protection only under the ISO-remembered class.
	t.fillCells(pos.Row, start, end, blank, t.skipProtectedCells(false))
	t.markLineDirty(int(pos.Row))
}

// inColumnSlice reports whether the cursor's column is inside the DECSLRM slice.
func (t *Crosswords) inColumnSlice(pos grid.Pos) bool {
	return int(pos.Col) >= int(t.marginLeft) && int(pos.Col) < int(t.marginRightEx)
}

// cursorInScrollRegion is the DECIC/DECDC gate: column inside the slice, row inside the region.
func (t *Crosswords) cursorInScrollRegion() bool {
	pos := t.grid.CursorPos()
	return t.inColumnSlice(pos) && int(pos.Row) >= int(t.scrollStart) && int(pos.Row) < int(t.scrollEnd)
}

// insertColumns is DECIC: a blank column at the cursor in every region row.
func (t *Crosswords) insertColumns(count int) {
	t.forEachRegionRow(func() { t.insertBlank(count) })
}

// deleteColumns is DECDC: count columns deleted at the cursor in every region row.
func (t *Crosswords) deleteColumns(count int) {
	t.forEachRegionRow(func() { t.deleteChars(count) })
}

// forEachRegionRow runs a column op per region row, restoring the cursor and wrap state.
func (t *Crosswords) forEachRegionRow(op func()) {
	if !t.cursorInScrollRegion() {
		return
	}
	pos := t.grid.CursorPos()
	shouldWrap := t.grid.CursorShouldWrap()
	for row := int(t.scrollStart); row < int(t.scrollEnd); row++ {
		t.grid.SetCursorPos(grid.NewPos(grid.Line(int32(row)), pos.Col))
		op()
	}
	t.grid.SetCursorPos(pos)
	t.grid.SetCursorShouldWrap(shouldWrap)
}

// backIndex is DECBI: one step left; at the left margin the region shifts one column right.
func (t *Crosswords) backIndex() {
	t.grid.SetCursorShouldWrap(false)
	pos := t.grid.CursorPos()
	if int(pos.Col) == int(t.marginLeft) {
		t.insertColumns(1)
		return
	}
	if pos.Col > 0 {
		t.damageCursor()
		pos.Col--
		t.grid.SetCursorPos(pos)
	}
}

// forwardIndex is DECFI: one step right; at the right margin the region shifts one column left.
func (t *Crosswords) forwardIndex() {
	t.grid.SetCursorShouldWrap(false)
	pos := t.grid.CursorPos()
	if int(pos.Col) == int(t.marginRightEx)-1 {
		// The scroll deletes at the left margin, not under the cursor.
		shouldWrap := t.grid.CursorShouldWrap()
		t.grid.SetCursorPos(grid.NewPos(pos.Row, t.marginLeft))
		t.deleteColumns(1)
		t.grid.SetCursorPos(pos)
		t.grid.SetCursorShouldWrap(shouldWrap)
		return
	}
	if int(pos.Col) < t.grid.Columns()-1 {
		t.damageCursor()
		pos.Col++
		t.grid.SetCursorPos(pos)
	}
}

func (t *Crosswords) insertBlankLines(lines int) {
	// DECSLRM: IL needs the cursor inside the slice in both axes; margins make it a slice move.
	pos := t.grid.CursorPos()
	if lines > 0 && int(pos.Row) >= int(t.scrollStart) && int(pos.Row) < int(t.scrollEnd) && t.inColumnSlice(pos) {
		if t.marginsActive() {
			t.rotateColumnSlice(pos.Row, lines, true)
		} else {
			t.scrollDownRelative(pos.Row, lines)
		}
		t.clearRowWrapAbove(pos.Row) // the row above now precedes fresh blanks: its soft-wrap claim is stale (xterm keeps it; VTE/iTerm2/ghostty drop it)
		if !t.marginsActive() {
			t.clearRowWrap(t.scrollEnd - 1) // the moved tail's old successor was pushed out of the region
		}
		t.linesMovedToLeftMargin()
	}
}

// linesMovedToLeftMargin is IL/DL's cursor reset: to the left margin, pending wrap dropped.
func (t *Crosswords) linesMovedToLeftMargin() {
	t.damageCursor()
	pos := t.grid.CursorPos()
	pos.Col = t.marginLeft
	t.grid.SetCursorPos(pos)
	t.grid.SetCursorShouldWrap(false)
	t.damageCursor()
}

// clearRowWrapAbove drops the wrap claim on the row above `l` after IL/DL moved the band below it — copying would join lines that were never one line, and a reflow would fuse them for good.
func (t *Crosswords) clearRowWrapAbove(l grid.Line) {
	t.clearRowWrap(l - 1)
}

// clearRowWrap drops the soft-wrap claim on row l after its successor changed.
func (t *Crosswords) clearRowWrap(l grid.Line) {
	if l < 0 || int(l) >= t.grid.ScreenLines() {
		return
	}
	row := t.grid.Row(l)
	cells := row.All()
	for i := range cells {
		if cells[i].Marks().Has(grid.FlagWrapLine) {
			cells[i].SetWrapLine(false)
		}
	}
}

func (t *Crosswords) deleteLines(lines int) {
	pos := t.grid.CursorPos()
	if lines <= 0 || int(pos.Row) < int(t.scrollStart) || int(pos.Row) >= int(t.scrollEnd) || !t.inColumnSlice(pos) {
		return
	}
	clamped := min(lines, int(t.scrollEnd)-int(pos.Row))
	if t.marginsActive() {
		t.rotateColumnSlice(pos.Row, clamped, false)
	} else {
		t.scrollUpRelative(pos.Row, clamped, false)
	}
	if clamped > 0 {
		t.clearRowWrapAbove(pos.Row) // the deleted band carried the old successor away: the row above's soft-wrap claim is stale
		if !t.marginsActive() && clamped < int(t.scrollEnd)-int(pos.Row) {
			t.clearRowWrap(t.scrollEnd - grid.Line(clamped) - 1) // the last moved row now precedes a blank
		}
		t.linesMovedToLeftMargin()
	}
}

// scrollUp services SU/SD on the whole region regardless of the cursor.
func (t *Crosswords) scrollUp(lines int) {
	if t.marginsActive() {
		t.rotateColumnSlice(t.scrollStart, lines, false)
		return
	}
	t.scrollUpRelative(t.scrollStart, lines, true)
}
func (t *Crosswords) scrollDown(lines int) {
	if t.marginsActive() {
		t.rotateColumnSlice(t.scrollStart, lines, true)
		return
	}
	t.scrollDownRelative(t.scrollStart, lines)
}

type protectedModeClass uint8

const (
	protectedModeOff protectedModeClass = iota
	protectedModeISO
	protectedModeDEC
)

// setProtectedMode arms the pen and remembers the class; off only clears the pen.
func (t *Crosswords) setProtectedMode(m protectedModeClass) {
	switch m {
	case protectedModeOff:
		t.setPenProtected(false)
	case protectedModeISO:
		t.protectedMode = protectedModeISO
		t.setPenProtected(true)
	case protectedModeDEC:
		t.protectedMode = protectedModeDEC
		t.setPenProtected(true)
	}
}

// setPenProtected toggles the template's FlagProtected mark, which write paths and fills consult.
func (t *Crosswords) setPenProtected(on bool) {
	tmpl := t.grid.CursorTemplate()
	if on {
		*tmpl = tmpl.AddMarks(grid.FlagProtected)
	} else {
		*tmpl = tmpl.WithMarks(tmpl.Marks() &^ grid.FlagProtected)
	}
}

// skipProtectedCells: the remembered ISO class or the DECSEL/DECSED request flag.
func (t *Crosswords) skipProtectedCells(requested bool) bool {
	return t.protectedMode == protectedModeISO || requested
}

// fillCells overwrites [left, right), skipping FlagProtected cells when asked.
func (t *Crosswords) fillCells(l grid.Line, left, right int, fill grid.Cell, skipProtected bool) {
	row := t.grid.Row(l)
	if fill == 0 && !skipProtected {
		if row.Blank() || (row.TailZero() && left >= row.Occ()) {
			return
		}
		cols := t.grid.Columns()
		if right >= cols {
			row.ClearTail(grid.Column(min(max(0, left), cols)))
			return
		}
	}
	cols := t.grid.Columns()
	left = max(0, min(left, cols))
	right = max(0, min(right, cols))
	slc := row.MutRange(grid.Column(left), grid.Column(right))
	if !skipProtected {
		for i := range slc {
			slc[i] = fill
		}
		return
	}
	for i := range slc {
		if !slc[i].HasProtected() {
			slc[i] = fill
		}
	}
}

// fillUnprotectedRegion walks rows cell-by-cell so guarded cells survive a region erase.
func (t *Crosswords) fillUnprotectedRegion(start, end grid.Line, fill grid.Cell) {
	for l := start; l < end; l++ {
		t.fillCells(l, 0, t.grid.Columns(), fill, true)
	}
}

// clearLine is EL with the selective-erase flag (DECSEL's `?` arm passes selective=true).
func (t *Crosswords) clearLine(m LineClearMode, selective bool) {
	bg := t.templateBG()
	blank := t.blankWithBg(bg)
	pos := t.grid.CursorPos()
	shouldWrap := t.grid.CursorShouldWrap()
	var left, right int
	switch m {
	case LineClearRight:
		if shouldWrap {
			return
		}
		left = int(pos.Col)
		right = t.grid.Columns()
	case LineClearLeft:
		left = 0
		right = int(pos.Col) + 1
	case LineClearAll:
		left = 0
		right = t.grid.Columns()
	}
	if right > t.grid.Columns() {
		right = t.grid.Columns()
	}
	// EL (spec): like ECH — any block intersecting the erased cells erases whole.
	var keep func(grid.Cell) bool
	if t.skipProtectedCells(selective) {
		keep = keepUnprotected
	}
	t.eraseBlocksTouching(pos.Row, pos.Row+1, left, right, blank, keep, nil)
	// A line clear across a wide-pair boundary splits it — clear the whole char at the seams.
	t.splitWideSeam(pos.Row, left, blank)
	t.splitWideSeam(pos.Row, right, blank)
	// The DECSEL request or the remembered ISO class skips guarded cells.
	t.fillCells(pos.Row, left, right, blank, t.skipProtectedCells(selective))
	// No dirty mark when the erase provably wrote nothing.
	if blank != 0 || !t.grid.Row(pos.Row).Blank() {
		t.markLineDirty(int(pos.Row))
	}
	// A clear intersecting the selection's cursor line drops it.
	if s := t.selection; s != nil && s.IntersectsRange(rngIncl(pos.Row, pos.Row)) {
		t.ClearSelection()
	}
	// The cleared line's atlas placements drop; floating kitty placements persist.
	t.dropAtlasGraphicsRows(int(pos.Row), int(pos.Row)+1)
}

// clearScreen is ED with the selective-erase flag (DECSED's `?` arm passes selective=true).
func (t *Crosswords) clearScreen(m ClearMode, selective bool) {
	bg := t.templateBG()
	blank := t.blankWithBg(bg)
	screenLines := t.grid.ScreenLines()
	pos := t.grid.CursorPos()
	// Protection: remembered ISO class or the DECSED request gates the whole ED family.
	skip := t.skipProtectedCells(selective)
	// ED (spec): any block intersecting the erased region erases whole; guarded cells under a selective erase do not count as touches.
	var keep func(grid.Cell) bool
	if skip {
		keep = keepUnprotected
	}
	// markLineDirtyForErase skips a proven no-op erase (already-blank row under def fill).
	markLineDirtyForErase := func(l int) {
		if blank == 0 && t.grid.Row(grid.Line(int32(l))).Blank() {
			return
		}
		t.markLineDirty(l)
	}
	switch m {
	case ClearAbove:
		if pos.Row > 0 {
			t.eraseBlocksTouching(0, pos.Row, 0, t.grid.Columns(), blank, keep, nil)
			if skip {
				t.fillUnprotectedRegion(0, pos.Row, blank)
			} else {
				t.grid.ResetRegion(0, pos.Row)
			}
		}
		end := min(int(pos.Col)+1, t.grid.Columns())
		// The cursor-row partial erase splits a wide pair at col 0 and end.
		t.eraseBlocksTouching(pos.Row, pos.Row+1, 0, end, blank, keep, nil)
		t.splitWideSeam(pos.Row, 0, blank)
		t.splitWideSeam(pos.Row, end, blank)
		t.fillCells(pos.Row, 0, end, blank, skip)
		for l := 0; l <= int(pos.Row); l++ {
			markLineDirtyForErase(l)
		}
		// Drop the selection if it intersects [0, cursor.row].
		if s := t.selection; s != nil && s.IntersectsRange(rngIncl(0, pos.Row)) {
			t.ClearSelection()
		}
		// The erased lines' atlas placements go with their content.
		t.dropAtlasGraphicsRows(0, int(pos.Row)+1)
	case ClearBelow:
		// The cursor-row tail erase splits a wide pair at cursor.col.
		t.eraseBlocksTouching(pos.Row, pos.Row+1, int(pos.Col), t.grid.Columns(), blank, keep, nil)
		t.splitWideSeam(pos.Row, int(pos.Col), blank)
		t.fillCells(pos.Row, int(pos.Col), t.grid.Columns(), blank, skip)
		if int(pos.Row) < screenLines-1 {
			t.eraseBlocksTouching(pos.Row+1, grid.Line(int32(screenLines)), 0, t.grid.Columns(), blank, keep, nil)
			if skip {
				t.fillUnprotectedRegion(pos.Row+1, grid.Line(int32(screenLines)), blank)
			} else {
				t.grid.ResetRegion(pos.Row+1, grid.Line(int32(screenLines)))
			}
		}
		for l := int(pos.Row); l < screenLines; l++ {
			markLineDirtyForErase(l)
		}
		// Drop the selection if it intersects [cursor.row, screen_lines).
		if s := t.selection; s != nil && s.IntersectsRange(rng(pos.Row, grid.Line(int32(screenLines)))) {
			t.ClearSelection()
		}
		// The erased rows' placements drop; kitty floats a partial erase, ClearAll takes it too.
		t.dropAtlasGraphicsRows(int(pos.Row), screenLines)
	case ClearAll:
		archived := 0
		if skip {
			// Guarded cells force the slow cell-by-cell walk (no fast whole-region reset).
			t.fillUnprotectedRegion(0, grid.Line(int32(screenLines)), blank)
			t.markFullyDamaged()
		} else if t.activePage != grid.PageMain {
			// Alt-screen clear is a plain wipe unless already blank-for-reset.
			if !t.grid.RegionIsDefBlank(0, grid.Line(int32(screenLines))) || t.selection != nil {
				t.grid.ResetRegion(0, grid.Line(int32(screenLines)))
				t.markFullyDamaged()
			}
		} else if t.atOsc133Running() {
			// While command output flows (OSC 133;C/D), erase is a plain wipe with no history archive.
			if !t.grid.RegionIsDefBlank(0, grid.Line(int32(screenLines))) || t.selection != nil {
				t.grid.ResetRegion(0, grid.Line(int32(screenLines)))
			}
			t.markFullyDamaged()
		} else {
			// Main-screen clear archives the content rows into scrollback; a blank viewport books no damage.
			var changed bool
			archived, changed = t.grid.ClearViewport()
			if changed || t.selection != nil {
				t.markFullyDamaged()
			}
		}
		// A full clear invalidates any selection.
		t.ClearSelection()
		// Every placement on the wiped screen dies, kitty direct included.
		t.dropGraphicsRows(0, screenLines)
		// History survivors follow the archive shift or paint offset by the archived count.
		if archived > 0 {
			t.shiftGraphicsAnchors(0, grid.Line(int32(screenLines)), int32(archived), true)
		}
		t.deleteUnplacedKittyImages()
	case ClearSaved:
		if t.grid.HistorySize() > 0 {
			// Placements the scroll pushed into history follow the purge — kitty direct included.
			t.dropHistoryGraphics()
			t.grid.ClearHistory()
			t.markFullyDamaged()
			// Drop the selection if it intersects history.
			if s := t.selection; s != nil && s.IntersectsRange(rngTo(0)) {
				t.ClearSelection()
			}
		}
		t.deleteUnplacedKittyImages()
	}
}

// reverse_index: at the region top scroll down 1 (inside the slice only), else move up clamped.
func (t *Crosswords) reverseIndex() {
	pos := t.grid.CursorPos()
	if pos.Row == t.scrollStart &&
		int(pos.Col) >= int(t.marginLeft) && int(pos.Col) < int(t.marginRightEx) {
		t.regionScrollDown(t.scrollStart, 1)
	} else {
		t.damageCursor()
		t.grid.SetCursorShouldWrap(false)
		next := max(pos.Row-1, 0)
		t.grid.SetCursorPos(grid.NewPos(next, pos.Col))
		t.damageCursor()
	}
}
