package crosswords

// ghostty_print_parity_test.go: Terminal.zig print/wrap/scroll edges.

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// Upstream Terminal.zig "input with no control characters"
func TestGhosttyPrintNoControlChars(t *testing.T) {
	term := newTerm(5, 10, 100)
	feed(term, "hello")
	assertRow(t, term, 0, "hello", "row0")
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 5 {
		t.Fatalf("cursor=%v want (0,5)", pos)
	}
}

// Upstream Terminal.zig "input with basic wraparound"
func TestGhosttyPrintBasicWraparound(t *testing.T) {
	term := newTerm(40, 5, 100)
	feed(term, "helloworldabc12")
	if pos := term.grid.CursorPos(); pos.Row != 2 || pos.Col != 4 {
		t.Fatalf("cursor=%v want (2,4)", pos)
	}
	if !term.grid.CursorShouldWrap() {
		t.Fatalf("pending wrap must be set")
	}
	if got := term.Format(FormatOptionsPlain()); got != "hello\nworld\nabc12" {
		t.Fatalf("plain=%q want %q", got, "hello\nworld\nabc12")
	}
}

// Upstream Terminal.zig "input that forces scroll"
func TestGhosttyPrintForcesScroll(t *testing.T) {
	term := newTerm(5, 1, 100)
	feed(term, "abcdef")
	if pos := term.grid.CursorPos(); pos.Row != 4 || pos.Col != 0 {
		t.Fatalf("cursor=%v want (4,0)", pos)
	}
	if got := term.Format(FormatOptionsPlain()); got != "b\nc\nd\ne\nf" {
		t.Fatalf("plain=%q want %q", got, "b\nc\nd\ne\nf")
	}
}

// Upstream Terminal.zig "print wide char"
func TestGhosttyPrintWideChar(t *testing.T) {
	term := newTerm(80, 80, 0)
	feed(term, "\U0001F600")
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 2 {
		t.Fatalf("cursor=%v want (0,2)", pos)
	}
	if c := term.grid.Cell(grid.NewPos(0, 0)); c.Char() != 0x1F600 || c.Wide() != grid.WideWide {
		t.Fatalf("cell(0,0)=%q wide=%v want the smiley as WideWide", string(c.Char()), c.Wide())
	}
	if c := term.grid.Cell(grid.NewPos(0, 1)); c.Wide() != grid.WideSpacer {
		t.Fatalf("cell(0,1) wide=%v want WideSpacer", c.Wide())
	}
}

// Upstream Terminal.zig "print wide char at edge creates spacer head"
func TestGhosttyPrintWideCharEdgeSpacerHead(t *testing.T) {
	term := newTerm(10, 10, 0)
	feed(term, "\x1b[1;10H") // row 1, col 10 (1-based)
	feed(term, "\U0001F600")
	if pos := term.grid.CursorPos(); pos.Row != 1 || pos.Col != 2 {
		t.Fatalf("cursor=%v want (1,2)", pos)
	}
	if c := term.grid.Cell(grid.NewPos(0, 9)); c.Wide() != grid.WideLeadingSpacer {
		t.Fatalf("cell(0,9) wide=%v want WideLeadingSpacer (spacer head)", c.Wide())
	}
	if c := term.grid.Cell(grid.NewPos(1, 0)); c.Char() != 0x1F600 || c.Wide() != grid.WideWide {
		t.Fatalf("cell(1,0)=%q wide=%v want the smiley as WideWide", string(c.Char()), c.Wide())
	}
	if c := term.grid.Cell(grid.NewPos(1, 1)); c.Wide() != grid.WideSpacer {
		t.Fatalf("cell(1,1) wide=%v want WideSpacer", c.Wide())
	}
}

// Upstream Terminal.zig "print over wide char at 0,0"
func TestGhosttyPrintOverWideCharAtOrigin(t *testing.T) {
	term := newTerm(80, 80, 0)
	feed(term, "\U0001F600")
	feed(term, "\x1b[1;1H")
	feed(term, "A")
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 1 {
		t.Fatalf("cursor=%v want (0,1)", pos)
	}
	if c := term.grid.Cell(grid.NewPos(0, 0)); c.Char() != 'A' || c.Wide() != grid.WideNarrow {
		t.Fatalf("cell(0,0)=%q wide=%v want narrow A", string(c.Char()), c.Wide())
	}
	if c := term.grid.Cell(grid.NewPos(0, 1)); c.Char() != ' ' || c.Wide() != grid.WideNarrow {
		// crosswords blank cells carry char=' ' (upstream 0) - equivalent.
		t.Fatalf("cell(0,1)=%q wide=%v want blank narrow (the orphaned spacer cleared)", string(c.Char()), c.Wide())
	}
}

// Upstream "print over wide char at col 0 corrupts previous row" (Zig).
func TestGhosttyPrintOverWideCorruptsPreviousRow(t *testing.T) {
	term := newTerm(3, 10, 0)
	feed(term, "中中中中中中中中中中") // ten wide: 5 per row ×2
	feed(term, "\x1b[2;1H")  // row 2, col 1 → grid (1,0), on top of a wide char
	feed(term, "A")
	if c := term.grid.Cell(grid.NewPos(1, 0)); c.Wide() != grid.WideNarrow {
		t.Fatalf("cell(1,0) wide=%v want narrow (just overwritten)", c.Wide())
	}
	if c := term.grid.Cell(grid.NewPos(0, 8)); c.Wide() != grid.WideWide {
		t.Fatalf("cell(0,8) wide=%v want WideWide (previous row's last wide survives)", c.Wide())
	}
	if c := term.grid.Cell(grid.NewPos(0, 9)); c.Wide() != grid.WideSpacer {
		t.Fatalf("cell(0,9) wide=%v want WideSpacer (the pair stays paired)", c.Wide())
	}
}

