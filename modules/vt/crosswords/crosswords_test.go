package crosswords

import (
	"strconv"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
	"github.com/antgroup/hugescm/modules/vt/parser"
)

// feed drives Crosswords t through a fresh p(Parser over the VT bytes.
func feed(t *Crosswords, s string) {
	parser.New().Advance(t, []byte(s))
}

// rowRunes returns the visible cells' characters of logical line l, with blank cells (C==0) rendered as ' '. Mirrors how a renderer reads a row.
func rowRunes(t *Crosswords, l grid.Line) []rune {
	row := t.grid.Row(l)
	cells := row.All()
	rs := make([]rune, len(cells))
	for i := range cells {
		if c := cells[i].Char(); c != 0 {
			rs[i] = c
		} else {
			rs[i] = ' '
		}
	}
	return rs
}

func runesEq(got, want []rune) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// assertRow checks the print of a logical line against a string expectation (blanks shown as spaces; trim trailing spaces for clarity of expectation).
func assertRow(t *testing.T, term *Crosswords, l grid.Line, want string, msg string) {
	t.Helper()
	got := strings.TrimRight(string(rowRunes(term, l)), " ")
	if got != want {
		t.Fatalf("%s: row %d = %q want %q", msg, l, got, want)
	}
}

func newTerm(rows, cols, scrollback int) *Crosswords {
	return New(rows, cols, scrollback, CursorShapeBlock)
}

func TestPrintABCDE(t *testing.T) {
	term := newTerm(3, 10, 0)
	feed(term, "ABCDE")
	assertRow(t, term, 0, "ABCDE", "print")
	pos := term.grid.CursorPos()
	if pos.Row != 0 || pos.Col != 5 {
		t.Fatalf("cursor=%v want (0,5)", pos)
	}
	// The cells past the printed run are blank.
	if full := rowRunes(term, 0); !runesEq(full[5:], []rune("     ")) {
		t.Fatalf("trailing cells not blank: %q", string(full[5:]))
	}
}

func TestWrapAcrossRows(t *testing.T) {
	// 2 visible rows × 3 cols, no scrollback; print 6 chars → row0 ABC, row1 DEF.
	term := newTerm(2, 3, 0)
	feed(term, "ABCDEF")
	assertRow(t, term, 0, "ABC", "row0")
	assertRow(t, term, 1, "DEF", "row1")
	// After 'F' the cursor parks on the last column with a pending wrap.
	pos := term.grid.CursorPos()
	if pos.Row != 1 || pos.Col != 2 || !term.grid.CursorShouldWrap() {
		t.Fatalf("cursor=%v shouldWrap=%v want (1,2)+wrap", pos, term.grid.CursorShouldWrap())
	}
}

func TestCRLFAndScrollback(t *testing.T) {
	// 2 rows × 8 cols, no scrollback: "A\r\nB\r\nC" → A scrolls off, row0 B, row1 C.
	term := newTerm(2, 8, 0)
	feed(term, "A\r\nB\r\nC")
	assertRow(t, term, 0, "B", "row0 after scroll")
	assertRow(t, term, 1, "C", "row1 after scroll")
}

func TestCursorAbsoluteMove(t *testing.T) {
	term := newTerm(5, 10, 0)
	feed(term, "\x1b[3;4H") // CUP to row3 col4 (1-based → row2 col3)
	pos := term.grid.CursorPos()
	if pos.Row != 2 || pos.Col != 3 {
		t.Fatalf("CUP cursor=%v want (2,3)", pos)
	}
	feed(term, "\x1b[G") // CHA to col1
	if c := term.grid.CursorPos().Col; c != 0 {
		t.Fatalf("CHA col=%d want 0", c)
	}
	feed(term, "\x1b[2d") // VPA to row2 (1-based → row1)
	if r := term.grid.CursorPos().Row; r != 1 {
		t.Fatalf("VPA row=%d want 1", r)
	}
}

