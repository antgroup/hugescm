package grid

import "testing"

// grid redraw-plan tests (AUTHOR mapping: prompt rows blanked with mark kept, one row per old row, never joining).

// TestGridRedrawBlankNoJoinGrow: the row above a blanked plan row must not pull its wrapped cells onto it — the line ends at the row before, and each old plan row becomes exactly one blank row with its mark.
func TestGridRedrawBlankNoJoinGrow(t *testing.T) {
	g := New(4, 4, 0)
	for c := range 4 {
		*g.Row(0).Mut(Column(c)) = mkCell(rune('a' + c))
	}
	g.Row(0).Mut(Column(3)).SetWrapLine(true)
	*g.Row(1).Mut(Column(0)) = mkCell('P')
	g.Row(1).SetSemanticPrompt(SemanticPromptPrompt)
	g.SetCursorPos(NewPos(1, 2))

	g.Resize(true, 4, 8, PromptRedrawLast)

	if got := g.TotalLines(); got != 4 || g.HistorySize() != 0 {
		t.Fatalf("total=%d history=%d want the 1:1 plan rows", got, g.HistorySize())
	}
	if got := g.Row(0); got.At(Column(3)).WrapLine() || string([]rune{'a', 'b', 'c', 'd'}) != rowStr(got, 4) {
		t.Fatalf("row0 wrap=%v cells=%q (the plan must end the line at the row before)", got.At(Column(3)).WrapLine(), rowStr(got, 8))
	}
	if got := g.Row(1); got.Occ() != 0 || got.SemanticPrompt() != SemanticPromptPrompt {
		t.Fatalf("plan row: occ=%d mark=%v want 0/prompt", got.Occ(), got.SemanticPrompt())
	}
	if pos := g.CursorPos(); pos.Row != Line(1) || pos.Col != Column(2) {
		t.Fatalf("cursor=%v want (1,2)", pos)
	}
}

// TestGridRedrawBlankNoJoinShrink: a carried tail split off the row above the plan flushes as its own row instead of riding onto the blanked plan row; the head keeps the line's wrap (head+tail stay one line), the tail does not wrap into the blank, and the plan row keeps its mark.
func TestGridRedrawBlankNoJoinShrink(t *testing.T) {
	g := New(4, 5, 10)
	// "abcde" with 'e' carrying the wrap bit: shrinking to 4 splits 'e' off as a carried tail.
	for c := range 5 {
		*g.Row(0).Mut(Column(c)) = mkCell(rune('a' + c))
	}
	g.Row(0).Mut(Column(4)).SetWrapLine(true)
	*g.Row(1).Mut(Column(0)) = mkCell('X')
	*g.Row(1).Mut(Column(1)) = mkCell('Y')
	g.Row(1).SetSemanticPrompt(SemanticPromptPrompt)
	g.SetCursorPos(NewPos(1, 2))

	g.Resize(true, 4, 4, PromptRedrawLast)

	// The flush adds one row, so the closed "abcd" line moves into scrollback.
	if got := g.TotalLines(); got != 5 || g.HistorySize() != 1 {
		t.Fatalf("total=%d history=%d want 5/1", got, g.HistorySize())
	}
	if head := g.Row(Line(-1)); head.Occ() != 4 || rowStr(head, 4) != "abcd" || !head.At(Column(3)).WrapLine() {
		t.Fatalf("head row=%q wrap=%v want \"abcd\" still wrapping onto the tail (same line)", rowStr(head, 4), head.At(Column(3)).WrapLine())
	}
	if flush := g.Row(Line(0)); rowStr(flush, 4) != "e   " || flush.At(Column(0)).WrapLine() {
		t.Fatalf("flush row=%q wrap=%v want \"e\" with the carried wrap cleared (line ends before the blank)", rowStr(flush, 4), flush.At(Column(0)).WrapLine())
	}
	if got := g.Row(Line(1)); got.Occ() != 0 || got.SemanticPrompt() != SemanticPromptPrompt {
		t.Fatalf("plan row: occ=%d mark=%v want 0/prompt", got.Occ(), got.SemanticPrompt())
	}
	if pos := g.CursorPos(); pos.Row != Line(1) || pos.Col != Column(2) {
		t.Fatalf("cursor=%v want (1,2)", pos)
	}
}

