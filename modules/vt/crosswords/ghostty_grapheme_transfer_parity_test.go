package crosswords

// upstream ghostty grapheme-transfer widening parity tests.

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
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
	// basco parks at width 1; ghostty widens and re-anchors the wrap.
	base := cellAt(term, 2, 2)
	if base.Char() != '❤' || base.Wide() != grid.WideNarrow {
		t.Fatalf("base=%q wide=%v want ❤ narrow at (2,2) (displaywidth divergence: ghostty re-anchors wide at (2,0))", string(base.Char()), base.Wide())
	}
	if got := string(extrasOf(term, 2, 2)); got != "\u200d👍" {
		t.Fatalf("extras=%q want [ZWJ, 👍]", got)
	}
	if pos := term.grid.CursorPos(); pos.Col != 2 || !term.grid.CursorShouldWrap() {
		t.Fatalf("cursor=%v wrap=%v want parked pending-wrap at (2,2)", pos, term.grid.CursorShouldWrap())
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
				feed(term, slrm(4, 0)) // DECLRMM left margin at col 4 (1-based)
			}
			feed(term, cup(0, 4))
			feed(term, "❤\u200d👍") // lands on the pending-wrap seam

			// a+combining survives verbatim in history (or on the parked screen).
			if alternate {
				// alt grid pins cap 0: no scrollback to check.
				feed(term, "\x1b[?1049l")
				continue
			}
			hist := term.grid.Row(-1).At(4)
			if hist.Char() != 'a' {
				t.Fatalf("alt=%v margins=%v: history=%q want 'a'", alternate, margins, string(hist.Char()))
			}
			if got := string(extrasAtRow(term, -1, 4)); got != "́" {
				t.Fatalf("alt=%v margins=%v: history extras=%q want [combining acute]", alternate, margins, got)
			}
			// basco parks at width 1; ghostty widens and migrates the wrap.
			x := 4
			base := cellAt(term, 0, grid.Column(x))
			if base.Char() != '❤' || base.Wide() != grid.WideNarrow {
				t.Fatalf("alt=%v margins=%v: base=%q wide=%v at (4,0) want ❤ narrow (displaywidth divergence)", alternate, margins, string(base.Char()), base.Wide())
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
	return ex.Zerowidth
}