// Upstream Terminal.zig "print wide char in single-width terminal"
func TestGhosttyPrintWideCharSingleWidthTerminal(t *testing.T) {
	term := newTerm(80, 1, 0)
	feed(term, "\U0001F600")
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 0 {
		t.Fatalf("cursor=%v want (0,0)", pos)
	}
	if !term.grid.CursorShouldWrap() {
		t.Fatalf("pending wrap must be set")
	}
	// Wide char degrades to blank narrow (blank=' ', verdict in ledger).
	if c := term.grid.Cell(grid.NewPos(0, 0)); c.Char() != ' ' || c.Wide() != grid.WideNarrow {
		t.Fatalf("cell(0,0)=%q wide=%v want blank narrow", string(c.Char()), c.Wide())
	}
}

// Terminal.zig "zero-width character at start": bare ZWJ prints nothing.
func TestGhosttyZeroWidthAtStart(t *testing.T) {
	term := newTerm(80, 80, 0)
	feed(term, "\u200d")
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 0 {
		t.Fatalf("cursor=%v want (0,0)", pos)
	}
	if got := term.Format(FormatOptionsPlain()); got != "" {
		t.Fatalf("plain=%q want empty", got)
	}
}

// Upstream "zero-width attaches to pending wrap cell" (PR 12581).
func TestGhosttyZeroWidthAttachesPendingWrap(t *testing.T) {
	term := newTerm(2, 2, 0)
	feed(term, "xå̲") // 'x', 'å' (parks at pending wrap), combining low line
	if got := term.Format(FormatOptionsPlain()); got != "xå̲" {
		t.Fatalf("plain=%q want %q", got, "xå̲")
	}
}

// ghosttyOriginFixture: DECSTBM 3-8, DECSLRM 4-9, DECOM [2,7]x[3,8].
func ghosttyOriginFixture(term *Crosswords) {
	feed(term, "\x1b[3;8r") // DECSTBM
	feed(term, slrm(4, 9))  // DECLRMM + DECSLRM
	feed(term, "\x1b[?6h")  // DECOM
}

// Upstream "setCursorPos saturates overflowing origin offsets" (Zig)
func TestGhosttyCursorPosSaturatesOriginOverflow(t *testing.T) {
	term := newTerm(10, 10, 0)
	ghosttyOriginFixture(term)
	// CSI cannot encode offsets this large; clamp saturates at region edge.
	feed(term, "\x1b[999999;999999H")
	if pos := term.grid.CursorPos(); pos.Row != 7 || pos.Col != 8 {
		t.Fatalf("cursor=%v want (7,8) — saturated at the region's bottom-right", pos)
	}
}

// Upstream Terminal.zig "setCursorRow and setCursorCol in origin mode"
func TestGhosttyCursorRowColInOriginMode(t *testing.T) {
	term := newTerm(10, 10, 0)
	ghosttyOriginFixture(term)
	feed(term, cup(1, 1)) // origin 2;2 → abs (3,3) (rows) / (3,3) (cols)
	feed(term, "\x1b[1G") // CHA col 1 → origin-relative: abs x = left = 3
	if pos := term.grid.CursorPos(); pos.Col != 3 || pos.Row != 3 {
		t.Fatalf("after CHA cursor=%v want (row 3, col 3)", pos)
	}
	feed(term, "\x1b[1d") // VPA row 1 → abs y = top = 2
	if pos := term.grid.CursorPos(); pos.Col != 3 || pos.Row != 2 {
		t.Fatalf("after VPA cursor=%v want (row 2, col 3)", pos)
	}
}

// Terminal.zig "cursorRowRelative and cursorColRelative in origin mode"
func TestGhosttyCursorRelativeInOriginMode(t *testing.T) {
	term := newTerm(10, 10, 0)
	ghosttyOriginFixture(term)
	feed(term, cup(1, 1)) // abs (3,3)
	feed(term, "\x1b[2a") // HPR 2 → abs x = 3+2+1 (= origin col 2 +2) = 6
	if pos := term.grid.CursorPos(); pos.Col != 6 || pos.Row != 3 {
		t.Fatalf("after HPR cursor=%v want (row 3, col 6)", pos)
	}
	feed(term, "\x1b[2e") // VPR 2 → abs y = 5
	if pos := term.grid.CursorPos(); pos.Col != 6 || pos.Row != 5 {
		t.Fatalf("after VPR cursor=%v want (row 5, col 6)", pos)
	}
	// Oversized moves clamp to the region edge.
	feed(term, "\x1b[100a\x1b[100e")
	if pos := term.grid.CursorPos(); pos.Col != 8 || pos.Row != 7 {
		t.Fatalf("after saturating HPR/VPR cursor=%v want (row 7, col 8)", pos)
	}
}

// Terminal.zig "cursorRow/ColRelative stop at screen edge"
func TestGhosttyCursorRelativeStopsAtScreenEdge(t *testing.T) {
	term := newTerm(10, 10, 0)
	feed(term, cup(2, 3)) // origin-free CUP 3;4 → abs (2,3)
	feed(term, "\x1b[2a") // HPR 2 → (2,5)
	feed(term, "\x1b[1e") // VPR 1 → (3,5)
	if pos := term.grid.CursorPos(); pos.Col != 5 || pos.Row != 3 {
		t.Fatalf("cursor=%v want (row 3, col 5)", pos)
	}
	// Oversized moves clamp to the screen edge.
	feed(term, "\x1b[999999a\x1b[999999e")
	if pos := term.grid.CursorPos(); pos.Col != 9 || pos.Row != 9 {
		t.Fatalf("cursor=%v want (9,9)", pos)
	}
}
