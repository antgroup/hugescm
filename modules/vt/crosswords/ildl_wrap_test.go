package crosswords

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// ildl_wrap_test.go — IL/DL move rows whole, so the wrap claim above the moved band goes stale the moment its successor is gone: the claim must drop (copy would join lines that were never one line, a reflow would fuse them; xterm keeps the stale flag, VTE/iTerm2/ghostty drop it — ghostty #15309).

// wrapRow feeds a line that soft-wraps into the next row and returns the wrap of row0's last cell.
func wrapRow(term *Crosswords) {
	feed(term, "ABA") // 2 cols: row0 "AB"+wrap, row1 "A"
}

func TestDLRelinquishesWrapAbove(t *testing.T) {
	term := newTerm(6, 2, 0)
	wrapRow(term)
	feed(term, "\r\nX\r\nY\r\nZ") // rows 2,3,4
	if !cellAt(term, 0, 1).WrapLine() {
		t.Fatalf("setup: row0 wrap missing")
	}
	feed(term, "\x1b[2;1H") // row1 — the wrapped successor
	feed(term, "\x1b[M")    // DL 1
	if c := cellAt(term, 0, 1); c.WrapLine() {
		t.Fatalf("row0 still claims a soft wrap after its successor was deleted")
	}
	if got := string(rowRunes(term, grid.Line(1))); got != "X " {
		t.Fatalf("rows moved wrong after DL: row1 = %q want %q", got, "X ")
	}
}

func TestILRelinquishesWrapAbove(t *testing.T) {
	term := newTerm(6, 2, 0)
	wrapRow(term)
	feed(term, "\r\nX\r\nY") // rows 2,3
	if !cellAt(term, 0, 1).WrapLine() {
		t.Fatalf("setup: row0 wrap missing")
	}
	feed(term, "\x1b[2;1H") // row1 — the wrapped successor
	feed(term, "\x1b[L")    // IL 1: blank row now follows row0
	if c := cellAt(term, 0, 1); c.WrapLine() {
		t.Fatalf("row0 still claims a soft wrap into a fresh blank")
	}
	if got := string(rowRunes(term, grid.Line(2))); got != "A " {
		t.Fatalf("rows moved wrong after IL: row2 = %q want %q (the old successor band shifts down)", got, "A ")
	}
}

func TestWrapIntactWithoutILDL(t *testing.T) {
	term := newTerm(6, 2, 0)
	wrapRow(term)
	feed(term, "\r\nX") // plain print on the successor row never touches the claim
	if !cellAt(term, 0, 1).WrapLine() {
		t.Fatalf("row0 lost its wrap without any IL/DL")
	}
}

// The last moved row also needs its claim dropped: its old successor left the region.
func TestILRelinquishesWrapOnMovedTail(t *testing.T) {
	term := newTerm(6, 2, 0)
	feed(term, "A\r\nB\r\nC\r\nD\r\nE\r\nF")
	term.grid.CellMut(grid.NewPos(4, 1)).SetWrapLine(true)
	feed(term, "\x1b[3;1H\x1b[L") // IL 1 at row2: old row4 lands at row5
	if cellAt(term, 5, 1).WrapLine() {
		t.Fatalf("moved tail still claims a soft wrap after IL")
	}
}

func TestDLRelinquishesWrapOnMovedTail(t *testing.T) {
	term := newTerm(6, 2, 0)
	feed(term, "A\r\nB\r\nC\r\nD\r\nE\r\nF")
	term.grid.CellMut(grid.NewPos(5, 1)).SetWrapLine(true)
	feed(term, "\x1b[3;1H\x1b[M") // DL 1 at row2: old row5 lands at row4, followed by a blank
	if cellAt(term, 4, 1).WrapLine() {
		t.Fatalf("moved tail still claims a soft wrap after DL")
	}
}
