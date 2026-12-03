package crosswords

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// decslrm_test.go — the ghostty DECSLRM/DECLRMM families (Terminal.zig setLeftAndRightMargin + the margin arms of the region-op matrix, the ghostty "0df4d5c5a terminal: margins" era). The margins arm only behind DECLRMM (?69), and the transport sequences a program must send (CSI Pl;Pr s / the ambiguous zero-param `CSI s`) are opt-in, so the margin-less oracle baseline is untouched — every family below feeds the arming bytes explicitly.  Naming refs: each test carries the ghostty source test it ports (the "Terminal.zig NNNN" markers are line numbers in the ~/oss/ghostty checkout's Terminal.zig).

// slrm arms DECLRMM and installs (left, right) as a 1-based DECSLRM pair; right <= 0 feeds the ONE-param shape (right defaults to the screen edge).
func slrm(left, right int) string {
	if right <= 0 {
		return fmt.Sprintf("\x1b[?69h\x1b[%ds", left)
	}
	return fmt.Sprintf("\x1b[?69h\x1b[%d;%ds", left, right)
}

// TestDecslrmSavesCursorWhenUnarmed: with DECLRMM OFF the whole no-intermediate `s` family is SCOSC save-cursor for ANY param count (NB: current ghostty no-ops the 1/2-param forms without 69; crane keeps SCOSC, arming 69 recovers the ghostty shapes).
func TestDecslrmSavesCursorWhenUnarmed(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, cup(1, 1)) // (1,1)
	feed(term, "\x1b[1s") // one-param SCOSC (params ignored)
	feed(term, "\x1b[5;5H")
	feed(term, "\x1b8")
	if pos := term.grid.CursorPos(); pos.Row != 1 || pos.Col != 1 {
		t.Fatalf("CSI 1 s (69 off) must stay SCOSC: %v", pos)
	}
	// Two-param form and the zero-param ambiguous form ride the same save; the second save overwrites the first's position.
	feed(term, cup(2, 2)) // (2,2)
	feed(term, "\x1b[1;2s")
	feed(term, "\x1b[s")
	feed(term, "\x1b[5;5H")
	feed(term, "\x1b8")
	if pos := term.grid.CursorPos(); pos.Row != 2 || pos.Col != 2 {
		t.Fatalf("CSI 1;2s // CSI s (69 off) must stay SCOSC saves: %v", pos)
	}
}

// TestDecslrmAmbiguousResetsMarginsWhenArmed — ghostty left_and_right_margin_ambiguous (stream_terminal.zig 663) + "setLeftAndRightMargin simple" (8191): `CSI s` with 69 ARMED is the margin-RESET form (setLeftAndRightMargin(0,0): full width + the cursor home), NOT a save.
func TestDecslrmAmbiguousResetsMarginsWhenArmed(t *testing.T) {
	term := newTerm(5, 5, 0)
	// Margins (2,4): CR from inside the slice lands on the left margin.
	feed(term, slrm(2, 4))
	feed(term, cup(0, 2)) // (0,2)
	feed(term, "\r")
	wrapMWantCursor(t, term, 0, 1, false, "CR homed onto the left margin")
	// `CSI s` resets the margins to full width and homes the cursor.
	feed(term, "\x1b[s")
	wrapMWantCursor(t, term, 0, 0, false, "ambiguous s resets + homes")
	feed(term, cup(0, 2))
	feed(term, "\r")
	wrapMWantCursor(t, term, 0, 0, false, "margins cleared: CR lands at col 0")

	// The ECH bar from ghostty 8191: armed full-width margins leave ECH the plain screen-clamped shape at the (reset+homéd) cursor.
	term2 := newTerm(5, 5, 0)
	feed(term2, "ABC")
	feed(term2, slrm(0, 0)) // armed full width (left 0→1, right 0→5)
	feed(term2, "\x1b[s")   // ambiguous: reset margins + home
	feed(term2, "\x1b[1X")
	eraseRWantRows(t, term2, " BC")
}

// TestDecslrmLeftOnly — ghostty "setLeftAndRightMargin left only" (8220): the one-param shape leaves the right edge alone; IL shrinks to the slice.
func TestDecslrmLeftOnly(t *testing.T) {
	term := newTerm(5, 5, 0)
	eraseRFill(term, "ABC", "DEF", "GHI")
	feed(term, slrm(2, 0)) // left margin col 1 (0-based), right = screen edge
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 0 {
		t.Fatalf("DECSLRM home is the screen home (0,0) off-origin: %v", pos)
	}
	feed(term, cup(0, 1)) // (0,1) = the left margin
	feed(term, "\x1b[1L")
	eraseRWantRows(t, term, "A", "DBC", "GEF", " HI")
	// Region store: left margin col 1, right margin = the screen edge.
	if term.marginLeft != grid.Column(1) || term.marginRightEx != grid.Column(5) {
		t.Fatalf("left-only region = (%d, %d)", term.marginLeft, term.marginRightEx)
	}
}

