// Charset, tab stop, cursor movement, and DECSC/DECRC state.

package crosswords

import "github.com/antgroup/hugescm/modules/vt/grid"

func (t *Crosswords) setActiveCharset(idx CharsetIndex) { t.activeCharset = idx }

func (t *Crosswords) configureCharset(idx CharsetIndex, ch StandardCharset) {
	t.charsets[idx] = ch
}

func (t *Crosswords) setHorizontalTabstop() {
	pos := t.grid.CursorPos()
	t.tabs.setAt(int(pos.Col), true)
}

func (t *Crosswords) clearTabs(m TabulationClearMode) {
	switch m {
	case TabClearCurrent:
		t.tabs.setAt(int(t.grid.CursorPos().Col), false)
	case TabClearAll:
		t.tabs.clearAll()
	}
}

// moveForwardTabs is CHT: repeat the margin-bounded HT walk count times.
func (t *Crosswords) moveForwardTabs(count int) {
	cols := int(t.marginRightEx)
	if !t.marginsActive() {
		cols = t.grid.Columns()
	}
	pos := t.grid.CursorPos()
	for range count {
		if int(pos.Col) == cols-1 {
			break
		}
		for c := int(pos.Col) + 1; c < cols; c++ {
			pos.Col = grid.Column(c)
			if t.tabs.at(c) {
				break
			}
		}
	}
	t.grid.SetCursorPos(pos)
	t.damageCursor()
}

func (t *Crosswords) moveBackwardTabs(count int) {
	// Origin mode's walk limit is the DECSLRM left margin; otherwise the screen edge.
	leftLimit := 0
	if t.mode.Has(ModeOrigin) {
		leftLimit = int(t.marginLeft)
	}
	pos := t.grid.CursorPos()
	for range count {
		col := int(pos.Col)
		if col <= leftLimit {
			break
		}
		for c := col - 1; c >= leftLimit; c-- {
			pos.Col = grid.Column(c)
			if t.tabs.at(c) {
				break
			}
		}
		t.grid.SetCursorShouldWrap(false)
	}
	t.grid.SetCursorPos(pos)
	t.damageCursor()
}

// cursorTo honours ORIGIN mode and clamps to the region and viewport.
func (t *Crosswords) cursorTo(line grid.Line, col grid.Column) {
	var yOffset, maxY grid.Line
	if t.mode.Has(ModeOrigin) {
		yOffset = t.scrollStart
		maxY = t.scrollEnd - 1
	} else {
		yOffset = 0
		maxY = t.grid.BottommostLine()
	}
	t.damageCursor()
	row := min(max(line+yOffset, 0), maxY)
	lastCol := t.grid.LastColumn()
	if t.mode.Has(ModeOrigin) {
		// Origin col offset + clamp; default margins reduce to the plain clamp.
		col = grid.Column(min(int(t.marginRightEx)-1, int(col)+int(t.marginLeft)))
	}
	col = min(col, lastCol)
	t.grid.SetCursorPos(grid.NewPos(row, col))
	t.grid.SetCursorShouldWrap(false)
	t.damageCursor()
}

// moveToRow is cursorTo's row-only form; the column is untouched.
func (t *Crosswords) moveToRow(line grid.Line) {
	var yOffset, maxY grid.Line
	if t.mode.Has(ModeOrigin) {
		yOffset = t.scrollStart
		maxY = t.scrollEnd - 1
	} else {
		yOffset = 0
		maxY = t.grid.BottommostLine()
	}
	t.damageCursor()
	row := min(max(line+yOffset, 0), maxY)
	t.grid.SetCursorPos(grid.NewPos(row, t.grid.CursorPos().Col))
	t.grid.SetCursorShouldWrap(false)
	t.damageCursor()
}

func (t *Crosswords) moveUp(rows int) {
	pos := t.grid.CursorPos()
	t.moveToRowClamped(pos.Row - grid.Line(rows))
}

