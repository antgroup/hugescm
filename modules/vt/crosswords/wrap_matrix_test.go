// Wrap matrix + wrap-seam CR/LF interplay + disabled-wraparound wide-char deferral, as equivalent VT bytes through the repo's parser; grid/cursor/pending-wrap seams assert current basco behavior with each ghostty divergence tagged `NB:`. Not ported: reverse wrap/mode 45, DECSLRM margins, VS15/VS16 widen, viewport scroll.
package crosswords

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// wrapMPlain returns the visible screen as trimmed plain text (blanks as spaces, trailing blank rows dropped) — the port of ghostty's plainString.
func wrapMPlain(term *Crosswords) string {
	return term.Format(FormatOptionsPlain())
}

// wrapMWantCursor asserts cursor row/col and the pending-wrap (shouldWrap) state. Pending wrap is the seam flag: set after printing into the last column, cleared by print-wrap, CR, CUP or any cursor move.
func wrapMWantCursor(t *testing.T, term *Crosswords, row, col int, park bool, msg string) {
	t.Helper()
	pos := term.grid.CursorPos()
	if pos.Row != grid.Line(row) || pos.Col != grid.Column(col) {
		t.Fatalf("%s: cursor=(%d,%d) want (%d,%d)", msg, pos.Row, pos.Col, row, col)
	}
	if got := term.grid.CursorShouldWrap(); got != park {
		t.Fatalf("%s: pending wrap = %v want %v", msg, got, park)
	}
}

// wrapMBG resolves a cell's background through the packed representation (style-table for text cells, inline color for bg-only erase cells) — the packed form of the pre-packing `cell.BG` read.
func wrapMBG(term *Crosswords, c grid.Cell) grid.Color {
	if c.IsBGOnly() {
		return c.BGOnlyColor()
	}
	return term.grid.StyleContent(c.StyleID()).BG
}

// wrapMWantWide asserts the wide-placement state of one content cell.
func wrapMWantWide(t *testing.T, term *Crosswords, row int, col int, c rune, wide grid.Wide, msg string) {
	t.Helper()
	cell := cellAt(term, row, grid.Column(col))
	if cell.Char() != c || cell.Wide() != wide {
		t.Fatalf("%s: cell(%d,%d) = C=%q Wide=%v want C=%q Wide=%v", msg, row, col, cell.Char(), cell.Wide(), c, wide)
	}
}

// TestWrapMatrixBasicWraparound — ghostty "input with basic wraparound" (Terminal.zig:5078): cursor parks on the last column with pending wrap set after the fill; each subsequent char soft-wraps. Two wraps carry the text across three rows and printing continues parked at the seam.
func TestWrapMatrixBasicWraparound(t *testing.T) {
	term := newTerm(40, 5, 0)
	feed(term, "helloworldabc12")
	assertRow(t, term, grid.Line(0), "hello", "row0")
	assertRow(t, term, grid.Line(1), "world", "row1")
	assertRow(t, term, grid.Line(2), "abc12", "row2")
	wrapMWantCursor(t, term, 2, 4, true, "after abc12")
	if wrapMPlain(term) != "hello\nworld\nabc12" {
		t.Fatalf("plain=%q want %q", wrapMPlain(term), "hello\nworld\nabc12")
	}
	// Printing after the wrap at the last column: one more char wraps again; the char lands at (3,0) and the cursor advances past it.
	feed(term, "x")
	assertRow(t, term, grid.Line(3), "x", "row3 after wrap continue")
	wrapMWantCursor(t, term, 3, 1, false, "after x print at seam")
}

// TestWrapMatrixForceScrollOneColumn — ghostty "input that forces scroll" (Terminal.zig:5112): a 1-column terminal parks the cursor after every print; the pending-wrap crossing at the bottom row scrolls the screen. Matches ghostty byte-for-byte.
func TestWrapMatrixForceScrollOneColumn(t *testing.T) {
	term := newTerm(5, 1, 0)
	feed(term, "abcdef")
	wrapMWantCursor(t, term, 4, 0, true, "cursor parked at bottom")
	// 'a' scrolled off the top; rows b..f remain.
	if wrapMPlain(term) != "b\nc\nd\ne\nf" {
		t.Fatalf("plain=%q want %q", wrapMPlain(term), "b\nc\nd\ne\nf")
	}
}

