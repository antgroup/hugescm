package crosswords

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// Resize-reflow semantics (ghostty Screen.zig resize tests asserting the current basco behavior; every divergence carries `// NB:`): a rows grow top-anchors the viewport (history unfolds from the top); column reflow treats every row above the anchor as scrollback and ignores DECAWM; the saved cursor is a plain (row,col,template,wrap) slot the column reflow does not remap (a resize must not home the cursor — SetSize's region reset is now a direct field write). Covered elsewhere (not duplicated): the oracle-parity reflow + wide-char remap pins and the SetSize saved-cursor/snapshot contracts in the other resize test files.

// TestResizeReflowGrowUnwrapsChainedSoftWrap "resize more cols with reflow that unwraps multiple times".
func TestResizeReflowGrowUnwrapsChainedSoftWrap(t *testing.T) {
	term := newTerm(3, 5, 0)
	feed(term, "1ABCD2EFGH3IJKL")
	if got := term.Format(FormatOptionsPlain()); got != "1ABCD\n2EFGH\n3IJKL" {
		t.Fatalf("setup: %q", got)
	}
	feed(term, cup(2, 0)) // cursor onto the '3' row (Screen.zig places it at x=0,y=2)
	term.SetSize(3, 15)
	if got := term.Format(FormatOptionsPlain()); got != "1ABCD2EFGH3IJKL" {
		t.Fatalf("grow: %q", got)
	}
	if p := term.grid.CursorPos(); p.Row != 0 || p.Col != 10 {
		t.Fatalf("cursor=%v, want (0,10) — the cursor followed the unwrap", p)
	}
}

// TestResizeReflowGrowUnwrapsToFullWidth "resize more cols with reflow that fits full width".
func TestResizeReflowGrowUnwrapsToFullWidth(t *testing.T) {
	term := newTerm(3, 5, 0)
	feed(term, "1ABCD2EFGH\r\n3IJKL")
	if got := term.Format(FormatOptionsPlain()); got != "1ABCD\n2EFGH\n3IJKL" {
		t.Fatalf("setup: %q", got)
	}
	feed(term, cup(1, 0)) // cursor on the '2' row, where the soft wrap is
	term.SetSize(3, 10)
	if got := term.Format(FormatOptionsPlain()); got != "1ABCD2EFGH\n3IJKL" {
		t.Fatalf("grow: %q", got)
	}
	if p := term.grid.CursorPos(); p.Row != 0 || p.Col != 5 {
		t.Fatalf("cursor=%v, want (0,5)", p)
	}
}

// TestResizeReflowGrowForcesMoreWrapping "resize more cols with reflow that forces more wrapping": a partial unwrap leaves the tail re-wrapped.
func TestResizeReflowGrowForcesMoreWrapping(t *testing.T) {
	term := newTerm(3, 5, 0)
	feed(term, "1ABCD2EFGH\r\n3IJKL")
	if got := term.Format(FormatOptionsPlain()); got != "1ABCD\n2EFGH\n3IJKL" {
		t.Fatalf("setup: %q", got)
	}
	feed(term, cup(1, 0))
	term.SetSize(3, 7)
	if got := term.Format(FormatOptionsPlain()); got != "1ABCD2E\nFGH\n3IJKL" {
		t.Fatalf("grow: %q", got)
	}
	if p := term.grid.CursorPos(); p.Row != 0 || p.Col != 5 {
		t.Fatalf("cursor=%v, want (0,5)", p)
	}
}

// TestResizeReflowGrowEndsInNewline "resize more cols with reflow that ends in newline": the last (newline-terminated) row is unwrapped, and the content matches.
func TestResizeReflowGrowEndsInNewline(t *testing.T) {
	term := newTerm(3, 6, 0)
	feed(term, "1ABCD2EFGH\r\n3IJKL")
	if got := term.Format(FormatOptionsPlain()); got != "1ABCD2\nEFGH\n3IJKL" {
		t.Fatalf("setup: %q", got)
	}
	feed(term, cup(2, 0)) // cursor on the '3'
	term.SetSize(3, 10)
	if got := term.Format(FormatOptionsPlain()); got != "1ABCD2EFGH\n3IJKL" {
		t.Fatalf("grow: %q", got)
	}
	// NB: ghostty keeps the cursor on the '3' (row 1 col 0) — its resize remaps the cursor's line as the rows above merge. basco leaves the cursor on the top row when the reflow happened above it.
	if p := term.grid.CursorPos(); p.Row != 0 || p.Col != 0 {
		t.Fatalf("cursor=%v, want (0,0) (kept on the top row)", p)
	}
}