// moveToRowClamped backs CUU/CUD/CNL/CPL/VPR. Like xterm, an upward move stops at the top margin when the cursor starts at or below it, and a downward move stops at the bottom margin when the cursor starts at or above it; otherwise it stops at the screen edge.
func (t *Crosswords) moveToRowClamped(line grid.Line) {
	t.damageCursor()
	pos := t.grid.CursorPos()
	lo, hi := grid.Line(0), t.grid.BottommostLine()
	switch {
	case line < pos.Row:
		if pos.Row >= t.scrollStart {
			lo = t.scrollStart
		}
		hi = pos.Row
	case line > pos.Row:
		if pos.Row <= t.scrollEnd-1 {
			hi = t.scrollEnd - 1
		}
		lo = pos.Row
	}
	row := min(max(line, lo), hi)
	t.grid.SetCursorPos(grid.NewPos(row, pos.Col))
	t.grid.SetCursorShouldWrap(false)
	t.damageCursor()
}

func (t *Crosswords) moveDown(rows int) {
	pos := t.grid.CursorPos()
	t.moveToRowClamped(pos.Row + grid.Line(rows))
}
func (t *Crosswords) moveDownAndCr(rows int) {
	pos := t.grid.CursorPos()
	// CNL = cursor down + carriage return.
	t.moveToRowClamped(pos.Row + grid.Line(rows))
	t.carriageReturn()
}
func (t *Crosswords) moveUpAndCr(rows int) {
	pos := t.grid.CursorPos()
	t.moveToRowClamped(pos.Row - grid.Line(rows))
	t.carriageReturn()
}
func (t *Crosswords) moveForward(cols grid.Column) {
	pos := t.grid.CursorPos()
	// DECSLRM: CUF clamps at the right margin inside the slice; beyond it runs to the screen edge.
	rightIncl := int(t.marginRightEx) - 1
	last := t.grid.LastColumn()
	if rightIncl >= int(pos.Col) && rightIncl < int(last) {
		last = grid.Column(int32(rightIncl))
	}
	if pos.Col+cols > last {
		pos.Col = last
	} else {
		pos.Col += cols
	}
	t.grid.SetCursorPos(pos)
	t.grid.SetCursorShouldWrap(false)
	t.damageCursor()
}
func (t *Crosswords) moveBackward(cols grid.Column) {
	if t.wrapMoveMode() != wrapMoveNone {
		t.moveBackwardWrapped(int(cols))
		return
	}
	pos := t.grid.CursorPos()
	limit := t.marginLeft
	if pos.Col < limit {
		// Already left of the margin (CUP-able with DECSLRM armed): clamp at the screen edge instead.
		limit = 0
	}
	if int(cols) > int(pos.Col-limit) {
		pos.Col = limit
	} else {
		pos.Col -= cols
	}
	t.grid.SetCursorPos(pos)
	t.grid.SetCursorShouldWrap(false)
	t.damageCursor()
}

// wrapMoveMode picks the cursor-left shape: none, reverse (?45), or reverse-extended (?1045).
type wrapMoveMode uint8

const (
	wrapMoveNone wrapMoveMode = iota
	wrapMoveReverse
	wrapMoveReverseExtended
)

func (t *Crosswords) wrapMoveMode() wrapMoveMode {
	if !t.mode.Has(ModeLineWrap) {
		return wrapMoveNone
	}
	if t.mode.Has(ModeReverseWrapExtended) {
		return wrapMoveReverseExtended
	}
	if t.mode.Has(ModeReverseWrap) {
		return wrapMoveReverse
	}
	return wrapMoveNone
}

