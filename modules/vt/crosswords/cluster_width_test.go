package crosswords

import (
	"testing"

	"github.com/antgroup/hugescm/modules/displaywidth"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// Self-consistency contract: displaywidth's first-cluster (len, width) must predict both the printed cell's absorbed codepoint count (base + Extra.ZeroWidth tail) and its printed width.

// lutClusterWidth: (codepoint count of the first cluster, its terminal width) — both straight from displaywidth.StringGraphemes.
func lutClusterWidth(cps []rune) (n, w int) {
	g := displaywidth.StringGraphemes(string(cps))
	if !g.Next() {
		return 0, 0
	}
	n = len([]rune(g.Value()))
	w = g.Width()
	return n, w
}

// cluster_width_matches_printed_layout: for a cluster printed into a fresh cell under mode 2027, the measurement predicts both the codepoint count the cell absorbs (base + tail) and its final cell width.
func TestClusterWidthMatchesPrintedLayout(t *testing.T) {
	corpus := [][]rune{
		{0x61},                     // plain narrow
		{0x4E00},                   // plain wide
		{0x65, 0x301},              // combining mark
		{0x2764, 0xFE0F},           // VS16 widens
		{0x231A, 0xFE0E},           // VS15 narrows (terminal kernel)
		{0x31, 0xFE0F, 0x20E3},     // keycap
		{0x1F468, 0x200D, 0x1F33E}, // ZWJ farmer
		{0x1F44D, 0x1F3FB},         // skin tone
		{0x1F1E7, 0x1F1F7},         // flag pair
		{0x1F39F, 0xFE0F},          // text-default emoji + VS16
	}
	for _, cps := range corpus {
		term := newTerm(3, 10, 100)
		feed(term, string(cps))
		n, _ := lutClusterWidth(cps)
		w := (&Crosswords{}).clusterWidth(cps[:n])
		if n != len(cps) {
			t.Fatalf("cluster %X: cluster_width said %d cps form one cluster, want %d", cps, n, len(cps))
		}
		if got := len(extrasOf(term, 0, 0)); 1+got != n {
			t.Fatalf("cluster %X: printed codepoint count 1+%d = %d, want %d", cps, got, 1+got, n)
		}
		printed := 1
		if cellAt(term, 0, 0).Wide() == grid.WideWide {
			printed = 2
		}
		if printed != w {
			t.Fatalf("cluster %X: printed cell width %d, want %d", cps, printed, w)
		}
	}
}

// cluster_width_matches_printed_layout_randomized: for arbitrary sequences over a joiner/selector/modifier/base alphabet, the first cluster's measured (len, width) must match the printed cell width and the cursor advance. Catches print-layout / segmentation divergence the curated corpus misses (selectors after joiners, stacked modifiers).
func TestClusterWidthMatchesPrintedLayoutRandomized(t *testing.T) {
	alphabet := []rune{
		0x61, 0x31, 0x4E00, 0x301, 0x200D, 0xFE0F, 0xFE0E, 0x20E3,
		0x1F468, 0x1F469, 0x1F33E, 0x1F3FB, 0x1F1E7, 0x1F1F7,
		0x2764, 0x231A, 0x1F39F, 0x2620, 0x1F3F4,
	}
	seed := uint64(0x9E37_79B9_7F4A_7C15)
	next := func(bound int) int {
		seed = seed*6364136223846793005 + 1
		return int((seed >> 33) % uint64(bound))
	}
	probe := newTerm(2, 8, 100) // the width-question posture (never prints)
	for i := range 2000 {
		n := 1 + next(7)
		cps := make([]rune, n)
		for j := range cps {
			cps[j] = alphabet[next(len(alphabet))]
		}
		// A cluster only owns a cell when its base takes width 0.
		if probe.cpWidth(cps[0]) == 0 {
			continue
		}
		lenC, _ := lutClusterWidth(cps)
		width := 0
		probeTerm := &Crosswords{}
		segments := splitOrphanModifiers(cps[:lenC])
		if len(segments) == 0 {
			width = probeTerm.clusterWidth(cps[:lenC])
		}
		for _, segment := range segments {
			width += probeTerm.clusterWidth(segment)
		}
		term := newTerm(4, 20, 100)
		feed(term, string(cps[:lenC]))
		if got := term.grid.CursorPos().Col; int(got) != width {
			t.Fatalf("iter %d cps %X: cursor advance %d, want %d", i, cps, got, width)
		}
	}
}

// Legacy (2027 off) variation selectors on an EMOJI base ATTACH (and never change width): 🎟+VS16 stays narrow with extras=[VS16] and cursor 1; the SAME term then puts ⌚+VS15 at cols 1-2 — stays wide with extras=[VS15] and cursor 3. The ExtPic-gated selector lands in the target's zerowidth tail, pure wcwidth semantics (the width the application cannot predict would desync every wcwidth-based redraw). The non-emoji half (a/x/# drop) stays pinned by TestLegacyVariationSelectorDroppedOffEmojiBase; the cluster-width MEASUREMENT side stays TestClusterWidthMatchesPrintedLayout's {0x231A, 0xFE0E} self-consistency.
func TestLegacyVariationSelectorsNeverChangeWidth(t *testing.T) {
	term := newTerm(3, 10, 100)
	feed(term, "\x1b[?2027l") // legacy: clustering off

	// Text-default emoji + VS16: stays narrow, selector attached.
	feed(term, "\U0001F39F")
	feed(term, "️")
	if cell := cellAt(term, 0, 0); cell.Wide() != grid.WideNarrow {
		t.Fatalf("🎟 wide=%v want Narrow (VS16 never widens in legacy)", cell.Wide())
	}
	if got := string(extrasOf(term, 0, 0)); got != "️" {
		t.Fatalf("(0,0) extras=%q want [VS16]", got)
	}
	if pos := term.grid.CursorPos(); pos.Col != 1 {
		t.Fatalf("cursor col=%d want 1", pos.Col)
	}

	// Emoji-default wide char + VS15: stays wide, selector attached.
	feed(term, "⌚")
	feed(term, "︎")
	if cell := cellAt(term, 0, 1); cell.Wide() != grid.WideWide {
		t.Fatalf("⌚ wide=%v want Wide (VS15 never narrows in legacy)", cell.Wide())
	}
	if got := string(extrasOf(term, 0, 1)); got != "︎" {
		t.Fatalf("(0,1) extras=%q want [VS15]", got)
	}
	if pos := term.grid.CursorPos(); pos.Col != 3 {
		t.Fatalf("cursor col=%d want 3 (wide pair spans cols 1-2)", pos.Col)
	}
}
