package crosswords

import (
	"fmt"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// assertRow/cellAt/cup/resetDamage/rowDirty come from the package's existing test files and are reused, not redefined) -----------------------------------

// eraseRCellBG resolves a cell's background through the packed representation (style-table for text cells, inline color for bg-only erase cells) — the packed form of the pre-packing `cell.BG` read.
func eraseRCellBG(term *Crosswords, row int, col grid.Column) grid.Color {
	c := cellAt(term, row, col)
	if c.IsBGOnly() {
		return c.BGOnlyColor()
	}
	return term.grid.StyleContent(c.StyleID()).BG
}

// eraseRFill prints the given rows joined with CR+LF (ghostty's printString/carriageReturn/linefeed scaffold).
func eraseRFill(t *Crosswords, rows ...string) {
	for i, r := range rows {
		if i > 0 {
			feed(t, "\r\n")
		}
		feed(t, r)
	}
}

// eraseRRegion installs a top/bottom scroll region via DECSTBM (1-based args; bottom <= 0 means "omit the second parameter").
func eraseRRegion(t *Crosswords, top, bottom int) string {
	if bottom <= 0 {
		return fmt.Sprintf("\x1b[%dr", top)
	}
	return fmt.Sprintf("\x1b[%d;%dr", top, bottom)
}

// eraseRWantRows asserts every trimmed viewport row against the expectation (missing trailing entries expect blank).
func eraseRWantRows(t *testing.T, term *Crosswords, want ...string) {
	t.Helper()
	for l := range term.grid.ScreenLines() {
		w := ""
		if l < len(want) {
			w = want[l]
		}
		got := strings.TrimRight(string(rowRunes(term, grid.Line(int32(l)))), " ")
		if got != w {
			t.Fatalf("row %d = %q want %q", l, got, w)
		}
	}
}

// TestEraseRegionDECSTBMEqualTopBottomIsRejected: a degenerate region (top == bottom) changes nothing — the region and the cursor stay put, and the following scroll runs on the unchanged (default) region (ghostty "setTopAndBottomMargin top equal to bottom", 8161-8191).
func TestEraseRegionDECSTBMEqualTopBottomIsRejected(t *testing.T) {
	term := newTerm(5, 5, 0)
	eraseRFill(term, "ABC", "DEF", "GHI")
	home := term.grid.CursorPos() // (2,3): the cursor the bad DECSTBM must not move
	if home.Row != 2 || home.Col != 3 {
		t.Fatalf("pre cursor=%v want (2,3)", home)
	}
	feed(term, "\x1b[2;2r") // top >= bottom → rejected
	if term.scrollStart != 0 || term.scrollEnd != 5 {
		t.Fatalf("degenerate set region=[%d,%d) want default [0,5)", term.scrollStart, term.scrollEnd)
	}
	if pos := term.grid.CursorPos(); pos.Row != 2 || pos.Col != 3 {
		t.Fatalf("degenerate moved cursor=%v want (2,3)", pos)
	}
	// SD 1 on the still-full region: everything shifts down one row (ghostty's follow-up asserts the same "\nABC\nDEF\nGHI" shape).
	feed(term, "\x1b[1T")
	eraseRWantRows(t, term, "", "ABC", "DEF", "GHI")
}

// TestEraseRegionDECSTBMTopOnlyDefaultsBottom: `\x1b[2r` (bottom omitted → the last row) plus the argument clamp `\x1b[2;99r` (ghostty "top only", 8101-8132, and the max(1,top)/min(rows,bottom) bounds of setTopAndBottomMargin).
func TestEraseRegionDECSTBMTopOnlyAndClamp(t *testing.T) {
	term := newTerm(5, 5, 0)
	eraseRFill(term, "ABC", "DEF", "GHI")
	feed(term, "\x1b[2r") // bottom defaults to the full height
	if term.scrollStart != 1 || term.scrollEnd != 5 {
		t.Fatalf("top-only region=[%d,%d) want [1,5)", term.scrollStart, term.scrollEnd)
	}
	// Region [1,5): SD 1 anchors ABC at row 0 and shifts only rows 1..4 (ghostty "top only" → "ABC\n\nDEF\nGHI").
	feed(term, "\x1b[1T")
	eraseRWantRows(t, term, "ABC", "", "DEF", "GHI")

	// Bottom saturates at the screen height (ghostty clamps bottom_req to rows).
	term2 := newTerm(5, 5, 0)
	feed(term2, eraseRRegion(term2, 2, 99))
	if term2.scrollStart != 1 || term2.scrollEnd != 5 {
		t.Fatalf("clamped region=[%d,%d) want [1,5)", term2.scrollStart, term2.scrollEnd)
	}
}

// TestEraseRegionDECSTBMHomesCursor: a valid DECSTBM homes the cursor — to (0,0) normally, and to the region top under ORIGIN mode (ghostty "setCursorPos (original test)" origin portion, 8018-8070).
func TestEraseRegionDECSTBMHomesCursor(t *testing.T) {
	term := newTerm(6, 8, 0)
	feed(term, "\x1b[6;8H")
	if pos := term.grid.CursorPos(); pos != (grid.Pos{Row: 5, Col: 7}) {
		t.Fatalf("pre cursor=%v want (5,7)", pos)
	}
	feed(term, eraseRRegion(term, 2, 5))
	if pos := term.grid.CursorPos(); pos != (grid.Pos{}) {
		t.Fatalf("DECSTBM cursor=%v want home", pos)
	}
	// Re-install under DECOM: the home position is the region top.
	feed(term, "\x1b[?6h")
	feed(term, eraseRRegion(term, 3, 5))
	if pos := term.grid.CursorPos(); pos.Row != 2 || pos.Col != 0 {
		t.Fatalf("origin DECSTBM cursor=%v want (2,0)", pos)
	}
}

// TestEraseRegionCUPResetsPendingWrap: any CUP clears the pending wrap before the next print lands at the requested cell (ghostty "cursorPos resets wrap", 7921-7940).
func TestEraseRegionCUPResetsPendingWrap(t *testing.T) {
	term := newTerm(2, 3, 0)
	feed(term, "ABCDEF") // row0 "ABC", row1 "DEF", cursor parked (1,2) + pending wrap
	if !term.grid.CursorShouldWrap() {
		t.Fatal("pre: pending wrap not set")
	}
	feed(term, "\x1b[1;1H")
	if term.grid.CursorShouldWrap() {
		t.Fatal("CUP did not reset pending wrap")
	}
	feed(term, "X")
	eraseRWantRows(t, term, "XBC", "DEF")
}

// TestEraseRegionCUPClampsOffScreen: a CUP past the bottom-right corner saturates there (ghostty "cursorPos off the screen", 7940-7956).
func TestEraseRegionCUPClampsOffScreen(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, "\x1b[500;500H")
	feed(term, "X")
	eraseRWantRows(t, term, "", "", "", "", "    X")
}