// TestDecslrmLeftAndRight — ghostty "setLeftAndRightMargin left and right" (8254): the slice confines IL to [left, right]; rows outside keep their columns.
func TestDecslrmLeftAndRight(t *testing.T) {
	term := newTerm(5, 5, 0)
	eraseRFill(term, "ABC", "DEF", "GHI")
	feed(term, slrm(1, 2))
	feed(term, cup(0, 1))
	feed(term, "\x1b[1L")
	eraseRWantRows(t, term, "  C", "ABF", "DEI", "GH")
	// NB: basco's IL does NOT land the cursor on the slice (ghostty's insertLines defer lands it on region.left; the divergence is the established cursor-restoration family).
	wrapMWantCursor(t, term, 0, 1, false, "basco IL leaves the cursor")
}

// TestDecslrmLeftEqualRightRejected — ghostty "left equal right" (8286) + "mode 69 unset" (8318): left >= right is rejected with no change at all — margins untouched AND no cursor home.
func TestDecslrmLeftEqualRightRejected(t *testing.T) {
	term := newTerm(5, 5, 0)
	eraseRFill(term, "ABC", "DEF", "GHI")
	feed(term, cup(1, 1)) // (1,1)
	feed(term, "\x1b[?69h\x1b[2;2s")
	if pos := term.grid.CursorPos(); pos.Row != 1 || pos.Col != 1 {
		t.Fatalf("degenerate DECSLRM must not home the cursor: %v", pos)
	}
	feed(term, cup(0, 1))
	feed(term, "\x1b[1L")
	// Margins never installed: IL stays the full-width shape.
	eraseRWantRows(t, term, "", "ABC", "DEF", "GHI")
}

// TestDecslrmRejectsWhenUnarmed — DECSLRM without 69 never installs margins (the gate lives in setLeftAndRightMargin; the cover test above pins the SCOSC side).
func TestDecslrmRejectsWhenUnarmed(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, "\x1b[1;2s")
	feed(term, cup(0, 2))
	feed(term, "\r")
	wrapMWantCursor(t, term, 0, 0, false, "no margins: CR lands at col 0")
}

// TestDecslrmPrintWrapsAtRightMargin — print parks at the right margin and soft-wraps onto the LEFT margin (ghostty print/printSlice right_limit).
func TestDecslrmPrintWrapsAtRightMargin(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, slrm(2, 4)) // left margin 1, right margin col 3
	wrapMWantCursor(t, term, 0, 0, false, "DECSLRM homes to the screen home")
	feed(term, "ABCDEF")
	eraseRWantRows(t, term, "ABCD", " EF")
	// F landed at (1,2), the cursor moved past it — the park only forms with the NEXT print at the margin.
	wrapMWantCursor(t, term, 1, 3, false, "the print ended at the margin")
}

// TestDecslrmPrintBeyondRightMargin — ghostty's right_limit arm: a cursor BEYOND the right margin (CUP'able with 69 armed) prints to the real screen edge, parks there, and its soft wrap is a reflow continuation (the real edge); the next print lands on the left margin.
func TestDecslrmPrintBeyondRightMargin(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, slrm(2, 4)) // left margin 1, right margin col 3
	// Print confined to the slice: the park cell is the margin, no reflow.
	feed(term, cup(0, 3)) // (0,3) = the right margin column
	feed(term, "X")
	eraseRWantRows(t, term, "   X")
	wrapMWantCursor(t, term, 0, 3, true, "parked at the margin (no reflow mark)")
	// Beyond the margin: the fill runs to the real edge and the wrap there IS the reflow mark.
	feed(term, cup(0, 4)) // (0,4)
	feed(term, "YZ")
	eraseRWantRows(t, term, "   XY", " Z")
	if cell := cellAt(term, 0, grid.Column(4)); !cell.WrapLine() {
		t.Fatal("real-edge wrap must carry the reflow mark")
	}
	wrapMWantCursor(t, term, 1, 2, false, "the wrap landed on the left margin")
}

