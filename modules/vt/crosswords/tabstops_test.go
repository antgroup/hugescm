// ghostty tab-stop tests on the repo's tabStops model (a Vec<bool> per grid): clearing, intervals, tabSet/tabClear/reset, HTS/TBC and resize survival.

package crosswords

import (
	"testing"
)

// tabsStopColsOf lists the columns with a set tab stop on a fresh-width term.
func tabsStopColsOf(term *Crosswords) []int {
	var out []int
	for c := range term.tabs.set {
		if term.tabs.at(c) {
			out = append(out, c)
		}
	}
	return out
}

// tabsColsEq compares two stop-column lists by value.
func tabsColsEq(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// tabsCursorCol is the 0-based cursor column shorthand.
func tabsCursorCol(term *Crosswords) int {
	return int(term.grid.CursorPos().Col)
}

// TestTabstopsHTMarch ports ghostty "Terminal: horizontal tabs" (20 cols: 8 → 16 → right edge 19, idempotent at the edge) and "stream_terminal.tabs" (A TAB B lands the caret one past the stop at col 8). NB: ghostty writes nothing for HT; basco leaves a tab-marker cell where the TAB printed, so the row reads "A\t B" (a '\t' cell) rather than ghostty's "A B" — cursor geometry is identical.
func TestTabstopsHTMarch(t *testing.T) {
	term := newTerm(2, 20, 0)
	feed(term, "1")
	for i, want := range []int{8, 16, 19, 19, 19, 19} {
		feed(term, "\t")
		if got := tabsCursorCol(term); got != want {
			t.Fatalf("HT #%d landed col %d want %d", i+1, got, want)
		}
	}
	// "stream_terminal.tabs": cursor ends one right of the stop at col 8.
	term80 := newTerm(2, 80, 0)
	feed(term80, "A\tB")
	if got := tabsCursorCol(term80); got != 9 {
		t.Fatalf("A\tB cursor = %d want 9", got)
	}
	// Basco keeps the tab-marker cell ('\t' at col 1) where ghostty's row reads "A B" — the leading 10 cells render "A\t B ".
	if got := string(rowRunes(term80, 0)[:10]); got != "A\t      B " {
		t.Fatalf("A\tB row head = %q want %q", got, "A\t      B ")
	}
}

// TestTabstopsHTBack ports ghostty "Terminal: horizontal tabs back" (CBT from the edge: 16 → 8 → 0, pinned at 0) and "horizontal tabs back starting on tabstop" (X at col 8, CBT back to col 0, A prints at the stop).
func TestTabstopsHTBack(t *testing.T) {
	term := newTerm(2, 20, 0)
	feed(term, "\x1b[1;20H") // rightmost col (19)
	for i, want := range []int{16, 8, 0, 0, 0} {
		feed(term, "\x1b[Z")
		if got := tabsCursorCol(term); got != want {
			t.Fatalf("CBT #%d landed col %d want %d", i+1, got, want)
		}
	}
	// Starting ON a tabstop: the walk still reaches col 0 — (ghostty has no stop at col 0 and ends the walk there anyway).
	term2 := newTerm(2, 20, 0)
	feed(term2, "\x1b[1;9HX\x1b[1;9H\x1b[ZA")
	if got := tabsCursorCol(term2); got != 1 {
		t.Fatalf("cursor after CBT+A = %d want 1", got)
	}
	if got := string(rowRunes(term2, 0)[:9]); got != "A       X" {
		t.Fatalf("row = %q want A       X", got)
	}
}

// TestTabstopsHTForwardOnStop ports ghostty "Terminal: horizontal tabs starting on tabstop": parked on a stop (col 8), HT jumps to the NEXT stop (16) — a stop under the cursor does not count as a landing spot.
func TestTabstopsHTForwardOnStop(t *testing.T) {
	term := newTerm(2, 20, 0)
	feed(term, "\x1b[1;9HX\x1b[1;9H\tA")
	// X at col 8, A at col 16 → "        X       A".
	if got := string(rowRunes(term, 0)[:17]); got != "        X       A" {
		t.Fatalf("row = %q want %q", got, "        X       A")
	}
}

// TestTabstopsHTSRecords ports ghostty "stream: HTS - Horizontal Tab Set" (ESC H → tab_set) plus the Tabstops.zig "basic" set/unset contract: a set stop is visible, an unset of an unset column is a no-op (not a toggle), and TBC 0 clears exactly the cursor's column.
func TestTabstopsHTSRecords(t *testing.T) {
	term := newTerm(2, 20, 0)
	feed(term, "\x1b[1;6H\x1bH") // ESC H at col 5
	if !term.tabs.at(5) {
		t.Fatal("ESC H did not set the stop at col 5")
	}
	if term.tabs.at(4) {
		t.Fatal("ESC H leaked to col 4")
	}
	// Unset of an unset column stays unset (no toggle).
	term.tabs.setAt(7, false)
	term.tabs.setAt(7, false)
	if term.tabs.at(7) {
		t.Fatal("double unset toggled the stop on")
	}
	// TBC 0 kills only the cursor column.
	feed(term, "\x1b[1;6H\x1b[0g")
	if term.tabs.at(5) {
		t.Fatal("TBC 0 left the cursor-column stop set")
	}
	if !term.tabs.at(8) {
		t.Fatal("TBC 0 cleared a stop that was not under the cursor")
	}
}

// TestTabstopsTBCCurrentClear ports ghostty "Terminal: tabClear single": HT onto the col-8 stop, TBC at that cursor clears it, and the next HT from home skips to col 16. Also covers TBC off a stop (no-op) and "CSI 4 g" (ghostty: invalid parameter → silence).
func TestTabstopsTBCCurrentClear(t *testing.T) {
	term := newTerm(2, 30, 0)
	feed(term, "\t\x1b[g") // HT lands at stop 8, then clear the stop at the cursor
	feed(term, "\x1b[1;1H\t")
	if got := tabsCursorCol(term); got != 16 {
		t.Fatalf("HT after TBC-0 = %d want 16", got)
	}
	// Clearing where no stop exists is a no-op (not a toggle).
	term2 := newTerm(2, 20, 0)
	feed(term2, "\x1b[1;5H\x1b[0g\t")
	if got := tabsCursorCol(term2); got != 8 {
		t.Fatalf("HT after off-stop TBC-0 = %d want 8", got)
	}
	// TBC 4 is neither 0/3: silence, stops survive.
	term3 := newTerm(2, 20, 0)
	feed(term3, "\x1b[1;1H\t\x1b[4g")
	if !term3.tabs.at(8) {
		t.Fatal("CSI 4 g cleared the stop (want silence)")
	}
}

// TestTabstopsTBCAllClear ports ghostty "Terminal: tabClear all" (TBC 3 → the next HT walks to the right edge, col cols-1) and the invalid CSI 2 g form (ghostty: parameter 2 is not a valid TabClear → silence).
func TestTabstopsTBCAllClear(t *testing.T) {
	term := newTerm(2, 30, 0)
	feed(term, "\x1b[3g")
	if stops := tabsStopColsOf(term); len(stops) != 0 {
		t.Fatalf("TBC 3 left stops %v", stops)
	}
	feed(term, "\x1b[1;1H\t")
	if got := tabsCursorCol(term); got != 29 {
		t.Fatalf("HT after TBC 3 = %d want 29 (right edge)", got)
	}
	// CSI 2 g: ghostty's TabClear enum knows 0 and 3 only → silence.
	term2 := newTerm(2, 20, 0)
	feed(term2, "\x1b[1;1H\t\x1b[2g")
	if !term2.tabs.at(8) {
		t.Fatal("CSI 2 g cleared stops (want silence)")
	}
}

// TestTabstopsTBCDefaultParamDivergence ports the parameter-default edge of ghostty's TBC handler: ghostty requires exactly one parameter ("CSI g" alone is invalid → silence). NB: ghostty answers bare "CSI g" with silence; basco defaults the missing TBC parameter to 0 and clears the stop at the cursor — divergence recorded as current behavior.
func TestTabstopsTBCDefaultParamDivergence(t *testing.T) {
	term := newTerm(2, 30, 0)
	feed(term, "\t\x1bH") // cursor on the col-8 stop, HTS for good measure
	feed(term, "\x1b[g")
	if term.tabs.at(8) {
		t.Fatal("bare CSI g left the curve: stop at 8 survived (basco clears it)")
	}
	feed(term, "\x1b[1;1H\t")
	if got := tabsCursorCol(term); got != 16 {
		t.Fatalf("HT after bare CSI g = %d want 16", got)
	}
}

// TestTabstopsTBCOverflowParam ports ghostty "stream: tab clear with overflowing param" — a CSI parameter string saturating past u16 must not panic and must not fire a tab clear. The parser saturates to maxUint16, which matches neither 0 nor 3, so every stop survives.
func TestTabstopsTBCOverflowParam(t *testing.T) {
	term := newTerm(2, 20, 0)
	feed(term, "\x1b[1;1H\t\x1bH") // explicit stop at col 8
	feed(term, "\x1b[388888888888888888888888888888888888g\x1b[0m")
	if !term.tabs.at(8) {
		t.Fatal("overflow TBC cleared the stop at 8")
	}
	if got := tabsCursorCol(term); got != 8 {
		t.Fatalf("overflow TBC moved the cursor to %d want 8", got)
	}
}

// TestTabstopsCSIWFamilyDivergence ports ghostty's "stream CSI W" set: CSI W / CSI 0W → tab set (HTS alias), CSI 2W → clear the stop at the cursor, CSI 5W → clear all, CSI ?5W → reset to the every-8 default; CSI ?2W / ?1;2;3W / >W / 99W are invalid → silence on both sides. NB: ghostty implements the whole Cursor Tabulation CSI W family; basco drains every non-intermediate W form (a deliberate no-op default) — divergence recorded as current behavior; the whole family is a P3 candidate.
func TestTabstopsCSIWFamilyDivergence(t *testing.T) {
	term := newTerm(2, 20, 0)
	feed(term, "\x1b[1;8H") // cursor col 7
	before := tabsStopColsOf(term)
	// CSI W would set a stop at col 7 in ghostty; basco drains.
	feed(term, "\x1b[W")
	if got := tabsStopColsOf(term); !tabsColsEq(got, before) {
		t.Fatalf("CSI W mutated stops: %v want %v", got, before)
	}
	// CSI 2W would clear the col-7 stop (unset anyway), CSI 5W would strip everything: both drain, stops intact.
	feed(term, "\x1b[5W")
	if got := tabsStopColsOf(term); len(got) == 0 {
		t.Fatal("CSI 5W cleared all stops (want drain)")
	}
	// CSI ?5W would reset to every-8; drains.
	feed(term, "\x1b[3;8H\x1bH") // custom stop at col 7
	feed(term, "\x1b[?5W")
	if !term.tabs.at(7) {
		t.Fatal("CSI ?5W ran a reset (want drain)")
	}
	// Invalid forms are silent here too (no reply, no state change).
	stops := tabsStopColsOf(term)
	feed(term, "\x1b[?2W\x1b[?1;2;3W\x1b[99W")
	if got := tabsStopColsOf(term); !tabsColsEq(got, stops) {
		t.Fatalf("invalid W forms mutated stops: %v want %v", got, stops)
	}
	if got := tabsCursorCol(term); got != 7 {
		t.Fatalf("cursor moved by W family: %d want 7", got)
	}
}

// TestTabstopsIntervalCount80 ports ghostty "Tabstops: interval" and "Tabstops: count on 80" (the superuser "11 tabstops on an 80-column console" reference). NB: ghostty resets stops at interval..cols-2 for a configurable interval (its test uses 4) and lands 9 stops on 80 cols with NO stop at column 0; basco's interval is the terminfo-8 constant and includes column 0, giving 10 stops on 80 cols (0,8,...,72) — divergence recorded.
func TestTabstopsIntervalCount80(t *testing.T) {
	term := newTerm(2, 80, 0)
	if !term.tabs.at(0) {
		t.Fatal("col 0 lost its stop (basco stops at every multiple of 8)")
	}
	if term.tabs.at(4) {
		t.Fatal("col 4 stopped under the every-8 interval")
	}
	if !term.tabs.at(8) {
		t.Fatal("col 8 lost its stop")
	}
	if got, want := tabsStopColsOf(term), 10; len(got) != want {
		t.Fatalf("80-col stop count = %d want %d (ghostty diverges at 9: no col-0 stop)", len(got), want)
	}
}

// TestTabstopsResizeReseedDivergence ports the model-level half of ghostty "Terminal: resize preserves tabstops on allocation failure" and "Tabstops: dynamic allocations" (a resized terminal keeps custom stops; stops beyond the new width simply go away). NB: ghostty preserves existing tab stops across resize; basco reseeds the every-8 set on every SetSize (custom stops are lost) — divergence recorded as current behavior; a Go test cannot reproduce the OOM-injection axis of the ghostty case.
func TestTabstopsResizeReseedDivergence(t *testing.T) {
	term := newTerm(2, 30, 0)
	feed(term, "\x1b[1;6H\x1bH") // custom stop at col 5
	if !term.tabs.at(5) {
		t.Fatal("ESC H stop at col 5 missing")
	}
	term.SetSize(2, 40)
	if term.tabs.at(5) {
		t.Fatal("custom stop survived resize (basco reseeds every-8)")
	}
	if !term.tabs.at(8) || !term.tabs.at(32) {
		t.Fatalf("resize did not reseed the every-8 stops: %v", tabsStopColsOf(term))
	}
	// Stops wider than the new width drop out with it.
	term.SetSize(2, 10)
	if got := tabsStopColsOf(term); !tabsColsEq(got, []int{0, 8}) {
		t.Fatalf("narrow resize stops = %v want [0 8]", got)
	}
}

// TestTabstopsRISReseed ports the reset-to-initial half of ghostty's tabReset ("CSI ?5W" in the W family): RIS is the only path that reseeds to every-8 in this stack, wiping custom stops together with everything else.
func TestTabstopsRISReseed(t *testing.T) {
	term := newTerm(2, 20, 0)
	feed(term, "\x1b[1;6H\x1b[3g\x1bH") // every-8 cleared, one custom stop at col 5
	if got := tabsStopColsOf(term); !tabsColsEq(got, []int{5}) {
		t.Fatalf("setup stops = %v want [5]", got)
	}
	feed(term, "\x1bc") // RIS
	if got := tabsStopColsOf(term); !tabsColsEq(got, []int{0, 8, 16}) {
		t.Fatalf("RIS stops = %v want the every-8 reseeds [0 8 16]", got)
	}
}

// TestTabstopsZeroWidthAndBounds ports the boundary rows of Tabstops.zig "interval with zero columns" / "basic" through the accessors: out-of-range columns read false and ignore writes, and a 1-column grid has only its col-0 stop on a fresh term.
func TestTabstopsZeroWidthAndBounds(t *testing.T) {
	term := newTerm(1, 1, 0)
	if !term.tabs.at(0) {
		t.Fatal("1-col grid lost the col-0 stop")
	}
	if term.tabs.at(1) {
		t.Fatal("out-of-range column reads set")
	}
	// Out-of-range writes are dropped (setAt bounds-checks).
	tabStop := tabStops{}
	tabStop.setAt(100, true)
	if tabStop.at(100) {
		t.Fatal("out-of-range write took effect")
	}
	tabStop.clearAll()
	if tabStop.at(0) {
		t.Fatal("clearAll left a stop")
	}
}