// TestEraseRegionCUPOriginClampsToRegion: under DECOM the CUP row is offset by the region top and saturated to the region bottom (ghostty "cursorPos relative to origin" 7975-7996 and "cursorPos limits with full scroll region" 7996-8018; the left/right half of the latter needs DECSLRM — skipped).
func TestEraseRegionCUPOriginClampsToRegion(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, eraseRRegion(term, 3, 4)) // region [2,4)
	feed(term, "\x1b[?6h")
	feed(term, "\x1b[1;1H") // origin-relative home → (2,0)
	if pos := term.grid.CursorPos(); pos.Row != 2 || pos.Col != 0 {
		t.Fatalf("origin home cursor=%v want (2,0)", pos)
	}
	feed(term, "X")
	if got := strings.TrimRight(string(rowRunes(term, 2)), " "); got != "X" {
		t.Fatalf("origin X row2=%q want X", got)
	}
	feed(term, "\x1b[500;500H") // saturates at (3,4): region bottom + region-side right clamp
	if pos := term.grid.CursorPos(); pos.Row != 3 || pos.Col != 4 {
		t.Fatalf("origin saturate cursor=%v want (3,4)", pos)
	}
	feed(term, "Y")
	if got := strings.TrimRight(string(rowRunes(term, 3)), " "); got != "    Y" {
		t.Fatalf("saturated Y row3=%q want '    Y'", got)
	}
}