// TestWrapMatrixPrintBottomRightCorner — printing at the bottom-right corner of the grid: the parked cursor wraps through wrapline → linefeed → scroll; the new char lands at (last row, col 0) with the old last row promoted to top. Matches ghostty's printWrap/index semantics.
func TestWrapMatrixPrintBottomRightCorner(t *testing.T) {
	term := newTerm(2, 5, 0)
	feed(term, "AAAAABBBBB")
	wrapMWantCursor(t, term, 1, 4, true, "parked bottom-right")
	feed(term, "C")
	assertRow(t, term, grid.Line(0), "BBBBB", "row0 after scroll")
	assertRow(t, term, grid.Line(1), "C", "row1 after scroll")
	wrapMWantCursor(t, term, 1, 1, false, "after corner print")
	if wrapMPlain(term) != "BBBBB\nC" {
		t.Fatalf("plain=%q want %q", wrapMPlain(term), "BBBBB\nC")
	}
}

// TestWrapMatrixSGRPreservesPendingWrap — SGR arriving mid-seam (while the cursor is parked with pending wrap) must not disturb the parking cursor nor clear the pending-wrap flag; the style rides into the cell printed after the wrap. Matches ghostty (SGR never touches the cursor).
func TestWrapMatrixSGRPreservesPendingWrap(t *testing.T) {
	term := newTerm(4, 5, 0)
	feed(term, "abcde")
	wrapMWantCursor(t, term, 0, 4, true, "parked")
	feed(term, "\x1b[41m") // SGR bg red mid-seam
	wrapMWantCursor(t, term, 0, 4, true, "SGR kept the park")
	feed(term, "F")
	assertRow(t, term, grid.Line(0), "abcde", "row0")
	assertRow(t, term, grid.Line(1), "F", "row1")
	wrapMWantCursor(t, term, 1, 1, false, "after F")
	if cell := cellAt(term, 1, grid.Column(0)); wrapMBG(term, cell).IsDefault() {
		t.Fatalf("F cell kept the default bg: %+v (SGR must survive the seam)", wrapMBG(term, cell))
	}
}

// TestWrapMatrixCRClearsPendingWrap — ghostty "carriage return unsets pending wrap" (Terminal.zig:7716). Matches exactly.
func TestWrapMatrixCRClearsPendingWrap(t *testing.T) {
	term := newTerm(80, 5, 0)
	feed(term, "hello")
	wrapMWantCursor(t, term, 0, 4, true, "parked")
	feed(term, "\r")
	wrapMWantCursor(t, term, 0, 0, false, "CR cleared pending wrap")
}

// TestWrapMatrixCUPResetsWrap — ghostty "cursorPos resets wrap" (Terminal.zig:7921): an absolute cursor move always clears the pending wrap so the following print overwrites in place. Matches exactly.
func TestWrapMatrixCUPResetsWrap(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, "ABCDE")
	wrapMWantCursor(t, term, 0, 4, true, "parked")
	feed(term, "\x1b[1;1H") // CUP home
	wrapMWantCursor(t, term, 0, 0, false, "CUP cleared pending wrap")
	feed(term, "X")
	assertRow(t, term, grid.Line(0), "XBCDE", "X overwrote A")
	wrapMWantCursor(t, term, 0, 1, false, "after X")
}