// TestResizeReflowGrowPendingWrapBecomesInsertion "resize more cols no reflow": pending wrap becomes the next insertion position.
func TestResizeReflowGrowPendingWrapBecomesInsertion(t *testing.T) {
	term := newTerm(3, 5, 0)
	feed(term, "ABCDE")
	if !term.grid.CursorShouldWrap() {
		t.Fatal("setup: pending wrap expected after a full-width line")
	}
	term.SetSize(3, 10)
	if p, wrap := term.grid.CursorPos(), term.grid.CursorShouldWrap(); p.Row != 0 || p.Col != 5 || wrap {
		t.Fatalf("cursor=%v wrap=%v, want (0,5) with the wrap cleared", p, wrap)
	}
	feed(term, "X")
	assertRow(t, term, 0, "ABCDEX", "the first print lands in the new space")
}

// TestResizeReflowShrinkRowsKeepsBottom "resize (no reflow) less rows" (reflow is moot for a rows-only resize).
func TestResizeReflowShrinkRowsKeepsBottom(t *testing.T) {
	term := newTerm(3, 10, 0)
	feed(term, "1ABCD\r\n2EFGH\r\n3IJKL")
	term.SetSize(2, 10)
	if got := term.Format(FormatOptionsPlain()); got != "2EFGH\n3IJKL" {
		t.Fatalf("shrink: %q, want the bottom two rows", got)
	}
	// ghostty moves the cursor up one row and keeps x=5 (Screen resize follow-lines). SetSize used to re-run setScrollingRegion for a region that no longer fit, which homed the cursor — a resize must not home (the region reset is now a direct field write, no DECSTBM side effects), so the ghostty semantic holds.
	if p := term.grid.CursorPos(); p.Row != 1 || p.Col != 5 {
		t.Fatalf("cursor=%v, want (1,5) (ghostty: up one row, keep x)", p)
	}
}

// TestResizeReflowShrinkRowsCursorFollowsLastLine "resize less rows moving cursor": the cursor ends on the last line.
func TestResizeReflowShrinkRowsCursorFollowsLastLine(t *testing.T) {
	term := newTerm(3, 5, 0)
	feed(term, "1ABCD\r\n2EFGH\r\n3IJKL")
	feed(term, cup(2, 1)) // on the 'I'
	if c := cellAt(term, 2, grid.Column(1)).Char(); c != 'I' {
		t.Fatalf("setup: cursor cell=%q want 'I'", string(c))
	}
	term.SetSize(1, 5)
	assertRow(t, term, 0, "3IJKL", "shrink to one row")
	if p := term.grid.CursorPos(); p.Row != 0 || p.Col != 1 {
		t.Fatalf("cursor=%v, want (0,1)", p)
	}
}

// TestResizeReflowShrinkRowsScrollbackPreserved "resize less rows with populated scrollback": the displaced rows go into history, not off the ring.
func TestResizeReflowShrinkRowsScrollbackPreserved(t *testing.T) {
	term := newTerm(3, 10, 5)
	feed(term, "1ABCD\r\n2EFGH\r\n3IJKL\r\n4ABCD\r\n5EFGH")
	if got := term.Format(FormatOptionsPlain()); got != "3IJKL\n4ABCD\n5EFGH" {
		t.Fatalf("setup: %q", got)
	}
	term.SetSize(1, 5)
	assertRow(t, term, 0, "5EFGH", "viewport shrinks to the last row")
	if got := term.grid.HistorySize(); got != 4 {
		t.Fatalf("history=%d, want 4 (the rows displaced by the shrink)", got)
	}
}