// TestDecslrmWideAtRightMarginNoSpacerHead — the wide-char-at-right-margin family (ghostty print wide arm): a wrap at the margin edge writes a PLAIN narrow blank, not a spacer head; the pair lands at the next line's left margin.
func TestDecslrmWideAtRightMarginNoSpacerHead(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, slrm(1, 4)) // slice [0,3]
	// Park the cursor on the margin cell via CUP (no pending wrap), then print the wide char: the margin-edge wrap-for-room writes a narrow blank and the pair lands at the next row's left margin.
	feed(term, cup(0, 3)) // (0,3) = the right margin column
	feed(term, "橋")
	if w := cellAt(term, 0, grid.Column(3)).Wide(); w != grid.WideNarrow {
		t.Fatalf("margin-edge wide wrap must not create a spacer head: %v", w)
	}
	if w := cellAt(term, 1, grid.Column(0)).Wide(); w != grid.WideWide {
		t.Fatalf("the pair must land at the next row's left margin: %v", cellAt(term, 1, grid.Column(0)))
	}
	eraseRWantRows(t, term, "", "橋")
}

// TestDecslrmCRClampsToMargin — ghostty Terminal.carriageReturn: origin mode always lands on the left margin; plain mode lands on it only from at-or-right of it (the cursor-left-of-margin corner falls to col 0).
func TestDecslrmCRClampsToMargin(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, slrm(2, 4)) // left margin col 1
	feed(term, cup(0, 2))
	feed(term, "\r")
	wrapMWantCursor(t, term, 0, 1, false, "CR from inside the slice → left margin")
	feed(term, cup(0, 0)) // cursor parked LEFT of the margin
	feed(term, "\r")
	wrapMWantCursor(t, term, 0, 0, false, "CR from left-of-margin falls to col 0")

	// Origin mode: CR always lands on the left margin.
	term2 := newTerm(5, 5, 0)
	feed(term2, "\x1b[?69h\x1b[2;4s\x1b[?6h")
	feed(term2, cup(0, 0))
	feed(term2, "\r")
	wrapMWantCursor(t, term2, 0, 1, false, "origin CR → left margin (even from col0)")
}

// TestDecslrmCUFClampsAtRightMargin — ghostty cursorRight: CUF stops at the right margin while the cursor is inside the slice; a cursor already beyond it still runs to the screen edge.
func TestDecslrmCUFClampsAtRightMargin(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, slrm(2, 4)) // right margin col 3
	feed(term, cup(0, 0))
	feed(term, "\x1b[9C")
	wrapMWantCursor(t, term, 0, 3, false, "CUF clamps at the right margin")
	feed(term, cup(0, 4)) // beyond the margin
	feed(term, "\x1b[1C")
	wrapMWantCursor(t, term, 0, 4, false, "CUF past the margin → screen edge")

	// The margin-less baseline is unchanged.
	term2 := newTerm(5, 5, 0)
	feed(term2, cup(0, 0))
	feed(term2, "\x1b[9C")
	wrapMWantCursor(t, term2, 0, 4, false, "margin-less CUF clamps at the edge")
}

// TestDecslrmCUBStopsAtLeftMargin — plain CUB (and BS) stops at the left margin; esctest test_CUB_StopsAtLeftMarginInScrollRegion / test_BS_StopsAtLeftMargin (ghostty 53fb05c6e flipped the no-wrap arm from a col-0 clamp). The reverse-wrap hand is below.
func TestDecslrmCUBStopsAtLeftMargin(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, slrm(2, 4))
	feed(term, cup(0, 2))
	feed(term, "\x1b[9D")
	wrapMWantCursor(t, term, 0, 1, false, "CUB stops at the left margin")
}

// TestDecslrmReverseWrapBeforeLeftMargin — ghostty "cursorLeft reverse wrap before left margin" (11232): with reverse wraparound armed, a cursor above the top margin parks at (margin hand 0, region top). Top/bottom margins only here — no LR margins — the moveBackwardWrapped margin hand at its defaults.
func TestDecslrmReverseWrapBeforeLeftMargin(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, rwReverse)
	feed(term, "\x1b[3;0r") // top margin row 2 (0-based)
	feed(term, "\x1b[1D")   // CUB 1 at (0,0)
	wrapMWantCursor(t, term, 2, 0, false, "parks at (0, top margin)")
	feed(term, "X")
	eraseRWantRows(t, term, "", "", "X")
}

