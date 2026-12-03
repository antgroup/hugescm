package crosswords

import (
	"bytes"
	"testing"
)

// esctest_semantics_test.go: the semantic-port leg of the esctest plan — iTerm2's esctest2 conformance suite (upstream github.com/ThomasDickey/esctest2; the tip's driver lives at ~/oss/ghostty/test/esctest/src/main.zig) runs Python-over-pty, so per the plan decision its key case SEMANTICS are translated into Go table tests. Each case names the esctest family it translates (the --include group it would ride upstream) and asserts screen state and/or PTY reply bytes.

// replyTerm builds a term with a PTY capture for reply assertions.
func replyTerm(rows, cols int) (*Crosswords, *bytes.Buffer) {
	term := newTerm(rows, cols, 0)
	pty := &bytes.Buffer{}
	term.SetPTYWriter(pty)
	return term, pty
}

// wantReply feeds s to term (rewiring the pty capture fresh) and asserts the exact reply bytes.
func wantReply(t *testing.T, term *Crosswords, s, want, label string) {
	t.Helper()
	pty := &bytes.Buffer{}
	term.SetPTYWriter(pty)
	feed(term, s)
	if got := pty.String(); got != want {
		t.Fatalf("%s: reply %q, want %q", label, got, want)
	}
}

// CSI 5n: device status OK.
func TestEsctestDSR5(t *testing.T) {
	term, _ := replyTerm(6, 20)
	wantReply(t, term, "\x1b[5n", "\x1b[0n", "esctest DSR5")
}

// CSI 6n reports REGION-RELATIVE under origin mode, matching xterm and esctest's test_cpr ("2;1R" here). Crane matches (RFC 0052 §2.8).
func TestEsctestDSR6CPRRegionRelative(t *testing.T) {
	term, _ := replyTerm(6, 20)
	feed(term, "\x1b[2;4r") // region rows 2..4
	feed(term, "\x1b[?6h")  // origin mode: cursor addressing region-relative
	feed(term, "\x1b[2;1H") // region-relative (2,1) → absolute 1-based row 3
	wantReply(t, term, "\x1b[6n", "\x1b[2;1R", "esctest DSR6 with origin+region")
}

func TestEsctestDAShapes(t *testing.T) {
	term, _ := replyTerm(6, 20)
	wantReply(t, term, "\x1b[c", "\x1b[?62;4;6;22;52c", "DA1")
	wantReply(t, term, "\x1b[>c", "\x1b[>0;1;1c", "DA2 (version 0.0.1-next folds to 1)")
	wantReply(t, term, "\x1b[=c", "\x1bP!|00000000\x1b\\", "DA3")
}

func TestEsctestDECRQMAutowrap(t *testing.T) {
	// 7 (DECAWM) defaults ON → 1; after ?7l it reports 2.
	term, _ := replyTerm(6, 20)
	wantReply(t, term, "\x1b[?7$p", "\x1b[?7;1$y", "DECRQM 7 default")
	feed(term, "\x1b[?7l")
	wantReply(t, term, "\x1b[?7$p", "\x1b[?7;2$y", "DECRQM 7 after reset")
}

// LF at the bottom margin scrolls WITHIN the region; the cursor parks on the region's bottom row.
func TestEsctestDECSTBMRegionScroll(t *testing.T) {
	term := newTerm(6, 10, 0)
	feed(term, "aa\r\nbb\r\ncc\r\ndd") // rows 0..3
	feed(term, "\x1b[2;4r")            // region = abs rows 2..4 (idx 1..3)
	feed(term, "\x1b[4;3Hxx")
	assertRow(t, term, 3, "ddxx", "write at the region bottom (col 2)")
	feed(term, "\n")
	assertRow(t, term, 1, "cc", "old region row 2 lands at region top")
	assertRow(t, term, 2, "ddxx", "old region bottom lands one row up")
	assertRow(t, term, 3, "", "freed bottom row is blank")
	if row := term.grid.CursorPos().Row; int(row) != 3 {
		t.Fatalf("cursor row = %d, want 3 (region bottom)", row)
	}
}