// TestResizeReflowGrowRowsPullsScrollbackKeepsCursorContent "resize more rows with populated scrollback": the cursor follows its content through the history pull.
func TestResizeReflowGrowRowsPullsScrollbackKeepsCursorContent(t *testing.T) {
	term := newTerm(3, 5, 5)
	feed(term, "1ABCD\r\n2EFGH\r\n3IJKL\r\n4ABCD\r\n5EFGH")
	if got := term.Format(FormatOptionsPlain()); got != "3IJKL\n4ABCD\n5EFGH" {
		t.Fatalf("setup: %q", got)
	}
	feed(term, cup(1, 0)) // on the '4'
	term.SetSize(10, 5)
	p := term.grid.CursorPos()
	if c := cellAt(term, int(p.Row), p.Col).Char(); c != '4' {
		t.Fatalf("cursor cell=%q, want '4' (content-follow through the pull)", string(c))
	}
	// NB: ghostty bottom-anchors the grown viewport (the dump stays "3IJKL\n4ABCD\n5EFGH" at the bottom); basco top-anchors — the pulled history unfolds from the top row.
	if got := term.Format(FormatOptionsPlain()); got != "1ABCD\n2EFGH\n3IJKL\n4ABCD\n5EFGH" {
		t.Fatalf("grow: %q (top-anchored)", got)
	}
}

// TestResizeReflowGrowColsPullsScrollback "resize more cols with populated scrollback": the unwrap pulls exactly one scrollback row into the viewport and nothing above it.
func TestResizeReflowGrowColsPullsScrollback(t *testing.T) {
	term := newTerm(3, 5, 5)
	feed(term, "1ABCD\r\n2EFGH\r\n3IJKL\r\n4ABCD5EFGH")
	if got := term.Format(FormatOptionsPlain()); got != "3IJKL\n4ABCD\n5EFGH" {
		t.Fatalf("setup: %q", got)
	}
	feed(term, cup(2, 0)) // on the '5'
	term.SetSize(3, 10)
	if got := term.Format(FormatOptionsPlain()); got != "2EFGH\n3IJKL\n4ABCD5EFGH" {
		t.Fatalf("grow: %q", got)
	}
	p := term.grid.CursorPos()
	if c := cellAt(term, int(p.Row), p.Col).Char(); c != '5' {
		t.Fatalf("cursor cell=%q, want '5'", string(c))
	}
}

// TestResizeReflowShrinkColsOverflowGoesToScrollback "resize less cols with reflow with trimmed rows": the reflowed overflow chunks leave the viewport.
func TestResizeReflowShrinkColsOverflowGoesToScrollback(t *testing.T) {
	term := newTerm(3, 5, 0)
	feed(term, "3IJKL\r\n4ABCD\r\n5EFGH")
	term.SetSize(3, 3)
	if got := term.Format(FormatOptionsPlain()); got != "CD\n5EF\nGH" {
		t.Fatalf("shrink: %q", got)
	}
	if got := term.grid.HistorySize(); got != 0 {
		t.Fatalf("history=%d, want 0 (no cap: the overflow was evicted)", got)
	}
}

// TestResizeReflowShrinkColsWraparoundDiverges "resize with wraparound off" (truncates: "01" retained) and 16149 "resize with wraparound on" (re-wraps it into the viewport: "23" with the overflow pushed above). Ghostty gates primary reflow on DECAWM (Terminal.zig resize); serow matches (RFC 0052 §2.4).
func TestResizeReflowShrinkColsWraparoundDiverges(t *testing.T) {
	term := newTerm(2, 4, 3)
	feed(term, "\x1b[?7l")
	feed(term, "0123")
	term.SetSize(2, 2)
	if got := term.Format(FormatOptionsPlain()); got != "01" {
		t.Fatalf("wraparound off shrink: %q, want \"01\" (truncate, no reflow)", got)
	}

	term = newTerm(2, 4, 3)
	feed(term, "\x1b[?7h")
	feed(term, "0123")
	term.SetSize(2, 2)
	if got := term.Format(FormatOptionsPlain()); got != "23" {
		t.Fatalf("wraparound on shrink: %q, want \"23\" (overflow pushed above)", got)
	}
	if got := string(rowRunes(term, grid.Line(-1))); got != "01" {
		t.Fatalf("wraparound on: the displaced line = %q, want \"01\" at Line(-1)", got)
	}
}

