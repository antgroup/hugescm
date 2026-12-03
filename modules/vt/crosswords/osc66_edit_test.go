package crosswords

// osc66_edit_test.go — OSC 66 editing-control semantics, each case pinned to the "Interaction with other terminal controls" section of the oracle rst.

import (
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// assertNoBlockAt fails when any cell of the w×h footprint at pos carries block state.
func assertNoBlockAt(t *testing.T, term *Crosswords, pos grid.Pos, w, h int, msg string) {
	t.Helper()
	for dr := range h {
		for dc := range w {
			p := grid.NewPos(grid.Line(int32(int(pos.Row)+dr)), grid.Column(int(pos.Col)+dc))
			c := term.grid.Cell(p)
			if c.Char() != 0 || c.Marks() != 0 || c.ExtrasID() != 0 {
				t.Fatalf("%s: cell %v residue char=%q marks=%x extras=%d", msg, p, c.Char(), c.Marks(), c.ExtrasID())
			}
		}
	}
}

// assertNoBlocksAnywhere fails when any viewport cell carries block state.
func assertNoBlocksAnywhere(t *testing.T, term *Crosswords, msg string) {
	t.Helper()
	for r := 0; r < term.grid.ScreenLines(); r++ {
		for c := 0; c < term.grid.Columns(); c++ {
			cell := term.grid.Cell(grid.NewPos(grid.Line(int32(r)), grid.Column(c)))
			if cell.HasTextBlockRow() || cell.HasTextBlockBelow() {
				t.Fatalf("%s: block follower at (%d,%d)", msg, r, c)
			}
			if id := cell.ExtrasID(); id != 0 {
				if e := term.grid.ExtrasContent(id); e != nil && e.TextBlock.Scale != 0 {
					t.Fatalf("%s: block lead at (%d,%d)", msg, r, c)
				}
			}
		}
	}
}

// assertBlockIntact fails unless exactly one block with the wanted text anchors in the viewport with its full w×h footprint aligned (lead followers + continuation).
func assertBlockIntact(t *testing.T, term *Crosswords, text string, w, h int, msg string) {
	t.Helper()
	var lead grid.Pos
	found := false
	for r := 0; r < term.grid.ScreenLines(); r++ {
		for c := 0; c < term.grid.Columns(); c++ {
			if tb, ok := textBlockAt(term.grid, grid.NewPos(grid.Line(int32(r)), grid.Column(c))); ok && tb.Text == text {
				if found {
					t.Fatalf("%s: block %q anchored twice", msg, text)
				}
				lead, found = grid.NewPos(grid.Line(int32(r)), grid.Column(c)), true
			}
		}
	}
	if !found {
		t.Fatalf("%s: block %q lost", msg, text)
	}
	for dc := 1; dc < w; dc++ {
		if !term.grid.Cell(grid.NewPos(lead.Row, lead.Col+grid.Column(dc))).HasTextBlockRow() {
			t.Fatalf("%s: block %q row follower at col %d lost", msg, text, dc)
		}
	}
	for dr := 1; dr < h; dr++ {
		for dc := range w {
			if !term.grid.Cell(grid.NewPos(lead.Row+grid.Line(int32(dr)), lead.Col+grid.Column(dc))).HasTextBlockBelow() {
				t.Fatalf("%s: block %q continuation cell (%d,%d) lost", msg, text, dr, dc)
			}
		}
	}
}

// assertNoBlockLead fails when a block with the wanted text still anchors anywhere in the viewport (residue check tolerating unrelated shifted-in content).
func assertNoBlockLead(t *testing.T, term *Crosswords, text string, msg string) {
	t.Helper()
	for r := 0; r < term.grid.ScreenLines(); r++ {
		for c := 0; c < term.grid.Columns(); c++ {
			if tb, ok := textBlockAt(term.grid, grid.NewPos(grid.Line(int32(r)), grid.Column(c))); ok && tb.Text == text {
				t.Fatalf("%s: block %q still anchored at (%d,%d)", msg, text, r, c)
			}
		}
	}
}

// assertNoBlockMarkers fails when any cell of the w×h footprint at pos carries block marker bits or block extras, ignoring plain chars (tab glyphs land after the erase).
func assertNoBlockMarkers(t *testing.T, term *Crosswords, pos grid.Pos, w, h int, msg string) {
	t.Helper()
	for dr := range h {
		for dc := range w {
			p := grid.NewPos(grid.Line(int32(int(pos.Row)+dr)), grid.Column(int(pos.Col)+dc))
			c := term.grid.Cell(p)
			if c.HasTextBlockRow() || c.HasTextBlockBelow() {
				t.Fatalf("%s: cell %v keeps a block marker", msg, p)
			}
			if id := c.ExtrasID(); id != 0 {
				if e := term.grid.ExtrasContent(id); e != nil && e.TextBlock.Scale != 0 {
					t.Fatalf("%s: cell %v keeps block extras", msg, p)
				}
			}
		}
	}
}

// assertBlockAt fails unless a block with the wanted text anchors at pos.
func assertBlockAt(t *testing.T, term *Crosswords, pos grid.Pos, text string, msg string) {
	t.Helper()
	tb, ok := blockAt(term, pos)
	if !ok || tb.Text != text {
		t.Fatalf("%s: block at %v = %+v ok=%v, want text %q", msg, pos, tb, ok, text)
	}
}

// TestOSC66ICH pins CSI @ (rst "Insert characters"): blocks intersecting the shifted span erase whole; a block fully inside the span rides the shift intact.
func TestOSC66ICH(t *testing.T) {
	term := newTerm(4, 16, 0)
	feed(term, "\x1b[2;1H")
	feed(term, osc66("s=2:w=2", "M")) // 4x2 block at rows 1-2, cols 0-3
	feed(term, osc66("w=2", "ab"))    // 2x1 block at (1,4)
	feed(term, "\x1b[2;3H")
	feed(term, "\x1b[3@")

	assertNoBlockAt(t, term, grid.NewPos(1, 0), 4, 2, "ICH multi-line intersect")
	assertBlockAt(t, term, grid.NewPos(1, 7), "ab", "ICH single-line shift")

	// Single-line block straddling the insert point.
	term = newTerm(4, 16, 0)
	feed(term, osc66("w=3", "abc"))
	feed(term, osc66("w=3", "def"))
	feed(term, "\x1b[1;5H")
	feed(term, "\x1b[2@")

	assertBlockAt(t, term, grid.NewPos(0, 0), "abc", "ICH block left of the insert survives")
	assertNoBlockAt(t, term, grid.NewPos(0, 3), 3, 1, "ICH split single-line block")
}

// TestOSC66DCH pins CSI P (rst "Delete characters"): blocks astride the cut erase whole; blocks right of the cut shift left intact.
func TestOSC66DCH(t *testing.T) {
	term := newTerm(4, 16, 0)
	feed(term, "\x1b[2;1H")
	feed(term, osc66("s=2:w=2", "M")) // 4x2 at rows 1-2, cols 0-3
	feed(term, osc66("w=2", "ab"))    // (1,4)
	feed(term, osc66("w=2", "cd"))    // (1,6)
	feed(term, "\x1b[2;3H")
	feed(term, "\x1b[2P")

	assertNoBlockLead(t, term, "M", "DCH multi-line intersect")
	assertBlockAt(t, term, grid.NewPos(1, 2), "ab", "DCH shift survivor")
	assertBlockAt(t, term, grid.NewPos(1, 4), "cd", "DCH shift survivor 2")
	assertNoBlockAt(t, term, grid.NewPos(2, 0), 4, 1, "DCH continuation row blank")

	// Single-line block astride the cut at start+count.
	term = newTerm(4, 16, 0)
	feed(term, osc66("w=3", "abc"))
	feed(term, osc66("w=3", "def"))
	feed(term, "\x1b[1;4H")
	feed(term, "\x1b[2P")

	assertBlockAt(t, term, grid.NewPos(0, 0), "abc", "DCH block left of the delete survives")
	assertNoBlockAt(t, term, grid.NewPos(0, 3), 3, 1, "DCH split single-line block")
}

// TestOSC66ECH pins CSI X: any block intersecting the erased cells erases whole, from a first-row cell, the lead itself, and a continuation row (rst "Erase characters").
func TestOSC66ECH(t *testing.T) {
	term := newTerm(4, 16, 0)
	feed(term, osc66("s=2:w=2", "M")) // 4x2 at rows 0-1, cols 0-3
	feed(term, "\x1b[1;3H")
	feed(term, "\x1b[2X")
	assertNoBlockAt(t, term, grid.NewPos(0, 0), 4, 2, "ECH first-row cell")

	feed(term, osc66("s=2:w=2", "M")) // 4x2 at rows 0-1, cols 2-5
	feed(term, "\x1b[1;3H")
	feed(term, "\x1b[1X")
	assertNoBlockAt(t, term, grid.NewPos(0, 2), 4, 2, "ECH lead cell")

	term = newTerm(4, 16, 0)
	feed(term, osc66("s=2:w=2", "M"))
	feed(term, "\x1b[2;2H")
	feed(term, "\x1b[1X")
	assertNoBlockAt(t, term, grid.NewPos(0, 0), 4, 2, "ECH continuation row")
}

// TestOSC66ED pins CSI J: any block intersecting the erased region erases whole, including rows outside the region the block spans (rst "Erase display").
func TestOSC66ED(t *testing.T) {
	// ClearBelow (0): a block astride the cursor row dies whole.
	term := newTerm(4, 16, 0)
	feed(term, osc66("s=2:w=2", "M")) // rows 0-1, cols 0-3
	feed(term, "\x1b[2;3H")
	feed(term, "\x1b[J")
	assertNoBlockAt(t, term, grid.NewPos(0, 0), 4, 2, "ED0 astride row")

	// ClearAbove (1): a block in the wiped rows dies whole.
	term = newTerm(6, 16, 0)
	feed(term, "\x1b[3;1H")
	feed(term, osc66("s=2:w=2", "M")) // rows 2-3
	feed(term, "\x1b[4;3H")
	feed(term, "\x1b[1J")
	assertNoBlockAt(t, term, grid.NewPos(2, 0), 4, 2, "ED1")

	// ClearAll (2): nothing survives in the viewport.
	term = newTerm(4, 16, 0)
	feed(term, osc66("s=2:w=2", "M"))
	feed(term, "\x1b[2J")
	assertNoBlocksAnywhere(t, term, "ED2")
}

// TestOSC66EL pins CSI K: like ECH, any block intersecting the erased cells in the line erases whole (rst "Erase in line").
func TestOSC66EL(t *testing.T) {
	// EL 0 through a first-row follower.
	term := newTerm(4, 16, 0)
	feed(term, osc66("s=2:w=2", "M"))
	feed(term, "\x1b[1;3H")
	feed(term, "\x1b[K")
	assertNoBlockAt(t, term, grid.NewPos(0, 0), 4, 2, "EL0")

	// EL 1 from a continuation row: the first row dies with the block.
	term = newTerm(4, 16, 0)
	feed(term, "\x1b[1;5H")
	feed(term, osc66("s=2:w=2", "M")) // rows 0-1, cols 4-7
	feed(term, "\x1b[2;7H")
	feed(term, "\x1b[1K")
	assertNoBlockAt(t, term, grid.NewPos(0, 4), 4, 2, "EL1")

	// EL 2.
	term = newTerm(4, 16, 0)
	feed(term, osc66("s=2:w=2", "M"))
	feed(term, "\x1b[2K")
	assertNoBlockAt(t, term, grid.NewPos(0, 0), 4, 2, "EL2")
}

// TestOSC66IL pins CSI L (rst "Insert lines"): blocks split by the insert line or the screen bottom erase whole; a clear block below rides the shift.
func TestOSC66IL(t *testing.T) {
	// Split at y: the block's second row sits on the insert line.
	term := newTerm(6, 16, 0)
	feed(term, "\x1b[2;1H")
	feed(term, osc66("s=2:w=2", "M")) // rows 1-2
	feed(term, "\x1b[3;1H")
	feed(term, "\x1b[1L")
	assertNoBlockAt(t, term, grid.NewPos(1, 0), 4, 2, "IL split at y")

	// Bottom cut: after the insert the block's rows run past the screen bottom.
	term = newTerm(6, 16, 0)
	feed(term, "\x1b[4;1H")
	feed(term, osc66("s=2:w=2", "M")) // rows 3-4
	feed(term, "\x1b[1;1H")
	feed(term, "\x1b[3L")
	assertNoBlockAt(t, term, grid.NewPos(3, 0), 4, 2, "IL bottom cut")

	// Intact: a block clear of both cuts moves down with its rows, aligned.
	term = newTerm(6, 16, 0)
	feed(term, "\x1b[3;1H")
	feed(term, osc66("s=2:w=2", "M")) // rows 2-3
	feed(term, "\x1b[1;1H")
	feed(term, "\x1b[1L")
	assertBlockAt(t, term, grid.NewPos(3, 0), "M", "IL survivor")
	for c := range 4 {
		if !term.grid.Cell(grid.NewPos(4, grid.Column(c))).HasTextBlockBelow() {
			t.Fatalf("IL survivor continuation cell (4,%d) lost its marker", c)
		}
	}
}

// TestOSC66DL pins CSI M: any block intersecting the deleted lines erases whole; a block below the deleted span rides the shift intact (rst "Delete lines").
func TestOSC66DL(t *testing.T) {
	term := newTerm(6, 16, 0)
	feed(term, "\x1b[2;1H")
	feed(term, osc66("s=2:w=2", "M")) // rows 1-2
	feed(term, "\x1b[4;1H")
	feed(term, osc66("s=2:w=2", "N")) // rows 3-4
	feed(term, "\x1b[3;1H")
	feed(term, "\x1b[1M")

	assertNoBlockLead(t, term, "M", "DL intersect")
	assertBlockAt(t, term, grid.NewPos(2, 0), "N", "DL survivor")
	for c := range 4 {
		if !term.grid.Cell(grid.NewPos(3, grid.Column(c))).HasTextBlockBelow() {
			t.Fatalf("DL survivor continuation cell (3,%d) lost its marker", c)
		}
	}
}

// TestOSC66Scroll pins the scroll story (rst-silent for SU/SD, implied by IL/DL): blocks ride their rows atomically; a block crossing the bottom cutoff erases.
func TestOSC66Scroll(t *testing.T) {
	// Printing scroll: the block rides up whole, alignment preserved.
	term := newTerm(6, 8, 0)
	feed(term, "\x1b[3;1H")
	feed(term, osc66("s=2:w=2", "M")) // rows 2-3
	feed(term, "\x1b[6;1H")
	feed(term, "\r\n\r\n")
	assertBlockAt(t, term, grid.NewPos(0, 0), "M", "scroll survivor")
	for c := range 4 {
		if !term.grid.Cell(grid.NewPos(1, grid.Column(c))).HasTextBlockBelow() {
			t.Fatalf("scroll survivor continuation cell (1,%d) lost its marker", c)
		}
	}

	// Bottom cutoff: the block's last row blanks on the scroll, so it erases whole.
	term = newTerm(6, 8, 0)
	feed(term, "\x1b[5;1H")
	feed(term, osc66("s=2:w=2", "M")) // rows 4-5
	feed(term, "\x1b[6;1H")
	feed(term, "\r\n")
	assertNoBlockAt(t, term, grid.NewPos(3, 0), 4, 2, "scroll bottom cutoff")

	// SD (CSI T): a block moves down whole.
	term = newTerm(6, 8, 0)
	feed(term, osc66("s=2:w=2", "M")) // rows 0-1
	feed(term, "\x1b[1T")
	assertBlockAt(t, term, grid.NewPos(1, 0), "M", "SD survivor")
	for c := range 4 {
		if !term.grid.Cell(grid.NewPos(2, grid.Column(c))).HasTextBlockBelow() {
			t.Fatalf("SD survivor continuation cell (2,%d) lost its marker", c)
		}
	}
}

// TestOSC66ResizeReflow pins the resize story (rst: resize may lose blocks): blocks torn by reflow surgery are lost whole; untouched blocks ride the row moves.
func TestOSC66ResizeReflow(t *testing.T) {
	// Column shrink: a block crossing the new width dies before the cells wrap; one whose rows all fit rides intact.
	term := newTerm(6, 16, 0)
	feed(term, "\x1b[2;5H")           // (1,4)
	feed(term, osc66("s=2:w=1", "M")) // 2x2 at rows 1-2, cols 4-5
	feed(term, "\x1b[4;9H")           // (3,8)
	feed(term, osc66("s=2:w=3", "N")) // 6x2 at rows 3-4, cols 8-13
	feed(term, "\x1b[1;1H")           // park the cursor inside the new width
	term.SetSize(6, 6)
	assertBlockAt(t, term, grid.NewPos(1, 4), "M", "shrink survivor")
	assertNoBlockLead(t, term, "N", "shrink width victim")
	for c := 4; c <= 5; c++ {
		if !term.grid.Cell(grid.NewPos(2, grid.Column(c))).HasTextBlockBelow() {
			t.Fatalf("shrink survivor continuation cell (2,%d) lost its marker", c)
		}
	}

	// Column grow: a multi-row block astride a merging wrapped row erases; a detached block rides the shift intact.
	term = newTerm(6, 10, 0)
	feed(term, strings.Repeat("x", 25)) // wrapped paragraph, rows 0-2
	feed(term, "\x1b[3;7H")
	feed(term, osc66("s=2:w=1", "M")) // 2x2 at rows 2-3, cols 6-7 — astride the merge
	term.SetSize(6, 16)
	assertNoBlocksAnywhere(t, term, "grow merge tear")

	term = newTerm(6, 10, 0)
	feed(term, strings.Repeat("x", 25))
	feed(term, "\x1b[5;1H")
	feed(term, osc66("s=2:w=1", "M")) // rows 4-5, clear of the merges
	term.SetSize(6, 16)
	assertBlockIntact(t, term, "M", 2, 2, "grow survivor")

	// Row shrink: a block astride the kept-range cuts erases; a block fully inside the kept range rides intact.
	term = newTerm(8, 10, 0)
	feed(term, "\x1b[2;1H")
	feed(term, osc66("s=2:w=1", "M")) // rows 1-2
	feed(term, "\x1b[5;1H")
	feed(term, osc66("s=2:w=1", "N")) // rows 4-5, astride the drop cut at row 5
	feed(term, "\x1b[5;1H")           // cursor row 4 → push 1, kept [1,5)
	term.SetSize(4, 10)
	assertBlockAt(t, term, grid.NewPos(0, 0), "M", "row-shrink survivor")
	assertNoBlockAt(t, term, grid.NewPos(3, 0), 2, 1, "row-shrink cut victim")
}

// TestOSC66CursorInsideBlock pins the spec cursor rule: movement stays single-cell and may rest on any cell of a block, placeholders included, without disturbing it.
func TestOSC66CursorInsideBlock(t *testing.T) {
	term := newTerm(4, 16, 0)
	feed(term, osc66("s=2:w=2", "M")) // 4x2 at rows 0-1
	feed(term, "\x1b[1;3H")           // onto a first-row follower
	if pos := term.grid.CursorPos(); pos != (grid.Pos{Row: 0, Col: 2}) {
		t.Fatalf("CUP inside block = %v, want (0,2)", pos)
	}
	feed(term, "\x1b[C") // CUF: one cell, no skip to the block edge
	if pos := term.grid.CursorPos(); pos != (grid.Pos{Row: 0, Col: 3}) {
		t.Fatalf("CUF from inside block = %v, want (0,3)", pos)
	}
	feed(term, "\x1b[D") // CUB back: single cell again
	if pos := term.grid.CursorPos(); pos != (grid.Pos{Row: 0, Col: 2}) {
		t.Fatalf("CUB from inside block = %v, want (0,2)", pos)
	}
	feed(term, "\x1b[2;3H") // onto a continuation cell
	feed(term, "\x1b[D")
	if pos := term.grid.CursorPos(); pos != (grid.Pos{Row: 1, Col: 1}) {
		t.Fatalf("CUB on continuation row = %v, want (1,1)", pos)
	}
	assertBlockAt(t, term, grid.NewPos(0, 0), "M", "cursor traffic kept the block")
	for _, p := range []grid.Pos{grid.NewPos(0, 3), grid.NewPos(1, 0), grid.NewPos(1, 3)} {
		if c := term.grid.Cell(p); !c.HasTextBlockRow() && !c.HasTextBlockBelow() {
			t.Fatalf("block cell %v lost its marker after cursor traffic", p)
		}
	}
}

// TestOSC66HTOverBlock pins HT painting onto a block cell: the owner erases whole before the tab glyph lands (spec-silent: HT treated as an overwrite).
func TestOSC66HTOverBlock(t *testing.T) {
	term := newTerm(4, 16, 0)
	feed(term, osc66("s=2:w=2", "M")) // 4x2 at cols 0-3
	feed(term, "\x1b[1;3H")           // onto a first-row follower
	feed(term, "\t")
	assertNoBlockMarkers(t, term, grid.NewPos(0, 0), 4, 2, "HT over block")
	if got := term.grid.Cell(grid.NewPos(0, 2)).Char(); got != '\t' {
		t.Fatalf("tab glyph = %q, want '\\t'", got)
	}
	for _, p := range []grid.Pos{grid.NewPos(0, 0), grid.NewPos(0, 1), grid.NewPos(0, 3), grid.NewPos(1, 0), grid.NewPos(1, 3)} {
		if c := term.grid.Cell(p); c.Char() != 0 {
			t.Fatalf("HT left residue at %v: %q", p, c.Char())
		}
	}
}

// TestOSC66DECALNClearsBlocks pins the whole-screen fill: DECALN overwrites every cell, so block state cannot survive it (spec-silent: fills erase blocks wholesale).
func TestOSC66DECALNClearsBlocks(t *testing.T) {
	term := newTerm(4, 8, 0)
	feed(term, osc66("s=2:w=2", "M"))
	feed(term, "\x1b#8")
	assertNoBlocksAnywhere(t, term, "DECALN")
	if got := term.grid.Cell(grid.NewPos(0, 0)).Char(); got != 'E' {
		t.Fatalf("DECALN cell = %q, want 'E'", got)
	}
}

// TestOSC66PrintOverwriteRule2 pins overwrite rule ② (rst overwritten-block rules): text over a block's top-left cell erases the whole block before it lands.
func TestOSC66PrintOverwriteRule2(t *testing.T) {
	term := newTerm(4, 12, 0)
	feed(term, osc66("s=2:w=2", "ab"))
	feed(term, "\x1b[1;1Hzz")
	assertNoBlocksAnywhere(t, term, "rule ② lead overwrite")
	assertRow(t, term, 0, "zz", "rule ②: new text after the erase")
}

// TestOSC66PrintStopsBulkAtBlockCells pins the bulk print's block gate: a run bulks only up to the first block cell; the block cell itself rides the per-rune rules.
func TestOSC66PrintStopsBulkAtBlockCells(t *testing.T) {
	term := newTerm(4, 12, 0)
	feed(term, "\x1b[2;5H")
	feed(term, osc66("s=1:w=1", "R")) // 1x1 block mid-row
	feed(term, "\x1b[2;1H")
	feed(term, "abcdefg")
	assertRow(t, term, 1, "abcdefg", "bulk prefix, then the gated per-rune tail")
	assertNoBlocksAnywhere(t, term, "the block cell erased under the incoming rune")
}

// TestOSC66PrintOverwriteRule3 pins overwrite rule ③: any top-row touch replaces the whole block, then the incoming text lands (kitty's clear-then-write order).
func TestOSC66PrintOverwriteRule3(t *testing.T) {
	term := newTerm(4, 12, 0)
	feed(term, osc66("s=2:w=2", "ab"))
	feed(term, "\x1b[1;3Hzz")
	assertNoBlocksAnywhere(t, term, "rule ③ row-follower overwrite")
	assertRow(t, term, 0, "  zz", "rule ③: whole block cleared, text at the touch point")
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 4 {
		t.Fatalf("rule ③ cursor = %v, want (0,4)", pos)
	}
}

// TestOSC66PrintOverwriteRule4 pins overwrite rule ④ (kitty move_cursor_past_multicell): a print on a continuation-row cell skips past the body cells, DECAWM-independent.
func TestOSC66PrintOverwriteRule4(t *testing.T) {
	term := newTerm(4, 12, 0)
	feed(term, osc66("s=2:w=2", "pq"))
	feed(term, "\x1b[2;4Hz") // cursor (1,3): a body cell of pq
	assertRow(t, term, 1, "    z", "rule ④: write lands past the body cells")
	assertBlockIntact(t, term, "pq", 4, 2, "rule ④ leaves the block whole")
	feed(term, "89") // the stream rides the bulk path past the block
	assertRow(t, term, 1, "    z89", "rule ④: stream continues correctly")
}

// TestOSC66PrintOverwriteRule4Wrap pins rule ④'s row-tail hop: body cells at the edge make the skip wrap onward (spec: it exists to enable wrapping across block rows).
func TestOSC66PrintOverwriteRule4Wrap(t *testing.T) {
	term := newTerm(4, 12, 0)
	feed(term, osc66("s=2:w=3", "ab")) // 6x2 at (0,0), body row 1 cols 0-5
	feed(term, osc66("s=2:w=3", "cd")) // 6x2 at (0,6), body row 1 cols 6-11
	feed(term, "\x1b[2;2Hxy")          // (1,1): the hop crosses both body rows, wraps, lands row 2
	assertRow(t, term, 1, "", "rule ④ wrap: body row untouched")
	assertRow(t, term, 2, "xy", "rule ④ wrap: write lands on the next row")
	assertBlockIntact(t, term, "ab", 6, 2, "rule ④ wrap keeps ab whole")
	assertBlockIntact(t, term, "cd", 6, 2, "rule ④ wrap keeps cd whole")
}

// TestOSC66PrintOverwriteRule1OnBodyCell pins overrun rule ① on a body cell: the mark joins the block lead, not the follower (kitty draw_combining_char walks back).
func TestOSC66PrintOverwriteRule1OnBodyCell(t *testing.T) {
	term := newTerm(4, 12, 0)
	feed(term, osc66("s=2:w=1", "a"))
	feed(term, "\x1b[2;3H") // cursor (1,2), target cell (1,1) is a body cell
	feed(term, "\xcc\x81")  // U+0301
	cell := term.grid.Cell(grid.NewPos(0, 0))
	e := term.grid.ExtrasContent(cell.ExtrasID())
	if e == nil || e.TextBlock.Scale != 2 || len(e.Zerowidth) != 1 || e.Zerowidth[0] != 0x0301 {
		t.Fatalf("rule ①: mark not on the lead: %+v", e)
	}
	if id := term.grid.Cell(grid.NewPos(1, 1)).ExtrasID(); id != 0 {
		t.Fatalf("rule ①: body cell kept the mark (extras id %d)", id)
	}
}

// TestOSC66PlaceSkipsBodyCellsInLandingSpan pins rule ④ at placement (kitty move_cursor_past_multicell): a landing window over foreign body cells hops past.
func TestOSC66PlaceSkipsBodyCellsInLandingSpan(t *testing.T) {
	term := newTerm(6, 12, 0)
	feed(term, "ab")                   // park the cursor at col 2
	feed(term, osc66("s=2:w=2", "bb")) // 4x2 at (0,2): rows 0-1, cols 2-5
	feed(term, "\x1b[2;1H")            // (1,0): clean cell left of bb's body
	feed(term, osc66("s=2:w=2", "cc")) // 4-wide window covers bb's body cells
	assertBlockIntact(t, term, "bb", 4, 2, "the hop leaves bb whole")
	assertBlockAt(t, term, grid.NewPos(1, 6), "cc", "the hop carried the landing past bb")
}

// TestOSC66PlaceNukesBodyUnderFootprint pins the placement-span nuke (kitty handle_fixed_width_multicell_command, screen.c:1800-1806): a body cell under the footprint erases its block whole, never split across the boundary.
func TestOSC66PlaceNukesBodyUnderFootprint(t *testing.T) {
	term := newTerm(6, 12, 0)
	feed(term, "\x1b[2;1H")           // (1,0)
	feed(term, osc66("s=2:w=1", "T")) // 2x2 at (1,0): rows 1-2, body row 2
	feed(term, "\x1b[1;4r")           // scroll region rows 0-3 (homes the cursor)
	feed(term, "\x1b[5;1H")           // (4,0), below the region: the fit lift alone moves the cursor
	feed(term, osc66("s=2:w=1", "c"))
	assertNoBlockLead(t, term, "T", "the lift landed on T's body row: nuked whole")
	assertBlockAt(t, term, grid.NewPos(2, 0), "c", "the new block lands on the cleared ground")
}