// rowStr renders the first cols cells of a row as runes (blanks as spaces).
func rowStr(r rowLike, cols int) string {
	out := make([]rune, 0, cols)
	for c := range cols {
		ch := r.At(Column(c)).Char()
		if ch == 0 {
			ch = ' '
		}
		out = append(out, ch)
	}
	return string(out)
}

// TestGridRedrawBlankCountShrink: a plan row whose content overflows the new width emits exactly one blank row instead of splitting, keeping the row count.
func TestGridRedrawBlankCountShrink(t *testing.T) {
	g := New(4, 8, 0)
	for c := range 3 {
		*g.Row(0).Mut(Column(c)) = mkCell(rune('a' + c))
	}
	for c := range 8 {
		*g.Row(1).Mut(Column(c)) = mkCell(rune('i' + c))
	}
	g.Row(1).SetSemanticPrompt(SemanticPromptPrompt)
	g.SetCursorPos(NewPos(1, 5))

	g.Resize(true, 4, 4, PromptRedrawLast)

	if got := g.TotalLines(); got != 4 || g.HistorySize() != 0 {
		t.Fatalf("total=%d history=%d want the 1:1 plan emission (no split)", got, g.HistorySize())
	}
	if rowStr(g.Row(0), 4) != "abc " {
		t.Fatalf("above-plan row=%q want \"abc\"", rowStr(g.Row(0), 4))
	}
	if got := g.Row(1); got.Occ() != 0 || got.SemanticPrompt() != SemanticPromptPrompt {
		t.Fatalf("plan row: occ=%d mark=%v want 0/prompt", got.Occ(), got.SemanticPrompt())
	}
	if pos := g.CursorPos(); pos.Row != Line(1) || pos.Col != Column(3) {
		t.Fatalf("cursor=%v want (1,3)", pos)
	}
}

// TestGridRedrawTrueWalksScrollback: the .true walk crosses into scrollback like
// upstream's page pins — a prompt mark that scrolled off the top is still found
// and the zone from it down is blanked (marks kept).
func TestGridRedrawTrueWalksScrollback(t *testing.T) {
	g := New(2, 4, 10)
	*g.Row(0).Mut(Column(0)) = mkCell('P')
	g.Row(0).SetSemanticPrompt(SemanticPromptPrompt)
	*g.Row(1).Mut(Column(0)) = mkCell('o')
	g.ScrollUp(Line(0), Line(2), 1) // the prompt row becomes history row -1
	if got := g.HistorySize(); got != 1 {
		t.Fatalf("history=%d want 1", got)
	}
	g.SetCursorPos(NewPos(1, 0))
	g.Resize(true, 2, 6, PromptRedrawTrue)

	if got := g.TotalLines(); got != 3 {
		t.Fatalf("total=%d want 3 (history kept)", got)
	}
	for l := Line(-1); l < 2; l++ {
		if occ := g.Row(l).Occ(); occ != 0 {
			t.Fatalf("row %d occ=%d want 0 (the walk reached the scrollback prompt)", l, occ)
		}
	}
	if mark := g.Row(Line(-1)).SemanticPrompt(); mark != SemanticPromptPrompt {
		t.Fatalf("history prompt mark=%v want Prompt kept", mark)
	}
}

// TestGridRedrawTrueRunToOldestNoPlan: a continuation run reaching the oldest
// row with no prompt and no terminator yields no plan (upstream's iterator
// returns nothing) — the row content stays.
func TestGridRedrawTrueRunToOldestNoPlan(t *testing.T) {
	g := New(2, 4, 10)
	*g.Row(0).Mut(Column(0)) = mkCell('a')
	*g.Row(1).Mut(Column(0)) = mkCell('b')
	g.ScrollUp(Line(0), Line(2), 1)
	for l := Line(-1); l < 2; l++ {
		g.Row(l).SetSemanticPrompt(SemanticPromptContinuation)
	}
	g.SetCursorPos(NewPos(1, 0))
	g.Resize(true, 2, 6, PromptRedrawTrue)

	if got := rowStr(g.Row(Line(-1)), 1); got != "a" {
		t.Fatalf("oldest row=%q want \"a\" (no plan must not blank)", got)
	}
	if got := rowStr(g.Row(Line(0)), 1); got != "b" {
		t.Fatalf("visible row=%q want \"b\" (no plan must not blank)", got)
	}
}