// TestEraseRegionILInsideScrollRegion: IL inserts a blank at the cursor row and shifts [cursor, region-bottom) down; content at the region bottom falls out; rows outside stay. Movement dirties exactly the region rows (ghostty "insertLines top/bottom scroll region", 8490-8524).
func TestEraseRegionILInsideScrollRegion(t *testing.T) {
	term := newTerm(5, 5, 0)
	eraseRFill(term, "ABC", "DEF", "GHI", "123")
	feed(term, eraseRRegion(term, 1, 3)) // region [0,3), homes cursor
	feed(term, cup(1, 1))                // cursor (1,1)
	resetDamage(term)
	feed(term, "\x1b[1L")
	eraseRWantRows(t, term, "ABC", "", "DEF", "123")
	if rowDirty(term, 1) != true || rowDirty(term, 2) != true {
		t.Fatalf("IL dirty rows 1=%v 2=%v", rowDirty(term, 1), rowDirty(term, 2))
	}
	if rowDirty(term, 0) || rowDirty(term, 3) || rowDirty(term, 4) {
		t.Fatal("IL dirtied rows outside the shifted span")
	}
	// NB divergence: ghostty moves the cursor to the LEFT MARGIN (region.left, same row) after IL and unsets pending wrap; crane leaves (row,col) where it was (no left/right margins exist to anchor the column).
	if pos := term.grid.CursorPos(); pos.Row != 1 || pos.Col != 1 {
		t.Fatalf("post-IL cursor=%v want (1,1) — ghostty would be (1,0)", pos)
	}
}

// TestEraseRegionILOutsideScrollRegionNoOp: cursor above/below the region → IL is a full no-op, not even damage (ghostty "insertLines outside of scroll region", 8460-8490).
func TestEraseRegionILOutsideScrollRegionNoOp(t *testing.T) {
	term := newTerm(5, 5, 0)
	eraseRFill(term, "ABC", "DEF", "GHI")
	feed(term, eraseRRegion(term, 3, 4)) // region [2,4)
	feed(term, cup(1, 1))                // above the region
	resetDamage(term)
	feed(term, "\x1b[1L")
	eraseRWantRows(t, term, "ABC", "DEF", "GHI")
	for l := range term.grid.ScreenLines() {
		if rowDirty(term, l) {
			t.Fatalf("no-op IL dirtied row %d", l)
		}
	}
}

// TestEraseRegionILClampsToRegionTail: an IL larger than the remaining region empties everything from the cursor row down (ghostty "insertLines more than remaining", 8746-8785).
func TestEraseRegionILClampsToRegionTail(t *testing.T) {
	term := newTerm(5, 2, 0)
	eraseRFill(term, "A", "B", "C", "D", "E")
	feed(term, cup(1, 0)) // row 1
	resetDamage(term)
	feed(term, "\x1b[20L")
	eraseRWantRows(t, term, "A")
	if !rowDirty(term, 1) || !rowDirty(term, 2) {
		t.Fatalf("clamp dirty rows 1..4 n/a: 1=%v", rowDirty(term, 1))
	}
	if rowDirty(term, 0) {
		t.Fatal("clamp IL dirtied row 0")
	}
}

// TestEraseRegionILFullScreenTemplateBgAndDamage: a full-region IL from the home position dirties the whole viewport (full damage) and fills freed rows with the CURRENT SGR background (ghostty "insertLines colors with bg color" 8383-8425 / "across page boundary marks all shifted rows dirty" 8524-8575; the page-boundary half has no PageList counterpart).
func TestEraseRegionILFullScreenTemplateBgAndDamage(t *testing.T) {
	term := newTerm(5, 5, 0)
	eraseRFill(term, "ABC", "DEF", "GHI")
	resetDamage(term)
	feed(term, cup(0, 0))
	feed(term, "\x1b[41m") // cursor template bg = red
	feed(term, "\x1b[1L")  // full-region IL from home
	eraseRWantRows(t, term, "", "ABC", "DEF", "GHI")
	for l := range term.grid.ScreenLines() {
		if !rowDirty(term, l) {
			t.Fatalf("full-region IL left row %d clean", l)
		}
	}
	if !term.fullDamage {
		t.Fatal("full-region IL did not raise full damage")
	}
	tmpl := term.templateBG()
	if tmpl.IsDefault() {
		t.Fatal("SGR 41m did not reach the cursor template")
	}
	// The INSERTED row (template-Reset by ScrollDown) carries the current SGR background: ghostty's "all cleared space is colored according to the current SGR state" holds on the insert row. NB divergence on the other side: a scroll-DOWN's displaced bottom rows arrive by ring rotation (old cells, not Reset), so a previously-blank bottom row keeps its default background — the scroll-UP side (IND/SU) template-Resets its freed tail rows instead.
	for c := range 5 {
		if got := eraseRCellBG(term, 0, grid.Column(c)); got != tmpl {
			t.Fatalf("inserted row0 col %d bg=%v want template %v", c, got, tmpl)
		}
	}
	if got := eraseRCellBG(term, 4, 0); !got.IsDefault() {
		t.Fatalf("bottom row bg=%v want default (rotated-in old cells, not re-Reset)", got)
	}
}