// TestResizeReflowGrowColsWideSpacerHeadRegen "resize more cols with wide spacer head": the leading spacer at the old rim is replaced by the wide glyph when space opens up.
func TestResizeReflowGrowColsWideSpacerHeadRegen(t *testing.T) {
	term := newTerm(2, 3, 0)
	feed(term, "  \U0001F600")
	if got := term.Format(FormatOptionsPlain()); got != "\n\U0001F600" {
		t.Fatalf("setup: %q (the wide pair wrapped off the 3-wide rim)", got)
	}
	if w := cellAt(term, 0, grid.Column(2)).Wide(); w != grid.WideLeadingSpacer {
		t.Fatalf("setup: (0,2)=%v, want the leading spacer", w)
	}
	term.SetSize(2, 4)
	if got := term.Format(FormatOptionsPlain()); got != "  \U0001F600" {
		t.Fatalf("grow: %q", got)
	}
	c := cellAt(term, 0, grid.Column(2))
	if c.Char() != '\U0001F600' || c.Wide() != grid.WideWide {
		t.Fatalf("grow: (0,2)=%q wide=%v, want the emoji regenerating the spacer head", string(c.Char()), c.Wide())
	}
	if w := cellAt(term, 0, grid.Column(3)).Wide(); w != grid.WideSpacer {
		t.Fatalf("grow: (0,3)=%v, want the spacer tail", w)
	}
}

// TestResizeReflowGrowColsRequiresWideSpacerHead "resize more cols requiring a wide spacer head": not enough room for the wide pair, but the wrapped rim still gets its leading spacer.
func TestResizeReflowGrowColsRequiresWideSpacerHead(t *testing.T) {
	term := newTerm(2, 2, 0)
	feed(term, "xx\U0001F600")
	if got := term.Format(FormatOptionsPlain()); got != "xx\n\U0001F600" {
		t.Fatalf("setup: %q", got)
	}
	term.SetSize(2, 3)
	if got := term.Format(FormatOptionsPlain()); got != "xx\n\U0001F600" {
		t.Fatalf("grow: %q", got)
	}
	if w := cellAt(term, 0, grid.Column(2)).Wide(); w != grid.WideLeadingSpacer {
		t.Fatalf("grow: (0,2)=%v, want the leading spacer (the pair wraps off the rim)", w)
	}
	if c := cellAt(term, 1, grid.Column(0)); c.Char() != '\U0001F600' || c.Wide() != grid.WideWide {
		t.Fatalf("grow: (1,0)=%q wide=%v, want the emoji", string(c.Char()), c.Wide())
	}
	if w := cellAt(term, 1, grid.Column(1)).Wide(); w != grid.WideSpacer {
		t.Fatalf("grow: (1,1)=%v, want the spacer tail", w)
	}
}

// TestResizeReflowShrinkColsEliminatesWideChar "resize less cols to eliminate wide char": a one-column grid cannot hold a wide pair, so it is blanked to a narrow cell.
func TestResizeReflowShrinkColsEliminatesWideChar(t *testing.T) {
	term := newTerm(1, 2, 0)
	feed(term, "\U0001F600")
	if got := term.Format(FormatOptionsPlain()); got != "\U0001F600" {
		t.Fatalf("setup: %q", got)
	}
	if w := cellAt(term, 0, grid.Column(0)).Wide(); w != grid.WideWide {
		t.Fatalf("setup: wide=%v, want the wide lead", w)
	}
	term.SetSize(1, 1)
	if got := term.Format(FormatOptionsPlain()); got != "" {
		t.Fatalf("shrink to 1 col: %q, want empty", got)
	}
	if w := cellAt(term, 0, grid.Column(0)).Wide(); w != grid.WideNarrow {
		t.Fatalf("shrink to 1 col: wide=%v, want a blanked narrow cell", w)
	}
}

// TestResizeReflowShrinkColsSpillsWideToScrollback "resize less cols to wrap wide char".
func TestResizeReflowShrinkColsSpillsWideToScrollback(t *testing.T) {
	term := newTerm(3, 3, 5)
	feed(term, "x\U0001F600")
	if got := term.Format(FormatOptionsPlain()); got != "x\U0001F600" {
		t.Fatalf("setup: %q", got)
	}
	term.SetSize(3, 2)
	// NB: ghostty keeps the reflowed pair inside the viewport — "x" with a trailing leading spacer, then the wrapped wide pair below it. basco treats the non-anchor reflow row as scrollback: Line(-1) carries "x"+leading spacer and the viewport anchors on the wide row.
	if got := term.Format(FormatOptionsPlain()); got != "\U0001F600" {
		t.Fatalf("shrink: %q (anchored on the wide row)", got)
	}
	if h := term.grid.HistorySize(); h != 1 {
		t.Fatalf("history=%d, want 1 (the spilled head row)", h)
	}
	if got := string(rowRunes(term, grid.Line(-1))); got != "x " {
		t.Fatalf("spilled row = %q, want \"x \" (narrow head + leading spacer)", got)
	}
}