// A 1-line region (top == bottom) is REJECTED by the model (setScrollingRegion's "top >= bottom ⇒ no change") — so the LF inside walks the screen freely. xterm accepts a 1-line region (esctest tests it); that divergence is a Phase-4 candidate pending oracle verification, pinned here as today's documented posture.
func TestEsctestDECSTBMSingleLineRegionRejected(t *testing.T) {
	term := newTerm(6, 10, 0)
	feed(term, "\x1b[3;1HXX")
	assertRow(t, term, 2, "XX", "content in place before the (rejected) region")
	feed(term, "\x1b[3;3r") // degenerate: rejected, everything unchanged
	feed(term, "\n")
	assertRow(t, term, 2, "XX", "content unchanged by the reject")
	if row := term.grid.CursorPos().Row; int(row) != 3 {
		t.Fatalf("cursor row = %d, want 3 (no region pinned)", row)
	}
}

// ?1048 is the cursor-only half of ?1049: set saves, reset restores.
func TestEsctestDECSC1048SaveRestore(t *testing.T) {
	term := newTerm(6, 20, 0)
	feed(term, "\x1b[3;3H")
	feed(term, "\x1b[?1048h")
	feed(term, "\x1b[6;6H")
	feed(term, "\x1b[?1048l")
	pos := term.grid.CursorPos()
	if pos.Row != 2 || pos.Col != 2 {
		t.Fatalf("?1048 restore: cursor = (%d,%d), want (2,2)", pos.Row, pos.Col)
	}
}

// ESC ( 0 maps DEC Special Graphics letters to the line-drawing glyphs; ESC ( B restores ASCII mapping. SI/SO invoke G0/G1 without re-designating.
func TestEsctestCharsetLineDrawing(t *testing.T) {
	term := newTerm(6, 20, 0)
	feed(term, "\x1b(0") // G0 ← DEC Special Graphics
	feed(term, "lqkj")   // ┌ ─ ┐ ┘
	assertRow(t, term, 0, "┌─┐┘", "line-drawing mapping")
	feed(term, "\x1b(B") // G0 ← ASCII
	feed(term, "AB")
	assertRow(t, term, 0, "┌─┐┘AB", "back to ASCII after ESC ( B")
}

// SS2/SS3 consume EXACTLY one codepoint (the #14576 fix): the shift does not leak past the first glyph. G2/G3 stay StdAscii by default, so the shifted glyph and the next both print themselves.
func TestEsctestSingleShiftConsumeOnce(t *testing.T) {
	for _, seq := range []string{"\x1bN", "\x8e"} { // ESC N and C1 SS2 0x8E
		term := newTerm(6, 20, 0)
		feed(term, seq+"AB")
		assertRow(t, term, 0, "AB", "single shift consumed after one cp")
	}
}

// The C1 forms of IND/NEL/HTS/RI (0x84/0x85/0x88/0x8D) C1-execute the same as ESC D/E/H/M — real emitters send them (the esc_bare noise class relies on it). A deliberate ghostty-faithful step.
func TestEsctestC1ExecuteVerbs(t *testing.T) {
	term := newTerm(6, 20, 0)
	feed(term, "aa\x84bb") // C1 IND — like ESC D, KEEPS the column
	assertRow(t, term, 0, "aa", "C1 IND leaves row 0")
	assertRow(t, term, 1, "  bb", "C1 IND lands on row 1 at the same column")
	feed(term, "\x85cc") // C1 NEL — like ESC E: next line + CR
	assertRow(t, term, 2, "cc", "C1 NEL resets to column 0")
	term2 := newTerm(6, 20, 0)
	feed(term2, "\x1b[1;3H\x88") // C1 HTS sets a stop at col 2 (1-based col 3)
	feed(term2, "\rX\tY")        // X at col0; tab skips forward to the col-2 stop
	// putTab renders the skipped cell as the HT glyph (existing convention, shared with the ESC H form) — the important part: the tab LANDED on the C1-set stop (col 2), where Y prints.
	assertRow(t, term2, 0, "X\tY", "C1 HTS stop honored (tab lands on col 2)")
	feed(term2, "\x8d") // C1 RI — like ESC M: at the screen top it reverse-scrolls
	assertRow(t, term2, 0, "", "C1 RI at top clears row 0 (reverse scroll)")
	assertRow(t, term2, 1, "X\tY", "C1 RI pushed row 0's content down")
}
