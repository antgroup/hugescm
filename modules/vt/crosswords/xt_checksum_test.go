package crosswords

import (
	"testing"
)

// DECRQCRA/XTCHECKSUM parity: "hello" → 0x214 → DEC-negated FDEC, XTCHECKSUM-1 positive, RIS restore, permission-gate silence; every case feeds the byte form through the parser and asserts the PTY reply (wantReply).

// XtChecksum gate note: every case opens the permission with SetXTChecksumReport(true) except the two gate tests — the closed-gate contract (unchanged drain, no reply) is what keeps the oracle byte-parity ledger stable.

// newXtcTerm builds a term with the reply permission opened.
func newXtcTerm(rows, cols int) *Crosswords {
	term := newTerm(rows, cols, 0)
	term.SetXTChecksumReport(true)
	return term
}

// --- gate: reply permission -------------------------------------------------

// ghostty "DECRQCRA disabled" (stream_terminal.zig:5979) — without the permission nothing is written. Late-opening keeps the DEC checksum: the gate-closed XTCHECKSUM below drained (no state), so hello stays negated.
func TestXTChecksumGateClosedStaysSilent(t *testing.T) {
	term := newTerm(24, 80, 0)
	feed(term, "hello")
	wantReply(t, term, "\x1b[1;1;1;1;1;5*y", "", "DECRQCRA without permission")
	wantReply(t, term, "\x1b[1#y", "", "XTCHECKSUM without permission")
	term.SetXTChecksumReport(true)
	wantReply(t, term, "\x1b[3;1;1;1;1;5*y", "\x1bP3!~FDEC\x1b\\", "late gate open keeps DEC form")
}

// ghostty "XTCHECKSUM ignored without xt checksum report" (stream_terminal.zig:6035): the closed gate ignores `CSI 1#y` — the variant stays the DEC default.
func TestXTChecksumGateClosedIgnoresExtension(t *testing.T) {
	term := newTerm(24, 80, 0)
	wantReply(t, term, "\x1b[1#y", "", "extension without permission")
	wantReply(t, term, "\x1b[3;1;1;1;1;5*y", "", "and no reply either")
}

// --- reply codec ------------------------------------------------------------

// The id echoes verbatim and the sum is 4-digit zero-padded uppercase hex (ghostty xt_checksum encode test with id 65535 / sum 0000 on a fresh screen — the empty rectangle still replies).
func TestXTChecksumReplyCodecIdEchoAndPad(t *testing.T) {
	term := newXtcTerm(24, 80)
	wantReply(t, term, "\x1b[65535;1;1;1;1;1*y", "\x1bP65535!~0000\x1b\\", "id echo + hex pad")
}

// --- DECRQCRA sums (ghostty stream_terminal.zig:6013 case) -------------------

// "hello" sums to 0x214, which the DEC checksum negates.
func TestXTChecksumHelloNegated(t *testing.T) {
	term := newXtcTerm(24, 80)
	feed(term, "hello")
	wantReply(t, term, "\x1b[3;1;1;1;1;5*y", "\x1bP3!~FDEC\x1b\\", "DEC negation of hello")
}

// ghostty: "XTCHECKSUM 1 turns off the negation" → 0214.
func TestXTChecksumPositiveBit(t *testing.T) {
	term := newXtcTerm(24, 80)
	feed(term, "hello")
	wantReply(t, term, "\x1b[1#y\x1b[4;1;1;1;1;5*y", "\x1bP4!~0214\x1b\\", "positive hello")
}

// ghostty: "A full reset restores the DEC checksum" → FDEC after RIS. A fresh (post-RIS) screen is all-undrawn: the same rectangle still replies, summing 0 (xt_checksum.compute "empty rectangle" subtitle).
func TestXTChecksumRISRestoresDEC(t *testing.T) {
	term := newXtcTerm(24, 80)
	feed(term, "hello")
	feed(term, "\x1b[1#y")
	wantReply(t, term, "\x1bc\x1b[5;1;1;1;1;5*y", "\x1bP5!~0000\x1b\\", "RIS resets variant and clears the screen")
}