// TestResizeReflowSavedCursorRoundtripAfterReflow "resize with reflow and saved cursor".
func TestResizeReflowSavedCursorRoundtripAfterReflow(t *testing.T) {
	term := newTerm(3, 2, 0)
	feed(term, "1A2B") // wraps to "1A"/"2B"
	feed(term, "\x1b[2;2H")
	if c := cellAt(term, 1, grid.Column(1)).Char(); c != 'B' {
		t.Fatalf("setup: cursor cell=%q want 'B'", string(c))
	}
	term.grid.SaveCursor(false)
	term.SetSize(3, 5)
	// The reflow re-joins the wrapped rows (content matches ghostty).
	if got := term.Format(FormatOptionsPlain()); got != "1A2B" {
		t.Fatalf("grow: %q", got)
	}
	term.grid.RestoreCursor()
	// NB: ghostty's saved cursor is a tracked pin the resize remaps, so its restore lands back on 'B' (0,3). basco stores a plain (row,col) slot the column reflow does not remap — the restore lands at the stale pre-resize point (1,1), now a blank row. Structural divergence, pinned (the lines-pull half IS paired, see TestCrosswordsSetSizeGrowsShiftsSavedCursor).
	if p := term.grid.CursorPos(); p.Row != 1 || p.Col != 1 {
		t.Fatalf("restore=%v, want the stale pre-resize slot (1,1)", p)
	}
}

// TestResizeReflowSavedCursorPendingWrapStaleAfterGrow "saved cursor survives repeated widening".
func TestResizeReflowSavedCursorPendingWrapStaleAfterGrow(t *testing.T) {
	term := newTerm(5, 4, 0)
	feed(term, "abc\r\nAAA|")
	term.grid.SaveCursor(false)
	term.SetSize(5, 5)
	term.SetSize(5, 6)
	term.grid.RestoreCursor()
	feed(term, "X")
	// NB: ghostty expects "abc\nAAA|X" — its reflow recomputes the saved cursor's pending wrap so the X appends. basco keeps savedCursorShouldWrap frozen across the resize (the stored '|' cell is no longer at the rim) and the X wraps to the next row.
	if got := term.Format(FormatOptionsPlain()); got != "abc\nAAA|\nX" {
		t.Fatalf("after repeated widening: %q (ghostty: %q — saved wrap recomputed)", got, "abc\nAAA|X")
	}
}

// TestResizeReflowGrowThenShrinkRoundTrip "resize more rows then shrink again": grow/shrink/grow is idempotent on the content.
func TestResizeReflowGrowThenShrinkRoundTrip(t *testing.T) {
	term := newTerm(3, 5, 10)
	feed(term, "1ABC")
	for i, size := range [][2]int{{10, 5}, {3, 5}, {10, 5}} {
		term.SetSize(size[0], size[1])
		if got := term.Format(FormatOptionsPlain()); got != "1ABC" {
			t.Fatalf("stage %d (rows=%d): %q", i, size[0], got)
		}
	}
}

// TestResizeReflowPendingWrapLiveCursorMatrix "resize pending wrap live and saved cursors": the pending-wrap state survives/narrows/reset per reflow shape, and the cursor never overwrites a wide glyph at the old rim. NB: ghostty resizes rows 5→6 in every case; basco pins with rows held (the rows growth shifts the anchor row — see the header). Two of the seven cases diverge from ghostty's dump: the reflow of "ABCD" leaves the non-anchor chunk in scrollback (ghostty keeps it in the viewport), so the visible tail is "DX"/"CD\nX" where ghostty shows "ABC\nDX"/"AB\nCD\nX".
func TestResizeReflowPendingWrapLiveCursorMatrix(t *testing.T) {
	cases := []struct {
		text    string
		cols    int
		pending bool
		want    string
	}{
		// Widening leaves room after the formerly full line.
		{text: "ABCD", cols: 6, pending: false, want: "ABCDX"},
		// Narrowing re-anchors the cursor on the tail chunk.
		{text: "ABCD", cols: 3, pending: false, want: "DX"},
		// The last character still fills a row: pending wrap survives.
		{text: "ABCD", cols: 2, pending: true, want: "CD\nX"},
		// A height-only resize also preserves pending wrap.
		{text: "ABCD", cols: 4, pending: true, want: "ABCD\nX"},
		// Reflow can merge previously wrapped rows.
		{text: "ABCDEFGH", cols: 6, pending: false, want: "ABCDEF\nGHX"},
		// A wide character at the old right edge must not be overwritten.
		{text: "AB界", cols: 6, pending: false, want: "AB界X"},
		// A cursor without pending wrap must not advance an extra cell.
		{text: "ABC", cols: 6, pending: false, want: "ABCX"},
	}
	for _, c := range cases {
		rows := 5
		if c.cols == 4 {
			rows = 6 // the height-only case: ghostty grows 5→6 rows
		}
		term := newTerm(rows, 4, 0)
		feed(term, c.text)
		term.SetSize(rows, c.cols)
		if got := term.grid.CursorShouldWrap(); got != c.pending {
			t.Errorf("%q cols=%d: pending wrap = %v, want %v", c.text, c.cols, got, c.pending)
		}
		feed(term, "X")
		if got := term.Format(FormatOptionsPlain()); got != c.want {
			t.Errorf("%q cols=%d: %q, want %q", c.text, c.cols, got, c.want)
		}
	}
}

