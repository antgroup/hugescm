package vt

// renderstate_block_test.go — OSC 66 block hydration through copyRow: roles, lead back-references and the fail-closed sentinel, per docs/vt/vt-contract.md §8.

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

func block66(meta, payload string) string {
	return "\x1b]66;" + meta + ";" + payload + "\x1b\\"
}

// requireBlockRef asserts one cell's hydrated block ref.
func requireBlockRef(t *testing.T, rs *RenderState, line, col int, role grid.BlockRole, leadLine, leadCol int, label string) {
	t.Helper()
	rc := rs.Cell(line, col)
	if rc.Block.Role != role || int(rc.Block.Line) != leadLine || int(rc.Block.Col) != leadCol {
		t.Fatalf("%s: cell (%d,%d) block = %+v, want role %d lead (%d,%d)", label, line, col, rc.Block, role, leadLine, leadCol)
	}
}

func TestRenderState_OSC66BlockHydration(t *testing.T) {
	s := newTestSurface(t, 20, 6)
	rs := s.NewRenderState()
	rs.Update()
	s.Inject([]byte("\x1b[H" + block66("s=2:w=2", "AB"))) // 4 cols × 2 rows anchored at (0,0)
	rs.Update()

	lead := rs.Cell(0, 0)
	if !lead.IsBlockLead() {
		t.Fatalf("lead cell (0,0) = %+v", lead.Block)
	}
	if lead.Extra == nil || lead.Extra.Block().Scale != 2 || lead.Extra.Block().Width != 2 || lead.Extra.Block().Text != "AB" {
		t.Fatalf("lead params = %+v", lead.Extra)
	}
	if lead.C != 'A' {
		t.Fatalf("lead char = %q", lead.C)
	}
	// Geometry: s*w columns × s rows, derived via the exported extent helper.
	w, h := s.term.TextBlockExtent(lead.Extra.Block())
	if w != 4 || h != 2 {
		t.Fatalf("extent = %dx%d, want 4x2", w, h)
	}
	requireBlockRef(t, rs, 0, 0, grid.BlockLead, 0, 0, "lead")

	// Same-row followers point at the lead; continuation-row followers too.
	for c := 1; c < 4; c++ {
		requireBlockRef(t, rs, 0, c, grid.BlockFollowerRow, 0, 0, "row follower")
		rc := rs.Cell(0, c)
		if !rc.IsBlockFollower() || rc.C != 0 || rc.Extra != nil {
			t.Fatalf("row follower (0,%d) = %+v char %q extra %v", c, rc.Block, rc.C, rc.Extra != nil)
		}
		requireBlockRef(t, rs, 1, c, grid.BlockFollowerBelow, 0, 0, "below follower")
	}
	requireBlockRef(t, rs, 1, 0, grid.BlockFollowerBelow, 0, 0, "below follower under lead")

	// Roles live in Block only: no block mark rides RenderCell.Flags (bit 16 was unrepresentable there).
	for l := range 2 {
		for c := range 4 {
			if f := rs.Cell(l, c).Flags; f&grid.FlagTextBlockRow != 0 {
				t.Fatalf("cell (%d,%d): FlagTextBlockRow leaked into Flags", l, c)
			}
		}
	}
	// A plain cell outside the block stays BlockNone.
	requireBlockRef(t, rs, 3, 7, grid.BlockNone, 0, 0, "outside")
	if rs.Cell(3, 7).IsBlockFollower() || rs.Cell(3, 7).IsBlockLead() {
		t.Fatal("outside cell reported block membership")
	}

	// Frozen-row discipline: an idle Update reuses the rows verbatim, refs included.
	before := rs.Row(0)
	rs.Update()
	if &rs.Row(0)[0] != &before[0] {
		t.Fatal("clean row was recopied by the idle Update")
	}
	if rs.Cell(0, 2).Block != (grid.BlockRef{Role: grid.BlockFollowerRow, Line: 0, Col: 0}) {
		t.Fatalf("frozen row lost its block ref: %+v", rs.Cell(0, 2).Block)
	}
}