// TestEraseRegionILBareParamMeansOne: `CSI L` with no parameter inserts one line (default-1; ghostty insertLines zero is only reachable via the direct Zig entry, so the byte-level default is what matters here).
func TestEraseRegionILBareParamMeansOne(t *testing.T) {
	term := newTerm(3, 5, 0)
	eraseRFill(term, "ABC", "DEF", "GHI")
	feed(term, cup(0, 0)) // IL inserts at the CURSOR row
	feed(term, "\x1b[L")
	eraseRWantRows(t, term, "", "ABC", "DEF")
}

// has no DL-CSI byte test in this range — 11498+ lives outside the port window, so the region interplay shape is asserted directly) -------------------------

// TestEraseRegionDLInsideAndOutsideRegion: DL deletes at the cursor row within the region, shifts up, frees the region bottom; outside the region it is a no-op; at the region bottom it clamps the count to the single tail row.
func TestEraseRegionDLInsideAndOutsideRegion(t *testing.T) {
	term := newTerm(5, 5, 0)
	eraseRFill(term, "ABC", "DEF", "GHI", "123")
	feed(term, eraseRRegion(term, 1, 3)) // region [0,3)
	feed(term, cup(1, 0))
	feed(term, "\x1b[1M") // delete row 1: DEF lost, GHI shifts up, 123 stays (below region)
	eraseRWantRows(t, term, "ABC", "GHI", "", "123")

	// Outside the region: no-op.
	feed(term, "\x1b[5;1H")
	feed(term, "\x1b[1M")
	eraseRWantRows(t, term, "ABC", "GHI", "", "123")

	// Repeated DL empties the region one row at a time (the "empty region" shape: freed rows accumulate blank; 123 below the region stays).
	feed(term, cup(1, 0))
	feed(term, "\x1b[1M")
	eraseRWantRows(t, term, "ABC", "", "", "123")

	// DL saturates at the region height: a count past the tail deletes the whole region (ABC goes, too) and leaves 123 in place.
	feed(term, cup(0, 0))
	feed(term, "\x1b[50M")
	eraseRWantRows(t, term, "", "", "", "123")
}

// TestEraseRegionSUScrollsRegionOnly: SU shifts [scrollStart, scrollEnd) up regardless of the cursor; the freed bottom row clears; rows outside stay (ghostty "scrollUp top/bottom scroll region", 9020-9051). Dirty shape: the scrolled span only.
func TestEraseRegionSUScrollsRegionOnly(t *testing.T) {
	term := newTerm(5, 5, 0)
	eraseRFill(term, "ABC", "DEF", "GHI")
	feed(term, eraseRRegion(term, 2, 3)) // region [1,3)
	feed(term, cup(1, 0))
	resetDamage(term)
	feed(term, "\x1b[1S")
	eraseRWantRows(t, term, "ABC", "GHI", "")
	if !rowDirty(term, 1) || !rowDirty(term, 2) {
		t.Fatalf("SU dirty 1=%v 2=%v want both dirty", rowDirty(term, 1), rowDirty(term, 2))
	}
	if rowDirty(term, 0) || rowDirty(term, 3) || rowDirty(term, 4) {
		t.Fatal("SU dirtied rows outside the region")
	}
	// NB divergence (dirty bits only): ghostty's scrollUp also dirties the cursor's FROM row because it dispositions the cursor through region-top and back; crane's SU/SD never reposition the cursor, so only the moved span carries damage. (ghostty still asserts y0 dirty in its test.)
	if pos := term.grid.CursorPos(); pos.Row != 1 || pos.Col != 0 {
		t.Fatalf("SU cursor=%v want (1,0) preserved", pos)
	}
}

// TestEraseRegionSUSaturatesAtRegionHeight: SU past the region height empties it entirely, leaving any rows below the region (and above) alone (ghostty "scrollUp full top/bottom region", 9214-9239).
func TestEraseRegionSUSaturatesAtRegionHeight(t *testing.T) {
	term := newTerm(5, 5, 0)
	eraseRFill(term, "AAAA", "ABCDE")
	feed(term, eraseRRegion(term, 2, 5)) // region [1,5)
	feed(term, "\x1b[4S")
	eraseRWantRows(t, term, "AAAA")
}

