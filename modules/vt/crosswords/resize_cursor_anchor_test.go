package crosswords

// resize_cursor_anchor_test.go pins the resize cursor-content-anchor: the cursor
// is an identity pointing at a cell, remapped by the column reflow (ghostty
// 321a32a42/e0e57281d, #15141 pin-follow model). The anchor must survive a
// combined rows+cols resize, a two-phase resize, and a plain column shrink;
// the grow-unwrap case is the NB contract the old arm already got right.

import (
	"testing"
)

// anchored runs one reflow-anchoring scenario: new 3×6 term with scrollback,
// feed, cup (0-based), the resize sequence, then the rune under the cursor.
func anchored(t *testing.T, sizes [][2]int, payload string, cupRow, cupCol int) (rune, struct {
	row, col int
}) {
	t.Helper()
	term := newTerm(3, 6, 9)
	feed(term, payload)
	feed(term, cup(cupRow, cupCol))
	for _, s := range sizes {
		term.SetSize(s[0], s[1])
	}
	pos := term.grid.CursorPos()
	cell := term.grid.Cell(pos)
	type out = struct{ row, col int }
	return rune(cell.Char()), out{row: int(pos.Row), col: int(pos.Col)}
}

func wantAnchor(t *testing.T, name string, sizes [][2]int, payload string, row, col int, ch rune) {
	t.Helper()
	got, pos := anchored(t, sizes, payload, row, col)
	if got != ch {
		t.Errorf("%s: cursor at {%d,%d} holds %q, want %q", name, pos.row, pos.col, got, ch)
	}
}

// TestResizeCursorAnchorCombo: a combined 3×6→5×3 resize (rows grow pulling
// scrollback down, cols shrink in the same SetSize) keeps the cursor on its cell.
func TestResizeCursorAnchorCombo(t *testing.T) {
	wantAnchor(t, "combo", [][2]int{{5, 3}},
		"1ABCD\r\n2EFGH\r\n3IJKL\r\n4ABCD\r\n6EFGH", 2, 0, '6')
}

// TestResizeCursorAnchorTwoPhase: the same shape reached in two SetSize calls
// (rows first, then cols) must anchor identically to the combined one.
func TestResizeCursorAnchorTwoPhase(t *testing.T) {
	wantAnchor(t, "two-phase", [][2]int{{5, 6}, {5, 3}},
		"1ABCD\r\n2EFGH\r\n3IJKL\r\n4ABCD\r\n6EFGH", 2, 0, '6')
}

// TestResizeCursorAnchorShrinkPlain: a pure column shrink with no rows change
// also remaps the anchor (the 4-line feed parks the bottom row on 'Z'; the cup
// targets the '6' line above it).
func TestResizeCursorAnchorShrinkPlain(t *testing.T) {
	wantAnchor(t, "shrink-plain", [][2]int{{4, 3}},
		"ABCDEF\r\nGHIJKL\r\n6EFGH\r\nZ", 1, 0, '6')
}

// TestResizeCursorAnchorGrowUnwrap: growing rows over a non-wrapped grid keeps
// the old arm's answer (NB contract, green before this battery existed).
func TestResizeCursorAnchorGrowUnwrap(t *testing.T) {
	wantAnchor(t, "grow-unwrap", [][2]int{{5, 6}},
		"ABCDEF\r\nGHIJKL\r\n6EFGH", 2, 0, '6')
}
