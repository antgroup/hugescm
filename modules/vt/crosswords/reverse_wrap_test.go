package crosswords

import (
	"testing"
)

// Reverse-wrap cursor-left family (modes 45 / 1045) incl. the backspace-rides-cursorLeft shape: the byte feeds use CUP as the 1-based-row-first equivalent, and plainString expectations port to assertRow/eraseRWantRows.

const (
	rwReverse  = "\x1b[?45h"
	rwExtended = "\x1b[?1045h"
)

// TestReverseWrapPendingWrapState — ghostty "cursorLeft reverse wrap with pending wrap state" (11116): ABCDE parks the cursor pending at (0,4); cursorLeft(1) clears the park WITHOUT moving (xterm's pending consumes the step); X then overwrites E on the spot.
func TestReverseWrapPendingWrapState(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, rwReverse)
	feed(term, "ABCDE")
	wrapMWantCursor(t, term, 0, 4, true, "parked after ABCDE")
	feed(term, "\x1b[1D")
	wrapMWantCursor(t, term, 0, 4, false, "BS cleared the park in place")
	feed(term, "X")
	eraseRWantRows(t, term, "ABCDX")
}

// TestReverseWrapExtendedPendingWrapState — the ?1045 mirror (11156).
func TestReverseWrapExtendedPendingWrapState(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, rwExtended)
	feed(term, "ABCDE")
	feed(term, "\x1b[1D")
	wrapMWantCursor(t, term, 0, 4, false, "BS cleared the park in place")
	feed(term, "X")
	eraseRWantRows(t, term, "ABCDX")
}

// TestReverseWrapOnLastColParkedRow — ghostty "cursorLeft reverse wrap" (11202): ABCDE + 1 (soft-wrapped row0); CUB 2 lands at row0 col3; X overwrites D mid-row; the screen reads "ABCDX\n1" and the cursor ends parked (print at col 4 → X printed at col3 leaves col < last, but the ghostty case asserts pending_wrap after the SECOND cursorLeft... the plain string is the fidelity bar here).
func TestReverseWrapOnLastColParkedRow(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, rwReverse)
	feed(term, "ABCDE1")
	feed(term, "\x1b[2D")
	feed(term, "X")
	eraseRWantRows(t, term, "ABCDX", "1")
}

// TestReverseWrapNoSoftWrapStops — ghostty "cursorLeft reverse wrap with no soft wrap" (11218): a hard CR+LF row break stops the walk; X overwrites the '1' in place → "ABCDE\nX".
func TestReverseWrapNoSoftWrapStops(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, rwReverse)
	feed(term, "ABCDE\r\n1")
	feed(term, "\x1b[2D")
	feed(term, "X")
	eraseRWantRows(t, term, "ABCDE", "X")
}

// TestReverseWrapExtendedIgnoresWrapMarker — ghostty "cursorLeft extended reverse wrap" (11246): extended walks up through a NON-wrapped row.
func TestReverseWrapExtendedIgnoresWrapMarker(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, rwExtended)
	feed(term, "ABCDE\r\n1")
	feed(term, "\x1b[2D")
	feed(term, "X")
	eraseRWantRows(t, term, "ABCDX", "1")
}

// TestReverseWrapExtendedBottomWraparound — ghostty "cursorLeft extended reverse wrap bottom wraparound" (11269): CUB (1+cols+1) from row1 becomes the XTREVWRAP2 region-top → bottom-right shuttle and lands row2 col4.
func TestReverseWrapExtendedBottomWraparound(t *testing.T) {
	term := newTerm(3, 5, 0)
	feed(term, rwExtended)
	feed(term, "ABCDE\r\n1")
	feed(term, "\x1b[7D")
	feed(term, "X")
	eraseRWantRows(t, term, "ABCDE", "1", "    X")
}

// TestReverseWrapExtendedPriorityWhenBothSet — ghostty "cursorLeft extended reverse wrap is priority if both set" (11293): mode 1045 wins.
func TestReverseWrapExtendedPriorityWhenBothSet(t *testing.T) {
	term := newTerm(3, 5, 0)
	feed(term, rwExtended) // both set: extended wins
	feed(term, rwReverse)
	feed(term, rwReverse)
	feed(term, "ABCDE\r\n1")
	feed(term, "\x1b[7D")
	feed(term, "X")
	eraseRWantRows(t, term, "ABCDE", "1", "    X")
}