// TestWrapMatrixCursorMovesClearPendingWrap — CUU/CUB/CUF landing on a parked cursor: each relative cursor move clears the pending wrap, so the following print overwrites where the cursor now sits instead of wrapping first. Matches ghostty's cursorUp/Down/Right/Left (they reset pending_wrap unconditionally; here without the reverse-wrap branch — mode 45 is not implemented in this repo).
func TestWrapMatrixCursorMovesClearPendingWrap(t *testing.T) {
	// CUF at the last column: clamps in place and clears the park, so the next print overwrites the last cell instead of wrapping.
	term := newTerm(3, 5, 0)
	feed(term, "\x1b[3;1H") // CUP row3 col1 → row2, col0
	feed(term, "AAAAA")
	wrapMWantCursor(t, term, 2, 4, true, "parked on row2")
	feed(term, "\x1b[1C") // CUF 1
	wrapMWantCursor(t, term, 2, 4, false, "CUF cleared pending wrap, clamped at last col")
	feed(term, "Y")
	assertRow(t, term, grid.Line(2), "AAAAY", "Y overwrote the last cell")
	wrapMWantCursor(t, term, 2, 4, true, "writing the last cell parked again")

	// CUB back from the park: lands short and prints in place.
	feed(term, "\x1b[2D") // CUB 2 → col2
	wrapMWantCursor(t, term, 2, 2, false, "CUB landed at col2")
	feed(term, "Z")
	assertRow(t, term, grid.Line(2), "AAZAY", "Z overwrote col2")
	wrapMWantCursor(t, term, 2, 3, false, "after Z")

	// CUU on a parked cursor: lands on the row above at the same column, park cleared, and the next print overwrites that row in place.
	feed(term, "\x1b[3;1HAAAAA") // recreate a fresh parked state
	wrapMWantCursor(t, term, 2, 4, true, "re-parked on row2")
	feed(term, "\x1b[A") // CUU
	wrapMWantCursor(t, term, 1, 4, false, "CUU landed on the row above, park cleared")
	feed(term, "Q")
	assertRow(t, term, grid.Line(1), "    Q", "Q overwrote the cell above")
	wrapMWantCursor(t, term, 1, 4, true, "writing the last cell parked again")
}

// TestWrapMatrixLFKeepsPendingWrap — ghostty "linefeed unsets pending wrap" (Terminal.zig:7683). NB: ghostty index() unsets pending_wrap, so after `LF` on a parked cursor the next char prints at (row+1, lastCol); basco linefeed() does NOT clear shouldWrap (divergence), so the next print triggers a full wrapline from (row+1, lastCol): the wrap flag lands as a WRAPLINE bit on that row's blank last cell and the char is pushed down one more row.
func TestWrapMatrixLFKeepsPendingWrap(t *testing.T) {
	term := newTerm(4, 5, 0)
	feed(term, "hello")
	wrapMWantCursor(t, term, 0, 4, true, "parked")
	feed(term, "\n")
	// Divergence: ghostty ends here with pending_wrap=false; basco keeps it.
	wrapMWantCursor(t, term, 1, 4, true, "LF kept pending wrap (divergence)")
	assertRow(t, term, grid.Line(1), "", "row1 still blank after LF")
	feed(term, "A")
	// Divergence: ghostty would put 'A' at (1,4) parking it; basco wraps again from the carried state: A lands on row2 col0-ish and the carried cell (1,4) gets the WRAPLINE bit.
	wrapMWantCursor(t, term, 2, 1, false, "A wrapped twice (divergence)")
	assertRow(t, term, grid.Line(2), "A", "A landed on row2")
	if cell := cellAt(term, 1, grid.Column(4)); !cell.WrapLine() {
		t.Fatalf("carried cell (1,4) lost the WRAPLINE bit: %+v", cell)
	}
}