// TestDecslrmReverseWrapBounceAtMargins — the reverse-wrap walk meets the DECSLRM hands: at the left margin on the top row, reverse mode parks (a no-op) and extended mode crosses the region top into the bottom-right = the right margin column (ghostty cursorLeft extended, XTREVWRAP2).
func TestDecslrmReverseWrapBounceAtMargins(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, rwReverse)
	feed(term, slrm(2, 4)) // home (0,0); the margin hand reads 0 for a cursor left of the margin
	// At the top row with the margin hand at 0: the reverse park is a no-op.
	feed(term, "\x1b[1D")
	wrapMWantCursor(t, term, 0, 0, false, "reverse park stays at (0, top)")

	// Extended mode: CUB 3 from the margin origin — the first leg has no room (already at the left margin), so it bounces across the region top into the bottom-right = the right margin column, and spends the remaining two steps inside the bottom row.
	term2 := newTerm(5, 5, 0)
	feed(term2, rwExtended)
	feed(term2, slrm(2, 4))
	feed(term2, "\x1b[3D")
	wrapMWantCursor(t, term2, 4, 1, false, "bounce lands at the bottom row's left margin")
}

// TestDecslrmCupOriginColOffset — ghostty setCursorPos origin arm: CUP/CHA under DECOM offset the column by the left margin and clamp into [left, right]; VPA is row-only (the column rides untouched).
func TestDecslrmCupOriginColOffset(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, slrm(2, 5)) // left margin col 1, right margin col 3
	feed(term, "\x1b[?6h") // origin mode
	feed(term, cup(0, 0))  // CUP 1;1 → the margin origin
	wrapMWantCursor(t, term, 0, 1, false, "origin CUP 1;1 lands on the left margin")
	feed(term, "\x1b[3G") // CHA 3 → col 2 + margin 1 = the right margin
	wrapMWantCursor(t, term, 0, 3, false, "origin CHA clamps into the slice")
	feed(term, "\x1b[1;99H")
	wrapMWantCursor(t, term, 0, 4, false, "origin CUP clamps at the right margin")
	feed(term, "\x1b[5d") // VPA: row only — the column rides untouched
	wrapMWantCursor(t, term, 4, 4, false, "VPA kept the column (col 4 from the CUP clamp)")

	// Origin OFF: the column lands as given.
	term2 := newTerm(5, 5, 0)
	feed(term2, slrm(2, 5))
	feed(term2, cup(0, 2))
	wrapMWantCursor(t, term2, 0, 2, false, "no origin: CHA col as-given")
}

// TestDecslrmICHInsideMargins — ghostty "insertBlanks inside left/right scroll region" (12675) + "large count" (12723, the origin variant).
func TestDecslrmICHInsideMargins(t *testing.T) {
	term := newTerm(10, 10, 0)
	feed(term, slrm(3, 5)) // slice [2,4]
	feed(term, cup(0, 2))  // (0,2)
	feed(term, "ABC")
	feed(term, cup(0, 2))
	feed(term, "\x1b[2@")
	feed(term, "X")
	eraseRWantRows(t, term, "  X A")

	// Large count with origin: ICH saturates the slice and the cursor was the DECOM margin origin.
	term3 := newTerm(10, 10, 0)
	feed(term3, "\x1b[?69h\x1b[?6h\x1b[3;5s")
	wrapMWantCursor(t, term3, 0, 2, false, "origin home is the margin origin")
	feed(term3, "\x1b[140@")
	feed(term3, "X")
	eraseRWantRows(t, term3, "  X")
}

// TestDecslrmICHOutsideMargins — ghostty "insertBlanks outside left/right scroll region" (12699): no insert, but the pending wrap still clears (ghostty clears pending_wrap BEFORE the margin check). The parked cursor here is armed with DECAWM off — with DEASLRM margins active a wrap-purpose print at the edge wraps onto the left margin instead of parking, so the parked shape needs wraparound off to reach.
func TestDecslrmICHOutsideMargins(t *testing.T) {
	term := newTerm(10, 6, 0)
	feed(term, slrm(3, 5)) // slice [2,4]; homes to (0,2)
	feed(term, "\x1b[?7l") // DECAWM off: prints park instead of wrapping
	feed(term, cup(0, 5))  // (0,5) — beyond the right margin
	feed(term, "XYZ")      // all overwrites at the screen edge, parked
	wrapMWantCursor(t, term, 0, 5, true, "pre: parked at the edge")
	feed(term, "\x1b[2@") // outside the slice → no-op; the park clears
	wrapMWantCursor(t, term, 0, 5, false, "ICH outside the slice cleared the park")
	feed(term, "X")
	eraseRWantRows(t, term, "     X")
}

// TestDecslrmICHWideStraddlingRightMargin — ghostty "insertBlanks wide char straddling right margin" (12917): a wide head ON the right margin must not orphan its tail when the shift runs (the AFL++ crash fix).
func TestDecslrmICHWideStraddlingRightMargin(t *testing.T) {
	term := newTerm(5, 10, 0)
	feed(term, cup(0, 0))
	feed(term, "ABCD橋")              // head at 4, spacer at 5
	feed(term, "\x1b[?69h\x1b[1;5s") // right margin = the wide head's column
	feed(term, cup(0, 2))            // (0,2)
	feed(term, "\x1b[1@")
	eraseRWantRows(t, term, "AB CD")
}

