package crosswords

import (
	"fmt"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// cellAt returns the live cell at (row, col) for width-layout assertions.
func cellAt(t *Crosswords, row int, col grid.Column) grid.Cell {
	return t.grid.Cell(grid.NewPos(grid.Line(int32(row)), col))
}

func TestCJKWideCharTwoCells(t *testing.T) {
	// U+4E2D (CJK Han) is East-Asian-Wide → width 2; one cell pair, cursor +2.
	term := newTerm(2, 8, 0)
	feed(term, "中")
	pos := term.grid.CursorPos()
	if pos.Row != 0 || pos.Col != 2 {
		t.Fatalf("cursor=%v want (0,2) after one wide", pos)
	}
	if lead := cellAt(term, 0, 0); lead.Char() != '中' || lead.Wide() != grid.WideWide {
		t.Fatalf("lead cell=%+v", lead)
	}
	if spacer := cellAt(term, 0, 1); spacer.Char() != ' ' || spacer.Wide() != grid.WideSpacer {
		t.Fatalf("spacer cell=%+v", spacer)
	}
}

func TestCJKWideAndNarrowMix(t *testing.T) {
	// A(0) wide-lead(1) wide-spacer(2) B(3); cursor at 4.
	term := newTerm(2, 8, 0)
	feed(term, "A中B")
	got := rowRunes(term, 0)
	want := []rune{'A', '中', ' ', 'B'}
	if !runesEq(got[:4], want) {
		t.Fatalf("row0=%q want %q", string(got), string(want))
	}
	if pos := term.grid.CursorPos(); pos.Col != 4 {
		t.Fatalf("cursor col=%d want 4", pos.Col)
	}
}

func TestCJKFullwidthAndHangulWide(t *testing.T) {
	// Fullwidth Latin (U+FF21 'Ａ') and Hangul syllable (가 U+AC00) are width 2.
	term := newTerm(2, 8, 0)
	feed(term, "Ａ가")
	if lead := cellAt(term, 0, 0); lead.Char() != 'Ａ' || lead.Wide() != grid.WideWide {
		t.Fatalf("fullwidth lead=%+v", lead)
	}
	if lead := cellAt(term, 0, 2); lead.Char() != '가' || lead.Wide() != grid.WideWide {
		t.Fatalf("hangul lead=%+v", lead)
	}
	if pos := term.grid.CursorPos(); pos.Col != 4 {
		t.Fatalf("cursor col=%d want 4", pos.Col)
	}
}

func TestCJKWideAtEndOfLineWraps(t *testing.T) {
	// 3 cols, LINE_WRAP default on. After "AB" the cursor is at col 2; the wide can't fit, so col 2 becomes a LeadingSpacer and the pair wraps to row 1.
	term := newTerm(3, 3, 0)
	feed(term, "AB中")
	if c := cellAt(term, 0, 2); c.Char() != ' ' || c.Wide() != grid.WideLeadingSpacer {
		t.Fatalf("row0 col2 (LeadingSpacer)=%+v", c)
	}
	if lead := cellAt(term, 1, 0); lead.Char() != '中' || lead.Wide() != grid.WideWide {
		t.Fatalf("row1 lead=%+v", lead)
	}
	if spacer := cellAt(term, 1, 1); spacer.Wide() != grid.WideSpacer {
		t.Fatalf("row1 spacer=%+v", spacer)
	}
	if pos := term.grid.CursorPos(); pos.Row != 1 || pos.Col != 2 {
		t.Fatalf("cursor=%v want (1,2)", pos)
	}
}

func TestCJKWideAtEndNoLineWrapParks(t *testing.T) {
	// LINE_WRAP off → the wide that won't fit parks shouldWrap instead of wrapping; nothing is printed.
	term := newTerm(2, 3, 0)
	term.mode &^= ModeLineWrap
	feed(term, "AB中")
	if !term.grid.CursorShouldWrap() {
		t.Fatal("wide-at-end with no LINE_WRAP should park shouldWrap")
	}
	if c := cellAt(term, 0, 2); c.Char() != 0 && c.Char() != ' ' {
		t.Fatalf("deferred wide leaked to row0 col2: %+v", c)
	}
}

func TestCJKWideOnOneColGridDropsToSpace(t *testing.T) {
	// A 1-col grid can't hold a pair: the glyph falls back to a blank narrow cell.
	term := newTerm(2, 1, 0)
	feed(term, "中")
	if c := cellAt(term, 0, 0); c.Char() != ' ' || c.Wide() != grid.WideNarrow {
		t.Fatalf("1-col drop cell=%+v", c)
	}
	if !term.grid.CursorShouldWrap() {
		t.Fatal("1-col print should park shouldWrap")
	}
}

func TestCJKWideREPReprintsWide(t *testing.T) {
	// REP (CSI Ps b) reprints precedingChar — a wide char re-vivifies the pair, so the wide fixture + \x1b[2b yields three wide pairs (6 cells on a 10-col row).
	term := newTerm(2, 10, 0)
	feed(term, "中\x1b[2b")
	for i, col := 0, grid.Column(0); i < 3; i, col = i+1, col+2 {
		if lead := cellAt(term, 0, col); lead.Char() != '中' || lead.Wide() != grid.WideWide {
			t.Fatalf("pair %d lead at col %d = %+v", i, col, lead)
		}
		if sp := cellAt(term, 0, col+1); sp.Wide() != grid.WideSpacer {
			t.Fatalf("pair %d spacer at col %d = %+v", i, col+1, sp)
		}
	}
}

func TestCJKWideInsertModeShiftsByTwo(t *testing.T) {
	// Insert a wide CJK char mid-line: the IRM shift generalizes to width 2, so existing content slides right by 2 (into the freed pair slot).
	term := newTerm(1, 8, 0)
	feed(term, "ABCDEF")
	term.grid.SetCursorPos(grid.NewPos(0, 2))
	term.mode |= ModeInsert
	feed(term, "中")
	// row0: A B wide(spacer) C D E F
	got := rowRunes(term, 0)
	want := []rune{'A', 'B', '中', ' ', 'C', 'D', 'E', 'F'}
	if !runesEq(got[:8], want) {
		t.Fatalf("row0=%q want %q", string(got), string(want))
	}
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 4 {
		t.Fatalf("cursor=%v want (0,4)", pos)
	}
	// The lead/spacer flags survived the shift write.
	if cellAt(term, 0, 2).Wide() != grid.WideWide || cellAt(term, 0, 3).Wide() != grid.WideSpacer {
		t.Fatalf("inserted wide flags lost: %+v / %+v", cellAt(term, 0, 2), cellAt(term, 0, 3))
	}
}

func TestCJKZeroWidthAttachesToPrecedingGlyph(t *testing.T) {
	// Width-0 (a combining mark, U+0301) attaches to the preceding glyph's Extra.Zerowidth + sets FlagGrapheme. The literal below uses escaped forms so the corpus stays ASCII: cell(0,0)=A (Extra.Zerowidth=[U+0301]), cell(0,1)=B, cursor col2 (no advance).
	term := newTerm(2, 8, 0)
	feed(term, "A\u0301B")
	c := cellAt(term, 0, 0)
	if c.Char() != 'A' {
		t.Fatalf("col0=%q want A", string(c.Char()))
	}
	if zw := extrasOf(term, 0, 0); len(zw) != 1 || zw[0] != '\u0301' {
		t.Fatalf("combining mark not attached: Zerowidth=%q", string(zw))
	}
	if !c.Marks().Has(grid.FlagGrapheme) {
		t.Fatalf("combining cell missing FlagGrapheme: marks=%v", c.Marks())
	}
	if got := cellAt(term, 0, 1); got.Char() != 'B' {
		t.Fatalf("col1=%q want B (combining must not occupy a cell)", string(got.Char()))
	}
	if pos := term.grid.CursorPos(); pos.Col != 2 {
		t.Fatalf("cursor=%v want col2", pos)
	}
}

func TestCJKZeroWidthAttachesToWideLead(t *testing.T) {
	// A combining mark after a wide char attaches to the wide lead (cursor-2), not the spacer (cursor-1).
	term := newTerm(2, 8, 0)
	feed(term, "\u4e2d\u0301")
	c := cellAt(term, 0, 0)
	if c.Char() != '\u4e2d' || c.Wide() != grid.WideWide {
		t.Fatalf("wide lead clobbered by combining attach: %+v", c)
	}
	if zw := extrasOf(term, 0, 0); len(zw) != 1 || zw[0] != '\u0301' {
		t.Fatalf("combining not attached to wide lead: zw=%q", string(zw))
	}
	// The spacer stays a plain spacer, no FlagGrapheme.
	if sp := cellAt(term, 0, 1); sp.Marks().Has(grid.FlagGrapheme) {
		t.Fatalf("spacer got FlagGrapheme: %+v", sp)
	}
	if pos := term.grid.CursorPos(); pos.Col != 2 {
		t.Fatalf("cursor=%v want col2", pos)
	}
}

func TestCJKPrintAsciiUnchanged(t *testing.T) {
	// The narrow path is the 4a byte-for-byte: ASCII still takes one cell each.
	term := newTerm(2, 8, 0)
	feed(term, "hello")
	assertRow(t, term, 0, "hello", "narrow ASCII")
	if pos := term.grid.CursorPos(); pos.Col != 5 {
		t.Fatalf("cursor col=%d want 5", pos.Col)
	}
}

// --- 6b-1: write_cell seam repair on overwrite --------------------------------

func TestCJKSeamClearSpacerOnLeadOverwrite(t *testing.T) {
	// A wide char lays a [WideWide] lead + [WideSpacer] spacer; overwriting the lead with a narrow char clears the orphaned spacer (Wide → Narrow).
	term := newTerm(2, 8, 0)
	feed(term, "中")         // (0,0)=lead, (0,1)=spacer, cursor (0,2)
	feed(term, "\x1b[1;1H") // CUP to (0,0)
	feed(term, "X")         // narrow overwrite the lead
	if c := cellAt(term, 0, 0); c.Char() != 'X' || c.Wide() != grid.WideNarrow {
		t.Fatalf("lead overwrite cell=%+v", c)
	}
	if c := cellAt(term, 0, 1); c.Wide() != grid.WideNarrow {
		t.Fatalf("orphaned spacer not cleared: %+v", c)
	}
}

func TestCJKSeamClearLeadOnSpacerOverwrite(t *testing.T) {
	// Overwriting the spacer half clears the orphaned lead (the whole wide char is gone).
	term := newTerm(2, 8, 0)
	feed(term, "中")         // (0,0)=lead, (0,1)=spacer, cursor (0,2)
	feed(term, "\x1b[1;2H") // CUP to (0,1) (the spacer)
	feed(term, "Y")         // narrow overwrite the spacer
	if c := cellAt(term, 0, 1); c.Char() != 'Y' || c.Wide() != grid.WideNarrow {
		t.Fatalf("spacer overwrite cell=%+v", c)
	}
	if c := cellAt(term, 0, 0); c.Char() != 0 || c.Wide() != grid.WideNarrow {
		t.Fatalf("orphaned lead not cleared: %+v", c)
	}
}

func TestCJKSeamClearsCrossRowLeadingSpacer(t *testing.T) {
	// A wide that wraps leaves a LeadingSpacer on the donor row's last cell; the pair lands on the next row's head. Overwriting that head severs the link, so the LeadingSpacer is Narrowed.
	term := newTerm(3, 3, 0)
	feed(term, "AB中") // row0=[A,B,LS], row1=[wide lead,wide sp,_], cursor (1,2)
	if c := cellAt(term, 0, 2); c.Wide() != grid.WideLeadingSpacer {
		t.Fatalf("setup: row0 col2 must be LeadingSpacer, got %+v", c)
	}
	feed(term, "\x1b[2;1H") // CUP to (1,0), the wide lead
	feed(term, "Z")         // narrow overwrite the lead
	// The lead is gone (Z, narrow); its spacer (1,1) is cleaned; the donor-row LeadingSpacer (0,2) is Narrowed (the cross-row link is severed).
	if c := cellAt(term, 1, 0); c.Char() != 'Z' || c.Wide() != grid.WideNarrow {
		t.Fatalf("overwrite cell=%+v", c)
	}
	if c := cellAt(term, 1, 1); c.Wide() != grid.WideNarrow {
		t.Fatalf("orphaned spacer not cleared: %+v", c)
	}
	if c := cellAt(term, 0, 2); c.Wide() != grid.WideNarrow {
		t.Fatalf("cross-row LeadingSpacer not cleared: %+v", c)
	}
}

func TestCJKSeamNoOpOnNarrowOverwrite(t *testing.T) {
	// Overwriting a narrow cell with a narrow cell is the fast path — no seam logic runs, and the shared 6a-narrow behavior is unchanged.
	term := newTerm(2, 8, 0)
	feed(term, "ABC")
	feed(term, "\x1b[1;2H") // CUP to (0,1) (a narrow 'B')
	feed(term, "X")
	if c := cellAt(term, 0, 1); c.Char() != 'X' || c.Wide() != grid.WideNarrow {
		t.Fatalf("narrow overwrite cell=%+v", c)
	}
	// Neighbors untouched.
	if c := cellAt(term, 0, 0); c.Char() != 'A' {
		t.Fatalf("neighbor clobbered: %+v", c)
	}
	if c := cellAt(term, 0, 2); c.Char() != 'C' {
		t.Fatalf("neighbor clobbered: %+v", c)
	}
}

// --- 6b-3: erase-side split_wide_seam ----------------------------------------

func TestCJKSeamEraseCharsAcrossWideLead(t *testing.T) {
	// ECH over a wide lead erases the whole char — the spacer col1 is outside the 1-cell erase range but the seam (at the [0,1) range's end col) clears the pair.
	term := newTerm(2, 8, 0)
	feed(term, "中")
	feed(term, "\x1b[1;1H") // CUP to (0,0) — the lead
	feed(term, "\x1b[X")    // ECH 1: erase 1 cell (= the lead)
	if c := cellAt(term, 0, 0); c.Char() != 0 {
		t.Fatalf("lead col0=%q want blank", c.Char())
	}
	if c := cellAt(term, 0, 1); c.Char() != 0 {
		t.Fatalf("spacer col1=%q want blank (cleared by seam, outside ECH range)", c.Char())
	}
}

func TestCJKSeamClearLineStartsAtSpacer(t *testing.T) {
	// EL from the wide spacer clears the pair at the boundary — the lead at col-1 is outside EL's [cursor,end) range but the seam blanks it.
	term := newTerm(2, 8, 0)
	feed(term, "A中BC")
	feed(term, "\x1b[1;3H") // CUP to (0,2) — the spacer
	feed(term, "\x1b[K")    // EL 0: clear cursor to end
	if c := cellAt(term, 0, 0); c.Char() != 'A' {
		t.Fatalf("col0=%q want A (untouched)", c.Char())
	}
	if c := cellAt(term, 0, 1); c.Char() != 0 {
		t.Fatalf("lead col1=%q want blank (outside EL, seam-cleared)", c.Char())
	}
}

func TestCJKSeamDeleteCharsAtSpacer(t *testing.T) {
	// DCH at the wide spacer clears the lead at col-1 (outside the 1-cell delete); B/C shift left into the freed slot.
	term := newTerm(2, 8, 0)
	feed(term, "A中BC")
	feed(term, "\x1b[1;3H") // CUP to (0,2) — the spacer
	feed(term, "\x1b[P")    // DCH 1: delete 1 cell
	if c := cellAt(term, 0, 0); c.Char() != 'A' {
		t.Fatalf("col0=%q want A", c.Char())
	}
	if c := cellAt(term, 0, 1); c.Char() != 0 {
		t.Fatalf("lead col1=%q want blank (seam)", c.Char())
	}
	if c := cellAt(term, 0, 2); c.Char() != 'B' {
		t.Fatalf("col2=%q want B (shifted)", c.Char())
	}
	if c := cellAt(term, 0, 3); c.Char() != 'C' {
		t.Fatalf("col3=%q want C (shifted)", c.Char())
	}
}

func TestCJKSeamInsertBlankPushesWideOffRow(t *testing.T) {
	// ICH 1 at col0 on a 4-col grid holding "AB"+wide: the wide lead is the last shifted cell (lands on the final column), so its spacer wouldn't survive the shift — the seam blanks the pair up front, no orphaned spacer.
	term := newTerm(2, 4, 0)
	feed(term, "AB中")
	feed(term, "\x1b[1;1H")
	feed(term, "\x1b[@") // ICH 1
	if c := cellAt(term, 0, 1); c.Char() != 'A' {
		t.Fatalf("col1=%q want A (shifted)", c.Char())
	}
	if c := cellAt(term, 0, 2); c.Char() != 'B' {
		t.Fatalf("col2=%q want B (shifted)", c.Char())
	}
	if c := cellAt(term, 0, 3); c.Char() != 0 || c.Wide() == grid.WideSpacer {
		t.Fatalf("col3=%+v want blank narrow (no orphaned spacer)", c)
	}
}

func TestCJKSeamEraseDisplayStartsAtSpacer(t *testing.T) {
	// ED (clear below) from the wide spacer clears the pair at the boundary — the lead at col-1 is outside the clear range but the seam blanks it.
	term := newTerm(2, 8, 0)
	feed(term, "A中中B")
	feed(term, "\x1b[1;5H") // CUP to (0,4) — the second wide's spacer
	feed(term, "\x1b[J")    // ED 0: clear below
	if c := cellAt(term, 0, 0); c.Char() != 'A' {
		t.Fatalf("col0=%q want A", c.Char())
	}
	if c := cellAt(term, 0, 1); c.Char() != '中' {
		t.Fatalf("first 中 lead col1=%q want 中 (untouched)", c.Char())
	}
	if c := cellAt(term, 0, 3); c.Char() != 0 {
		t.Fatalf("second 中 lead col3=%q want blank (outside ED, seam-cleared)", c.Char())
	}
}

// --- full grapheme segmentation ---

func TestCJKGraphemeZWJFamilyOneCluster(t *testing.T) {
	// Headline 6b-4 fix: a ZWJ emoji family is ONE grapheme cluster of width 2 (not three codepoints * 2 = 6 cells). displaywidth joins it; uniseg v0.4.7 split it (man+ZWJ, woman) — the reason for the switch.
	term := newTerm(2, 8, 0)
	feed(term, "\U0001F468\u200d\U0001F469") // man, ZWJ, woman
	lead := cellAt(term, 0, 0)
	if lead.Char() != '\U0001F468' || lead.Wide() != grid.WideWide {
		t.Fatalf("ZWJ-family lead=%+v want man-wide", lead)
	}
	if spacer := cellAt(term, 0, 1); spacer.Wide() != grid.WideSpacer {
		t.Fatalf("spacer=%+v", spacer)
	}
	// The tail (ZWJ + the second emoji) is attached to the lead + FlagGrapheme.
	if term.grid.ExtrasContent(lead.ExtrasID()) == nil || !lead.Marks().Has(grid.FlagGrapheme) {
		t.Fatalf("cluster tail not attached: extras=%d flags=%+v", lead.ExtrasID(), lead.Marks())
	}
	// ONE 2-cell glyph, not 6 — cursor at col 2 (no stray content past it).
	if pos := term.grid.CursorPos(); pos.Col != 2 {
		t.Fatalf("cursor=%v want col2 (one cluster, not 6 cells)", pos)
	}
	if c := cellAt(term, 0, 2); c.Char() != 0 {
		t.Fatalf("col2=%q want blank (no stray content past the one cluster)", c.Char())
	}
}

func TestCJKGraphemeVS16EmojiWide(t *testing.T) {
	// ❤ (per-cp width 1, ambiguous) + VS16 → one emoji cluster of width 2 (the per-rune path would miscount it as 1). The cluster-width-mismatch branch of printCluster.
	term := newTerm(2, 8, 0)
	feed(term, "❤️")
	lead := cellAt(term, 0, 0)
	if lead.Char() != '❤' || lead.Wide() != grid.WideWide {
		t.Fatalf("VS16 emoji lead=%+v want ❤ wide", lead)
	}
	if spacer := cellAt(term, 0, 1); spacer.Wide() != grid.WideSpacer {
		t.Fatalf("spacer=%+v", spacer)
	}
	if term.grid.ExtrasContent(lead.ExtrasID()) == nil || !lead.Marks().Has(grid.FlagGrapheme) {
		t.Fatalf("VS16 tail not attached: Extras=%d", lead.ExtrasID())
	}
	if pos := term.grid.CursorPos(); pos.Col != 2 {
		t.Fatalf("cursor=%v want col2", pos)
	}
}

// TestAmbiguousBandStaysNarrow is the retired CJK-06's surviving posture pin (moved out of the deleted terminal_width_ambiguous_test.go's wide-posture file): the EastAsianWidth "Ambiguous" band prints ONE cell — the zero-value displaywidth posture the VT oracle gate pins byte-for-byte. With the knob gone this is the ONLY posture; a red here means the ambiguous band moved, which is a grapheme-contract break, not a knob change.
func TestAmbiguousBandStaysNarrow(t *testing.T) {
	term := newTerm(2, 8, 0)
	for _, r := range ambiguousProbe() {
		if w := term.cpWidth(r); w != 1 {
			t.Errorf("narrow cpWidth(%U) = %d, want 1 (the only posture)", r, w)
		}
	}
	if w := term.cpWidth('A'); w != 1 {
		t.Errorf("cpWidth(A) = %d, want 1 in every posture", w)
	}
	if w := term.cpWidth('中'); w != 2 {
		t.Errorf("cpWidth(中) = %d, want 2 in every posture", w)
	}
}

// ambiguousProbe is the EastAsianWidth "Ambiguous" band sample (ellipsis, arrows, box drawing, °±×§ …) — one cell apiece under the retired-knob posture the pin above holds.
func ambiguousProbe() []rune {
	return []rune{'…', '→', '←', '─', '│', '┼', '°', '×', '±', '§', '☆', '○', '‥', '∞'}
}

func TestLegacyVariationSelectorDroppedOffEmojiBase(t *testing.T) {
	term := newTerm(3, 10, 10000)
	feed(term, "\x1b[?2027l") // legacy: clustering off
	feed(term, "a")
	feed(term, "️") // VS16 on non-emoji 'a' -> dropped
	cell := cellAt(term, 0, 0)
	if zw := extrasOf(term, 0, 0); len(zw) != 0 {
		t.Fatalf("VS16 leaked as an extra on non-emoji 'a': zw=%q", string(zw))
	}
	if cell.Wide() != grid.WideNarrow {
		t.Fatalf("'a' wide=%v want Narrow", cell.Wide())
	}
	// Ordinary combining mark still attaches (legacy wcwidth semantics).
	feed(term, "́") // U+0301
	if got := extrasOf(term, 0, 0); len(got) != 1 || got[0] != '́' {
		t.Fatalf("legacy mark attach failed: extras=%q want [U+0301]", string(got))
	}
}

// cell_text keeps the zero-width marks: a cell with 'e' + U+0301 reads back "é". (the bg-only half is packed-Square-specific and N/A in basco's plain Cell — dropped; the mark-inclusion assertion is the portable part. Asserts via a local cellText over the cell's C + Extra.Zerowidth.)

func TestCpWidthVariationSelectorsZeroWidth(t *testing.T) {
	// The bare-New posture — the ONLY posture since the CJK-06 knob retired: these direct table tests pin the oracle-narrow default.
	term := newTerm(2, 8, 0)
	for _, c := range []rune{'︎', '️'} { // VS15, VS16
		if w := term.cpWidth(c); w != 0 {
			t.Errorf("cpWidth(%U) = %d, want 0 (zero-width variation selector)", c, w)
		}
	}
}

// Every byte 0x20..0x7E prints one cell. basco has no direct cpWidth sweep; the gap-map noted ASCII=1 is covered only for a few samples via integration. Pin the full printable-ASCII range on cpWidth directly.

func TestCpWidthPrintableASCIISingleCell(t *testing.T) {
	term := newTerm(2, 8, 0)
	for c := rune(0x20); c <= 0x7E; c++ {
		if w := term.cpWidth(c); w != 1 {
			t.Errorf("cpWidth(%q U+%04X) = %d, want 1", c, c, w)
		}
	}
}

func cup(row, col int) string { return fmt.Sprintf("\x1b[%d;%dH", row+1, col+1) }

// vs16 on a non-emoji base is dropped (no presentation shift): the cell stays narrow, the VS attaches nowhere, the cursor advanced past the base.

// vs16 on a non-emoji base is dropped (no presentation shift): the cell stays narrow, the VS attaches nowhere, the cursor advanced past the base.
func TestVS16OnNonEmojiBaseLeavesNarrow(t *testing.T) {
	term := newTerm(3, 10, 0)
	feed(term, "a️")

	if got := cellAt(term, 0, 0).Char(); got != 'a' {
		t.Fatalf("col0=%q want 'a'", got)
	}
	if got := cellAt(term, 0, 0).Wide(); got != grid.WideNarrow {
		t.Fatalf("col0 wide=%v want Narrow", got)
	}
	if got := cellAt(term, 0, 1).Wide(); got != grid.WideNarrow {
		t.Fatalf("col1 wide=%v want Narrow", got)
	}
	if pos := term.grid.CursorPos(); pos.Col != 1 {
		t.Fatalf("cursor col=%d want 1", pos.Col)
	}
}

// vs16 on an already-wide emoji is a no-op (it is already wide).

// vs16 on an already-wide emoji is a no-op (it is already wide).
func TestVS16OnAlreadyWideEmojiIsNoop(t *testing.T) {
	term := newTerm(3, 10, 0)
	feed(term, "\U0001F91D️") // 🤝 (default-wide) + VS16
	if got := cellAt(term, 0, 0).Wide(); got != grid.WideWide {
		t.Fatalf("col0 wide=%v want Wide", got)
	}
	if got := cellAt(term, 0, 1).Wide(); got != grid.WideSpacer {
		t.Fatalf("col1 wide=%v want Spacer", got)
	}
	if pos := term.grid.CursorPos(); pos.Col != 2 {
		t.Fatalf("cursor col=%d want 2", pos.Col)
	}
}

// vs15 narrows a default-emoji-presentation emoji (👍 has a VS15 narrowing seq).

// vs15 narrows a default-emoji-presentation emoji (👍 has a VS15 narrowing seq).
func TestVS15NarrowsDefaultEmoji(t *testing.T) {
	t.Skip("displaywidth emoji-presentation gap: 👍 (U+1F44D, EAW=W) is kept wide " +
		"and NOT narrowed by a following VS15 (U+FE0E), which upstream narrows per " +
		"emoji-variation-sequences.txt. displaywidth's variation table does not " +
		"implement VS15 narrowing of wide emoji; " +
		"flip this skip off if displaywidth gains the table.")
	term := newTerm(3, 10, 0)
	feed(term, "\U0001F44D︎") // 👍 + VS15
	if got := cellAt(term, 0, 0); got.Char() != '\U0001F44D' || got.Wide() != grid.WideNarrow {
		t.Fatalf("col0=%+v want 👍 Narrow", got)
	}
	if got := cellAt(term, 0, 1).Wide(); got != grid.WideNarrow {
		t.Fatalf("col1 wide=%v want Narrow", got)
	}
	if pos := term.grid.CursorPos(); pos.Col != 1 {
		t.Fatalf("cursor col=%d want 1", pos.Col)
	}
	if term.grid.CursorShouldWrap() {
		t.Fatal("should_wrap should be false")
	}
}

// vs15 on an emoji that has NO VS entry (🤝) cannot narrow it: stays Wide+Spacer.

// vs15 on an emoji that has NO VS entry (🤝) cannot narrow it: stays Wide+Spacer.
func TestVS15OnNonListedEmojiIsNoop(t *testing.T) {
	term := newTerm(3, 10, 0)
	feed(term, "\U0001F91D︎") // 🤝 + VS15
	if got := cellAt(term, 0, 0).Wide(); got != grid.WideWide {
		t.Fatalf("col0 wide=%v want Wide", got)
	}
	if got := cellAt(term, 0, 1).Wide(); got != grid.WideSpacer {
		t.Fatalf("col1 wide=%v want Spacer", got)
	}
	if pos := term.grid.CursorPos(); pos.Col != 2 {
		t.Fatalf("cursor col=%d want 2", pos.Col)
	}
}

// vs16 with no preceding base is ignored.

// vs16 with no preceding base is ignored.
func TestVS16AtColumnZeroNoop(t *testing.T) {
	term := newTerm(3, 10, 0)
	feed(term, "️")
	if got := cellAt(term, 0, 0).Wide(); got != grid.WideNarrow {
		t.Fatalf("col0 wide=%v want Narrow", got)
	}
	if pos := term.grid.CursorPos(); pos.Col != 0 {
		t.Fatalf("cursor col=%d want 0", pos.Col)
	}
}

// repairing a stranded spacer at the row's last column must keep WRAPLINE.

// repairing a stranded spacer at the row's last column must keep WRAPLINE.
func TestSeamRepairPreservesWrapline(t *testing.T) {
	term := newTerm(3, 4, 0)
	feed(term, "aa宽b") // a,a,wide(Wide@2,Spacer@3),b wraps; WRAPLINE on (0,3)
	if !cellAt(term, 0, 3).WrapLine() {
		t.Fatalf("setup: (0,3) must carry WRAPLINE")
	}
	feed(term, cup(0, 2))
	feed(term, "\x1b[X") // ECH 1: blank the lead; sweep repairs the spacer
	if got := cellAt(term, 0, 3).Wide(); got != grid.WideNarrow {
		t.Fatalf("(0,3) wide=%v want Narrow (repaired)", got)
	}
	if !cellAt(term, 0, 3).WrapLine() {
		t.Fatalf("(0,3) lost WRAPLINE during repair")
	}
}

// ED partial-row clears split pairs at the cursor boundary too.

// ED partial-row clears split pairs at the cursor boundary too.
func TestClearScreenPartialRowsRepairSeams(t *testing.T) {
	// Above: cursor on the lead → clears [..=0], strands the spacer.
	above := newTerm(3, 6, 0)
	feed(above, "宽") // Wide@0, Spacer@1
	feed(above, cup(0, 0))
	feed(above, "\x1b[1J") // ED Above
	if got := cellAt(above, 0, 1).Wide(); got != grid.WideNarrow {
		t.Fatalf("above: spacer (0,1) wide=%v want Narrow", got)
	}

	// Below: cursor on the spacer → strands the lead.
	below := newTerm(3, 6, 0)
	feed(below, "a宽") // a@0, Wide@1, Spacer@2
	feed(below, cup(0, 2))
	feed(below, "\x1b[0J") // ED Below
	if got := cellAt(below, 0, 1).Wide(); got != grid.WideNarrow {
		t.Fatalf("below: lead (0,1) wide=%v want Narrow", got)
	}
	if got := cellAt(below, 0, 1).Char(); got != 0 {
		t.Fatalf("below: lead (0,1) C=%q want blank", got)
	}
}

// DCH dragging a row-final LeadingSpacer into the interior reverts it narrow.

func TestDeleteCharsNormalizesInteriorLeadingSpacer(t *testing.T) {
	term := newTerm(3, 4, 0)
	feed(term, "aaa宽") // LeadingSpacer at (0,3), pair wraps
	if got := cellAt(term, 0, 3).Wide(); got != grid.WideLeadingSpacer {
		t.Fatalf("setup: (0,3) wide=%v want LeadingSpacer", got)
	}
	feed(term, cup(0, 0))
	feed(term, "\x1b[P") // DCH 1
	if got := cellAt(term, 0, 2).Wide(); got != grid.WideNarrow {
		t.Fatalf("(0,2) wide=%v want Narrow (LeadingSpacer normalized)", got)
	}
}

// ECH erasing only the spacer half clears the stranded lead; mirror: erase through the lead strands the spacer.

// ECH erasing only the spacer half clears the stranded lead; mirror: erase through the lead strands the spacer.
func TestEraseCharsRepairsSplitWidePair(t *testing.T) {
	// erase just the spacer
	t1 := newTerm(2, 6, 0)
	feed(t1, "宽") // Wide@0, Spacer@1
	feed(t1, cup(0, 1))
	feed(t1, "\x1b[X") // ECH 1: erase the spacer
	if got := cellAt(t1, 0, 0); got.Wide() != grid.WideNarrow || got.Char() != 0 {
		t.Fatalf("lead (0,0)=%+v want blank Narrow", got)
	}
	if got := cellAt(t1, 0, 1).Wide(); got != grid.WideNarrow {
		t.Fatalf("spacer (0,1) wide=%v want Narrow", got)
	}

	// mirror: erase through the lead (a + lead), strand the spacer
	t2 := newTerm(2, 6, 0)
	feed(t2, "a宽") // a@0, Wide@1, Spacer@2
	feed(t2, cup(0, 0))
	feed(t2, "\x1b[2X") // ECH 2: erase 'a' + the lead
	if got := cellAt(t2, 0, 2); got.Wide() != grid.WideNarrow || got.Char() != 0 {
		t.Fatalf("spacer (0,2)=%+v want blank Narrow", got)
	}
}

// DCH shifting a spacer into a position whose lead was deleted clears the orphan.

// DCH shifting a spacer into a position whose lead was deleted clears the orphan.
func TestDeleteCharsRepairsOrphanedSpacer(t *testing.T) {
	term := newTerm(2, 6, 0)
	feed(term, "a宽") // a@0, Wide@1, Spacer@2
	feed(term, cup(0, 1))
	feed(term, "\x1b[P") // DCH 1: delete the lead; spacer shifts to col1
	if got := cellAt(term, 0, 1); got.Wide() != grid.WideNarrow || got.Char() != 0 {
		t.Fatalf("(0,1)=%+v want blank Narrow (orphan cleared)", got)
	}
}

// EL to the left of the cursor (sitting on a pair's lead) erases the lead; the spacer past the cleared range must go too.

// EL to the left of the cursor (sitting on a pair's lead) erases the lead; the spacer past the cleared range must go too.
func TestClearLineLeftRepairsStrandedSpacer(t *testing.T) {
	term := newTerm(2, 6, 0)
	feed(term, "宽") // Wide@0, Spacer@1
	feed(term, cup(0, 0))
	feed(term, "\x1b[1K") // EL Left: clear col 0 only
	if got := cellAt(term, 0, 1); got.Wide() != grid.WideNarrow || got.Char() != 0 {
		t.Fatalf("spacer (0,1)=%+v want blank Narrow", got)
	}
}

// clearing the wide char at column 0 of a wrapped row reverts the donor row's LeadingSpacer (the cross-row link is severed).

// clearing the wide char at column 0 of a wrapped row reverts the donor row's LeadingSpacer (the cross-row link is severed).
func TestClearLineRevertsStaleLeadingSpacer(t *testing.T) {
	term := newTerm(3, 3, 0)
	feed(term, "aa宽") // LeadingSpacer at (0,2), pair on row1
	if got := cellAt(term, 0, 2).Wide(); got != grid.WideLeadingSpacer {
		t.Fatalf("setup: (0,2) wide=%v want LeadingSpacer", got)
	}
	feed(term, cup(1, 0))
	feed(term, "\x1b[2K") // EL All on row1
	if got := cellAt(term, 0, 2).Wide(); got != grid.WideNarrow {
		t.Fatalf("(0,2) wide=%v want Narrow (LeadingSpacer reverted)", got)
	}
}

// vs16 at the last column widens a text-default emoji and wraps the base to the next row (LeadingSpacer carries the wrap).

// vs16 at the last column widens a text-default emoji and wraps the base to the next row (LeadingSpacer carries the wrap).
func TestVS16AtLastColumnWrapsBaseToNextRow(t *testing.T) {
	t.Skip("displaywidth emoji-presentation gap: 🎟 (U+1F39F, a text-default " +
		"emoji, EAW=Ambiguous) is NOT widened by a following VS16 (U+FE0F), so " +
		"there is no wrap to the next row; upstream widens it and wraps. displaywidth " +
		"widens ❤ (U+2764)+VS16 (covered) but not 🎟+VS16 — its emoji-variation " +
		"table is partial; flip this skip off if " +
		"displaywidth gains the table.")
	term := newTerm(3, 3, 0)
	feed(term, "aa\U0001F39F") // aa🎟; 🎟 base at col2, should_wrap parked
	if !term.grid.CursorShouldWrap() {
		t.Fatal("setup: should_wrap must be true after base at last col")
	}
	feed(term, "️") // VS16 widens → wraps
	if got := cellAt(term, 0, 0).Char(); got != 'a' {
		t.Fatalf("(0,0)=%q want 'a'", got)
	}
	if got := cellAt(term, 0, 1).Char(); got != 'a' {
		t.Fatalf("(0,1)=%q want 'a'", got)
	}
	if got := cellAt(term, 0, 2).Wide(); got != grid.WideLeadingSpacer {
		t.Fatalf("(0,2) wide=%v want LeadingSpacer", got)
	}
	if got := cellAt(term, 1, 0); got.Char() != '\U0001F39F' || got.Wide() != grid.WideWide {
		t.Fatalf("(1,0)=%+v want 🎟 Wide", got)
	}
	if got := cellAt(term, 1, 1).Wide(); got != grid.WideSpacer {
		t.Fatalf("(1,1) wide=%v want Spacer", got)
	}
	if pos := term.grid.CursorPos(); pos.Row != 1 || pos.Col != 2 {
		t.Fatalf("cursor=%v want (1,2)", pos)
	}
	if term.grid.CursorShouldWrap() {
		t.Fatal("should_wrap should be false after wrap")
	}
}
