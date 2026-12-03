package crosswords

// charset_single_shift_test.go — SS2/SS3 single-shift parity with ghostty #14576 ("apply a single shift to exactly one printed character"): the shift is consumed by EVERY received codepoint — a combining mark or VS16 cancels it unmapped (DEC STD 070 3.8.3.2) — and cluster paths consume the shift on the lead, never re-applying it to spacers/tails. crane landed the FIXED semantics arms-first (its SS2/SS3 drain arm predates this fix), so the upstream repro cases assert the fixed behavior directly: with the DEC special set in G2, "j" maps to "┘" and cancellation keeps the glyph raw.

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

func TestSS2MapsExactlyOneGlyph(t *testing.T) {
	term := newTerm(2, 10, 0)
	feed(term, "x\x1b*0\x1bNjk")
	// 'x' via G0, SS2 then 'j' via G2 (DEC special: j→┘), then the LOCKING shift (G0) is back: 'k' prints raw.
	assertRow(t, term, 0, "x┘k", "SS2 one glyph via G2")
}

func TestSS3MapsExactlyOneGlyph(t *testing.T) {
	term := newTerm(2, 10, 0)
	feed(term, "x\x1b+0\x1bOjk")
	assertRow(t, term, 0, "x┘k", "SS3 one glyph via G3")
}

func TestSS2ConsumedByCombiningMark(t *testing.T) {
	// Upstream: "x + SS2 + U+0301 + a" must print x′a (the mark cancels the shift) — pre-fix it printed the NEXT character through G2. Here 'j' would become ┘ if the shift leaked.
	term := newTerm(2, 10, 0)
	feed(term, "x\x1b*0\x1bŃjk")
	assertRow(t, term, 0, "xjk", "combining mark cancels SS2")
	if zw := extrasOf(term, 0, 0); len(zw) != 1 || zw[0] != 0x0301 {
		t.Fatalf("combining mark not attached to 'x': zw=%q", string(zw))
	}
}

func TestSS2ConsumedByVS16LegacyDrop(t *testing.T) {
	// 2027 OFF: a VS16 on a non-emoji base is dropped (legacy path) but still consumes the shift — 'j' must stay raw.
	term := newTerm(2, 10, 0)
	feed(term, "x\x1b*0\x1bN️jk")
	assertRow(t, term, 0, "xjk", "VS16 cancels SS2 (legacy drop)")
}

func TestSS2CombiningMark2027ClusterPath(t *testing.T) {
	// 2027 ON: the lone combining mark is one width-0 cluster — the cluster path cancels the shift (printCluster's width-0 arm), 'k' stays raw.
	term := newTerm(2, 10, 0)
	feed(term, "\x1b[?2027hx\x1b*0\x1bŃk")
	assertRow(t, term, 0, "xk", "width-0 cluster cancels SS2")
}

func TestSS2WideClusterLeadConsumesOnce(t *testing.T) {
	// 2027 ON: ❤ + VS16 is ONE width-2 cluster (lead cpWidth 1) → the wide cluster path consumes the shift for the LEAD; the VS16 tail attaches raw; the following 'j' must NOT map (no re-consumption, no leak).
	term := newTerm(2, 12, 0)
	feed(term, "\x1b[?2027h\x1b*0\x1bN❤️jk")
	if got := rowRunes(term, 0)[:4]; got[0] != 0x2764 || got[1] != ' ' || got[2] != 'j' {
		t.Fatalf("row0=%q want ❤ (VS16 attached) j — no shift leak", string(got))
	}
	if lead := cellAt(term, 0, 0); lead.Wide() != grid.WideWide {
		t.Fatalf("lead wide=%v want WideWide", lead.Wide())
	}
}

func TestSS2WideLeadSpacerUnmapped(t *testing.T) {
	// A wide lead under SS2 maps the lead, never the spacer pair ('中' is identity under DEC special; the spacer renders as its blank ' ').
	term := newTerm(2, 10, 0)
	feed(term, "\x1b*0\x1bN中a")
	assertRow(t, term, 0, "中 a", "wide lead consumes, spacer untouched")
}

func TestSS2LockingShiftUntouched(t *testing.T) {
	// G1 via SO/SO-locking is composable with a one-shot SS2, and the SS2 expiry returns to whatever locking state was active at the time.
	term := newTerm(2, 10, 0)
	feed(term, "\x1b)0\x0ejk\x1b*0\x1bNj\x0fi")
	// SO: G1=special → j→┘ k→┐ (locking); SS2 via G2=special → j→┘ again; SI: G0 → i raw.
	assertRow(t, term, 0, "┘┐┘i", "single shift composes with locking shift")
}

func TestRISClearsPendingSingleShift(t *testing.T) {
	term := newTerm(2, 10, 0)
	feed(term, "\x1b*0\x1bN\x1bcj")
	if term.singleShift != ssNone {
		t.Fatalf("singleShift=%d want ssNone after RIS", term.singleShift)
	}
	assertRow(t, term, 0, "j", "RIS cancels the pending shift")
}

func TestC1SS2ArmsTheShift(t *testing.T) {
	// The 8-bit C1 form arms the same one-shot as ESC N (ghostty stream maps C1 execute to ESC+0x40 — 0x8E→ESC N, 0x8F→ESC O).
	term := newTerm(2, 10, 0)
	feed(term, "x\x1b*0\x8ejk")
	assertRow(t, term, 0, "x┘k", "C1 0x8E arms SS2")
	term2 := newTerm(2, 10, 0)
	feed(term2, "x\x1b+0\x8fjk")
	assertRow(t, term2, 0, "x┘k", "C1 0x8F arms SS3")
}

func TestSoftResetClearsPendingSingleShift(t *testing.T) {
	// DECSTR wipes the charset tables (its pre-existing xterm-style choice); a stale armed shift must not survive and map later glyphs silently.
	term := newTerm(2, 10, 0)
	feed(term, "\x1b*0\x1bN\x1b[!pj")
	if term.singleShift != ssNone {
		t.Fatalf("singleShift=%d want ssNone after DECSTR", term.singleShift)
	}
	assertRow(t, term, 0, "j", "DECSTR cancels the pending shift")
}

func TestREPConsumesPendingSingleShift(t *testing.T) {
	// Upstream's "REP uses the current charset" bar (Terminal.zig ~14552): storage is raw, re-mapping happens at print time — so the pending SS2 applies to the FIRST repeat ('j'→┘ via G2) and repeats after it run on the locking shift ('j' again via G0), matching `j ESC*0 ESC N CSI 2b` upstream.
	term := newTerm(2, 10, 0)
	feed(term, "j\x1b*0\x1bN\x1b[2b")
	assertRow(t, term, 0, "j┘j", "REP consumes the shift once")
}

func TestSS2CancelledByLoneMarkNextClusterUsesLocking(t *testing.T) {
	// One PrintCodepoints burst under 2027: a lone combining mark is its own width-0 cluster (UAX29 — Extend with no base) → the SS2 cancels there; the NEXT cluster in the same burst ('j') maps via the LOCKING shift (G0) — the dead shift must not come back for the follower.
	term := newTerm(2, 10, 0)
	feed(term, "\x1b[?2027h\x1b*0\x1bŃj")
	if term.singleShift != ssNone {
		t.Fatalf("singleShift=%d want ssNone after the width-0 cluster", term.singleShift)
	}
	assertRow(t, term, 0, "j", "next cluster in the burst uses the locking shift")
}