// Note: ghostty's standalone "\x1bc hello *y → FDEC" concatenation relies on RIS NOT clearing the screen text their harness pre-prints; the basco RIS clears the model like ghostty's fullReset, so the fresh-screen zero above is the faithful port of both halves.

// --- selection defaults and clamping (xt_checksum.zig tests) ---------------

// Omitted coordinates default to the full screen, blanks trim, so "hello" on row 1 still sums to the hello-only total.
func TestXTChecksumSelectionDefaults(t *testing.T) {
	term := newXtcTerm(5, 10)
	feed(term, "hello")
	wantReply(t, term, "\x1b[4*y", "\x1bP4!~FDEC\x1b\\", "omitted coords = whole screen")
}

// Coordinates past the screen clamp (ghostty "selection defaults and clamping").
func TestXTChecksumSelectionClamps(t *testing.T) {
	term := newXtcTerm(5, 10)
	feed(term, "hello")
	wantReply(t, term, "\x1b[7;1;1;1;99;99*y", "\x1bP7!~FDEC\x1b\\", "clamped to the screen")
}

// An inverted rectangle sums to zero but still replies (xt_checksum selection "Returns null if the rectangle is empty" → sum 0).
func TestXTChecksumEmptyRectangleStillReplies(t *testing.T) {
	term := newXtcTerm(5, 10)
	feed(term, "hello")
	wantReply(t, term, "\x1b[8;0;2;1;1;5*y", "\x1bP8!~0000\x1b\\", "inverted rect sum 0")
}

// --- cell-value classes: wide, fold, attributes -----------------------------

// The spacer tail of a wide pair counts as ESC (0x1B) in DEC mode; 中 (U+4E2D) is outside the DEC fold ranges → ESC too. Sum 0x36 → negated 0xFFCA.
func TestXTChecksumWidePairTailCountsESC(t *testing.T) {
	term := newXtcTerm(5, 10)
	feed(term, "中")
	wantReply(t, term, "\x1b[2;1;1;1;1;2*y", "\x1bP2!~FFCA\x1b\\", "wide pair folds ESC+ESC")
}

// Full mode (bit 4 + positive bit 0 = 17) counts raw codepoints and SKIPS spacer tails: k(0x6B) + 中(0x4E2D) = 0x4E98.
func TestXTChecksumFullModeRawCodepointsSkipTail(t *testing.T) {
	term := newXtcTerm(5, 10)
	feed(term, "k中")
	feed(term, "\x1b[17#y")
	wantReply(t, term, "\x1b[3;1;1;1;1;3*y", "\x1bP3!~4E98\x1b\\", "full keeps raw cps, skips tail")
}

// Video attributes add (bold 0x80 per cell): 0x41+0x80 + 0x42+0x80 = 0x1C1 → DEC-negated 0xFE3F.
func TestXTChecksumAttributesAdd(t *testing.T) {
	term := newXtcTerm(5, 10)
	feed(term, "\x1b[1mAB")
	wantReply(t, term, "\x1b[2;1;1;1;1;2*y", "\x1bP2!~FE7D\x1b\\", "bold adds 0x80 per cell")
}

// no-attributes (bit 1 = 2, and bit 0 = positive) drops the bold addend: 0x41+0x42 = 0x83.
func TestXTChecksumNoAttributesBit(t *testing.T) {
	term := newXtcTerm(5, 10)
	feed(term, "\x1b[1mAB")
	feed(term, "\x1b[3#y")
	wantReply(t, term, "\x1b[2;1;1;1;1;2*y", "\x1bP2!~0083\x1b\\", "no-attributes drops the 0x80s")
}

// Undrawn cells: DEC mode skips; the undrawn (8) / no-trim (4) bits count them as spaces. 13 = positive(1) + no-trim(4) + undrawn(8).
func TestXTChecksumUndrawnSpaces(t *testing.T) {
	term := newXtcTerm(5, 10)
	feed(term, "A")
	wantReply(t, term, "\x1b[2;1;1;1;1;3*y", "\x1bP2!~FFBF\x1b\\", "undrawn skipped in DEC mode")
	feed(term, "\x1b[13#y")
	wantReply(t, term, "\x1b[3;1;1;1;1;3*y", "\x1bP3!~0081\x1b\\", "undrawn counted as spaces")
}

