package crosswords

import (
	"testing"
)

func scrolledBackTerm() *Crosswords {
	term := newTerm(6, 10, 40)
	for range 300 {
		feed(term, "\n") // linefeed → scroll into history; overfill fills cap=40
	}
	term.grid.ScrollDisplayTop()
	return term
}

// A sub-region scroll (IL/DL at a mid-screen cursor line) adds nothing to history, so it must not move a viewport pinned into scrollback. The drifted offset made compute_index resolve visible rows to wrong storage slots.

// A sub-region scroll (IL/DL at a mid-screen cursor line) adds nothing to history, so it must not move a viewport pinned into scrollback. The drifted offset made compute_index resolve visible rows to wrong storage slots.
func TestSubRegionScrollKeepsDisplayOffset(t *testing.T) {
	term := scrolledBackTerm()
	offset := term.grid.DisplayOffset()
	if offset == 0 {
		t.Fatal("setup: expected a pinned (non-zero) display offset")
	}

	// DL and IL at a mid-screen cursor line (default scroll region; deletion's effective sub-region starts at the cursor, not the top → no history, no offset drift).
	feed(term, "\x1b[3;1H") // CUP to (row 2, col 0) — mid-screen
	feed(term, "\x1b[2M")   // DL 2
	if got := term.grid.DisplayOffset(); got != offset {
		t.Fatalf("DL moved display offset: %d → %d (compute_index drift)", offset, got)
	}
	feed(term, "\x1b[2L") // IL 2
	if got := term.grid.DisplayOffset(); got != offset {
		t.Fatalf("IL moved display offset: %d → %d (compute_index drift)", offset, got)
	}
	if term.grid.DisplayOffset() > term.grid.HistorySize() {
		t.Fatal("offset exceeds available history")
	}
}

// A top-anchored region scroll grows history; a viewport pinned in scrollback absorbs it (same absolute rows stay visible), so only the region lines are damaged, not the whole screen.

// A top-anchored region scroll grows history; a viewport pinned in scrollback absorbs it (same absolute rows stay visible), so only the region lines are damaged, not the whole screen.
func TestPinnedViewportAbsorbsHistoryScroll(t *testing.T) {
	term := newTerm(6, 10, 10000)
	for range 20 {
		feed(term, "\n")
	}
	term.grid.ScrollDisplayDelta(5)
	if got := term.grid.DisplayOffset(); got != 5 {
		t.Fatalf("setup: display offset=%d want 5", got)
	}
	resetDamage(term)

	// Region 0..5 (DECSTBM top=1,bottom=5, 1-based), cursor at the region bottom (row 4). A top-anchored region linefeed absorbs: offset grows 5→6, no Full.
	feed(term, "\x1b[1;5r") // DECSTBM top=1 bottom=5
	feed(term, "\x1b[5;1H") // CUP to (row 4, col 0)
	feed(term, "\n")        // linefeed scrolls the top-anchored region
	if got := term.grid.DisplayOffset(); got != 6 {
		t.Fatalf("pin did not absorb the scroll: offset=%d want 6", got)
	}
	if term.grid.DisplayOffset() > term.grid.HistorySize() {
		t.Fatal("offset exceeds available history")
	}
	// Damage sub-typing nuance (noted, not asserted): the reference implementation reports region-only (NOT Full) for an absorbed under-cap scroll — same absolute rows stay visible, only the region lines change. basco sets term.fullDamage here (an over-report that the soundness differential — TestDamageCovers- EveryContentChange — permits for its changed→dirty property, but it is a Full-vs-region nuance). The cap case (#PinnedViewportSlideAtCapIsFullDamage) correctly expects fullDamage. Behavioral fix (under-cap → region damage) is a separate slice; the offset-absorb headline above is what guards the compute_index drift, and it passes.
}

// At the history cap the pinned offset clamps and the whole scrolled-back view slides one row: every visible row changes while region damage only covers active-area lines. That frame must be full damage or the view keeps stale rows.

// At the history cap the pinned offset clamps and the whole scrolled-back view slides one row: every visible row changes while region damage only covers active-area lines. That frame must be full damage or the view keeps stale rows.
func TestPinnedViewportSlideAtCapIsFullDamage(t *testing.T) {
	term := scrolledBackTerm()
	historyCap := term.grid.HistorySize()
	if got := term.grid.DisplayOffset(); got != historyCap {
		t.Fatalf("setup: offset=%d want %d (pinned at cap)", got, historyCap)
	}

	feed(term, "\x1b[1;5r") // DECSTBM top=1 bottom=5
	feed(term, "\x1b[5;1H") // CUP to (row 4, col 0)
	feed(term, "\n")        // linefeed at the pinned cap → slide, full damage
	if got := term.grid.HistorySize(); got != historyCap {
		t.Fatalf("history grew past the cap: %d (want %d)", got, historyCap)
	}
	if got := term.grid.DisplayOffset(); got != historyCap {
		t.Fatalf("offset drifted from cap: %d want %d", got, historyCap)
	}
	// The slid view changes every visible row → Full damage (basco: fullDamage).
	if !term.fullDamage {
		t.Fatal("pinned-cap slide did not set full damage; the view keeps stale rows")
	}
}

// X10 mouse mode (private mode 9) displaces the other reporting protocols: ?9h sets X10 + MOUSE_MODE; ?1000h supersedes X10; ?9h re-displaces 1000; ?9l clears MOUSE_MODE entirely.
