package crosswords

// Guardrail tests for the style/pen machinery (style-table sweep contract first, lazy pen next). Companion to grid/style_test.go (table-level pins).

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// TestPrintStrBulkMarksStyled pins the may-reference bit: the PrintStr bulk fast path writes styled cells through Row.MutRange, which the style sweep gates on Row.Styled — an unmarked row would let the sweep free live ids under the lazy pen (the sweep-side machinery itself is pinned at grid/style_test.go).
func TestPrintStrBulkMarksStyled(t *testing.T) {
	term := newTerm(4, 40, 100)
	feed(term, "\x1b[38;5;196m"+"ABCD EFGH") // bulk segment with a styled pen
	if !term.grid.Row(0).Styled {
		t.Fatal("bulk PrintStr write did not mark the row's Styled may-reference bit")
	}
}

// TestSGRBurstIdempotentNoIntern pins the lazy pen: re-sending the same SGR attribute must not churn the style table once the pen value stops changing (per-dispatch interning grew the table once per redundant token).
func TestSGRBurstIdempotentNoIntern(t *testing.T) {
	term := newTerm(4, 40, 100)
	feed(term, "\x1b[31mX") // a distinct pen, materialized once
	before := term.grid.StyleTableLen()
	feed(term, "\x1b[31m\x1b[31m\x1b[31m")
	if after := term.grid.StyleTableLen(); after != before {
		t.Fatalf("idempotent SGR burst grew the style table: %d -> %d", before, after)
	}
}

// TestSGRWithoutPrintDefersIntern pins the write-time materialization: an attribute burst with no cell write must leave the style table untouched — transient in-between styles never pollute it (the per-dispatch scheme interned each one). The table is warmed first so the sentinel slot doesn't skew the Len deltas (Len is len(slots)-1; a nil table reports -1).
func TestSGRWithoutPrintDefersIntern(t *testing.T) {
	term := newTerm(4, 40, 100)
	feed(term, "\x1b[31mB") // warm the table (sentinel + one live slot)
	base := term.grid.StyleTableLen()
	feed(term, "\x1b[1;31m\x1b[48;2;1;2;3m\x1b[4m\x1b[2m\x1b[34m")
	if after := term.grid.StyleTableLen(); after != base {
		t.Fatalf("SGR-only burst interned %d styles", after-base)
	}
	feed(term, "A") // the write materializes exactly one pen
	if count := term.grid.StyleTableLen() - base; count != 1 {
		t.Fatalf("one styled write interned %d styles, want 1", count)
	}
}

// TestSwapAltCopyCursorRestylesIntoDestination pins the ?47/?1047 fix: the copied cursor carries the pen VALUE, re-interned into the destination grid's table — a verbatim template copy resolved against the wrong table (stale or default) ever since the style ids went table-local (1B/1C).
func TestSwapAltCopyCursorRestylesIntoDestination(t *testing.T) {
	red := grid.Color{Kind: grid.ColorNamed, Named: grid.NamedRed}
	term := newTerm(4, 40, 0)
	feed(term, "\x1b[31mX")
	feed(term, "\x1b[?47h") // swap; cursor (pos + SGR pen) copied onto the alt grid
	if st := template(term); st.FG != red {
		t.Fatalf("after ?47h pen lost: %+v", st.FG)
	}
	feed(term, "Y")
	pos := term.grid.CursorPos()
	if got := term.grid.StyleContent(term.grid.Cell(grid.NewPos(pos.Row, pos.Col-1)).StyleID()).FG; got != red {
		t.Fatalf("cell written after ?47h not red: %+v", got)
	}
	feed(term, "\x1b[?47l") // swap back: symmetric copy returns the primary pen
	if st := template(term); st.FG != red {
		t.Fatalf("after ?47l pen lost: %+v", st.FG)
	}
}

// TestSwapAlt1049PenZeroed documents the ?1049 contract (red line: crane does NOT carry the pen into the alt screen — upstream does; recorded so a future convergence is a deliberate act against this test + oracle-full, not drift).
func TestSwapAlt1049PenZeroed(t *testing.T) {
	term := newTerm(4, 40, 0)
	feed(term, "\x1b[31m")
	feed(term, "\x1b[?1049h")
	if st := template(term); !st.FG.IsDefault() {
		t.Fatalf("?1049h alt template should start default, got %+v", st.FG)
	}
}

