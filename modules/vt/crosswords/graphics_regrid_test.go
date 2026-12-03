package crosswords

// The regrid remap (graphics_store.go's regridGraphics): a SetSize reflow re-anchors the inline placements onto the rows their content landed on instead of dropping them. Rows move through the exact [grid.ReflowRemap] (column pass) plus the absolute-row frame algebra (line passes); rows the reflow consumed drop the placement; the transmit store never comes here.  Anchor expectations below were derived against grid/resize.go's actual ring mechanics (decreaseScrollLimit/ShrinkLines trim the deepest-history side, ShrinkVisibleLines+Rotate free the newest viewport rows) — not guessed from the resize comments.

import (
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/graphics"
)

func placeTestGraphicAt(term *Crosswords, id graphics.GraphicID, row, col int) {
	term.graphics = append(term.graphics, graphics.PlacedImage{
		ID:        id,
		AnchorRow: row,
		AnchorCol: col,
	})
}

// A column shrink re-wraps the anchor's row content; the placement rides the wrap (row-precise remap). The reflow pushes the split row's first half one row into history (the re-wrapped text needs one extra screen row), so the b-row — the anchor's row — keeps its screen row.
func TestRegridShrinkColsRidesWrappedRow(t *testing.T) {
	term := New(4, 20, 10, CursorShapeBlock)
	id := graphics.NewGraphicID(graphics.AtlasImageKey(7))
	term.PrintStr(strings.Repeat("a", 20)) // fills row 0 to the last column (wrap latched)
	term.PrintStr(strings.Repeat("b", 10)) // the first b wraps onto row 1, col 0
	placeTestGraphic(term, id, 1)
	term.SetSize(4, 10) // re-wrap: the a-row splits, the b-row stays on screen row 1
	if row, ok := graphicAnchor(term, id); !ok || row != 1 {
		t.Fatalf("shrunk reflow anchor = (%d, %v), want (1, true) (the b row's new home)", row, ok)
	}
}

// An overhang anchor clamps to the new right edge (ghostty's no-reflow pin clamp, PageList.zig:2834) instead of stranding past it.
func TestRegridShrinkColsClampsOverhangAnchor(t *testing.T) {
	term := New(4, 20, 10, CursorShapeBlock)
	id := graphics.NewGraphicID(graphics.AtlasImageKey(8))
	placeTestGraphicAt(term, id, 0, 15)
	term.SetSize(4, 10)
	if p := term.graphics[0]; p.AnchorCol != 9 {
		t.Fatalf("overhang anchor col = %d, want 9 (cols-1)", p.AnchorCol)
	}
	if p := term.graphics[0]; p.AnchorRow != 0 {
		t.Fatalf("overhang anchor row = %d, want 0 (its row survived the reflow)", p.AnchorRow)
	}
}

// A column grow REJOINS soft-wrapped rows; a placement anchored on the continuation row moves up onto the merged row.
func TestRegridGrowColsRidesJoinedRow(t *testing.T) {
	term := New(4, 10, 10, CursorShapeBlock)
	id := graphics.NewGraphicID(graphics.AtlasImageKey(9))
	term.PrintStr(strings.Repeat("a", 20)) // row 0 wraps into row 1
	placeTestGraphic(term, id, 1)
	term.SetSize(4, 20) // join: the 20 a's re-fuse onto row 0
	if row, ok := graphicAnchor(term, id); !ok || row != 0 {
		t.Fatalf("joined reflow anchor = (%d, %v), want (0, true)", row, ok)
	}
}

// A column shrink whose reflow spills the ring: rows that survived land in history and keep their placement (re-anchored); a row whose reflowed half went off the ring drops its placement (the window check against the post-reflow ring frame).
func TestRegridRingSpillSplit(t *testing.T) {
	term := New(4, 20, 2, CursorShapeBlock) // ring cap = 2 history + 4 lines
	kept := graphics.NewGraphicID(graphics.AtlasImageKey(10))
	dropped := graphics.NewGraphicID(graphics.AtlasImageKey(11))
	term.PrintStr(strings.Repeat("a", 20)) // fills row 0 (wrap latched)
	term.PrintStr(strings.Repeat("b", 20)) // wraps onto row 1, fills it (wrap latched)
	term.PrintStr(strings.Repeat("c", 20)) // wraps onto row 2, fills it
	placeTestGraphicAt(term, dropped, 0, 0)
	placeTestGraphicAt(term, kept, 1, 0)
	term.SetSize(4, 10) // three full rows re-wrap to six; the ring keeps the newest
	if row, ok := graphicAnchor(term, kept); !ok || row != -1 {
		t.Fatalf("spill survivor anchor = (%d, %v), want (-1, true) (its reflowed row slid into history)", row, ok)
	}
	if _, ok := graphicAnchor(term, dropped); ok {
		t.Fatal("spill-affected anchor survived, want dropped (its reflowed half fell off the ring)")
	}
}