// TestRenderState_OSC66AdjacentSameParamBlocks pins the ambiguity resistance: two identical blocks side by side resolve followers by position, not by params.
func TestRenderState_OSC66AdjacentSameParamBlocks(t *testing.T) {
	s := newTestSurface(t, 20, 6)
	rs := s.NewRenderState()
	rs.Update()
	s.Inject([]byte("\x1b[H" + block66("s=2", "ab"))) // w=0 split: block "a" at col 0, block "b" at col 2
	rs.Update()

	requireBlockRef(t, rs, 0, 0, grid.BlockLead, 0, 0, "block a lead")
	requireBlockRef(t, rs, 0, 1, grid.BlockFollowerRow, 0, 0, "block a follower")
	requireBlockRef(t, rs, 1, 0, grid.BlockFollowerBelow, 0, 0, "block a below")
	requireBlockRef(t, rs, 0, 2, grid.BlockLead, 0, 2, "block b lead")
	requireBlockRef(t, rs, 0, 3, grid.BlockFollowerRow, 0, 2, "block b follower")
	requireBlockRef(t, rs, 1, 3, grid.BlockFollowerBelow, 0, 2, "block b below")

	// Both leads carry their own cluster; same shape, different text.
	if a, b := rs.Cell(0, 0).Extra.Block(), rs.Cell(0, 2).Extra.Block(); a.Text != "a" || b.Text != "b" {
		t.Fatalf("split leads = %q / %q", a.Text, b.Text)
	}
}

// TestRenderState_OSC66FollowerUnresolvable pins the fail-closed sentinel: scrolls erase straddling blocks whole and leads never cross the viewport top, so an unresolvable follower only arises from broken structure (or direct grid surgery).
func TestRenderState_OSC66FollowerUnresolvable(t *testing.T) {
	g := grid.New(2, 8, 0)
	row := g.Raw().Row(0)
	row.Put(3, grid.MakeCell('p', 0, 0, 0, grid.WideNarrow)) // no block above: broken structure
	row2 := g.Raw().Row(1)
	row2.Put(3, grid.MakeCell(0, 0, 0, grid.FlagTextBlockBelow, grid.WideNarrow))

	rs := &RenderState{}
	top := rs.copyRow(g, row, 0)
	rs.rows = [][]grid.RenderCell{top}
	below := rs.copyRow(g, row2, 1)
	if below[3].Block.Role != grid.BlockFollowerBelow {
		t.Fatalf("unresolvable follower role = %+v", below[3].Block)
	}
	if below[3].Block.Line >= 0 {
		t.Fatalf("unresolvable follower ref = %+v, want Line < 0", below[3].Block)
	}
}

// TestRenderState_IncrementalMatchesFullSnapshot_OSC66Blocks drives block placements, overwrites, edits and scrolls through the incremental-vs-oracle drive.
func TestRenderState_IncrementalMatchesFullSnapshot_OSC66Blocks(t *testing.T) {
	s := newTestSurface(t, 24, 8)
	inc := s.NewRenderState()
	inc.Update()
	driveEquivalence(t, s, inc, []driveStep{
		injectStep("wide block placed", "\x1b[H"+block66("s=3:w=2", "XY")),
		injectStep("split frame blocks", block66("s=2", "abcd")),
		injectStep("overwrite a lead (rule 2)", "\x1b[1;1H"+block66("s=2:w=1", "Z")),
		injectStep("DCH through a block", "\x1b[1;2H\x1b[2P"),
		injectStep("ECH over a follower", "\x1b[2;2H\x1b[3X"),
		{label: "scroll into history", apply: func(*testing.T, *Surface) { s.Scroll(2) }},
		nopStep("idle while scrolled: refs must not go stale"),
		{label: "scroll back to live", apply: func(*testing.T, *Surface) { s.Scroll(-2) }},
		injectStep("EL clears the block row", "\x1b[1;1H\x1b[2K"),
		injectStep("plain text after blocks", "plain\r\n"),
	})
}

func TestRenderState_OSC66BlockRefsFollowScrollRotation(t *testing.T) {
	s := newTestSurface(t, 20, 5)
	rs := s.NewRenderState()
	rs.Update()
	s.Inject([]byte("\x1b[2;1H" + block66("s=2:w=2", "AB"))) // block at rows 1..2
	rs.Update()
	requireBlockRef(t, rs, 1, 0, grid.BlockLead, 1, 0, "before scroll")
	s.Inject([]byte("\x1b[5;1H\n")) // output scroll up by one row
	rs.Update()

	full := s.NewRenderState()
	full.Update()
	for l := range 5 {
		for c := range 20 {
			if got, want := rs.Cell(l, c).Block, full.Cell(l, c).Block; got != want {
				t.Fatalf("cell (%d,%d) block=%+v, want %+v after rotation", l, c, got, want)
			}
		}
	}
	requireBlockRef(t, rs, 0, 0, grid.BlockLead, 0, 0, "lead after scroll")
	requireBlockRef(t, rs, 1, 0, grid.BlockFollowerBelow, 0, 0, "follower after scroll")
}