func TestCursorRelativeMoves(t *testing.T) {
	term := newTerm(5, 10, 0)
	feed(term, "\x1b[2;2H") // (1,1)
	feed(term, "\x1b[3C")   // CUF 3 → col4
	feed(term, "\x1b[2A")   // CUU 2 → clamps to row0
	pos := term.grid.CursorPos()
	if pos.Row != 0 || pos.Col != 4 {
		t.Fatalf("rel cursor=%v want (0,4)", pos)
	}
	// CNL/CPL: from (0,4), CNL 1 → row1 col0; CPL 1 → row0 col0.
	feed(term, "\x1b[E") // CNL 1
	pos = term.grid.CursorPos()
	if pos.Row != 1 || pos.Col != 0 {
		t.Fatalf("CNL cursor=%v want (1,0)", pos)
	}
}

func TestEraseInLine(t *testing.T) {
	term := newTerm(3, 8, 0)
	feed(term, "ABCDE")
	feed(term, "\x1b[3G") // col3 (0-based 2)
	feed(term, "\x1b[K")  // EL right
	assertRow(t, term, 0, "AB", "EL right from col3")
	// EL left from same col after re-writing.
	feed(term, "\x1b[3G\x1b[1K") // back to col3, EL LEFT clears [0, col3]
	assertRow(t, term, 0, "", "EL left wipes [0,col3)")
}

func TestEraseInDisplay(t *testing.T) {
	term := newTerm(3, 8, 0)
	feed(term, "ABCDE\r\nFGHIJ\r\nKLMNO")
	// ED below from (0,0) erases the whole display (all default).
	feed(term, "\x1b[H\x1b[J")
	assertRow(t, term, 0, "", "ED below row0")
	assertRow(t, term, 1, "", "ED below row1")
	assertRow(t, term, 2, "", "ED below row2")
}

func TestEraseChars(t *testing.T) {
	term := newTerm(2, 8, 0)
	feed(term, "ABCDEFGH")
	feed(term, "\x1b[2G") // col2
	feed(term, "\x1b[3X") // ECH 3
	got := string(rowRunes(term, 0))
	// CHA \x1b[2G is 1-based → 0-based col 1 ('B'); ECH 3 erases cols 1,2,3 (B,C,D). Col0 'A' stays, E,F,G,H (cols 4..7) untouched.
	if got != "A   EFGH" {
		t.Fatalf("ECH = %q want 'A   EFGH'", got)
	}
}

func TestDeleteChars(t *testing.T) {
	term := newTerm(1, 8, 0)
	feed(term, "ABCDEFGH")
	feed(term, "\x1b[2G") // col2
	feed(term, "\x1b[3P") // DCH 3: shift EFGH left, fill end with blank
	got := string(rowRunes(term, 0))
	if got != "AEFGH   " {
		// A at col0, EFGH shifted to col1..4, col5..7 blank.
		t.Fatalf("DCH = %q want 'AEFGH   '", got)
	}
}

func TestInsertBlankAndInsertLines(t *testing.T) {
	// ICH: push chars right, fill gap with blanks.
	term := newTerm(1, 8, 0)
	feed(term, "ABCDEFGH")
	feed(term, "\x1b[2G") // col2
	feed(term, "\x1b[2@") // ICH 2 → AB..{blank,blank}..CDEFGH but cols clipped to 8
	got := string(rowRunes(term, 0))
	// CHA \x1b[2G is 1-based → 0-based col 1 ('B'); ICH 2 inserts 2 blanks at cols 1,2 and pushes B,C,D,E,F into cols 3..7 (G,H dropped).
	if got != "A  BCDEF" {
		t.Fatalf("ICH = %q want 'A  BCDEF'", got)
	}
}

func TestScrollUp(t *testing.T) {
	// 3 rows, write ABC / DEF / GHI then SU 1 → top scrolled off (no scrollback).
	term := newTerm(3, 3, 0)
	feed(term, "ABC\r\nDEF\r\nGHI")
	// cursor ended at (2,2)+wrap; move home and SU.
	feed(term, "\x1b[H\x1b[S") // SU 1
	assertRow(t, term, 0, "DEF", "SU row0")
	assertRow(t, term, 1, "GHI", "SU row1")
	assertRow(t, term, 2, "", "SU bottom freed")
}