// TestEraseRegionSUScrollbackOnFullRegion: a full-width, top-anchored region SU scrolls the displaced row into history (ghostty "scrollUp creates scrollback in primary screen", 9269-9317).
func TestEraseRegionSUScrollbackOnFullRegion(t *testing.T) {
	term := newTerm(5, 5, 10)
	eraseRFill(term, "ABC", "DEF", "GHI")
	feed(term, "\x1b[1S")
	eraseRWantRows(t, term, "DEF", "GHI")
	if got := term.grid.HistorySize(); got != 1 {
		t.Fatalf("history=%d want 1", got)
	}
	if got := strings.TrimRight(string(rowRunes(term, grid.Line(-1))), " "); got != "ABC" {
		t.Fatalf("history top=%q want ABC", got)
	}
}

// TestEraseRegionSUTopSubRegionTextOnly: a TOP-anchored but height-narrowed region scrolls in place without a history-side contract worth pinning here (ghostty "scrollUp top region no scrollback", 10956-10978, uses the deleteLines path when its scrollback budget is 0; the repo clamps the same way at maxScrollLimit=0).
func TestEraseRegionSUTopSubRegionTextOnly(t *testing.T) {
	term := newTerm(5, 5, 0)
	eraseRFill(term, "AAAA", "BBBB", "CCCC", "DDDD", "EEEE")
	feed(term, eraseRRegion(term, 1, 3)) // region [0,3)
	feed(term, "\x1b[1S")
	eraseRWantRows(t, term, "BBBB", "CCCC", "", "DDDD", "EEEE")
}

// TestEraseRegionSDFullRegion: SD shifts the default region down, clearing the freed top row, preserving the cursor (ghostty "scrollDown simple", 9410-9443).
func TestEraseRegionSDFullRegion(t *testing.T) {
	term := newTerm(5, 5, 0)
	eraseRFill(term, "ABC", "DEF", "GHI")
	feed(term, cup(1, 1))
	resetDamage(term)
	feed(term, "\x1b[1T")
	eraseRWantRows(t, term, "", "ABC", "DEF", "GHI")
	for l := range term.grid.ScreenLines() {
		if !rowDirty(term, l) {
			t.Fatalf("full-region SD left row %d clean", l)
		}
	}
	if pos := term.grid.CursorPos(); pos.Row != 1 || pos.Col != 1 {
		t.Fatalf("SD cursor=%v want (1,1) preserved", pos)
	}
}

// TestEraseRegionSDSubRegion: an SD confined to a middle region moves only the region rows; rows above/below stay (ghostty "scrollDown outside of scroll region" region shape, 9495-9531).
func TestEraseRegionSDSubRegion(t *testing.T) {
	term := newTerm(5, 5, 0)
	eraseRFill(term, "ABC", "DEF", "GHI")
	feed(term, eraseRRegion(term, 3, 4)) // region [2,4)
	feed(term, cup(1, 1))
	resetDamage(term)
	feed(term, "\x1b[1T")
	eraseRWantRows(t, term, "ABC", "DEF", "", "GHI")
	if !rowDirty(term, 2) || !rowDirty(term, 3) {
		t.Fatalf("SD dirty 2=%v 3=%v want both dirty", rowDirty(term, 2), rowDirty(term, 3))
	}
	if rowDirty(term, 0) || rowDirty(term, 1) || rowDirty(term, 4) {
		t.Fatal("SD dirtied rows outside the region")
	}
}

// TestEraseRegionRIAtRegionTopScrolls: RI from the region top scrolls that region down by one and the printed char lands on the freed top row (ghostty "reverseIndex top of scrolling region", 10158-10192).
func TestEraseRegionRIAtRegionTopScrolls(t *testing.T) {
	term := newTerm(10, 2, 0)
	feed(term, cup(1, 0))
	eraseRFill(term, "A", "B", "C", "D") // rows 1..4
	feed(term, eraseRRegion(term, 2, 5)) // region [1,5)
	feed(term, cup(1, 0))
	feed(term, "\x1bM")
	feed(term, "X")
	eraseRWantRows(t, term, "", "X", "A", "B", "C")
}

// TestEraseRegionRINotTopOfScreen: RI off the region top just moves the cursor up one (clamped at row 0), drawing over the cell it passes (ghostty "reverseIndex" 10096-10124, "not top of screen" 10214-10236 and "outside top/bottom margins" 10258-10280).
func TestEraseRegionRINotTopOfScreen(t *testing.T) {
	term := newTerm(5, 5, 0)
	eraseRFill(term, "A")
	feed(term, cup(1, 0))
	feed(term, "B")
	feed(term, cup(2, 0))
	feed(term, "C")
	feed(term, cup(1, 0))
	feed(term, "\x1bM")
	feed(term, "X")
	eraseRWantRows(t, term, "X", "B", "C")
}