// The parked screen's set re-anchors in lockstep with its own grid. Its zero-cap scrollback makes the grow a pure deficit scroll (deficit-scroll skew folded out) — the anchor's content does not move, so the anchor keeps its row instead of drifting.
func TestRegridParkedScreenRemaps(t *testing.T) {
	term := New(4, 8, 10, CursorShapeBlock)
	id := graphics.NewGraphicID(graphics.AtlasImageKey(12))
	term.inactiveGraphicsScreen.graphics = append(term.inactiveGraphicsScreen.graphics, graphics.PlacedImage{
		ID:        id,
		AnchorRow: 1,
	})
	term.SetSize(6, 8)
	p := term.inactiveGraphicsScreen.graphics[0]
	if p.AnchorRow != 1 {
		t.Fatalf("parked screen anchor row = %d, want 1 (its content row did not move)", p.AnchorRow)
	}
	if len(term.graphics) != 0 {
		t.Fatalf("active screen gained %d phantom placements", len(term.graphics))
	}
}

// TestRegridTracksOnlyTheCarryingScreens pins the per-screen arming law (each screen arms independently): a screen with no placements keeps the reflow's fast paths even when the OTHER screen parks an image. Observable through grid.ReflowRemap: the column pass builds the remap only under the tracking arm, so a slow-path shrink (overflowing content) with a nil remap = the primary grid was never armed. The carrying screen still reflows — the same resize arms its own grid and remaps its anchor.
func TestRegridTracksOnlyTheCarryingScreens(t *testing.T) {
	// Parked-screen placements ⇒ the placement-free ACTIVE screen keeps the reflow fast path. The parked screen carries overflowing content (its column pass runs either way) plus the placement; the alt screen the resize lands on carries nothing.
	term := New(4, 20, 10, CursorShapeBlock)
	term.PrintStr(strings.Repeat("a", 40)) // wraps rows 0-1
	term.swapAltCopyCursor()               // park the a-content screen (mode-47 shape: no clear, no purge)
	parked := graphics.NewGraphicID(graphics.AtlasImageKey(13))
	term.inactiveGraphicsScreen.graphics = append(term.inactiveGraphicsScreen.graphics, graphics.PlacedImage{
		ID:        parked,
		AnchorRow: 1,
		AnchorCol: 0,
	})
	term.SetSize(4, 10)
	// Observable through grid.ReflowRemap: the column pass builds the remap ONLY under the tracking arm, so a nil remap on the active grid = it was never armed (its column pass runs either way — empty here, but the same nil holds with content, which is the pre-fix red: both grids armed).
	if got := term.grid.ReflowRemap(); got != nil {
		t.Fatal("placement-free active grid built a reflow remap while only the parked screen carries placements — the fast path was lost")
	}
	if got := term.inactiveGrid.ReflowRemap(); got == nil {
		t.Fatal("parked screen carries placements but was not armed for its own reflow")
	}
	// The carrying screen still reflows: the anchor survives the same resize (the row it lands on is the wrap algebra's; the row-precision pin lives in TestRegridShrinkColsRidesWrappedRow — this pin is the arming).
	if row, ok := graphicAnchorParked(term, parked); !ok || row < 0 {
		t.Fatalf("parked anchor = (%d, %v), want a live placement — the carrying screen still reflows", row, ok)
	}

	// Primary placements still reflow: the same resize arms the primary grid and the anchor rides the remap onto its re-wrapped row.
	term2 := New(4, 20, 10, CursorShapeBlock)
	term2.PrintStr(strings.Repeat("a", 20)) // fills row 0 (wrap latched)
	term2.PrintStr(strings.Repeat("b", 10)) // the first b wraps onto row 1
	id := graphics.NewGraphicID(graphics.AtlasImageKey(14))
	placeTestGraphicAt(term2, id, 1, 0)
	term2.SetSize(4, 10)
	if got := term2.grid.ReflowRemap(); got == nil {
		t.Fatal("primary screen carries placements but no reflow remap was built")
	}
	if row, ok := graphicAnchor(term2, id); !ok || row != 1 {
		t.Fatalf("primary anchor = (%d, %v), want (1, true) — the carrying screen still reflows", row, ok)
	}
	if len(term2.graphics) != 1 {
		t.Fatalf("primary placements = %d, want 1", len(term2.graphics))
	}
}

// graphicAnchorParked is graphicAnchor's parked-screen half.
func graphicAnchorParked(term *Crosswords, id graphics.GraphicID) (row int, ok bool) {
	for _, p := range term.inactiveGraphicsScreen.graphics {
		if p.ID == id {
			return p.AnchorRow, true
		}
	}
	return 0, false
}