func TestScrollRegion(t *testing.T) {
	// 4 rows: top/bottom stay; region rows 2-3 (1-based) → logical [1,3).
	term := newTerm(4, 4, 0)
	feed(term, "1111\r\n2222\r\n3333\r\n4444")
	// DECSTBM top=2 bottom=3 → scrollStart=Line(1), scrollEnd=Line(3).
	feed(term, "\x1b[2;3r") // sets region AND homes cursor
	feed(term, "\x1b[2;1H") // cursor at region top (logical row1, "2222")
	feed(term, "\x1b[1L")   // IL 1: insert blank at row1, "2222" shifts down to row2,
	// and the previous region-bottom content ("3333") falls off the region. Rows outside the region (row0=1111, row3=4444) stay put.
	assertRow(t, term, 0, "1111", "above-region fixed row")
	assertRow(t, term, 1, "", "IL inserted blank at region top")
	assertRow(t, term, 2, "2222", "region-top content shifted down")
	assertRow(t, term, 3, "4444", "below-region fixed row")
}

func TestTabstops(t *testing.T) {
	// Default stops every 8 cols. 10-col grid: HT advances to col8 (stop).
	term := newTerm(2, 10, 0)
	feed(term, "\t") // HT from col0 → next stop (col8, 0-based index 8)
	if c := term.grid.CursorPos().Col; c != 8 {
		t.Fatalf("first HT col=%d want 8", c)
	}
	// HTS at the cursor then move home + TBC clears that stop; another HT should then skip past the cleared stop to the next default (col0 stop already exists; here we only assert the surface methods don't panic).
	feed(term, "\x1bH") // HTS at col8
}

func TestLineDrawingCharset(t *testing.T) {
	term := newTerm(1, 8, 0)
	// ESC ( 0 designates G0 = DEC Special, then SO invokes G0 (default activeCharset was G0 already; SI maps back to ASCII). Use SO.
	feed(term, "\x1b(0") // designate G0 = line drawing
	feed(term, "\x0E")   // SO → active G1 (still default ASCII). Hmm, need G0.
	// The default active charset is G0; configuring G0 to line-drawing makes the next print go through the line-drawing map directly.
	term.activeCharset = CharsetG0
	term.charsets[CharsetG0] = StdSpecialCharacterAndLineDrawing
	feed(term, "q") // horizontal line ─
	if c := rowRunes(term, 0)[0]; c != '─' {
		t.Fatalf("line-drawing 'q'=%U want ─ (U+2500)", c)
	}
	// Switch back to ASCII and print — should pass 'q' through unchanged.
	term.charsets[CharsetG0] = StdAscii
	feed(term, "\x1b[5Gq") // move to col5, print 'q'
	if c := rowRunes(term, 0)[4]; c != 'q' {
		t.Fatalf("ascii 'q'=%q want 'q'", c)
	}
}

func TestRepeatChar(t *testing.T) {
	term := newTerm(1, 12, 0)
	feed(term, "A")       // 'A', cursor col1
	feed(term, "\x1b[3b") // REP 3 → 3 more 'A's → col4 total 4 A's
	got := strings.TrimRight(string(rowRunes(term, 0)), " ")
	if got != "AAAA" {
		t.Fatalf("REP = %q want 'AAAA'", got)
	}
}

func TestDECSCDECRC(t *testing.T) {
	term := newTerm(4, 8, 0)
	feed(term, "\x1b[3;3H\x1b7") // save cursor at (2,2)
	feed(term, "\x1b[H\x1b8")    // home then restore → (2,2)
	pos := term.grid.CursorPos()
	if pos.Row != 2 || pos.Col != 2 {
		t.Fatalf("DECSC/DECRC cursor=%v want (2,2)", pos)
	}
}