// TestWrapMatrixLFWithPendingWrapScrolls — LF on a parked cursor at the bottom row scrolls the screen; the pending wrap survives the scroll (same divergence as TestWrapMatrixLFKeepsPendingWrap — ghostty index() would clear it) so the next print wraps off-screen once more.
func TestWrapMatrixLFWithPendingWrapScrolls(t *testing.T) {
	term := newTerm(2, 5, 0)
	feed(term, "hello")
	wrapMWantCursor(t, term, 0, 4, true, "parked row0")
	feed(term, "\n") // moves to row1, keeps the pending wrap (divergence)
	wrapMWantCursor(t, term, 1, 4, true, "at bottom row, still parked")
	feed(term, "\n") // LF at the bottom → scrollUpRelative; 'hello' drops off
	assertRow(t, term, grid.Line(0), "", "row0 blank after scroll")
	assertRow(t, term, grid.Line(1), "", "row1 blank after scroll")
	wrapMWantCursor(t, term, 1, 4, true, "pending wrap survived the scroll (divergence)")
}

// TestWrapMatrixLNMDoesNotCarriageReturn — ghostty "linefeed mode automatic carriage return" (Terminal.zig:7700) expects "123456\nX" with mode 20 on. NB: ghostty LNM makes LF act as CR; basco: mode 20 is registered in the mode table (NamedModeLineFeedNewLine) but linefeed() ignores it (divergence, P3 candidate), so X prints at the carried column.
func TestWrapMatrixLNMDoesNotCarriageReturn(t *testing.T) {
	term := newTerm(10, 10, 0)
	feed(term, "\x1b[20h") // LNM on (ghostty: LF → CR+LF)
	feed(term, "123456\nX")
	assertRow(t, term, grid.Line(0), "123456", "row0")
	// Divergence: ghostty puts X at (1,0); basco keeps the column.
	assertRow(t, term, grid.Line(1), "      X", "X at the carried column (divergence)")
	wrapMWantCursor(t, term, 1, 7, false, "cursor after X")
}

// TestWrapMatrixDECAWMOffParksAndOverwrites — ghostty's disabled-wraparound model with narrow chars (Terminal.zig:1467/1491 semantics): printing at the last column still parks (pending wrap set) even when DECAWM is off, and the next print overwrites the parked cell in place (never wraps). Matches.
func TestWrapMatrixDECAWMOffParksAndOverwrites(t *testing.T) {
	term := newTerm(4, 5, 0)
	feed(term, "\x1b[?7l") // DECAWM off
	feed(term, "hello")
	wrapMWantCursor(t, term, 0, 4, true, "parked with DECAWM off")
	feed(term, "B")
	assertRow(t, term, grid.Line(0), "hellB", "B overwrote the parked cell")
	wrapMWantCursor(t, term, 0, 4, true, "still parked after overwrite")
}

// TestWrapMatrixDECAWMOffWideCharDeferred — ghostty "disabled wraparound with wide char and one space" / "…no space" (Terminal.zig:7160/7192): with DECAWM off a wide char that has no room on the row is not printed at all, and the wide attempt parks the cursor instead (ghostty sets pending_wrap in both branches). Matches exactly (the wide is deferred — only REP / CSI b reprints it, via the precedingChar slot).
func TestWrapMatrixDECAWMOffWideCharDeferred(t *testing.T) {
	for _, tc := range []struct {
		name     string
		pre      string // chars printed before the wide attempt
		lastColC rune   // wanted C at the last column
		want     string // wanted row0 content
	}{
		{"one space", "AAAA", 0, "AAAA"},    // room for the lead cell: nothing printed, blank col4
		{"no space", "AAAAA", 'A', "AAAAA"}, // parked: nothing printed, A survives
	} {
		t.Run(tc.name, func(t *testing.T) {
			term := newTerm(5, 5, 0)
			feed(term, "\x1b[?7l")
			feed(term, tc.pre)
			feed(term, "\U0001F6A8") // police car light, width 2
			assertRow(t, term, grid.Line(0), tc.want, "nothing wrapped")
			if cell := cellAt(term, 0, grid.Column(4)); cell.Char() != tc.lastColC || cell.Wide() != grid.WideNarrow {
				t.Fatalf("cell(0,4) = C=%q Wide=%v want C=%q Wide=WideNarrow", cell.Char(), cell.Wide(), tc.lastColC)
			}
			wrapMWantCursor(t, term, 0, 4, true, "wide attempt parked")
		})
	}
}