// TestResizeReflowWideCharThenPrintDoesNotPanic "resize less cols with wide char then print" (mitchellh/ghostty#272): a wide pair in a shrunken grid, then printing another wide pair at the old rim must not panic and must end on a well-formed grid.
func TestResizeReflowWideCharThenPrintDoesNotPanic(t *testing.T) {
	term := newTerm(3, 3, 0)
	feed(term, "x\U0001F600")
	feed(term, cup(1, 1))
	term.SetSize(3, 2)
	feed(term, "\U0001F600") // the crash repro: a wide pair at the narrowed rim
	if term.grid.Columns() != 2 {
		t.Fatalf("columns=%d, want 2", term.grid.Columns())
	}
	// A snapshot walk must terminate (same page-integrity guard as ghostty's print-over-wide invariants).
	_ = term.ContentsFormatted()
}

func TestCrosswordsSetSizeGrowsShiftsSavedCursor(t *testing.T) {
	term := newTerm(4, 4, 3) // a few lines of scrollback to pull from
	// Fill the screen so scrolling into history builds history; pin the cursor.
	feed(term, "aaaa\r\nbbbb\r\ncccc\r\ndddd")
	// Now there are 4 on-screen rows; save the cursor deep in the grid then park it so a saved-cursor row < the current one is observable.
	term.grid.SetCursorPos(grid.NewPos(grid.Line(1), 0))
	term.grid.SaveCursor(false)
	savedBefore := term.grid.SavedCursorPos()
	if savedBefore.Row != grid.Line(1) {
		t.Fatalf("saved cursor row=%d want 1 (sanity)", savedBefore.Row)
	}

	// Grow the viewport by 2; there is scrollback (none yet, with the small feed above it may be 0). Drive a resize that grows and asserts saved cursor row only INCREASES when history is pulled — i.e. never desyncs downwards. (The exact delta depends on history size, which varies; the invariant is saved.row >= savedBefore.row and consistent with the primary cursor's.)
	term.SetSize(4, 6)

	savedAfter := term.grid.SavedCursorPos()
	primaryAfter := term.grid.CursorPos()
	// Both cursors stay in [0, lines-1] and never go negative.
	if savedAfter.Row < 0 || savedAfter.Row > grid.Line(3) {
		t.Errorf("saved cursor row=%d out of [0,5]", savedAfter.Row)
	}
	if primaryAfter.Row < 0 || primaryAfter.Row > grid.Line(3) {
		t.Errorf("primary cursor row=%d out of [0,5]", primaryAfter.Row)
	}
	// A grow can only move the saved/primary cursor *down* (from history) or hold — it must never move downwards past the pre-resize position when no scrollback pull happened here (historySize may be 0, so both stay 1).
	if savedAfter.Row < savedBefore.Row {
		t.Errorf("grow moved saved cursor %d → %d (must hold or move up)",
			savedBefore.Row, savedAfter.Row)
	}
}

// TestCrosswordsSetSizeReflowCapOverflowBumpsLinesEvicted (risk #6 in the slice 3b plan): shrink_columns' reflow can overflow the scrollback cap; the oldest lines fall off the ring and advance the absolute-row base via totalLinesScrolled. If that bump is missed (resize.rs:541), the stable absolute-row anchor space drifts and a later ReflowRemap baseAbs is wrong. Construct content long enough that shrinking reflows many rows past the cap, then assert LinesEvicted grew.

