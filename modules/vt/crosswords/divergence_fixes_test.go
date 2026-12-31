package crosswords

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// Locks the malformed-CSI/SGR divergences the oracle gate (byte-diff over ghostty's fuzz corpus) pinned as reproducible — not corpus-file-dependent.

// Class A — SGR out-of-range color: for any value > 0xFF the whole color is DROPPED — fg/bg/underline-color are left unchanged, NOT mod-256. The RGB form short-circuits in r,g,b order so trailing semicolon params re-enter the SGR loop. Surfaced by the gate (id_000855 `38;5;1938m`; basco emitted `38;5;146m` instead of dropping).
func TestSGROutOfWorkColorDrops(t *testing.T) {
	// Out-of-range 256-index: bg is NOT set (kept default).
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[38;5;1938m")
	if c := template(term).FG; !c.IsDefault() {
		t.Fatalf("38;5;1938m fg=%+v want default (out-of-range dropped, not 146)", c)
	}
	// In-range boundary stays exact.
	feed(term, "\x1b[38;5;255m")
	if c := template(term).FG; c.Kind() != grid.ColorIndexed || c.Index() != 255 {
		t.Fatalf("38;5;255m fg=%+v want Indexed{255}", c)
	}
	// Out-of-range 256-index on the background: prior bg unchanged.
	feed(term, "\x1b[48;5;4m") // bg = Indexed 4
	if c := template(term).BG; c.Kind() != grid.ColorIndexed || c.Index() != 4 {
		t.Fatalf("48;5;4m bg=%+v want Indexed{4}", c)
	}
	feed(term, "\x1b[48;5;300m") // 300 > 0xFF → drop, bg stays Indexed 4
	if c := template(term).BG; c.Kind() != grid.ColorIndexed || c.Index() != 4 {
		t.Fatalf("48;5;300m bg=%+v want unchanged Indexed{4}", c)
	}

	// RGB with an out-of-range first component (field-order short-circuit): `38;2;300;1m` drops the color and the trailing `;1` re-enters the SGR loop as Bold. basco must consume exactly up to the bad component.
	term2 := newTerm(1, 4, 0)
	feed(term2, "\x1b[38;2;300;1m")
	c := template(term2)
	if !c.FG.IsDefault() || !c.Flags.Has(grid.FlagBold) {
		t.Fatalf("38;2;300;1m template=%+v want default fg + Bold (color dropped, ;1→Bold)", c)
	}
}

// Class B — alt-screen enter (DECSET 1049): the cursor POSITION is preserved onto the alt grid (xterm 1049 saves the cursor and switches, it does NOT home it), but the alt screen's cursor TEMPLATE starts DEFAULT (resolved against the alt grid's fresh, empty style set). Earlier basco both homed the cursor AND carried the SGR, so `AB\x1b[?1049hC` put "C" at col 0 instead of col 2.
func TestAltScreenPreservesCursorPosition(t *testing.T) {
	term := newTerm(1, 8, 0)
	feed(term, "AB\x1b[?1049hC")
	// C lands at col 2 (the pre-alt cursor position, preserved).
	if got := string(rowRunes(term, 0)); got != "  C     " {
		t.Fatalf("alt row0=%q want \"  C     \" (cursor position preserved)", got)
	}
	if pos := term.grid.CursorPos(); int(pos.Col) != 3 {
		t.Fatalf("alt cursor col=%d want 3", pos.Col)
	}
	if !term.mode.Has(ModeAltScreen) {
		t.Fatal("?1049h should set AltScreen")
	}
}

// TestAltScreenResetsSGRToDefault locks that the alt screen starts with a default SGR template even when the primary carried non-default SGR into the swap: `31mX\x1b[?1049hC` paints C default on the alt screen, not red.
func TestAltScreenResetsSGRToDefault(t *testing.T) {
	term := newTerm(1, 8, 0)
	feed(term, "\x1b[31mX\x1b[?1049hC") // X (red) on primary; alt enter preserves col1; C default on alt
	cell := term.grid.Row(0).At(1)      // C at col 1
	if cell.Char() != 'C' {
		t.Fatalf("alt col1=%q want 'C'", string(cell.Char()))
	}
	if st := term.grid.StyleContent(cell.StyleID()); !st.FG.IsDefault() {
		t.Fatalf("alt C cell style FG=%+v want default (SGR not carried from primary)", st.FG)
	}
}