// TestDecslrmICHWideTailOrphanedOnFullClear — ghostty "insertBlanks wide char spacer_tail orphaned beyond right margin" (12952): a clear reaching exactly the right margin still clears the tail living just beyond it.
func TestDecslrmICHWideTailOrphanedOnFullClear(t *testing.T) {
	term := newTerm(5, 10, 0)
	for range 5 {
		feed(term, "中")
	} // wide pairs on cols 0-9
	feed(term, "\x1b[?69h\x1b[1;9s") // left 0, right margin col 8 → tail at 9 outside
	feed(term, "a")                  // DECSLRM home (0,0), print advances to col 1
	feed(term, "\x1b[8@")            // fills exactly to the margin
	eraseRWantRows(t, term, "a")
}

// TestDecslrmDCHWideAcrossRightMargin — ghostty "deleteChars wide char across right margin" (13583): a wide pair whose head sits ON the right margin gets CLEARED whole (NOT visually split — the ghostty-vs-xterm NB), and the shift stays inside the slice.
func TestDecslrmDCHWideAcrossRightMargin(t *testing.T) {
	term := newTerm(3, 8, 0)
	feed(term, "123456橋")
	eraseRWantRows(t, term, "123456橋")
	feed(term, slrm(2, 7)) // slice [1,6] — wide head at col 6, spacer at 7
	// The DECSLRM home must not disturb the row.
	eraseRWantRows(t, term, "123456橋")
	feed(term, cup(0, 1)) // (0,1)
	feed(term, "\x1b[1P")
	eraseRWantRows(t, term, "13456")
}

// TestDecslrmDLMargins — ghostty "deleteLines left/right scroll region" (11926) + "from top" (11959) + "high count" (11991): DL shifts up inside the slice and is a no-op for a cursor outside it.
func TestDecslrmDLMargins(t *testing.T) {
	term := newTerm(10, 10, 0)
	eraseRFill(term, "ABC123", "DEF456", "GHI789")
	feed(term, slrm(2, 4)) // slice [1,3]
	feed(term, cup(1, 1))  // (1,1) — inside the slice
	feed(term, "\x1b[1M")
	eraseRWantRows(t, term, "ABC123", "DHI756", "G   89")

	// From the top: the cursor row's slice participates.
	term2 := newTerm(10, 10, 0)
	eraseRFill(term2, "ABC123", "DEF456", "GHI789")
	feed(term2, slrm(2, 4))
	feed(term2, cup(0, 1))
	feed(term2, "\x1b[1M")
	eraseRWantRows(t, term2, "AEF423", "DHI756", "G   89")

	// Saturating count.
	term3 := newTerm(10, 10, 0)
	eraseRFill(term3, "ABC123", "DEF456", "GHI789")
	feed(term3, slrm(2, 4))
	feed(term3, cup(1, 1))
	feed(term3, "\x1b[100M")
	eraseRWantRows(t, term3, "ABC123", "D   56", "G   89")
}

// TestDecslrmILMargins — the IL no-op arm (cursor outside the slice; the inside arm lives in the LeftOnly/LeftAndRight family above).
func TestDecslrmILMargins(t *testing.T) {
	term := newTerm(10, 10, 0)
	eraseRFill(term, "ABC123", "DEF456", "GHI789")
	feed(term, slrm(2, 4))
	feed(term, cup(1, 0)) // (1,0) — LEFT of the left margin
	feed(term, "\x1b[5L") // no-op: the cursor is outside the slice
	eraseRWantRows(t, term, "ABC123", "DEF456", "GHI789")
}

// TestDecslrmRiInAndOutMargins — ghostty "reverseIndex left/right margins" (10280) + "outside left/right margins" (10302): RI scrolls only for a cursor inside the slice; outside it just moves the cursor up.
func TestDecslrmRiInAndOutMargins(t *testing.T) {
	term := newTerm(5, 5, 0)
	eraseRFill(term, "ABC", "DEF", "GHI")
	feed(term, slrm(2, 3)) // slice [1,2]
	feed(term, cup(0, 1))  // (0,1)
	feed(term, "\x1bM")
	eraseRWantRows(t, term, "A", "DBC", "GEF", " HI")

	term2 := newTerm(5, 5, 0)
	eraseRFill(term2, "ABC", "DEF", "GHI")
	feed(term2, slrm(2, 3))
	feed(term2, cup(0, 0)) // (0,0) — left of the left margin
	feed(term2, "\x1bM")
	eraseRWantRows(t, term2, "ABC", "DEF", "GHI")
}