// TestCrosswordsSetSizeReflowCapOverflowBumpsLinesEvicted (risk #6 in the slice 3b plan): shrink_columns' reflow can overflow the scrollback cap; the oldest lines fall off the ring and advance the absolute-row base via totalLinesScrolled. If that bump is missed (resize.rs:541), the stable absolute-row anchor space drifts and a later ReflowRemap baseAbs is wrong. Construct content long enough that shrinking reflows many rows past the cap, then assert LinesEvicted grew.
func TestCrosswordsSetSizeReflowCapOverflowBumpsLinesEvicted(t *testing.T) {
	// Small scrollback cap (2) so reflow overflow is trivially reachable.
	term := newTerm(3, 8, 2)
	// Print a long single logical line (no CR/LF) so it occupies row 0 fully, then soft-wrap... actually print enough material to force reflow past the cap: many cells per visible line across multiple visible lines.
	feed(term, "12345678") // one full 8-wide row, no wrap
	// Add wrapped content so shrinking width splits into many rows > cap.
	feed(term, "abcdefgh\x1b[?7h")
	// Now shrink to 1 column: each cell of the wrapped content becomes its own row, blowing past the scrollback cap (maxScrollLimit=2 + lines=3 = 5). The reflow must evict the oldest and bump totalLinesScrolled.
	evictedBefore := term.grid.LinesEvicted()
	term.SetSize(3, 1)
	evictedAfter := term.grid.LinesEvicted()
	if evictedAfter <= evictedBefore {
		t.Errorf("reflow cap overflow: LinesEvicted %d → %d (should grow)",
			evictedBefore, evictedAfter)
	}
	// The grid ring is bounded by cap+lines after the reflow — no overrun.
	total := term.grid.TotalLines()
	capLimit := 2 + 3
	if total > capLimit {
		t.Errorf("grid total_lines=%d exceeds cap+lines=%d after reflow", total, capLimit)
	}
}

// TestResizeReflowGrowRowsShrinkColsPullsScrollback (mirror of ghostty 321a32a42): growing rows with the cursor at the bottom pulls the scrollback down, and shrinking cols in the SAME resize must not push it back — one combined resize unfolds exactly like the two separate resizes would.
func TestResizeReflowGrowRowsShrinkColsPullsScrollback(t *testing.T) {
	term := newTerm(2, 5, 100)
	feed(term, "1A\r\n2B\r\n3C\r\n")
	if got := term.Format(FormatOptionsPlain()); got != "3C" {
		t.Fatalf("setup: %q", got)
	}
	if h := term.grid.HistorySize(); h != 2 {
		t.Fatalf("setup: history=%d, want 2", h)
	}

	term.SetSize(4, 4)
	if got := term.Format(FormatOptionsPlain()); got != "1A\n2B\n3C" {
		t.Fatalf("resize: %q, want the scrollback pulled down", got)
	}
	if h := term.grid.HistorySize(); h != 0 {
		t.Fatalf("history=%d, want 0 after the pull-down", h)
	}
	if p := term.grid.CursorPos(); p.Row != 3 || p.Col != 0 {
		t.Fatalf("cursor=%v, want (3,0) at the new bottom", p)
	}
}

func TestResizeNeverReflowsAltScreen(t *testing.T) {
	term := newTerm(3, 6, 0)
	feed(term, "PQ")
	feed(term, "\x1b[?1049h\x1b[H")
	feed(term, "ABCDEF")
	// Ghostty never reflows the alt screen: shrink truncates in place.
	term.SetSize(3, 4)
	if c := cellAt(term, 0, 0).Char(); c != 'A' {
		t.Fatalf("alt row 0 head = %q, want A", string(c))
	}
	if c := cellAt(term, 0, 3).Char(); c != 'D' {
		t.Fatalf("alt row 0 tail = %q, want D (truncated, not rewrapped)", string(c))
	}
	if cellAt(term, 1, 0).Char() != 0 {
		t.Fatalf("alt row 1 = %q, want empty (EF must not rewrap)", string(cellAt(term, 1, 0).Char()))
	}
	// The primary grid is untouched by the alt resize either way.
	feed(term, "\x1b[?1049l")
	if got := term.Format(FormatOptionsPlain()); got != "PQ" {
		t.Fatalf("primary after alt resize = %q, want PQ", got)
	}
}
