// Query/report CSI families: XTWINOPS (14/16 pixel sizes, 18/21 cells/title, 22/23 title push/pop), DECSTR (`CSI ! p`), DA3 (`CSI = c`), DECXCPR (`CSI ? 6 n`) and kitty's `CSI ? 996 n`. Pixel reports stay silent only before [SetCellSize] (sizes unknowable).
package crosswords

import (
	"math"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// windowOps answers XTWINOPS (`CSI Ps ; Ps ; Ps t`) — params default 0, so a bare `CSI t` reads as function 0; the xterm 14/16/18/21/22/23 subset and DECSLPP (Ps >= 24) are answered, unsupported subfunctions keep the drain.
func (t *Crosswords) windowOps(get func() ([]uint16, bool)) {
	// The leading param is read once; re-taking inside the switch would consume past the end.
	fn := func(def uint16) int {
		if g, ok := get(); ok && len(g) > 0 && g[0] != 0 {
			return int(g[0])
		}
		return int(def)
	}
	op := fn(0)
	switch op {
	case 14: // report window size in pixels: "CSI 4 ; height ; width t".
		if t.viewWPx > 0 && t.viewHPx > 0 {
			t.reportPxPair('4', t.viewHPx, t.viewWPx)
		}
	case 16: // report cell size in pixels: "CSI 6 ; height ; width t".
		if t.cellWPx > 0 && t.cellHPx > 0 {
			t.reportPxPair('6', t.cellHPx, t.cellWPx)
		}
	case 18: // report screen size in cells: "CSI 8 ; rows ; cols t".
		t.writeTTYf("\x1b[8;%d;%dt", int(t.grid.ScreenLines()), int(t.grid.Columns()))
	case 21: // report the window title: "OSC l {title} ST" (xterm's report form).
		// Answered unconditionally (no permission model exists here; ghostty gates this report on a permission that defaults off).
		t.writePTY([]byte("\x1b]l" + t.title + "\x1b\\"))
	case 22: // push title (selectors 0/1/2 all collapse — the model holds one title).
		t.pushTitle()
	case 23: // pop title.
		t.popTitle()
	default:
		// DECSLPP (`CSI Ps t`, Ps >= 24): the parameter itself is the line count (esctest XtermWinops_DECSLPP).
		if op >= 24 {
			t.linesPerPage = uint16(op)
		}
	}
}

// reportPxPair renders "\x1b[{code};{h};{w}t" for the pixel-size reports (14t window / 16t cell); values are free unsigned ints, no protocol scaling.
func (t *Crosswords) reportPxPair(code byte, hPx, wPx float64) {
	t.writeTTYf("\x1b[%d;%d;%dt", code-'0', int(math.Round(hPx)), int(math.Round(wPx)))
}

// pushTitle pushes the current title; overflow drops the OLDEST entry, and the selector param is not discriminated (the model holds one title).
func (t *Crosswords) pushTitle() {
	const titleStackMaxDepth = 4096
	if len(t.titleStack) >= titleStackMaxDepth {
		t.titleStack = t.titleStack[1:]
	}
	t.titleStack = append(t.titleStack, t.title)
}

// popTitle pops and restores through setTitle, which only emits when the title actually changes.
func (t *Crosswords) popTitle() {
	if n := len(t.titleStack); n > 0 {
		popped := t.titleStack[n-1]
		t.titleStack = t.titleStack[:n-1]
		t.setTitle(popped)
	}
}

// softReset is DECSTR (`CSI ! p`, "soft terminal reset"): presentation-mode defaults (cursor visible, IRM/DECOM off, autowrap on, app keypad/cursor off), charset/SGR/saved-cursor/scroll-region defaults, sync disarm, full damage. NOT touched: cursor position (DECSTR ≠ RIS), DECSCUSR shape, the paste/focus/mouse mode groups, mode-2027.
func (t *Crosswords) softReset() {
	t.mode = t.mode.
		Set(ModeShowCursor|ModeLineWrap, true).
		Set(ModeInsert|ModeOrigin|ModeAppCursor|ModeAppKeypad, false)
	t.activeCharset = CharsetG0
	t.charsets = [4]StandardCharset{StdAscii, StdAscii, StdAscii, StdAscii}
	t.singleShift = ssNone // a stale armed SS2/SS3 would map post-DECSTR glyphs silently
	// SGR default: the pen clear — the same action the CSI `0m` path runs (the iterator constructor is parser-private, so call the action directly).
	t.sgrReset()
	t.grid.ResetSavedCursor()
	// Character protection: DECSTR clears the pen guard and the remembered class (DEC's DECSTR table: DECSCA to unprotected; esctest arbitrates — ghostty's softReset keeps it and fails the DECRQSS_DECSCA→DECSED bleed pair). Scroll region resets bounds-only — DECSTR does not home the cursor.
	t.setPenProtected(false)
	t.protectedMode = protectedModeOff
	t.scrollStart = 0
	t.scrollEnd = grid.Line(int32(t.grid.ScreenLines()))
	// DECSTR restores the checksum variant and the main-display status line (ghostty softReset).
	t.xtChecksumFlags = t.xtChecksumFlagsDefault
	t.statusDisplay = 0
	t.disarmSync()
	t.markFullyDamaged()
}

// tertiaryDA answers DA3 (`CSI = c`) with the "DCS ! | {8 hex digits} ST" unit-ID reply (zeros = xterm's default).
func (t *Crosswords) tertiaryDA() {
	t.writePTY([]byte("\x1bP!|00000000\x1b\\"))
}

// deviceStatusPrivate answers the private-form DSRs: DECXCPR (`CSI ? 6 n`) reports `CSI ? {row} ; {col} R` (no page element — the kitty/tmux form, vim parses both), `CSI ? 996 n` the color-scheme query (mode-independent); XTSMGRAPHICS (?S) stays drained.
func (t *Crosswords) deviceStatusPrivate(fn int) {
	switch fn {
	case 6:
		// Region-relative under origin mode, mirroring DSR 6.
		pos := t.grid.CursorPos()
		row, col := int(pos.Row)+1, int(pos.Col)+1
		if t.mode.Has(ModeOrigin) {
			if row -= int(t.scrollStart); row < 1 {
				row = 1
			}
			if col -= int(t.marginLeft); col < 1 {
				col = 1
			}
		}
		t.writeTTYf("\x1b[?%d;%dR", row, col)
	case 996:
		t.colorSchemeQuery()
	}
}