// TestDecslrmIndexInAndOutMargins — ghostty "index inside/outside left/right margin" (10703/10728): IND scrolls only for a cursor inside the slice; a cursor at the region bottom but outside it neither scrolls nor moves.
func TestDecslrmIndexInAndOutMargins(t *testing.T) {
	term := newTerm(5, 10, 0)
	eraseRFill(term, "AAAAAA", "AAAAAA", "AAAAAA")
	feed(term, "\x1b[1;3r") // TB region rows [0,3)
	feed(term, slrm(1, 3))  // slice [0,2]
	feed(term, cup(2, 0))   // (2,0) — region bottom, inside the slice
	feed(term, "\x1bD")
	eraseRWantRows(t, term, "AAAAAA", "AAAAAA", "   AAA")
	wrapMWantCursor(t, term, 2, 0, false, "IND on the bottom row stays")

	term2 := newTerm(5, 10, 0)
	feed(term2, "\x1b[1;3r")
	feed(term2, slrm(4, 6)) // slice [3,5]
	feed(term2, cup(2, 2))  // (2,2)
	feed(term2, "A")
	feed(term2, cup(2, 0)) // (2,0) — outside the slice
	feed(term2, "\x1bD")   // no scroll, no move
	feed(term2, "X")
	eraseRWantRows(t, term2, "", "", "X A")
}

// TestDecslrmSUDMargins — ghostty "scrollUp full top/bottomleft/right scroll region" (9239): SU moves the slice in place over the TB region, rows and columns outside it untouched; SD (9531) mirrors it.
func TestDecslrmSUDMargins(t *testing.T) {
	term := newTerm(5, 5, 0)
	eraseRFill(term, "top")
	feed(term, cup(4, 0))
	feed(term, "ABCDE")
	feed(term, "\x1b[2;5r")          // TB region rows [1,5)
	feed(term, "\x1b[?69h\x1b[2;4s") // slice [1,3]
	feed(term, "\x1b[4S")            // SU 4 saturates: the slice empties
	eraseRWantRows(t, term, "top", "", "", "", "A   E")

	term2 := newTerm(10, 10, 0)
	eraseRFill(term2, "ABC123", "DEF456", "GHI789")
	feed(term2, slrm(2, 4))
	feed(term2, cup(1, 1))
	feed(term2, "\x1b[1T")
	eraseRWantRows(t, term2, "A   23", "DBC156", "GEF489", " HI7")
	wrapMWantCursor(t, term2, 1, 1, false, "SD leaves the cursor")
}

// TestDecslrmHTStopsAtRightMargin — ghostty horizontalTab: HT moves one column per step while the cursor is left of region.right, so it parks on the right margin; CHT (CSI I) rides the same walk.
func TestDecslrmHTStopsAtRightMargin(t *testing.T) {
	term := newTerm(5, 10, 0)
	feed(term, slrm(2, 4)) // slice [1,3]; home (0,1)
	feed(term, "\t")       // HT: walks to the next stop — the right margin
	wrapMWantCursor(t, term, 0, 3, false, "HT parks at the right margin")
	// CHT on the parked cursor is a no-op (the walk stops moving).
	feed(term, "\x1b[4I")
	wrapMWantCursor(t, term, 0, 3, false, "CHT stops moving at the margin")

	// The margin-less baseline is unchanged (default stop at col 8).
	term2 := newTerm(5, 10, 0)
	feed(term2, "\t")
	wrapMWantCursor(t, term2, 0, 8, false, "margin-less HT unchanged")
}

// TestDecslrmCBTOriginLeftLimit — ghostty horizontalTabBack: with origin mode the CBT walk stops at the DECSLRM left margin.
func TestDecslrmCBTOriginLeftLimit(t *testing.T) {
	term := newTerm(5, 10, 0)
	feed(term, slrm(2, 5)) // left margin col 1; home (0,1)
	feed(term, cup(0, 2))  // (0,2)
	feed(term, "\x1bH")    // HTS at col 2
	// Origin mode (basco does not home on ?6h — the cursor stays (0,2)); CBT from col 2 with no stop right of the margin walks onto the margin.
	feed(term, "\x1b[?6h")
	feed(term, "\x1b[3Z") // CBT 3
	wrapMWantCursor(t, term, 0, 1, false, "CBT stops at the origin's left margin")
	// Walking again cannot cross the margin.
	feed(term, "\x1b[3Z")
	wrapMWantCursor(t, term, 0, 1, false, "CBT cannot leave through the margin")
}

