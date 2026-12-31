package crosswords

// ghostty_scrollback_parity_test.go — upstream scrollback limit family; the bytes axis is treated as semantically equivalent under a zero cap, verdict in docs/serow-vt-roadmap.md.

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// Upstream "forwards optional scrollback limits" — the construction cap reaches the engine; no amount of input exceeds 123.
func TestGhosttyScrollbackConstructionCap(t *testing.T) {
	term := newTerm(3, 10, 123)
	for range 200 {
		feed(term, "x\r\n")
	}
	if got := term.grid.HistorySize(); got > 123 {
		t.Fatalf("HistorySize=%d exceeds the construction cap 123", got)
	}
	if got := term.grid.HistorySize(); got != 123 {
		t.Fatalf("HistorySize=%d, want exactly the cap 123", got)
	}
}

// Upstream "setScrollbackMaxLines" — shrinking evicts immediately, raising resumes growth without a jump.
func TestGhosttyScrollbackShrinkThenRaise(t *testing.T) {
	term := newTerm(3, 10, 1000)
	for range 50 {
		feed(term, "line\r\n")
	}
	// On a 3-row screen the first LF fills it after 2 lines; each later LF archives one line = 48.
	if got := term.grid.HistorySize(); got != 48 {
		t.Fatalf("HistorySize=%d, want 48 before the shrink", got)
	}
	term.grid.UpdateHistory(10)
	if got := term.grid.HistorySize(); got > 10 {
		t.Fatalf("HistorySize=%d after shrink to 10", got)
	}
	term.grid.ScrollDisplayTop()
	if got := term.grid.DisplayOffset(); got != term.grid.HistorySize() {
		t.Fatalf("DisplayOffset=%d must clamp to the shrunken history %d", got, term.grid.HistorySize())
	}
	// Growth resumes after the cap is raised again.
	term.grid.UpdateHistory(1000)
	for range 60 {
		feed(term, "more\r\n")
	}
	if got := term.grid.HistorySize(); got <= 10 {
		t.Fatalf("HistorySize=%d after re-raise — growth must resume", got)
	}
}

// Upstream "setScrollbackMaxBytes(0)" — a zero cap drops all history, stays zeroed, and growth resumes when re-enabled (bytes-axis zero-cap semantics).
func TestGhosttyScrollbackZeroDiscards(t *testing.T) {
	term := newTerm(3, 10, 1000)
	for range 30 {
		feed(term, "gone\r\n")
	}
	term.grid.UpdateHistory(0)
	if got := term.grid.HistorySize(); got != 0 {
		t.Fatalf("HistorySize=%d after cap 0, want all history discarded", got)
	}
	for range 20 {
		feed(term, "still-zero\r\n")
	}
	if got := term.grid.HistorySize(); got != 0 {
		t.Fatalf("HistorySize=%d — a zero cap must not re-accumulate", got)
	}
	term.grid.UpdateHistory(100)
	for range 30 {
		feed(term, "back\r\n")
	}
	if got := term.grid.HistorySize(); got == 0 {
		t.Fatalf("HistorySize=0 after re-enable — growth must resume")
	}
}

// Upstream "setScrollback only affects primary screen" — the ring stays empty while alt is active; the parked primary accepts a cap change.
func TestGhosttyScrollbackCapIsPerGrid(t *testing.T) {
	term := newTerm(3, 10, 1000)
	feed(term, "\x1b[?1049h") // enter alt
	if !term.mode.Has(ModeAltScreen) {
		t.Fatalf("alt screen must be active")
	}
	// The parked primary takes the cap; the active alt keeps its construction-time zero cap.
	term.mainGrid.UpdateHistory(7)
	for range 30 {
		feed(term, "alt\r\n")
	}
	if got := term.grid.HistorySize(); got != 0 {
		t.Fatalf("alt HistorySize=%d — the alt screen carries no scrollback by construction", got)
	}
	feed(term, "\x1b[?1049l") // leave alt: the primary's shrunken cap now serves
	for range 20 {
		feed(term, "p\r\n")
	}
	if got := term.grid.HistorySize(); got > 7 {
		t.Fatalf("primary HistorySize=%d, want <= 7 after the cap change", got)
	}
}

// Upstream "linefeed on single row screen prunes cursor page" — on a 1-row screen the LF archives the only row, the cursor stays intact and the OSC 8 link survives on the archived row.
func TestGhosttySingleRowStyleAndLinkSurviveScroll(t *testing.T) {
	term := newTerm(1, 3, 10)
	feed(term, "\x1b[1m")                        // bold
	feed(term, "\x1b]8;;http://example.com\x07") // link open
	feed(term, "aa")                             // the row the LF will archive
	feed(term, "\r\n")                           // LF: the row archives
	feed(term, "\x1b]8;;\x07")                   // link close
	feed(term, "b")
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 1 {
		t.Fatalf("cursor=%v want (0,1) — 'b' printed on the fresh row", pos)
	}
	if c := term.grid.Cell(grid.NewPos(0, 0)); c.Char() != 'b' {
		t.Fatalf("cell(0,0)=%q want 'b'", string(c.Char()))
	}
	// Scroll back one page to the archived row (logical row -1); the extras link still lives.
	term.grid.ScrollDisplayTop()
	if got := term.grid.DisplayOffset(); got != 1 {
		t.Fatalf("DisplayOffset=%d, want 1 (the archived row)", got)
	}
	archived := term.grid.Row(-1)
	for col := range 2 {
		cell := archived.At(grid.Column(col))
		if cell.Char() != 'a' {
			t.Fatalf("archived cell(%d)=%q want 'a'", col, string(cell.Char()))
		}
		ex := term.grid.ExtrasContent(cell.ExtrasID())
		if ex == nil || ex.Hyperlink == nil || ex.Hyperlink.URI() != "http://example.com" {
			t.Fatalf("archived cell(%d) lost the hyperlink (extras=%v)", col, ex)
		}
	}
}