// TestWrapMatrixDECAWMOffOnDeferredWideHandoff — the pending wrap set by a deferred wide print survives DECAWM toggled off→on, and the following print soft-wraps normally. The deferred wide itself is never reprinted (ghostty identical: the parked cursor wraps on the next print, 'B' at (1,0)).
func TestWrapMatrixDECAWMOffOnDeferredWideHandoff(t *testing.T) {
	term := newTerm(3, 5, 0)
	feed(term, "\x1b[?7l")
	feed(term, "AAAA")
	feed(term, "\U0001F6A8") // deferred → parked
	wrapMWantCursor(t, term, 0, 4, true, "parked by the deferred wide")
	feed(term, "\x1b[?7h") // DECAWM back on
	feed(term, "B")
	assertRow(t, term, grid.Line(0), "AAAA", "last col untouched by the wrap")
	assertRow(t, term, grid.Line(1), "B", "B soft-wrapped to row1")
	wrapMWantCursor(t, term, 1, 1, false, "after B")
}

// TestWrapMatrixPrintWideChar — ghostty "print wide char" (Terminal.zig:5238): a wide char is two cells [WideWide][WideSpacer] and the cursor advances past both. Matches exactly.
func TestWrapMatrixPrintWideChar(t *testing.T) {
	term := newTerm(80, 80, 0)
	feed(term, "\U0001F600") // smiley
	wrapMWantCursor(t, term, 0, 2, false, "cursor past the pair")
	wrapMWantWide(t, term, 0, 0, 0x1F600, grid.WideWide, "lead")
	wrapMWantWide(t, term, 0, 1, ' ', grid.WideSpacer, "spacer")
}

// TestWrapMatrixWideCharAtEdgeCreatesSpacerHead — ghostty "print wide char at edge creates spacer head" (Terminal.zig:5261): printing a wide char on the last column first fills that cell with a LeadingSpacer and soft-wraps, then lays the pair at the head of the next row. Matches exactly.
func TestWrapMatrixWideCharAtEdgeCreatesSpacerHead(t *testing.T) {
	term := newTerm(10, 10, 0)
	feed(term, "\x1b[1;10H") // CUP row1 col10 → (0,9), the last column
	wrapMWantCursor(t, term, 0, 9, false, "CUP at the last column")
	feed(term, "\U0001F600")
	wrapMWantCursor(t, term, 1, 2, false, "cursor past the wrapped pair")
	if cell := cellAt(term, 0, grid.Column(9)); cell.Wide() != grid.WideLeadingSpacer {
		t.Fatalf("cell(0,9) Wide=%v want WideLeadingSpacer", cell.Wide())
	}
	wrapMWantWide(t, term, 1, 0, 0x1F600, grid.WideWide, "wrapped lead")
	wrapMWantWide(t, term, 1, 1, ' ', grid.WideSpacer, "wrapped spacer")
	if cell := cellAt(term, 0, grid.Column(9)); !cell.WrapLine() {
		t.Fatalf("spacer head cell lost the WRAPLINE bit (layout detail)")
	}
}

// TestWrapMatrixWideCharSingleColumn — ghostty "print wide char with 1-column width" (Terminal.zig:5295) / "…in single-width terminal" (Terminal.zig:5307): the pair can never be laid out, so a blank narrow cell parks the cursor at (0,0). NB: ghostty leaves the cell EMPTY (codepoint 0); basco prints a ' ' narrow cell (divergence in cell representation only).
func TestWrapMatrixWideCharSingleColumn(t *testing.T) {
	term := newTerm(80, 1, 0)
	feed(term, "\U0001F600")
	wrapMWantCursor(t, term, 0, 0, true, "parked on the single column")
	wrapMWantWide(t, term, 0, 0, ' ', grid.WideNarrow, "blank narrow placeholder")
}

