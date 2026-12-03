package crosswords

import (
	"testing"
)

// vt420_hscroll_test.go — port of the ghostty VT420 horizontal-scrolling tests (Terminal.zig insertColumns/deleteColumns/backIndex/forwardIndex, commit 44a4911e9): DECIC (`CSI Pn ' }`) / DECDC (`CSI Pn ' ~`) act once per scrolling-region row at the cursor column and no-op outside the region; DECBI (ESC 6) / DECFI (ESC 9) step one column at the screen edges and scroll the region at the DECSLRM margins.

// wantRows asserts every visible row's text.
func wantRows(t *testing.T, term *Crosswords, rows int, want map[int]string) {
	t.Helper()
	for l := range rows {
		if got := rowText(term, l); got != want[l] {
			t.Fatalf("row %d: got %q, want %q", l, got, want[l])
		}
	}
}

// TestDecicInsertsColumnsPerRegionRow — ghostty "insertColumns": plain full-screen insert at 0-based (1,1) shifts every row; cursor unchanged.
func TestDecicInsertsColumnsPerRegionRow(t *testing.T) {
	term := newTerm(3, 8, 0)
	feed(term, "abcdefg\r\nABCDEFG\r\nzyxwvut")
	feed(term, cup(1, 1))
	feed(term, "\x1b[2'}")
	wantRows(t, term, 3, map[int]string{0: "a  bcdef", 1: "A  BCDEF", 2: "z  yxwvu"})
	if pos := term.grid.CursorPos(); pos.Row != 1 || pos.Col != 1 {
		t.Fatalf("DECIC must not move the cursor: %v", pos)
	}
}

// TestDecicConfinesToMargins — ghostty "insertColumns with margins": the insert shifts within the DECSLRM slice only; rows outside keep their shape.
func TestDecicConfinesToMargins(t *testing.T) {
	term := newTerm(4, 8, 0)
	feed(term, "abcdefg\r\nABCDEFG\r\nzyxwvut\r\nZYXWVUT")
	feed(term, slrm(2, 5))  // arms 69 + DECSLRM (2,5), ghostty 1-based
	feed(term, "\x1b[2;3r") // vertical region ghostty rows 2..3
	feed(term, cup(1, 2))
	feed(term, "\x1b[1'}")
	wantRows(t, term, 4, map[int]string{0: "abcdefg", 1: "AB CDFG", 2: "zy xwut", 3: "ZYXWVUT"})
}

// TestDecicNoopsOutsideScrollingRegion — ghostty "insertColumns outside scrolling region": a cursor off the region (column or row axis) is a no-op.
func TestDecicNoopsOutsideScrollingRegion(t *testing.T) {
	term := newTerm(4, 8, 0)
	feed(term, "abcdefg\r\nABCDEFG")
	feed(term, slrm(2, 5))
	feed(term, cup(0, 0)) // 0-based: col 0 sits left of the left margin
	feed(term, "\x1b[10'}")
	feed(term, "\x1b[3;4r") // vertical region ghostty rows 3..4
	feed(term, cup(0, 2))   // row 0 above the region
	feed(term, "\x1b[10'}")
	wantRows(t, term, 4, map[int]string{0: "abcdefg", 1: "ABCDEFG"})
}

// TestDecdcDeletesColumnsPerRegionRow — ghostty "deleteColumns": plain full-screen delete at 0-based (1,1) pulls every row left two cells; cursor unchanged.
func TestDecdcDeletesColumnsPerRegionRow(t *testing.T) {
	term := newTerm(3, 8, 0)
	feed(term, "abcdefg\r\nABCDEFG\r\nzyxwvut")
	feed(term, cup(1, 1))
	feed(term, "\x1b[2'~")
	wantRows(t, term, 3, map[int]string{0: "adefg", 1: "ADEFG", 2: "zwvut"})
	if pos := term.grid.CursorPos(); pos.Row != 1 || pos.Col != 1 {
		t.Fatalf("DECDC must not move the cursor: %v", pos)
	}
}

// TestDecdcConfinesToMargins — ghostty "deleteColumns with margins" (count 99 clamps at the region's right margin, leaving beyond-margin cells intact).
func TestDecdcConfinesToMargins(t *testing.T) {
	term := newTerm(4, 8, 0)
	feed(term, "abcdefg\r\nABCDEFG\r\nzyxwvut\r\nZYXWVUT")
	feed(term, slrm(2, 5))
	feed(term, "\x1b[2;3r")
	feed(term, cup(1, 2))
	feed(term, "\x1b[99'~")
	wantRows(t, term, 4, map[int]string{0: "abcdefg", 1: "AB   FG", 2: "zy   ut", 3: "ZYXWVUT"})
}