// DECRC restores the saved absolute position and origin bit; it never re-homes when origin mode changed between save and restore (ghostty Terminal.zig:2719).
func TestDECRCAcrossOriginKeepsSavedPosition(t *testing.T) {
	term := newTerm(24, 80, 0)
	feed(term, "\x1b[5;6H\x1b7")     // CUP(5,6) origin off, DECSC
	feed(term, "\x1b[2;20r\x1b[?6h") // region + origin on (homes to the region top)
	feed(term, "\x1b8")              // DECRC: origin off, cursor back to (4,5)
	if pos := term.grid.CursorPos(); pos.Row != 4 || pos.Col != 5 {
		t.Fatalf("DECRC pos=%v want (4,5) (saved position must survive the origin flip)", pos)
	}
	if term.mode.Has(ModeOrigin) {
		t.Fatal("DECRC must restore origin off from the save slot")
	}
}

func TestRISResetsState(t *testing.T) {
	term := newTerm(3, 8, 0)
	feed(term, "XYZ")
	feed(term, "\x1bc") // RIS
	assertRow(t, term, 0, "", "RIS clears screen")
	if c := term.grid.CursorPos(); c.Row != 0 || c.Col != 0 {
		t.Fatalf("RIS cursor=%v want (0,0)", c)
	}
}

func TestDECALN(t *testing.T) {
	term := newTerm(2, 4, 0)
	feed(term, "\x1b#8") // DECALN fills with E
	assertRow(t, term, 0, "EEEE", "DECALN row0")
	assertRow(t, term, 1, "EEEE", "DECALN row1")
}

// TestDECALNDefaultCells pins the DECALN default cells: the E-pattern fills with DEFAULT cells, so a live SGR state must not bleed into it (the former CursorTemplate fill painted the pattern in the program's current colors + flags + wide state).
func TestDECALNDefaultCells(t *testing.T) {
	term := newTerm(2, 4, 0)
	// A warped template: red bg + bold + an underline color, and a wide pair on row 0 before the fill ('中' = wide lead + its wide spacer).
	feed(term, "\x1b[41;1;58:2::1:2:3m中")
	feed(term, "\x1b#8")
	for row := range grid.Line(2) {
		for col := range grid.Column(4) {
			c := term.grid.Cell(grid.NewPos(row, col))
			if c.Char() != 'E' {
				t.Fatalf("decaln cell(%d,%d) C=%q want 'E'", row, col, c.Char())
			}
			// 1B: the DECALN fill writes the default (0) style — template colors + SGR flags must not leak through it.
			if c.StyleID() != 0 {
				st := term.grid.StyleContent(c.StyleID())
				if !st.FG.IsDefault() || !st.BG.IsDefault() || !st.UnderlineColor.IsDefault() ||
					st.Flags != 0 {
					t.Fatalf("decaln cell(%d,%d) carries template style FG=%v BG=%v UL=%v flags=%v",
						row, col, st.FG, st.BG, st.UnderlineColor, st.Flags)
				}
			}
			if c.Wide() != grid.WideNarrow || c.ExtrasID() != 0 {
				t.Fatalf("decaln cell(%d,%d) wide=%v extra!=nil", row, col, c.Wide())
			}
		}
	}
}

// A history row narrower than the grid (or a stale position beyond history) must end iteration instead of panicking.
func TestGridIteratorSurvivesNarrowRows(t *testing.T) {
	term := newTerm(5, 10, 10000) // make_crosswords stand-in; needs >=2 history rows
	for range 6 {
		feed(term, "\n")
	}
	// Narrow the stored rows to width 2 (a stale geometry narrower than the grid columns).
	term.grid.Raw().ShrinkAllRows(2)
	if two := term.grid.Row(grid.Line(-2)); !two.Valid() || two.Len() != 2 {
		t.Fatalf("setup: wide row at Line(-2) len=%d", two.Len())
	}
	// Advance from history into the narrow row — must not panic; may end early.
	it := term.grid.IterFrom(grid.NewPos(grid.Line(-3), 0))
	for {
		if _, ok := it.Next(); !ok {
			break
		}
	}
	// A stale position beyond history ends the iteration (no panic, zero cells).
	sit := term.grid.IterFrom(grid.NewPos(grid.Line(-40), 0))
	n := 0
	for {
		if _, ok := sit.Next(); !ok {
			break
		}
		n++
	}
	if n != 0 {
		t.Fatalf("stale-position iteration yielded %d cells, want 0", n)
	}
}