// TestEraseRegionRIAboveRegionMovesUpClamped: cursor above the region top — RI moves up one row (clamped at the screen top), no scroll (ghostty "outside top/bottom margins", 10258-10280).
func TestEraseRegionRIAboveRegionMovesUpClamped(t *testing.T) {
	term := newTerm(5, 5, 0)
	eraseRFill(term, "A")
	feed(term, cup(1, 0))
	feed(term, "B")
	feed(term, eraseRRegion(term, 2, 3)) // region [1,3), homes cursor
	// DECOM off: CUP still reaches the row above the region.
	feed(term, cup(0, 0))
	feed(term, "\x1bM")
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 0 {
		t.Fatalf("RI cursor=%v want (0,0) clamped", pos)
	}
	eraseRWantRows(t, term, "A", "B")
	feed(term, "X")
	eraseRWantRows(t, term, "X", "B")
}

// TestEraseRegionINDAtRegionBottomScrolls: IND at the region bottom scrolls that region up, keeping the column (ghostty "index bottom of scroll region…" composite, 10525-10636).
func TestEraseRegionINDAtRegionBottomScrolls(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, eraseRRegion(term, 1, 2)) // region [0,2)
	feed(term, "A")
	feed(term, cup(1, 0))
	feed(term, "B")
	feed(term, "\x1bD") // region bottom → scroll [0,2): B→row0, A lost to history (no cap)
	eraseRWantRows(t, term, "B", "")
	feed(term, "\r") // the scroll keeps the column (ghostty CRs before printing too)
	feed(term, "C")
	eraseRWantRows(t, term, "B", "C")
}

// TestEraseRegionINDMovementAndClamps: IND preserving the column (ghostty "index no scroll region, top of screen" 10448-10469), moving down one while outside a region (ghostty "index outside of scrolling region", 10415-10427) and refusing to move at the bottom-most row below a region (ghostty "index from the bottom outside of scroll region", 10427-10448).
func TestEraseRegionINDMovementAndClamps(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, cup(0, 1))
	feed(term, "A") // A at (0,1); the print advances the cursor to (0,2)
	feed(term, "\x1bD")
	if pos := term.grid.CursorPos(); pos.Row != 1 || pos.Col != 2 {
		t.Fatalf("IND cursor=%v want (1,2): the column survives the move", pos)
	}
	eraseRWantRows(t, term, " A", "")

	// Above a non-top region: one row down, INTO the region.
	term2 := newTerm(5, 5, 0)
	feed(term2, eraseRRegion(term2, 2, 5))
	feed(term2, "\x1bD")
	if pos := term2.grid.CursorPos(); pos.Row != 1 || pos.Col != 0 {
		t.Fatalf("IND above region cursor=%v want (1,0)", pos)
	}

	// Bottom-most row below the region: IND is inert.
	term3 := newTerm(5, 5, 0)
	feed(term3, eraseRRegion(term3, 1, 2)) // region [0,2)
	feed(term3, cup(4, 0))
	feed(term3, "A") // the print advances the cursor to col 1
	feed(term3, "\x1bD")
	if pos := term3.grid.CursorPos(); pos.Row != 4 || pos.Col != 1 {
		t.Fatalf("IND below region cursor=%v want (4,1): inert at the bottom-most row", pos)
	}
	eraseRWantRows(t, term3, "", "", "", "", "A")
	feed(term3, "B")
	eraseRWantRows(t, term3, "", "", "", "", "AB")
}

// TestEraseRegionINDBottomOfScreenTemplateBg: full-height IND at the screen bottom scrolls everything and refills the freed row from the CURRENT SGR background (ghostty "index bottom of primary screen background sgr", 10491-10525).
func TestEraseRegionINDBottomOfScreenTemplateBg(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, cup(4, 0))
	feed(term, "A")
	feed(term, "\x1b[41m")
	feed(term, "\x1bD")
	eraseRWantRows(t, term, "", "", "", "A")
	tmpl := term.templateBG()
	if tmpl.IsDefault() {
		t.Fatal("SGR 41m did not reach the cursor template")
	}
	for c := range 5 {
		if got := eraseRCellBG(term, 4, grid.Column(c)); got != tmpl {
			t.Fatalf("freed row4 col %d bg=%v want template %v", c, got, tmpl)
		}
	}
	if got := eraseRCellBG(term, 3, 0 /* 'A' cell */); !got.IsDefault() {
		t.Fatalf("pre-existing cell bg=%v want default", got)
	}
}

