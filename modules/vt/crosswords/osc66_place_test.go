package crosswords

// osc66_place_test.go — OSC 66 grid placement, each case pinned to the section of docs/knowledge/kitty-text-sizing-protocol.rst it exercises (the oracle rst).

import (
	"strconv"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// osc66 feeds one text-sizing frame: metadata;p1;p2 joined as the frame body.
func osc66(meta, payload string) string {
	return "\x1b]66;" + meta + ";" + payload + "\x1b\\"
}

// blockAt resolves the TextBlock anchored at pos (lead cells only).
func blockAt(term *Crosswords, pos grid.Pos) (grid.TextBlock, bool) {
	return textBlockAt(term.grid, pos)
}

// TestOSC66PlaceSplitGeometry pins the "How it works" w=0 example: the normal cell split, each cell upgraded to an s by s block, cursor advancing s per cell in-row.
func TestOSC66PlaceSplitGeometry(t *testing.T) {
	term := newTerm(4, 12, 0)
	feed(term, osc66("s=2", "ab"))

	for i, want := range []struct {
		col  int
		text string
	}{
		{0, "a"},
		{2, "b"},
	} {
		lead, ok := blockAt(term, grid.NewPos(0, grid.Column(want.col)))
		if !ok {
			t.Fatalf("block %d: no TextBlock lead at (0,%d)", i, want.col)
		}
		if lead.Text != want.text || lead.Scale != 2 || lead.Width != 0 {
			t.Fatalf("block %d lead = %+v", i, lead)
		}
		// The lead holds the payload's first rune; same-row cells right of it are followers, the row below continuation (the lead carries no marker itself).
		if got := term.grid.Cell(grid.NewPos(0, grid.Column(want.col))).Char(); got != rune(want.text[0]) {
			t.Fatalf("block %d lead char = %q", i, got)
		}
		if term.grid.Cell(grid.NewPos(0, grid.Column(want.col))).HasTextBlockRow() {
			t.Fatalf("block %d lead carries a follower marker", i)
		}
		follow := term.grid.Cell(grid.NewPos(0, grid.Column(want.col+1)))
		if !follow.HasTextBlockRow() || follow.HasTextBlockBelow() || follow.Char() != 0 {
			t.Fatalf("block %d row follower = %v/%v/%q", i, follow.HasTextBlockRow(), follow.HasTextBlockBelow(), follow.Char())
		}
		below := term.grid.Cell(grid.NewPos(1, grid.Column(want.col)))
		if !below.HasTextBlockBelow() || below.Char() != 0 {
			t.Fatalf("block %d below follower = %v/%q", i, below.HasTextBlockBelow(), below.Char())
		}
	}
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 4 {
		t.Fatalf("cursor = %v, want (0,4)", pos)
	}
	if !term.grid.Row(0).Dirty() || !term.grid.Row(1).Dirty() {
		t.Fatalf("placed rows not dirty")
	}
}

// TestOSC66PlaceWideGraphemeBlock pins the w=0 wide-char shape: both cells of a width-2 grapheme upgrade into one block u*s wide by s tall (the glyph renders once).
func TestOSC66PlaceWideGraphemeBlock(t *testing.T) {
	term := newTerm(4, 12, 0)
	feed(term, osc66("s=2", "\U0001F408")) // 🐈

	lead, ok := blockAt(term, grid.NewPos(0, 0))
	if !ok {
		t.Fatal("no lead for the wide-grapheme block")
	}
	if lead.Text != "\U0001F408" || lead.Scale != 2 {
		t.Fatalf("lead = %+v", lead)
	}
	w, h := term.TextBlockExtent(lead)
	if w != 4 || h != 2 {
		t.Fatalf("extent = %dx%d, want 4x2", w, h)
	}
	for _, c := range []int{1, 2, 3} {
		if !term.grid.Cell(grid.NewPos(0, grid.Column(c))).HasTextBlockRow() {
			t.Fatalf("top-row follower at %d missing", c)
		}
		if term.grid.Cell(grid.NewPos(1, grid.Column(c))).HasTextBlockBelow() == false {
			t.Fatalf("below follower at %d missing", c)
		}
	}
	if pos := term.grid.CursorPos(); pos.Col != 4 {
		t.Fatalf("cursor = %v, want col 4 (s * width 2)", pos)
	}
}

// TestOSC66PlaceExplicitWidth pins the w>0 shape: the whole frame payload renders in one s*w by s block ("How it works", non-zero w).
func TestOSC66PlaceExplicitWidth(t *testing.T) {
	term := newTerm(4, 12, 0)
	feed(term, osc66("s=2:w=3", "abc"))

	lead, ok := blockAt(term, grid.NewPos(0, 0))
	if !ok {
		t.Fatal("no lead for the explicit-width block")
	}
	if lead.Width != 3 || lead.Text != "abc" {
		t.Fatalf("lead = %+v", lead)
	}
	if w, h := term.TextBlockExtent(lead); w != 6 || h != 2 {
		t.Fatalf("extent = %dx%d, want 6x2", w, h)
	}
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 6 {
		t.Fatalf("cursor = %v, want (0,6)", pos)
	}
}

// TestOSC66PlaceScaleOnePlainPrint pins the backwards-compatibility shape: s=1 w=0 is plain text (spec intro: fully backwards compatible), no block markers or extras.
func TestOSC66PlaceScaleOnePlainPrint(t *testing.T) {
	term := newTerm(4, 12, 0)
	feed(term, osc66("s=1", "ab"))

	assertRow(t, term, 0, "ab", "scale-1 frame")
	for _, p := range []grid.Pos{grid.NewPos(0, 0), grid.NewPos(0, 1)} {
		c := term.grid.Cell(p)
		if c.ExtrasID() != 0 || c.Marks() != 0 {
			t.Fatalf("cell %v carries block state: extras=%d marks=%x", p, c.ExtrasID(), c.Marks())
		}
	}
}

// TestOSC66PlaceOversizeDiscard pins "Wrapping and overwriting behavior": a block larger than the screen is discarded whole, cursor untouched.
func TestOSC66PlaceOversizeDiscard(t *testing.T) {
	term := newTerm(4, 6, 0)
	feed(term, osc66("s=2:w=4", "x")) // 8 columns wide on a 6-column screen
	if pos := term.grid.CursorPos(); pos.Col != 0 {
		t.Fatalf("width overflow: cursor moved to %v", pos)
	}
	if _, ok := blockAt(term, grid.NewPos(0, 0)); ok {
		t.Fatal("width overflow: block placed anyway")
	}

	term = newTerm(3, 12, 0)
	feed(term, osc66("s=4", "x")) // 4 rows tall on a 3-row screen
	if pos := term.grid.CursorPos(); pos.Col != 0 {
		t.Fatalf("height overflow: cursor moved to %v", pos)
	}
	if _, ok := blockAt(term, grid.NewPos(0, 0)); ok {
		t.Fatal("height overflow: block placed anyway")
	}

	term = newTerm(4, 12, 0)
	feed(term, "\x1b[1;2r") // region height 2: a 3-row block is oversized even on a 4-row screen
	feed(term, osc66("s=3", "x"))
	if _, ok := blockAt(term, grid.NewPos(0, 0)); ok {
		t.Fatal("region-height overflow: block placed anyway")
	}
}

// TestOSC66PlaceScrollsToFit pins the kitty vertical fit (screen.c:1786-1797): scroll to free lines, lift the cursor onto the block's top row, land whole.
func TestOSC66PlaceScrollsToFit(t *testing.T) {
	term := newTerm(4, 12, 0)
	feed(term, "A\r\nB\r\nC\r\nD") // rows A..D, cursor at (3,1)
	feed(term, osc66("s=2", "x"))  // 2 rows tall: needs one scrolled line

	assertRow(t, term, 0, "B", "scroll-to-fit moved row B up")
	assertRow(t, term, 1, "C", "scroll-to-fit moved row C up")
	lead, ok := blockAt(term, grid.NewPos(2, 1))
	if !ok || lead.Scale != 2 {
		t.Fatalf("no block at the lifted anchor (2,1): ok=%v", ok)
	}
	if !term.grid.Cell(grid.NewPos(3, 1)).HasTextBlockBelow() {
		t.Fatal("block continuation row missing at (3,1)")
	}
	if pos := term.grid.CursorPos(); pos != (grid.Pos{Row: 2, Col: 3}) {
		t.Fatalf("cursor = %v, want (2,3)", pos)
	}
}

// TestOSC66PlaceBelowRegionLifts pins the rare kitty arm (screen.c:1793): a cursor below the scroll region lifts onto the freed rows without scrolling anything.
func TestOSC66PlaceBelowRegionLifts(t *testing.T) {
	term := newTerm(4, 12, 0)
	feed(term, "A\r\nB\r\nC\r\nD")
	feed(term, "\x1b[1;2r") // region rows 0-1; DECSTBM homes the cursor
	feed(term, "\x1b[4;3H") // below the region, col 2
	feed(term, osc66("s=2", "x"))

	assertRow(t, term, 2, "C", "rows below the region must not scroll")
	assertRow(t, term, 3, "D", "rows below the region must not scroll")
	if _, ok := blockAt(term, grid.NewPos(0, 2)); !ok {
		t.Fatal("block did not lift into the region bottom")
	}
	if pos := term.grid.CursorPos(); pos != (grid.Pos{Row: 0, Col: 4}) {
		t.Fatalf("cursor = %v, want (0,4)", pos)
	}
}

// TestOSC66PlaceWrap pins the DECAWM-on wrapping rule: no room for s*w on the line, so the cursor moves to the start of the next line and the block draws there.
func TestOSC66PlaceWrap(t *testing.T) {
	term := newTerm(4, 6, 0)
	feed(term, "\x1b[1;4H")
	feed(term, osc66("s=2:w=2", "x")) // 4 wide, 2 free at col 3

	lead, ok := blockAt(term, grid.NewPos(1, 0))
	if !ok {
		t.Fatal("block did not wrap to the next line")
	}
	if w, _ := term.TextBlockExtent(lead); w != 4 {
		t.Fatalf("wrapped block width = %d", w)
	}
	if pos := term.grid.CursorPos(); pos != (grid.Pos{Row: 1, Col: 4}) {
		t.Fatalf("cursor = %v, want (1,4)", pos)
	}
}

// TestOSC66PlaceNoWrapMoveBack pins the DECAWM-off rule: the cursor moves back as far as needed to fit s*w cells and the block draws there.
func TestOSC66PlaceNoWrapMoveBack(t *testing.T) {
	term := newTerm(4, 6, 0)
	feed(term, "\x1b[?7l")
	feed(term, "\x1b[1;4H")
	feed(term, osc66("s=2:w=2", "x"))

	if _, ok := blockAt(term, grid.NewPos(0, 2)); !ok {
		t.Fatal("block did not move back to fit")
	}
	if _, ok := blockAt(term, grid.NewPos(1, 0)); ok {
		t.Fatal("block wrapped despite DECAWM off")
	}
	if pos := term.grid.CursorPos(); pos != (grid.Pos{Row: 0, Col: 5}) {
		t.Fatalf("cursor = %v, want parked (0,5)", pos)
	}
	if !term.grid.CursorShouldWrap() {
		t.Fatal("DECAWM-off fit at the edge does not park like Print")
	}
}

// TestOSC66OverwriteLeadErasesBlock pins overwrite rule ②: overwriting the top-left cell erases the entire multicell.
func TestOSC66OverwriteLeadErasesBlock(t *testing.T) {
	term := newTerm(4, 8, 0)
	feed(term, osc66("s=2:w=2", "xx"))
	feed(term, "\x1b[1;1H")
	feed(term, osc66("w=1", "Q"))

	if got := term.grid.Cell(grid.NewPos(0, 0)).Char(); got != 'Q' {
		t.Fatalf("new cell = %q", got)
	}
	for _, p := range []grid.Pos{
		grid.NewPos(0, 1), grid.NewPos(0, 2), grid.NewPos(0, 3),
		grid.NewPos(1, 0), grid.NewPos(1, 1), grid.NewPos(1, 2), grid.NewPos(1, 3),
	} {
		c := term.grid.Cell(p)
		if c.Char() != 0 || c.Marks() != 0 || c.ExtrasID() != 0 {
			t.Fatalf("old block cell %v not erased: char=%q marks=%x extras=%d", p, c.Char(), c.Marks(), c.ExtrasID())
		}
	}
}

// TestOSC66OverwriteTopRowSpaces pins overwrite rule ③: overwriting any first-row cell replaces the whole block with blanks (wide-char backwards compatibility).
func TestOSC66OverwriteTopRowSpaces(t *testing.T) {
	term := newTerm(4, 8, 0)
	feed(term, osc66("s=2:w=2", "xx"))
	feed(term, "\x1b[1;3H") // first-row follower of the old block
	feed(term, osc66("w=1", "Q"))

	if got := term.grid.Cell(grid.NewPos(0, 2)).Char(); got != 'Q' {
		t.Fatalf("new cell = %q", got)
	}
	if _, ok := blockAt(term, grid.NewPos(0, 0)); ok {
		t.Fatal("old lead survived a first-row overwrite")
	}
	for _, p := range []grid.Pos{grid.NewPos(0, 0), grid.NewPos(0, 1), grid.NewPos(0, 3), grid.NewPos(1, 0), grid.NewPos(1, 3)} {
		if c := term.grid.Cell(p); c.Char() != 0 || c.Marks() != 0 {
			t.Fatalf("old block cell %v not blanked: char=%q marks=%x", p, c.Char(), c.Marks())
		}
	}
}

// TestOSC66OverwriteBelowRowSkips pins overwrite rule ④: a landing on a continuation-row cell moves the cursor past that block's cells on the row, DECAWM-independent.
func TestOSC66OverwriteBelowRowSkips(t *testing.T) {
	term := newTerm(4, 8, 0)
	feed(term, osc66("s=3:w=1", "x")) // 3 wide, 3 tall at (0,0)
	feed(term, "\x1b[2;2H")           // continuation-row cell of the old block
	feed(term, osc66("w=1", "Q"))

	if got := term.grid.Cell(grid.NewPos(1, 3)).Char(); got != 'Q' {
		t.Fatalf("landing did not skip past the block row: cell (1,3) = %q", got)
	}
	if pos := term.grid.CursorPos(); pos != (grid.Pos{Row: 1, Col: 4}) {
		t.Fatalf("cursor = %v, want (1,4)", pos)
	}
	// The old block's cells on that row stay intact.
	if _, ok := blockAt(term, grid.NewPos(0, 0)); !ok {
		t.Fatal("old lead lost")
	}
	for _, c := range []int{0, 1, 2} {
		if !term.grid.Cell(grid.NewPos(1, grid.Column(c))).HasTextBlockBelow() {
			t.Fatalf("old block cell (1,%d) lost its marker", c)
		}
	}
}

// TestOSC66CombiningAttachesToBlockLead pins overwrite rule ①: a combining frame joins the preceding multicell, resolving a follower to its lead; the block survives COW.
func TestOSC66CombiningAttachesToBlockLead(t *testing.T) {
	term := newTerm(4, 8, 0)
	feed(term, osc66("s=2", "e"))
	feed(term, osc66("s=2", "́")) // combining acute alone

	lead := term.grid.Cell(grid.NewPos(0, 0))
	if !lead.HasGrapheme() {
		t.Fatal("attached mark did not set the grapheme marker")
	}
	e := term.grid.ExtrasContent(lead.ExtrasID())
	if e == nil || len([]rune(e.ZeroWidth)) != 1 || []rune(e.ZeroWidth)[0] != 0x0301 {
		t.Fatalf("lead extras = %+v, want one U+0301", e)
	}
	if e.Block().Scale != 2 || e.Block().Text != "e" {
		t.Fatalf("TextBlock lost across the attach: %+v", e.Block())
	}
	if w, h := term.TextBlockExtent(e.Block()); w != 2 || h != 2 {
		t.Fatalf("extent drifted after attach: %dx%d", w, h)
	}
}

// TestOSC66AdjacentIdenticalBlocks pins walk correctness across identical adjacent blocks (interned extras content is shared, so walks must run on the marker bits).
func TestOSC66AdjacentIdenticalBlocks(t *testing.T) {
	term := newTerm(4, 8, 0)
	feed(term, osc66("s=2:w=1", "x"))
	feed(term, osc66("s=2:w=1", "x"))

	// Rule ③ at block B's top-row follower erases B only.
	feed(term, "\x1b[1;4H")
	feed(term, osc66("w=1", "Q"))
	if _, ok := blockAt(term, grid.NewPos(0, 2)); ok {
		t.Fatal("block B survived")
	}
	if _, ok := blockAt(term, grid.NewPos(0, 0)); !ok {
		t.Fatal("block A erased by B's overwrite")
	}
	if !term.grid.Cell(grid.NewPos(1, 1)).HasTextBlockBelow() {
		t.Fatal("block A's continuation cell disturbed")
	}

	// Rule ④ at B's continuation row skips past B, not into A.
	feed(term, "\x1b[1;3H")
	feed(term, osc66("s=2:w=1", "x")) // re-place B at cols 2-3
	feed(term, "\x1b[2;3H")
	feed(term, osc66("w=1", "Q"))
	if got := term.grid.Cell(grid.NewPos(1, 4)).Char(); got != 'Q' {
		t.Fatalf("rule ④ skip crossed blocks: (1,4) = %q", got)
	}
}

// TestOSC66BlockOverWideCharSeam pins block/wide-char coexistence: a block write over one half of a wide pair repairs the orphaned half like the print paths do.
func TestOSC66BlockOverWideCharSeam(t *testing.T) {
	term := newTerm(4, 8, 0)
	feed(term, "你")
	feed(term, "\x1b[1;2H") // onto the spacer half
	feed(term, osc66("w=1", "Q"))

	lead := term.grid.Cell(grid.NewPos(0, 0))
	if lead.Wide() != grid.WideNarrow || lead.Char() != 0 {
		t.Fatalf("orphaned wide lead not repaired: char=%q wide=%v", lead.Char(), lead.Wide())
	}
	if got := term.grid.Cell(grid.NewPos(0, 1)).Char(); got != 'Q' {
		t.Fatalf("block cell = %q", got)
	}
}

// TestOSC66WrapMultiBlockFrame pins per-character wrapping inside one w=0 frame; the move_cursor_past_multicell hop carries the wrapped cursor past body rows.
func TestOSC66WrapMultiBlockFrame(t *testing.T) {
	term := newTerm(4, 6, 0)
	feed(term, osc66("s=2", "abcdef"))

	for i, c := range []rune("abcdef") {
		row, col := (i/3)*2, (i%3)*2
		lead, ok := blockAt(term, grid.NewPos(grid.Line(int32(row)), grid.Column(col)))
		if !ok || lead.Text != string(c) {
			t.Fatalf("block %q not at (%d,%d): ok=%v", c, row, col, ok)
		}
	}
}

// TestOSC66RISClearsBlocks pins that block state lives only in cells, so RIS clears it.
func TestOSC66RISClearsBlocks(t *testing.T) {
	term := newTerm(4, 8, 0)
	feed(term, osc66("s=2:w=2", "x"))
	feed(term, "\x1bc")

	if c := term.grid.Cell(grid.NewPos(0, 0)); c.Char() != 0 || c.ExtrasID() != 0 || c.Marks() != 0 {
		t.Fatalf("RIS left block residue: char=%q extras=%d marks=%x", c.Char(), c.ExtrasID(), c.Marks())
	}
	if pos := term.grid.CursorPos(); pos != (grid.Pos{}) {
		t.Fatalf("cursor = %v after RIS", pos)
	}
}

// TestOSC66PlaceDefersToDECSLRM pins the margin interplay (kitty screen_scroll is full-width, no left/right margins): region-height fit gate, full-width fit scroll, margin-edge blocks wrap inside the slice.
func TestOSC66PlaceDefersToDECSLRM(t *testing.T) {
	term := newTerm(6, 12, 0)
	feed(term, "\x1b[?69h\x1b[1;5r\x1b[2;10s")
	feed(term, "\x1b[5;1HM") // full-width marker outside the slice, on the region's last row
	feed(term, "\x1b[5;5H")  // (4,4), inside the slice
	feed(term, osc66("s=2:w=1", "k"))
	if got := term.grid.Cell(grid.NewPos(3, 0)).Char(); got != 'M' {
		t.Fatalf("fit scroll moved the column slice, not whole rows: (3,0) = %q", got)
	}
	assertBlockAt(t, term, grid.NewPos(3, 4), "k", "block lifted to the freed region rows")
	feed(term, osc66("s=6:w=1", "T")) // taller than the 5-row region
	assertNoBlockLead(t, term, "T", "region-oversize block dropped whole")
	feed(term, "\x1b[3;10H") // (2,9): a 2-wide block would cross marginRightEx
	feed(term, osc66("s=2:w=1", "w"))
	assertBlockAt(t, term, grid.NewPos(3, 1), "w", "margin-edge block wrapped inside the slice")
	if _, ok := blockAt(term, grid.NewPos(2, 9)); ok {
		t.Fatal("block crossed the right margin instead of wrapping")
	}
	assertBlockIntact(t, term, "k", 2, 2, "earlier block survives the margin wrap")
}

// TestOSC66PlaceAbandonsWholeWhenExtrasExhausted pins the extras-table failure path: a refused lead slot lands nothing (a lead-less marker body is wreckage), cursor holds.
func TestOSC66PlaceAbandonsWholeWhenExtrasExhausted(t *testing.T) {
	// grid.ExtrasAlloc tops out at 65535 live slots, so exhaust it with one unique lead alloc per frame, payloads tiled 2x2 on one screen.
	const cols, perRow = 512, 256
	term := newTerm(514, cols, 0)
	var b strings.Builder
	for i := range 65540 {
		b.WriteString(osc66("s=2:w=1", strconv.Itoa(i)))
	}
	feed(term, b.String())
	leads := 0
	for r := 0; r < term.grid.ScreenLines(); r++ {
		for c := range cols {
			if _, ok := textBlockAt(term.grid, grid.NewPos(grid.Line(int32(r)), grid.Column(c))); ok {
				leads++
			}
		}
	}
	if leads != 65535 {
		t.Fatalf("leads = %d, want the 65535 the id space holds", leads)
	}
	assertBlockIntact(t, term, "0", 2, 2, "first block intact under the flood")
	assertBlockIntact(t, term, "65534", 2, 2, "last placed block intact")
	if c := term.grid.Cell(grid.NewPos(510, grid.Column(510))); c.Char() != 0 || c.HasTextBlockRow() || c.ExtrasID() != 0 {
		t.Fatalf("abandoned frame leaked cells: char=%q", c.Char())
	}
	want := grid.NewPos(510, grid.Column(510))
	if pos := term.grid.CursorPos(); pos != want {
		t.Fatalf("cursor = %v, want the hold at %v after the abandoned frames", pos, want)
	}
}

// TestOSC66PlaceMarginSliceDiscardsOversizedBlock pins the DECAWM-off back-up guard: with DECSLRM armed a block wider than the right-margin slice must fail closed like the wrap-on arm — backing up past column 0 used to set a negative cursor and panic row.At.
func TestOSC66PlaceMarginSliceDiscardsOversizedBlock(t *testing.T) {
	term := newTerm(4, 12, 0)
	feed(term, "\x1b[?69h\x1b[1;10s\x1b[?7l")
	feed(term, osc66("s=4:w=3", "X")) // 12 cells wide against a 10-cell margin slice
	if _, ok := blockAt(term, grid.NewPos(0, grid.Column(0))); ok {
		t.Fatalf("oversized block placed inside the margin slice")
	}
	if p := term.grid.CursorPos(); int(p.Col) < 0 || int(p.Col) >= 10 {
		t.Fatalf("cursor escaped the margin slice: col=%d", p.Col)
	}
}

// TestOSC66PlaceMarginSliceKeepsLeftGutter pins the shared left-margin edge: a block that back-spaces to fit must fail closed rather than write into the left gutter (the self-review reproduction: marginLeft=7, cursor col 8, a 4-cell block back-ups to col 6).
func TestOSC66PlaceMarginSliceKeepsLeftGutter(t *testing.T) {
	term := newTerm(4, 12, 0)
	feed(term, "\x1b[?69h\x1b[8;10s\x1b[?7l\x1b[1;9H")
	feed(term, osc66("s=4:w=1", "X"))
	for c := range 7 {
		if _, ok := blockAt(term, grid.NewPos(0, grid.Column(c))); ok {
			t.Fatalf("block crossed the left margin: lead at col %d", c)
		}
	}
}