// Two distinct back-to-back OSC 8 hyperlinks must use distinct cell-owned Extras (post aliasing-fix: each printed cell owns its *CellExtra). Their URIs differ; the pointers differ.

// DECSTBM narrows the scroll region but must NOT shrink the viewport: screen_lines + the visible row count stay the full height, regardless of the region or the alternate screen. Scrolled into history, the viewport still spans the screen and starts one line up per scrolled line.
func TestVisibleRowsIgnoreTheScrollRegion(t *testing.T) {
	firstRow5 := func(term *Crosswords) string {
		rs := make([]rune, 5)
		for c := range 5 {
			rs[c] = cellAt(term, 0, grid.Column(c)).Char()
		}
		return string(rs)
	}
	fill := func(term *Crosswords, rows int) {
		for i := range rows {
			feed(term, cup(i, 0))
			feed(term, "line"+strconv.Itoa(i))
		}
	}

	// Region narrowed at both ends: full height, no vertical shift.
	t1 := newTerm(10, 20, 100)
	fill(t1, 10)
	feed(t1, "\x1b[2;8r")
	if got := t1.grid.ScreenLines(); got != 10 {
		t.Fatalf("DECSTBM 2;8r screen_lines=%d want 10 (region must not shrink viewport)", got)
	}
	if got := firstRow5(t1); got != "line0" {
		t.Fatalf("first row=%q want line0", got)
	}

	// Region narrowed at the bottom only (vim status-line pattern).
	t2 := newTerm(10, 20, 100)
	fill(t2, 10)
	feed(t2, "\x1b[1;9r")
	if got := t2.grid.ScreenLines(); got != 10 {
		t.Fatalf("DECSTBM 1;9r screen_lines=%d want 10", got)
	}
	if got := firstRow5(t2); got != "line0" {
		t.Fatalf("bottom-narrowed first row=%q want line0", got)
	}

	// Same on the alternate screen.
	t3 := newTerm(6, 20, 100)
	fill(t3, 6)
	feed(t3, "\x1b[?1049h\x1b[1;3r")
	if got := t3.grid.ScreenLines(); got != 6 {
		t.Fatalf("alt DECSTBM screen_lines=%d want 6", got)
	}

	// Scrolled into history: viewport spans screen height, offset grows.
	t4 := newTerm(4, 20, 100)
	fill(t4, 4)
	for i := range 4 {
		feed(t4, "\r\nscroll"+strconv.Itoa(i))
	}
	feed(t4, "\x1b[2;3r")
	t4.grid.ScrollDisplayDelta(2)
	if got := t4.grid.DisplayOffset(); got != 2 {
		t.Fatalf("scrolled display_offset=%d want 2", got)
	}
	if got := t4.grid.ScreenLines(); got != 4 {
		t.Fatalf("scrolled screen_lines=%d want 4", got)
	}
}

// TestDECSCUSRInvalidPsIsNoOp: DECSCUSR (CSI Ps SP q) with an INVALID Ps must leave both the shape AND the blink gate alone (the handler returns from the arm untouched). The old shape ran `blinkingCursor = id%2 == 1` outside the valid-id switch, so a stray printf '\033[7 q' turned blinking ON while the shape stayed put.

// linefeed on a 1x1 grid grows total_lines 1->2 (history grows).
func TestLinefeed(t *testing.T) {
	term := newTerm(1, 1, 10000) // rows1 cols1
	if got := term.grid.TotalLines(); got != 1 {
		t.Fatalf("total_lines=%d want 1", got)
	}
	feed(term, "\n")
	if got := term.grid.TotalLines(); got != 2 {
		t.Fatalf("after linefeed total_lines=%d want 2", got)
	}
}