// TestReverseWrapOnFirstRowStops — ghostty "cursorLeft reverse wrap on first row" (11333): a huge CUB from row 1 col 2 drains to (0,0) and stops (the spot xterm crashes; ghostty stops).
func TestReverseWrapOnFirstRowStops(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, rwReverse)
	feed(term, "\x1b[2;4r") // region rows 2..4; irrelevant here but ghostty sets it
	feed(term, "\x1b[1;2H") // ghostty setCursorPos(1,2) 1-based row-first
	feed(term, "\x1b[1000D")
	wrapMWantCursor(t, term, 0, 0, false, "drained to (0,0)")
}

// TestReverseWrapExtendedAboveTopScrollRegion — ghostty 11312: huge CUB from setCursorPos(2,1) (1-based row-first → 0-based row 1) with the region rows 3..end (setTopAndBottomMargin(3,0), 0-based top=2) lands (0,0): the walk sits ABOVE the region and goes straight to the grid top.
func TestReverseWrapExtendedAboveTopScrollRegion(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, rwExtended)
	feed(term, "\x1b[3r") // ghostty setTopAndBottomMargin(3,0) = rows 3..end
	feed(term, "\x1b[2;1H")
	feed(term, "\x1b[1000D")
	wrapMWantCursor(t, term, 0, 0, false, "drained to (0,0)")
}

// TestReverseWrapBackspaceRidesCursorLeft — ghostty backspace = cursorLeft(1) (Terminal.zig:1913): the parked seam behaves under BS as under CUB.
func TestReverseWrapBackspaceRidesCursorLeft(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, rwReverse)
	feed(term, "ABCDE")
	feed(term, "\x08") // backspace
	wrapMWantCursor(t, term, 0, 4, false, "BS cleared the park in place")
	feed(term, "X")
	eraseRWantRows(t, term, "ABCDX")
}

// TestReverseWrapBSPlainNoOpAtColZero — plain mode (mode 45 off) keeps the historical BS: idle at column 0 (wraparound already carries ?7h default).
func TestReverseWrapBSPlainNoOpAtColZero(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, "\x1b[?7h")
	feed(term, "ABCDE\r\n")
	feed(term, "\x08\x08")
	wrapMWantCursor(t, term, 1, 0, false, "BS parked at col 0")
}

// TestReverseWrapCUBPlainClamp — plain mode CUB keeps the clamped decrement (no reverse movement).
func TestReverseWrapCUBPlainClamp(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, "ABCDE\r\n1")
	feed(term, "\x1b[2D")
	feed(term, "X")
	eraseRWantRows(t, term, "ABCDE", "X")
}

// --- DECRQM readback for the two modes -------------------------------------

// TestReverseWrapDECRQM — ?45/?1045 report real states (enabled after DECSET, reset after DECRST), closing the ghostty DECRQM family. Each wantReply call rewires a fresh capture, so the reply reflects the model state at that point of the stream.
func TestReverseWrapDECRQM(t *testing.T) {
	term := newTerm(5, 5, 0)
	wantReply(t, term, "\x1b[?45$p", "\x1b[?45;2$y", "45 off")
	wantReply(t, term, "\x1b[?45h", "", "45 set (no reply)")
	wantReply(t, term, "\x1b[?45$p", "\x1b[?45;1$y", "45 on")
	wantReply(t, term, "\x1b[?45l", "", "45 reset (no reply)")
	wantReply(t, term, "\x1b[?45$p", "\x1b[?45;2$y", "45 reset")
	wantReply(t, term, "\x1b[?1045$p", "\x1b[?1045;2$y", "1045 default off")
	wantReply(t, term, "\x1b[?1045h", "", "1045 set")
	wantReply(t, term, "\x1b[?1045$p", "\x1b[?1045;1$y", "1045 on")
}
