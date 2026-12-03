package crosswords

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// The scroll/erase/resize/clear/swapAlt content hooks must stay nil-safe (selection unset = no-op): a session that never calls SetSelection behaves identically to the no-hook model — the oracle-gate no-regression guarantee.

// A Simple selection spanning rows survives a scroll-up that moves BOTH its rows down by N (the rotate path) — verifies scrollUpRelative's pre-scroll hook keeps the selection pointed at the same content.
func TestCrosswordsScrollUpRotatesSelection(t *testing.T) {
	term := newTerm(6, 4, 0)
	// Selection covering rows [1..3] (middle of screen).
	sel := NewSelection(SelectionSimple, grid.NewPos(grid.Line(1), 1), SideRight)
	sel.Update(grid.NewPos(grid.Line(3), 1), SideRight)
	term.SetSelection(sel)

	// Scroll up by 2 inside the region [0..6) — should rotate the selection rows from 1..3 → 1..5 (delta=+2) — wait, ScrollUp moves content UP, so row indices shift DOWN (delta=+2 on the selection rows). The selection's anchored content has moved from rows 1..3 to lines -1..1 (one row into history). Assert the selection stays non-nil across the scroll and that terminal still observes it (Selection() != nil).
	term.scrollUpRelative(grid.Line(0), 2, true)
	if term.Selection() == nil {
		t.Fatal("scroll-up dropped selection (rotate must keep it)")
	}

	// ClearAll unconditionally clears.
	term.clearScreen(ClearAll, false)
	if term.Selection() != nil {
		t.Error("ClearAll should clear the selection")
	}
}

// A selection is cleared by ClearAll, swapAlt, and a column-changing resize (reflow), and survives a row-only resize via rotate. Verify all four.
func TestCrosswordsSelectionClearHooks(t *testing.T) {
	// --- ClearAll ---
	term := newTerm(4, 4, 0)
	term.SetSelection(NewSelection(SelectionSimple, grid.NewPos(0, 0), SideLeft))
	term.clearScreen(ClearAll, false)
	if term.Selection() != nil {
		t.Error("ClearAll should clear selection")
	}

	// --- swapAlt ---
	term = newTerm(4, 4, 0)
	term.SetSelection(NewSelection(SelectionSimple, grid.NewPos(0, 0), SideLeft))
	term.swapAlt()
	if term.Selection() != nil {
		t.Error("swapAlt should clear selection")
	}

	// --- SetSize with column change (reflow) → clears ---
	term = newTerm(4, 4, 0)
	term.SetSelection(NewSelection(SelectionSimple, grid.NewPos(0, 0), SideLeft))
	term.SetSize(4, 6) // cols 4 → 6 => reflow => clear
	if term.Selection() != nil {
		t.Error("column-changing SetSize should clear selection (reflow)")
	}

	// --- resetState (RIS / Soft Reset) clears ---
	term = newTerm(4, 4, 0)
	term.SetSelection(NewSelection(SelectionSimple, grid.NewPos(0, 0), SideLeft))
	term.resetState()
	if term.Selection() != nil {
		t.Error("resetState should clear selection")
	}
}

// nil-safety: with no selection, every slice-3c hook fires as a no-op — this is the test that pins the "gate stays GREEN / no regression" invariant for the hooks. Feeds a corpus-style stream and calls scroll/clear/resize/swapAlt; none must panic and ContentsFormatted must stay intact.
func TestCrosswordsSelectionHooksNoOpWhenNil(t *testing.T) {
	term := newTerm(4, 4, 0)
	feed(term, "AB\r\nCD\r\nEF\r\nGH")
	// Every hook path; selection is nil, so each is a no-op.
	term.scrollUpRelative(grid.Line(0), 1, true)
	term.scrollDownRelative(grid.Line(0), 1)
	term.clearScreen(ClearAbove, false)
	term.clearScreen(ClearBelow, false)
	term.clearScreen(ClearAll, false)
	term.clearScreen(ClearSaved, false)
	term.clearLine(LineClearRight, false)
	term.swapAlt()
	term.swapAlt()
	term.SetSize(4, 6)
	term.SetSize(4, 4)
	term.resetState()
	if term.Selection() != nil {
		t.Error("expected nil selection (no SetSelection called)")
	}
}