// TestDecbiStepsLeftClamped — ghostty "backIndex moves cursor left": plain step left; left of the left margin it keeps stepping but clamps at the screen's left edge.
func TestDecbiStepsLeftClamped(t *testing.T) {
	term := newTerm(3, 8, 0)
	feed(term, cup(1, 4))
	feed(term, "\x1b6")
	wrapMWantCursor(t, term, 1, 3, false, "plain DECBI steps one left")
	feed(term, slrm(3, 5))
	feed(term, cup(0, 1)) // left of the left margin (0-based margin col 2)
	feed(term, "\x1b6")
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 0 {
		t.Fatalf("DECBI left of the margin must step to the screen edge: %v", pos)
	}
	feed(term, "\x1b6")
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 0 {
		t.Fatalf("DECBI clamps at the screen edge: %v", pos)
	}
}

// TestDecbiShiftsRegionAtLeftMargin — ghostty "backIndex scrolls at left margin": at the left margin a blank column enters at the margin and the region tail is lost; the cursor stays on the margin.
func TestDecbiShiftsRegionAtLeftMargin(t *testing.T) {
	term := newTerm(5, 8, 0)
	feed(term, " abcde\r\n fghij\r\n klmno\r\n pqrst\r\n uvwxy")
	feed(term, slrm(3, 5))
	feed(term, "\x1b[2;4r")
	feed(term, cup(2, 2)) // the left margin, 0-based
	feed(term, "\x1b6")
	wrapMWantCursor(t, term, 2, 2, false, "DECBI at the left margin keeps the cursor there")
	wantRows(t, term, 5, map[int]string{0: " abcde", 1: " f ghj", 2: " k lmo", 3: " p qrt", 4: " uvwxy"})
}

// TestDecfiStepsRightClamped — ghostty "forwardIndex moves cursor right": plain step right; right of the right margin it keeps stepping but clamps at the screen's right edge.
func TestDecfiStepsRightClamped(t *testing.T) {
	term := newTerm(3, 8, 0)
	feed(term, cup(1, 4))
	feed(term, "\x1b9")
	wrapMWantCursor(t, term, 1, 5, false, "plain DECFI steps one right")
	feed(term, slrm(3, 5))
	feed(term, cup(0, 6)) // right of the right margin (0-based margin col 4)
	feed(term, "\x1b9")
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 7 {
		t.Fatalf("DECFI right of the margin must step to the screen edge: %v", pos)
	}
	feed(term, "\x1b9")
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 7 {
		t.Fatalf("DECFI clamps at the screen edge: %v", pos)
	}
}

// TestDecfiShiftsRegionAtRightMargin — ghostty "forwardIndex scrolls at right margin": the region shifts left (its left-margin column is lost), a blank fills at the right margin, and the cursor returns to the right margin — not the delete site.
func TestDecfiShiftsRegionAtRightMargin(t *testing.T) {
	term := newTerm(5, 8, 0)
	feed(term, " abcde\r\n fghij\r\n klmno\r\n pqrst\r\n uvwxy")
	feed(term, slrm(3, 5))
	feed(term, "\x1b[2;4r")
	feed(term, cup(2, 4)) // the right margin, 0-based
	feed(term, "\x1b9")
	wrapMWantCursor(t, term, 2, 4, false, "DECFI at the right margin returns the cursor to the margin")
	wantRows(t, term, 4, map[int]string{0: " abcde", 1: " fhi j", 2: " kmn o", 3: " prs t"})
}

// TestDecfiClearsPendingWrap — ghostty "forwardIndex scrolls whole screen at right edge": a parked wrap is consumed by DECFI without wrapping, the full-width region shifts left, and the screen loses its left column.
func TestDecfiClearsPendingWrap(t *testing.T) {
	term := newTerm(2, 4, 0)
	feed(term, "abcd")
	if !term.grid.CursorShouldWrap() {
		t.Fatalf("print must park the cursor on the pending-wrap state")
	}
	feed(term, "\x1b9")
	if term.grid.CursorShouldWrap() {
		t.Fatalf("DECFI consumes the pending wrap without wrapping")
	}
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 3 {
		t.Fatalf("DECFI at the right edge keeps the cursor: %v", pos)
	}
	if got, want := rowText(term, 0), "bcd"; got != want {
		t.Fatalf("row 0: got %q, want %q", got, want)
	}
}