// The rectangle's first counted cell keeps its plain space in trim mode.
func TestXTChecksumFirstSpaceSurvivesTrim(t *testing.T) {
	term := newXtcTerm(5, 10)
	feed(term, cup(0, 0))
	feed(term, " ")
	wantReply(t, term, "\x1b[2;1;1;1;1;3*y", "\x1bP2!~FFE0\x1b\\", "leading space survives trim")
}

// Extended attributes (italic) keep a LATER space from being trimmed.
func TestXTChecksumExtendedAttributesKeepSpaces(t *testing.T) {
	term := newXtcTerm(5, 10)
	feed(term, "A\x1b[3m B")
	// A=0x41 (bold none), space italic kept, B=0x42: sum 0x41+0x20+0x42 = 0xA3 → negated 0xFF5D.
	wantReply(t, term, "\x1b[2;1;1;1;1;3*y", "\x1bP2!~FF5D\x1b\\", "italic space survives trim")
}

// --- DECOM offset (xt_checksum selection origin hand) ----------------------

// Under DECOM the coordinates offset by the scroll region top (ghostty Request.selection with o.top 0-indexed): region rows 2..4, hello on the region's first row, origin-relative top 1 → absolute row 2.
func TestXTChecksumDecomOffsetsByRegionTop(t *testing.T) {
	term := newXtcTerm(5, 10)
	feed(term, cup(0, 0))
	feed(term, "\r\nhello") // row 2 in 1-based terms
	feed(term, "\x1b[2;4r") // region rows 2..4 (1-based)
	feed(term, "\x1b[?6h")  // origin mode
	wantReply(t, term, "\x1b[3;1;1;1;1;5*y", "\x1bP3!~FDEC\x1b\\", "DECOM offsets by region top")
}

// --- invalid shapes are silent ----------------------------------------------

// >6 params on DECRQCRA and >1 on XTCHECKSUM: ghostty log-warns and drops — no reply, no variant change.
func TestXTChecksumInvalidShapesSilent(t *testing.T) {
	term := newXtcTerm(5, 10)
	feed(term, "hello")
	wantReply(t, term, "\x1b[1;1;1;1;1;5;9*y", "", "7 params rejected")
	wantReply(t, term, "\x1b[1;2#y", "", "2 params on #y rejected")
	wantReply(t, term, "\x1b[9;1;1;1;1;5*y", "\x1bP9!~FDEC\x1b\\", "DEC variant intact")
}

// Bits beyond u5 drop (ghostty @truncate): 33 = 0b100001 → positive only.
func TestXTChecksumBitsBeyondU5Truncate(t *testing.T) {
	term := newXtcTerm(5, 10)
	feed(term, "hello")
	wantReply(t, term, "\x1b[33#y\x1b[2;1;1;1;1;5*y", "\x1bP2!~0214\x1b\\", "bits beyond u5 truncate")
}

// DECSTR (soft reset) restores the seeded default like RIS, discarding the live XTCHECKSUM variant (ghostty softReset, Terminal.zig:5918).
func TestXTChecksumDECSTRRestoresDefault(t *testing.T) {
	term := newXtcTerm(5, 10)
	feed(term, "hello")
	feed(term, "\x1b[1#y") // positive variant
	feed(term, "\x1b[!p")  // DECSTR → default (DEC variant)
	wantReply(t, term, "\x1b[4;1;1;1;1;5*y", "\x1bP4!~FDEC\x1b\\", "DECSTR restores the default variant")
}

// Rows fold left→right, top→bottom (the row-iterator order): rows 1..2 / col 1 = a(0x61)+c(0x63) = 0xC4 → negated 0xFF3C.
func TestXTChecksumRectFoldRowMajor(t *testing.T) {
	term := newXtcTerm(5, 10)
	feed(term, "ab\r\nc")
	wantReply(t, term, "\x1b[2;0;1;1;2;1*y", "\x1bP2!~FF3C\x1b\\", "row-major fold")
}