// TestWrapMatrixZeroWidthAtStartDropped — ghostty "zero-width character at start" (Terminal.zig:5173): a zero-width opener at col 0 with nothing to attach is ignored; the cursor and grid stay untouched. Matches exactly.
func TestWrapMatrixZeroWidthAtStartDropped(t *testing.T) {
	term := newTerm(80, 80, 0)
	feed(term, "\u200d") // U+200D ZWJ with no preceding glyph
	wrapMWantCursor(t, term, 0, 0, false, "cursor untouched")
	assertRow(t, term, grid.Line(0), "", "row still blank")
	wrapMWantCursor(t, term, 0, 0, false, "no anchor, dropped")
}

// TestWrapMatrixZeroWidthAtPendingWrapAttaches — ghostty "zero-width character attaches to pending wrap cell" (Terminal.zig:5189, PR #12581; grapheme clustering disabled to exercise the fallback). Crane now attaches the mark to the parked cursor cell (RFC 0052 §2.8).
func TestWrapMatrixZeroWidthAtPendingWrapAttaches(t *testing.T) {
	term := newTerm(2, 2, 0)
	feed(term, "\x1b[?2027l") // legacy per-rune path
	feed(term, "xå̲")         // x å COMBINING LOW LINE
	assertRow(t, term, grid.Line(0), "xå", "mark attached to the parked cell")
	wrapMWantCursor(t, term, 0, 1, true, "still parked at the seam")
	if cell := cellAt(term, 0, grid.Column(1)); !cell.HasExtra() {
		t.Fatalf("cell(0,1) carried no zero-width data (expected the attached mark)")
	}
}

// TestWrapMatrixWideCharCombiningCluster — "wide char + combining at seam": a combining mark tails a wide lead; the mark rides the LEAD cell (the spacer-side attach heuristic steps cursor-1 over a WideSpacer back to the lead) and the pair + tail do not perturb the wrap seam. Mode 2027 on (the cluster path) and off (the per-rune legacy path) agree.
func TestWrapMatrixWideCharCombiningCluster(t *testing.T) {
	run := func(t *testing.T, feedMS string) {
		t.Helper()
		term := newTerm(2, 10, 0)
		feed(term, feedMS)
		wrapMWantCursor(t, term, 0, 3, false, "cursor past narrow A")
		cell := cellAt(term, 0, grid.Column(0))
		if cell.Char() != '中' || cell.Wide() != grid.WideWide {
			t.Fatalf("lead cell C=%q Wide=%v want 中/WideWide", cell.Char(), cell.Wide())
		}
		ex := term.grid.ExtrasContent(cell.ExtrasID())
		if ex == nil || len(ex.Zerowidth) != 1 || ex.Zerowidth[0] != 0x0300 {
			t.Fatalf("lead zero-width tail = want [0x0300]")
		}
		if cell := cellAt(term, 0, grid.Column(1)); cell.Wide() != grid.WideSpacer {
			t.Fatalf("cell(0,1) Wide=%v want WideSpacer", cell.Wide())
		}
		if cell := cellAt(term, 0, grid.Column(2)); cell.Char() != 'A' {
			t.Fatalf("cell(0,2) C=%q want A", cell.Char())
		}
	}
	t.Run("cluster 2027 on", func(t *testing.T) { run(t, "中̀A") })
	t.Run("legacy 2027 off", func(t *testing.T) { run(t, "\x1b[?2027l中̀A") })
}

// TestWrapMatrixPrintSingleVeryLongLine — ghostty "print single very long line" (Terminal.zig:5229, issue 1400): a 1000-char line in a 5×5 grid must simply not crash; the steady state is a parked cursor on the last row with the row full.
func TestWrapMatrixPrintSingleVeryLongLine(t *testing.T) {
	term := newTerm(5, 5, 0)
	line := make([]byte, 1000)
	for i := range line {
		line[i] = 'x'
	}
	feed(term, string(line))
	wrapMWantCursor(t, term, 4, 4, true, "parked at the seam after 1000 prints")
	assertRow(t, term, grid.Line(4), "xxxxx", "last row full")
}