// TestDecslrmDECRQM69 — ?69 is a supported mode: DECRPM answers set/reset.
func TestDecslrmDECRQM69(t *testing.T) {
	term, _ := replyTerm(5, 10)
	wantReply(t, term, "\x1b[?69$p", "\x1b[?69;2$y", "DECLRMM default reset")
	wantReply(t, term, "\x1b[?69h\x1b[?69$p", "\x1b[?69;1$y", "DECLRMM set")
	wantReply(t, term, "\x1b[?69l\x1b[?69$p", "\x1b[?69;2$y", "DECLRMM reset")
}

// TestDecslrmMode69ResetClearsMargins — ghostty stream_terminal's enable_left_and_right_margin disable arm: DISARMING ?69 clears the margins back to full width WITHOUT homing the cursor.
func TestDecslrmMode69ResetClearsMargins(t *testing.T) {
	term := newTerm(5, 10, 0)
	feed(term, slrm(2, 5))
	feed(term, cup(0, 2))
	feed(term, "\x1b[?69l") // margins clear; the cursor does NOT home
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 2 {
		t.Fatalf("?69l must not home the cursor: %v", pos)
	}
	feed(term, "\r")
	wrapMWantCursor(t, term, 0, 0, false, "CR lands at col 0 again")
}

// TestDecslrmResetPathsClearMargins — the region wipes (RIS, DECCOLM, DECALN, the host resize) all clear the DECSLRM margins; DECLRMM itself stays armed through DECCOLM (ghostty "DECCOLM resets scroll region" 16422).
func TestDecslrmResetPathsClearMargins(t *testing.T) {
	// RIS.
	term := newTerm(5, 10, 0)
	feed(term, slrm(2, 5))
	feed(term, "\x1bc")
	feed(term, cup(0, 2))
	feed(term, "\r")
	wrapMWantCursor(t, term, 0, 0, false, "RIS cleared the margins")

	// DECCOLM: margins clear, ?69 stays armed.
	term2, _ := replyTerm(5, 10)
	feed(term2, slrm(2, 5))
	feed(term2, "\x1b[?3h") // DECCOLM (?3 set) runs the side effects
	feed(term2, "\x1b[?3l")
	wantReply(t, term2, "\x1b[?69$p", "\x1b[?69;1$y", "DECCOLM keeps DECLRMM armed")
	feed(term2, cup(0, 2))
	feed(term2, "\r")
	wrapMWantCursor(t, term2, 0, 0, false, "DECCOLM cleared the margins")

	// DECALN.
	term3 := newTerm(5, 10, 0)
	feed(term3, slrm(2, 5))
	feed(term3, "\x1b#8")
	eraseRWantRows(t, term3, "EEEEEEEEEE", "EEEEEEEEEE", "EEEEEEEEEE", "EEEEEEEEEE", "EEEEEEEEEE")
	feed(term3, cup(0, 2))
	feed(term3, "\r")
	wrapMWantCursor(t, term3, 0, 0, false, "DECALN cleared the margins")

	// SetSize (the host resize leg — direct call, no byte transport).
	term4 := newTerm(5, 10, 0)
	feed(term4, slrm(2, 5))
	term4.SetSize(6, 12)
	if term4.marginsActive() {
		t.Fatal("SetSize must clear the margins")
	}
}

// TestDecslrmChecksumOriginCol — ghostty rectXtChecksum (Terminal.zig 422): under DECOM, DECRQCRA offsets the columns by the DECSLRM left margin exactly as it offsets rows by the scroll-region top. The same rectangle queried margin-relative folds the same cells as the absolute query on a margin-less terminal.
func TestDecslrmChecksumOriginCol(t *testing.T) {
	termA, _ := replyTerm(4, 10)
	termA.SetXTChecksumReport(true)
	feed(termA, cup(0, 2)) // (0,2)
	feed(termA, "AB")
	wantReply(t, termA, "\x1b[1;0;1;3;1;4*y", "\x1bP1!~FF7D\x1b\\", "absolute rect [2..3]")

	termB, _ := replyTerm(4, 10)
	termB.SetXTChecksumReport(true)
	feed(termB, "\x1b[?69h\x1b[?6h\x1b[3;5s") // left margin col 2
	feed(termB, "AB")                         // the DECSLRM home parked (0,2)
	wantReply(t, termB, "\x1b[1;0;1;1;1;2*y", "\x1bP1!~FF7D\x1b\\", "margin-relative rect == the absolute one")
}