// TestSGRColorStreamReentry pins the semicolon-stream re-entry contract (the parseSGRColor short-circuit): a color component past 0xFF aborts the color WITHOUT consuming the rest of its stream, and the trailing parameters re-enter the SGR loop exactly where the aborted color stopped — `38;2;300;1m` must still apply Bold via the trailing `;1`.
func TestSGRColorStreamReentry(t *testing.T) {
	blue := grid.Color{Kind: grid.ColorNamed, Named: grid.NamedBlue}
	term := newTerm(4, 40, 100)
	feed(term, "\x1b[38;2;300;1mX") // fg dropped (>255), trailing ;1 → Bold
	st := template(term)
	if st.FG.Kind != grid.ColorDefault {
		t.Fatalf("38;2;300 must drop the color (short-circuit), got %+v", st.FG)
	}
	if st.Flags.Has(grid.FlagBold) == false {
		t.Fatal("trailing ;1 after an aborted color must apply Bold")
	}
	feed(term, "\x1b[m\x1b[38;5;300;34mY") // indexed dropped, trailing 34 → named blue
	st2 := template(term)
	if st2.FG != blue {
		t.Fatalf("38;5;300 must drop, trailing 34 apply: %+v", st2.FG)
	}
	if st2.Flags.Has(grid.FlagBold) {
		t.Fatal("new parse must not leak the previous Bold")
	}
}

// TestPenSurvivesResizeWithPendingSync pins the F3 fix: a pen set but never materialized (no print after the SGR) must survive a line-changing resize — the resize's internal fills run under the taken default template and must not consume the pen's dirty flag, or the first print after the resize comes out default-styled (the R2 lazy-pen regression the review found).
func TestPenSurvivesResizeWithPendingSync(t *testing.T) {
	red := grid.Color{Kind: grid.ColorNamed, Named: grid.NamedRed}
	term := newTerm(4, 40, 100)
	feed(term, "\x1b[31m") // pending, not materialized
	term.SetSize(300, 40)  // growth exhausts scrollback → ScrollUp fires inside
	feed(term, "X")
	pos := term.grid.CursorPos()
	cell := term.grid.Cell(grid.NewPos(pos.Row, pos.Col-1))
	if got := term.grid.StyleContent(cell.StyleID()).FG; got != red {
		t.Fatalf("post-resize print lost the pending pen: %+v", got)
	}
	// The resize fills themselves stay default (the fill runs under a taken zero template) — scrollback rows created by the growth must not carry the red pen.
	for l := range 20 {
		for col := range 40 {
			if l == int(pos.Row) && col == int(pos.Col)-1 {
				continue // the printed X itself
			}
			c := term.grid.Cell(grid.NewPos(grid.Line(l), grid.Column(col)))
			if !c.IsEmpty() {
				t.Fatalf("resize fill carried the pen style at (%d,%d): %q", l, col, c.Char())
			}
		}
	}
}

// TestSwapAltCopyCursorReinternsExtras pins the F4 fix: an OSC 8 link open across a ?47 swap must carry its CONTENT into the destination table — not its id swapping between grids who number slots differently (losing the link on a fresh table; grafting the wrong URI once the other table's ids collide).
func TestSwapAltCopyCursorReinternsExtras(t *testing.T) {
	term := newTerm(4, 40, 0)
	// Primary: open link A (primary table slot 1), print under it.
	feed(term, "\x1b]8;;http://A\x07A")
	feed(term, "\x1b[?47h") // enter alt with A still open (template carries it)
	// Alt table: slot 1 is free — B interns AT 1, which the old verbatim template ride would alias back onto the primary.
	feed(term, "\x1b]8;;http://B\x07")
	feed(term, "\x1b[?47l") // swap back with B open on the now-primary grid
	feed(term, "Z")         // Z lands under B's hyperlink
	pos := term.grid.CursorPos()
	z := term.grid.Cell(grid.NewPos(pos.Row, pos.Col-1))
	ext := term.grid.ExtrasContent(z.ExtrasID())
	if ext == nil || ext.Hyperlink == nil || ext.Hyperlink.URI() != "http://B" {
		uri := "<nil>"
		if ext != nil && ext.Hyperlink != nil {
			uri = ext.Hyperlink.URI()
		}
		t.Fatalf("Z under link B resolved %q (the A/B slot alias)", uri)
	}
	// And the primary's own link A cell never changed.
	aCell := term.grid.Cell(grid.NewPos(0, 0))
	aExt := term.grid.ExtrasContent(aCell.ExtrasID())
	if aCell.Char() != 'A' || aExt == nil || aExt.Hyperlink == nil || aExt.Hyperlink.URI() != "http://A" {
		t.Fatalf("primary link-A cell corrupted: %q %+v", aCell.Char(), aExt)
	}
}