// moveBackwardWrapped is the xterm reverse-wraparound walk over the wrap-move mode.
func (t *Crosswords) moveBackwardWrapped(count int) {
	mode := t.wrapMoveMode()
	if count < 1 {
		count = 1
	}
	pos := t.grid.CursorPos()
	if t.grid.CursorShouldWrap() {
		// xterm: the pending wrap consumes one step of the move.
		if count <= 1 {
			t.grid.SetCursorShouldWrap(false)
			return
		}
		count -= 1
		t.grid.SetCursorShouldWrap(false)
	}

	// The walk's left floor is the left margin, or col 0 when the cursor is left of it.
	leftMargin := 0
	if int(pos.Col) >= int(t.marginLeft) {
		leftMargin = int(t.marginLeft)
	}
	rightMargin := max(int(t.marginRightEx)-1, 0)
	top := int(t.scrollStart)
	if mode == wrapMoveReverse && int(pos.Col) == leftMargin && int(pos.Row) <= top {
		pos = grid.NewPos(grid.Line(int32(top)), grid.Column(leftMargin))
		t.wrapAbsSet(pos)
		t.damageCursor()
		return
	}
	for {
		maxVal := int(pos.Col) - leftMargin
		amount := min(count, maxVal)
		count -= amount
		pos.Col = grid.Column(int(pos.Col) - amount)
		t.grid.SetCursorPos(pos)
		if count == 0 {
			break
		}
		if int(pos.Row) == top {
			if mode != wrapMoveReverseExtended {
				break
			}
			// XTREVWRAP2: cross the region top into the bottom-right (scrollEnd exclusive).
			bottomRow := int(t.scrollEnd) - 1
			pos = grid.NewPos(grid.Line(int32(bottomRow)), grid.Column(rightMargin))
			t.wrapAbsSet(pos)
			count -= 1
			continue
		}
		if int(pos.Row) == 0 {
			// Grid top: both modes stop here (xterm crashes; ghostty documents the stop).
			break
		}
		if mode != wrapMoveReverseExtended && !t.rowSoftWrapped(grid.Line(int(pos.Row)-1)) {
			break
		}
		pos = grid.NewPos(grid.Line(int32(int(pos.Row)-1)), grid.Column(rightMargin))
		t.wrapAbsSet(pos)
		count -= 1
	}
	t.grid.SetCursorShouldWrap(false)
	t.damageCursor()
}

// wrapAbsSet lands the cursor at an absolute (row, col) point, clearing the pending wrap.
func (t *Crosswords) wrapAbsSet(pos grid.Pos) {
	t.grid.SetCursorShouldWrap(false)
	t.grid.SetCursorPos(pos)
}

// rowSoftWrapped reports the row's soft-wrap marker (WRAPLINE on the tail cell).
func (t *Crosswords) rowSoftWrapped(row grid.Line) bool {
	last := t.grid.Columns() - 1
	if last < 0 {
		return false
	}
	return t.grid.Cell(grid.NewPos(row, grid.Column(last))).WrapLine()
}
func (t *Crosswords) gotoLine(line grid.Line) {
	// VPA is a row-only move: the column is untouched.
	t.moveToRow(line)
}
func (t *Crosswords) gotoCol(col grid.Column) {
	pos := t.grid.CursorPos()
	// cursorTo adds the origin offset on top, so feed a region-relative row first in origin mode.
	line := pos.Row
	if t.mode.Has(ModeOrigin) {
		line -= t.scrollStart
	}
	t.cursorTo(line, col)
}

// saveCursorPosition snapshots cursor position + template onto the grid's saved-cursor seam; the origin bit rides along (per screen, like ghostty's saved_cursor).
func (t *Crosswords) saveCursorPosition() {
	t.grid.SaveCursor(t.mode.Has(ModeOrigin))
}

func (t *Crosswords) restoreCursorPosition() {
	t.damageCursor()
	// Restore origin from the slot and keep the saved absolute position (ghostty Terminal.zig:2719 — no re-home).
	t.mode = t.mode.Set(ModeOrigin, t.grid.RestoreCursor())
	t.damageCursor()
}