// TestDecslrmMode69NoUnknown: arming ?69 and driving the DECSLRM shapes must not fire OnUnknownSequence — the mode and its transport are handled, and the unarmed `s` family is SCOSC (silent either way).
func TestDecslrmMode69NoUnknown(t *testing.T) {
	spy := &spyDelegate{}
	term := newTerm(5, 5, 0)
	term.SetDelegate(spy)
	feed(term, slrm(2, 4))
	feed(term, "\x1b[s")
	feed(term, "\x1b[1;2s")
	feed(term, "\x1b[?69l")
	if len(spy.unknowns) != 0 {
		t.Fatalf("armed DECSLRM must be silent: %v", spy.unknowns)
	}

	spy2 := &spyDelegate{}
	term2 := newTerm(5, 5, 0)
	term2.SetDelegate(spy2)
	feed(term2, "\x1b[1;2s")
	feed(term2, "\x1b[s")
	feed(term2, "\x1b[3;5;9s") // unarmed: SCOSC ride-along
	if len(spy2.unknowns) != 0 {
		t.Fatalf("unarmed s family (SCOSC) is silent too: %v", spy2.unknowns)
	}
}

// TestDecslrmSilentOnPTY — the margins answer nothing: every family op leaves the pty capture empty.
func TestDecslrmSilentOnPTY(t *testing.T) {
	var pty bytes.Buffer
	term := newTerm(5, 10, 0)
	term.SetPTYWriter(&pty)
	feed(term, slrm(2, 4))
	feed(term, "\x1b[1L\x1b[1M\x1b[1@\x1b[1P\x1b[s\t\x1bD\x1bM\r")
	if pty.Len() != 0 {
		t.Fatalf("margins must not write to the pty: %q", pty.String())
	}
}

// TestDecslrmCSINoiseDoesNotPoisonTheArm — the fuzz-garbled arms the corpus actually carries (the CC 42 B-swallow family, ghostty stream-cmin/id_002711…): the arm's param region walks through executed C0s / ignored DEL / no-table-row high bytes (advanceCsiParam semantics), so `\\x1b[?\\x7f\\x0069h` still arms DECLRMM; and the junk CSI `\\x1b[\\x00\\x14\\x00\\xffs` dispatches 's' with an EMPTY param set (C0s executed, 0xFF a no-op) — the armed-69 ambiguous zero-param form resets the margins and HOMES the cursor (ghostty left_and_right_margin_ambiguous → setLeftAndRightMargin(0,0)); the following ground-state `FF FF` prints U+FFFD over the freshly homed cursor, overwriting the 'B'.  With mode 69 unsupported, 's' stays SCOSC save-cursor and the FFDFs land at the ORIGINAL cursor — the pre-arming vs armed oracle diff was a semantic advance not a regression (the oracle full-gate ledger).
func TestDecslrmCSINoiseDoesNotPoisonTheArm(t *testing.T) {
	// The garbled arm alone: DEL+NUL between '?' and the digits still arm 69.
	term := newTerm(5, 5, 0)
	feed(term, "\x1b[?\x7f\x0069h") // garbled DECSET 69
	feed(term, cup(2, 2))
	feed(term, "\x1b[s") // ambiguous zero-param 's': armed → reset + home
	wrapMWantCursor(t, term, 0, 0, false, "garbled arm arms 69; ambiguous s homes")

	// The corpus shape: lone malformed UTF-8 lead + arm + junk CSI — the FFDFs land at HOME (overwriting the 'B'), cursor ends (0,2).
	term2 := newTerm(4, 40, 0)
	feed(term2, "\xccBCCCC")
	feed(term2, "\x1b[?\x7f\x0069h")
	feed(term2, "\x1b[\x00\x14\x00\xffs\xff\xff")
	assertRow(t, term2, 0, "��CCCC", "reset homes the cursor; FFDFs overwrite at home")
	if pos := term2.grid.CursorPos(); pos.Row != 0 || pos.Col != 2 {
		t.Fatalf("cursor after the FFDFs at home = %v, want (0,2)", pos)
	}

	// Parity leg (69 OFF): the junk 's' stays SCOSC — the FFDFs land at the ORIGINAL cursor.
	term3 := newTerm(4, 40, 0)
	feed(term3, "ABCC")
	feed(term3, "\x1b[\x00\x14\x00\xffs\xff\xff")
	assertRow(t, term3, 0, "ABCC��", "69 off: s is save-cursor; FFDFs land at the original cursor")
	if pos := term3.grid.CursorPos(); pos.Row != 0 || pos.Col != 6 {
		t.Fatalf("cursor after SCOSC + FFDFs = %v, want (0,6)", pos)
	}
}