// through mode 69's left/right margins, so the row-local semantics are the ported part) ---------------------------------------------------------------

// TestEraseRegionECHClampAndMinimum: ECH saturates at the row's right edge and a param of 0 erases the minimum one cell (ghostty "eraseChars beyond screen edge" 9772-9789, "minimum one" 9752-9772).
func TestEraseRegionECHClampAndMinimum(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, "  ABC")
	feed(term, cup(0, 3))
	feed(term, "\x1b[10X")
	eraseRWantRows(t, term, "  A")

	term2 := newTerm(5, 5, 0)
	feed(term2, "ABC")
	feed(term2, cup(0, 0))
	feed(term2, "\x1b[0X") // 0 → default 1
	feed(term2, "X")
	eraseRWantRows(t, term2, "XBC")
}

// TestEraseRegionECHWidePairBoundaries: ECH across a wide-pair boundary erases the WHOLE pair — the seam split, not half a glyph (ghostty "eraseChars wide char boundary conditions" 9977-10001 and "splits proper cell boundaries" 10001-10032).
func TestEraseRegionECHWidePairBoundaries(t *testing.T) {
	term := newTerm(1, 8, 0)
	feed(term, "😀a😀b😀") // pairs at [0,2) [3,5) [6,8), 'a' col2, 'b' col5
	feed(term, cup(0, 1))
	feed(term, "\x1b[3X")              // [1,4): both seam-adjacent pairs erased + 'a'
	eraseRWantRows(t, term, "     b😀") // the wide lead renders; the trailing spacer space is trimmed

	// 30-col row: ECH 4 from the third wide glyph's lead cell erases that pair and the next one; neighboring pair spacers survive the seams. spacers survive.
	term2 := newTerm(1, 30, 0)
	feed(term2, "x食べて下さい")
	feed(term2, cup(0, 5))
	feed(term2, "\x1b[4X")
	eraseRWantRows(t, term2, "x食 べ     さ い") // pair spacers render as spaces (rowRunes convention)
}

// TestEraseRegionECHDCHICHIgnoreTopBottomRegion: ICH/DCH/ECH are row-local — a vertical scroll region (top/bottom margins via DECSTBM) neither restricts nor redirects them (ghostty only gates these on x-in-[left,right] margins, which the repo does not model — see the mode-69 test below). "ICH clamps at right edge of region" in ghostty's matrix here means the row edge, since no left/right margin exists to clamp inside.
func TestEraseRegionECHDCHICHIgnoreTopBottomRegion(t *testing.T) {
	// ECH inside a region row leaves neighbouring region rows untouched.
	term := newTerm(4, 8, 0)
	eraseRFill(term, "ABCDEFGH", "IJKLMNOP", "QRSTUVWX", "12345678")
	feed(term, eraseRRegion(term, 1, 4))
	feed(term, cup(1, 2))
	feed(term, "\x1b[3X")
	eraseRWantRows(t, term, "ABCDEFGH", "IJ   NOP", "QRSTUVWX", "12345678")
	// DCH: row-local shift-left, tail blanked, other rows (inside AND outside the region) untouched.
	term2 := newTerm(4, 8, 0)
	eraseRFill(term2, "ABCDEFGH", "IJKLMNOP", "QRSTUVWX", "12345678")
	feed(term2, eraseRRegion(term2, 1, 3))
	feed(term2, cup(0, 0))
	feed(term2, "\x1b[2P")
	eraseRWantRows(t, term2, "CDEFGH", "IJKLMNOP", "QRSTUVWX", "12345678")
	// ICH at the row edge: count saturates, the row tail is blanked, nothing is pushed out.
	term3 := newTerm(1, 8, 0)
	feed(term3, "ABCDEFGH")
	feed(term3, cup(0, 3))
	feed(term3, "\x1b[99@")
	eraseRWantRows(t, term3, "ABC")
}

// TestEraseRegionMode69DECSLRMSilent: DECSET 69 (enable_left_and_right_margin) arms DECLRMM since DECSLRM landed (decslrm_test.go), but arming alone installs NO margins — the slice is the default full width, so the IL here stays the full-width shape (ghostty's "setLeftAndRightMargin left only" 8220-8254 gives "A\nDBC\nGEF\n HI" only once CSI Pl;Pr s installs real margins). The byte-level families live in decslrm_test.go.
func TestEraseRegionMode69DECSLRMSilent(t *testing.T) {
	term := newTerm(5, 5, 0)
	eraseRFill(term, "ABC", "DEF", "GHI")
	feed(term, "\x1b[?69h") // DECLRMM armed — no margins installed
	feed(term, cup(1, 1))
	resetDamage(term)
	feed(term, "\x1b[1L")
	// Full-width IL (ghostty: "A\nDBC\nGEF\n HI" once margins exist).
	eraseRWantRows(t, term, "ABC", "", "DEF", "GHI")
	if term.grid.CursorShouldWrap() {
		t.Fatal("IL did not clear a parked cursor")
	}
}