// linefeed moves the cursor down a row, clamps at the max row, and scrolls into history (21 linefeeds on a 3-row grid: cursor parks at the bottom, 19 history rows -> total_lines 22).

// linefeed moves the cursor down a row, clamps at the max row, and scrolls into history (21 linefeeds on a 3-row grid: cursor parks at the bottom, 19 history rows -> total_lines 22).
func TestLinefeedMovingCursor(t *testing.T) {
	term := newTerm(3, 1, 10000) // rows3 cols1
	pos := term.grid.CursorPos()
	if pos.Col != 0 || pos.Row != 0 {
		t.Fatalf("initial cursor=%v want (0,0)", pos)
	}
	feed(term, "\n")
	pos = term.grid.CursorPos()
	if pos.Col != 0 || pos.Row != 1 {
		t.Fatalf("after 1 LF cursor=%v want (1,0)", pos)
	}
	for range 20 {
		feed(term, "\n")
	}
	pos = term.grid.CursorPos()
	if pos.Col != 0 || pos.Row != 2 {
		t.Fatalf("after 21 LFs cursor=%v want (2,0) (clamped at max row)", pos)
	}
	if got := term.grid.TotalLines(); got != 22 {
		t.Fatalf("total_lines=%d want 22 (3 screen + 19 history)", got)
	}
}

// OSC 8 spanning a linefeed: cells on both rows of the span carry the same link (post aliasing-fix each printed cell owns its Extra clone — the pointer is distinct but the URI is shared by every cell of the link).

func TestDecalnResetsRegionOriginHomes(t *testing.T) {
	term, _, _ := newSpyTerm(24, 80, 0)

	feed(term, "\x1b[5;10r\x1b[?6h\x1b[4;5H\x1b#8")
	if term.scrollStart != 0 || term.scrollEnd != grid.Line(24) {
		t.Fatalf("decaln region: %d..%d, want 0..24", term.scrollStart, term.scrollEnd)
	}
	if term.mode.Has(ModeOrigin) {
		t.Fatal("decaln left origin mode on")
	}
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 0 {
		t.Fatalf("decaln cursor %v, want 0;0", pos)
	}
	if c := term.grid.Cell(grid.NewPos(3, 3)); c.Char() != 'E' {
		t.Fatalf("decaln cell %q, want E", c.Char())
	}
}

func TestDeleteLinesAtRegionTopKeepsHistoryClean(t *testing.T) {
	term, _, _ := newSpyTerm(24, 80, 100)

	feed(term, "A\r\nB\r\nC\x1b[H")
	feed(term, "\x1b[M")
	// DL at the region top is a pure in-region move: the deleted row must not surface as history.
	if term.grid.HistorySize() != 0 {
		t.Fatalf("history %d after DL, want 0", term.grid.HistorySize())
	}
	// Row content: B rotated up to the top, C second, bottom blank.
	if c := term.grid.Cell(grid.NewPos(0, 0)).Char(); c != 'B' {
		t.Fatalf("row 0 = %q, want B", c)
	}
	if c := term.grid.Cell(grid.NewPos(1, 0)).Char(); c != 'C' {
		t.Fatalf("row 1 = %q, want C", c)
	}
	// IND at the bottom row still archives.
	feed(term, "\x1b[24;1H\x1bD")
	if term.grid.HistorySize() != 1 {
		t.Fatalf("history %d after IND, want 1", term.grid.HistorySize())
	}
}

func TestDcsUTF8PayloadStaysInString(t *testing.T) {
	term, _, _ := newSpyTerm(24, 80, 0)

	// Ghostty's cited case: tmux passes pane content through a DCS with UTF-8 bytes.
	feed(term, "X\x1bPq Ü tail\x1b\\")
	assertRow(t, term, 0, "X", "DCS payload never reaches the screen")
}
