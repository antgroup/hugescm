package crosswords

// ghostty_scroll_region_parity_test.go — semantic equivalent of the upstream Screen.zig region-scroll family (CSI S/T × DECSTBM); internal structural assertions restated as semantic predicates.

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// Upstream Screen.zig "cursorScrollRegionUp simple" — scrolls up inside the region, blanks the region bottom, leaves rows below untouched, no archiving.
func TestGhosttyScrollRegionUpSimple(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, "1ABCD\r\n2EFGH\r\n3IJKL\r\n4MNOP\r\n5QRST")
	feed(term, "\x1b[1;3r") // region rows 0-2
	feed(term, cup(2, 1))   // region bottom (row 2), col 1
	feed(term, "\x1b[1S")   // SU 1
	if got := term.Format(FormatOptionsPlain()); got != "2EFGH\n3IJKL\n\n4MNOP\n5QRST" {
		t.Fatalf("plain=%q want the region scrolled, rows below untouched", got)
	}
	// The cursor stays put, landing on the new blank row.
	if pos := term.grid.CursorPos(); pos.Row != 2 || pos.Col != 1 {
		t.Fatalf("cursor=%v want (2,1)", pos)
	}
	if got := term.grid.HistorySize(); got != 0 {
		t.Fatalf("HistorySize=%d — a region SU must not archive", got)
	}
}

// Upstream Screen.zig "cursorScrollRegionUp with styled erased row" — the scrolled-away bold row's style must not leak into the blank row (styles count restated as a cell assertion).
func TestGhosttyScrollRegionUpStyledErasedRow(t *testing.T) {
	term := newTerm(3, 5, 0)
	feed(term, "\x1b[1m") // bold
	feed(term, "1ABCD")
	feed(term, "\x1b[0m") // unset
	feed(term, "\r\n2EFGH\r\n3IJKL")
	feed(term, cup(2, 0))
	feed(term, "\x1b[1S")
	if got := term.Format(FormatOptionsPlain()); got != "2EFGH\n3IJKL" {
		t.Fatalf("plain=%q want the region scrolled", got)
	}
	// The blank row uses the default template style; the scrolled-away bold style dies with it.
	wantID := term.grid.CursorTemplate().StyleID()
	if got := term.grid.Cell(grid.NewPos(2, 0)).StyleID(); got != wantID {
		t.Fatalf("blank row style id %d, want the default %d (bold leaked)", got, wantID)
	}
}

// Upstream Screen.zig "scroll down from 0" — scrolls down inside the region, blanks the region top, the squeezed-out row is dropped.
func TestGhosttyScrollDownFromRegionTop(t *testing.T) {
	term := newTerm(4, 5, 0)
	feed(term, "1ABCD\r\n2EFGH\r\n3IJKL\r\n4MNOP")
	feed(term, "\x1b[1;2r") // region rows 0-1
	feed(term, cup(0, 0))
	feed(term, "\x1b[1T") // SD 1
	if got := term.Format(FormatOptionsPlain()); got != "\n1ABCD\n3IJKL\n4MNOP" {
		t.Fatalf("plain=%q want the region scrolled down, top blank", got)
	}
	if got := term.grid.HistorySize(); got != 0 {
		t.Fatalf("HistorySize=%d — a region SD must not archive", got)
	}
}

// Upstream Screen.zig "cursorScrollRegionUp region spans pages with background SGR", wide-pair shape — full pairs rotate inside the region, no orphaned half cell at the seam.
func TestGhosttyScrollRegionUpWideSeam(t *testing.T) {
	term := newTerm(3, 6, 0)
	feed(term, "中中中\r\n中中中\r\n中中中") // three wide chars per 6-col row
	feed(term, "\x1b[1;2r")         // region rows 0-1
	feed(term, cup(1, 0))
	feed(term, "\x1b[1S")
	if got := term.Format(FormatOptionsPlain()); got != "中中中\n\n中中中" {
		t.Fatalf("plain=%q want the wide rows rotated within the region", got)
	}
	// Pairs survive the rotation intact.
	for col := 0; col < 6; col += 2 {
		if c := term.grid.Cell(grid.NewPos(0, grid.Column(col))); c.Char() != '中' || c.Wide() != grid.WideWide {
			t.Fatalf("cell(0,%d)=%q wide=%v want the wide lead intact", col, string(c.Char()), c.Wide())
		}
		if c := term.grid.Cell(grid.NewPos(0, grid.Column(col+1))); c.Wide() != grid.WideSpacer {
			t.Fatalf("cell(0,%d) wide=%v want the paired spacer", col+1, c.Wide())
		}
	}
	// The blank row is plain narrow.
	if c := term.grid.Cell(grid.NewPos(1, 0)); c.Wide() != grid.WideNarrow {
		t.Fatalf("cell(1,0) wide=%v want plain narrow blank", c.Wide())
	}
	// Rows below the region are untouched.
	if pos := term.grid.CursorPos(); pos.Row != 1 {
		t.Fatalf("cursor row=%d want 1 (SU never moves the cursor)", pos.Row)
	}
}