// TestEraseRegionWrapSeams: the cursor/flag bits the structural ops must keep straight — (a) the DECSTBM homing + IL path clears a parked pending wrap through the cursor move, (b) IL leaves the pending wrap parked at off-region cursors (ghostty "insertLines resets pending wrap" 8785-8804 clears it — NB divergence), (c) a soft-wrap FLAG survives an ECH that only clips the row head (ghostty "eraseChars resets wrap" 9827-9858 CLEARS the row wrap marker — NB divergence, crane keeps the bit on the untouched tail cell so the resize reflow still joins the rows).
func TestEraseRegionWrapSeams(t *testing.T) {
	// (a) IL on a home-region cursor with a parked wrap: printable wrap fires.
	term := newTerm(3, 2, 0)
	feed(term, "AB") // parked at (0,1) + pending wrap
	if !term.grid.CursorShouldWrap() {
		t.Fatal("pre: pending wrap not set")
	}
	feed(term, "\x1b[1L") // "AB" moves to row 1, cursor still (0,1) parked
	eraseRWantRows(t, term, "", "AB")
	// NB divergence: ghostty unsets pending_wrap inside insertLines — its follow-up print would overwrite row0 col0 ("B\nABCDE" shape); crane keeps the wrap parked, so the print wraps onto the shifted row.
	feed(term, "C")
	eraseRWantRows(t, term, "", "CB")
	if term.grid.CursorShouldWrap() {
		t.Fatal("pending wrap survived a print")
	}

	// (b) ECH leaves the parked wrap pending (ghostty clears it, 9808-9827).
	term2 := newTerm(5, 5, 0)
	feed(term2, "ABCDE")
	if !term2.grid.CursorShouldWrap() {
		t.Fatal("pre: pending wrap not set")
	}
	feed(term2, "\x1b[1X")
	if !term2.grid.CursorShouldWrap() {
		t.Fatal("ECH cleared the pending wrap — crane divergence, still live")
	}
	// NB divergence (visible): ghostty clears pending_wrap inside ECH, so its X lands at row0 col4 ("ABCDX"); crane keeps the wrap parked, so the print wraps and X lands on the next row instead.
	feed(term2, "X")
	eraseRWantRows(t, term2, "ABCD", "X")

	// (c) The WRAPLINE bit of a wrapped row survives an ECH confined to the row head (bit lives on the tail cell, outside the erase span).
	term3 := newTerm(3, 5, 0)
	feed(term3, "ABCDE123")
	if !cellAt(term3, 0, grid.Column(4)).WrapLine() {
		t.Fatal("pre: row0 tail lost the WRAPLINE flag")
	}
	feed(term3, cup(0, 0))
	feed(term3, "\x1b[1X")
	if !cellAt(term3, 0, grid.Column(4)).WrapLine() {
		t.Fatal("ECH head clip disturbed the tail WRAPLINE bit (ghostty would)")
	}
	eraseRWantRows(t, term3, " BCDE", "123")
}

// TestEraseRegionDECALNResetsRegionAndCursor: ghostty's DECALN resets margins, disables origin mode and homes the cursor (Terminal.zig decaln, 3778+ — reachable from the region-op family); crane now matches (RFC 0052 §2.2).
func TestEraseRegionDECALNResetsRegionAndCursor(t *testing.T) {
	term := newTerm(5, 5, 0)
	eraseRFill(term, "ABC")
	feed(term, eraseRRegion(term, 2, 3)) // region [1,3)
	feed(term, cup(1, 0))
	feed(term, "\x1b#8")
	eraseRWantRows(t, term, "EEEEE", "EEEEE", "EEEEE", "EEEEE", "EEEEE") // fill ignores the region
	if term.scrollStart != 0 || term.scrollEnd != 5 {
		t.Fatalf("region=[%d,%d) want [0,5)", term.scrollStart, term.scrollEnd)
	}
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 0 {
		t.Fatalf("cursor=%v want (0,0)", pos)
	}
}
