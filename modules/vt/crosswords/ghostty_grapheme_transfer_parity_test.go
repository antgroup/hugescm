package crosswords

// upstream ghostty grapheme-transfer widening parity tests.

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// Upstream "grapheme transfer when widening wraps below the scroll region".
func TestGhosttyGraphemeTransferWidenBelowScrollRegion(t *testing.T) {
	term := newTerm(3, 3, 0)
	feed(term, "\x1b[1;2r") // DECSTBM rows 1-2
	feed(term, cup(2, 2))   // last column, below the region
	feed(term, "❤\u200d👍")  // one cluster in a single frame
	// A wrap below the region never scrolls.
	if got := term.grid.HistorySize(); got != 0 {
		t.Fatalf("HistorySize=%d — a wrap below the scroll region must not scroll", got)
	}
	// The cluster widens and re-anchors at the left margin of the same (below-region) row.
	base := cellAt(term, 2, 0)
	if base.Char() != '❤' || base.Wide() != grid.WideWide {
		t.Fatalf("base=%q wide=%v want ❤ wide at (2,0)", string(base.Char()), base.Wide())
	}
	if got := string(extrasOf(term, 2, 0)); got != "\u200d👍" {
		t.Fatalf("extras=%q want [ZWJ, 👍]", got)
	}
	if got := cellAt(term, 2, 1).Wide(); got != grid.WideSpacer {
		t.Fatalf("(2,1) wide=%v want spacer", got)
	}
}

// Upstream "grapheme transfer when widening scrolls a single row".
func TestGhosttyGraphemeTransferWidenScrollsSingleRow(t *testing.T) {
	for _, alternate := range []bool{false, true} {
		for _, margins := range []bool{false, true} {
			term := newTerm(1, 5, 10)
			if alternate {
				feed(term, "\x1b[?1049h")
			}
			// a+combining parks on the previous row.
			feed(term, cup(0, 4))
			feed(term, "á") // a + U+0301
			feed(term, "\n") // the single row scrolls into history
			if margins {
				feed(term, slrm(3, 0)) // DECLRMM left margin at col 3 (1-based)
			}
			feed(term, cup(0, 4))
			feed(term, "❤\u200d👍") // lands on the pending-wrap seam

			// a+combining survives verbatim in history (or on the parked screen).
			if alternate {
				// alt grid pins cap 0: no scrollback to check.
				feed(term, "\x1b[?1049l")
				continue
			}
			found := false
			for l := -term.grid.HistorySize(); l <= 0; l++ {
				hist := term.grid.Row(grid.Line(l)).At(4)
				if hist.Char() != 'a' {
					continue
				}
				if got := string(extrasAtRow(term, l, 4)); got != "́" {
					t.Fatalf("alt=%v margins=%v row %d: history extras=%q want [combining acute]", alternate, margins, l, got)
				}
				found = true
				break
			}
			if !found {
				t.Fatalf("alt=%v margins=%v: the a+combining history row disappeared", alternate, margins)
			}
			// The widened cluster re-anchors at the left margin of the active row.
			x := 0
			if margins {
				x = 2
			}
			base := cellAt(term, 0, grid.Column(x))
			if base.Char() != '❤' || base.Wide() != grid.WideWide {
				t.Fatalf("alt=%v margins=%v: base=%q wide=%v at (%d,0) want ❤ wide", alternate, margins, string(base.Char()), base.Wide(), x)
			}
			if got := string(extrasOf(term, 0, x)); got != "\u200d👍" {
				t.Fatalf("alt=%v margins=%v: extras=%q want [ZWJ, 👍]", alternate, margins, got)
			}
		}
	}
}

// extrasAtRow reads the logical row's zerowidth tail (negative = history).
func extrasAtRow(term *Crosswords, line int, col int) []rune {
	cell := term.grid.Row(grid.Line(line)).At(grid.Column(col))
	ex := term.grid.ExtrasContent(cell.ExtrasID())
	if ex == nil {
		return nil
	}
	return []rune(ex.ZeroWidth)
}
