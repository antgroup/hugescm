// graphics_scroll_test.go pins the inline-image hooks onto the scroll/erase semantics: grid-plane (atlas: sixel/iTerm2) placements shift with region scrolls and die under erasure; floating kitty placements ride a full-screen scroll-up and survive the PARTIAL erases, but a full-screen wipe (ED 2) or a scrollback purge (ED 3) takes kitty too — ghostty reaps the pins with the destroyed rows, the user's "clear" must actually clear. Composite-row model: AnchorRow is a grid composite line; the deltas applied by the hooks reproduce absolute-row behavior (see shiftGraphicsAnchors).
package crosswords

import (
	"testing"

	"github.com/antgroup/hugescm/modules/graphics"
	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

func placeTestGraphic(term *Crosswords, id graphics.GraphicID, anchorRow int) {
	term.graphics = append(term.graphics, graphics.PlacedImage{
		ID:        id,
		AnchorRow: anchorRow,
		AnchorCol: 0,
	})
}

func graphicAnchor(term *Crosswords, id graphics.GraphicID) (int, bool) {
	for _, p := range term.graphics {
		if p.ID == id {
			return p.AnchorRow, true
		}
	}
	return 0, false
}

// A full-screen scroll-up ARCHIVES: the atlas placement drifts into history rows and stays referenceable (its absolute row — nothing else to do in the composite model).
func TestScrollUpArchivesAtlasIntoHistory(t *testing.T) {
	term := New(4, 8, 10, CursorShapeBlock)
	atlas := graphics.NewGraphicID(graphics.AtlasImageKey(1))
	placeTestGraphic(term, atlas, 2)
	term.scrollUp(3)
	row, ok := graphicAnchor(term, atlas)
	if !ok {
		t.Fatal("atlas placement dropped on an in-cap scroll, want archived into history")
	}
	if row != -1 {
		t.Fatalf("archived anchor = %d, want 2-3 = -1", row)
	}
}

// Overflowing the history ring kills the placement (kitty retain expires with lines_evicted).
func TestScrollUpEvictsPastRingCap(t *testing.T) {
	term := New(4, 8, 2, CursorShapeBlock) // scrollback cap 2
	atlas := graphics.NewGraphicID(graphics.AtlasImageKey(1))
	placeTestGraphic(term, atlas, 2)
	term.scrollUp(3)
	term.scrollUp(3)
	if _, ok := graphicAnchor(term, atlas); ok {
		t.Fatal("placement survived scrolling past the ring cap, want expired")
	}
}

// A mid-region scroll-up (IL form) WIPES the region's top lines instead of archiving them: the placement dies at the region boundary; rows above the region stand still.
func TestMidRegionScrollUpWipesInsteadOfArchiving(t *testing.T) {
	term := New(4, 8, 10, CursorShapeBlock)
	term.scrollStart, term.scrollEnd = 2, grid.Line(4)
	upper := graphics.NewGraphicID(graphics.AtlasImageKey(1))
	inside := graphics.NewGraphicID(graphics.AtlasImageKey(2))
	placeTestGraphic(term, upper, 0)
	placeTestGraphic(term, inside, 2)
	term.scrollUpRelative(2, 1, true)
	if row, ok := graphicAnchor(term, upper); !ok || row != 0 {
		t.Fatalf("row 0 (above the region) = (%d,%v), want untouched (0,true)", row, ok)
	}
	if _, ok := graphicAnchor(term, inside); ok {
		t.Fatal("region-top placement survived a mid-region scroll, want wiped (IL discards, not archives)")
	}
}

// A scroll-down shifts the grid plane down with the content and lets kitty float; a full-screen scroll-up takes kitty along.
func TestScrollDownShiftsAtlasKittyFloats(t *testing.T) {
	term := New(4, 8, 10, CursorShapeBlock)
	atlas := graphics.NewGraphicID(graphics.AtlasImageKey(1))
	kitty := graphics.NewGraphicID(graphics.KittyImageKey(7))
	placeTestGraphic(term, atlas, 2)
	placeTestGraphic(term, kitty, 2)
	term.scrollDown(1)
	if row, ok := graphicAnchor(term, atlas); !ok || row != 3 {
		t.Fatalf("atlas anchor after scrollDown = (%d,%v), want 2+1 = 3", row, ok)
	}
	if row, ok := graphicAnchor(term, kitty); !ok || row != 2 {
		t.Fatalf("kitty anchor after scrollDown = (%d,%v), want pinned 2", row, ok)
	}
	term.scrollUp(1)
	if row, ok := graphicAnchor(term, kitty); !ok || row != 1 {
		t.Fatalf("kitty anchor after full scrollUp = (%d,%v), want following 2-1 = 1", row, ok)
	}
}

// A scroll-down NEVER moves history rows — grid.DownRelative rotates the live region only — so a placement already archived into history stays pinned while live anchors shift (the history-extension clause was archiving-only; letting RI/SED shift history anchors drifted the image up the ring as a ghost over content it no longer overlapped).
func TestScrollDownPinsHistoryAnchors(t *testing.T) {
	term := New(4, 8, 10, CursorShapeBlock)
	atlas := graphics.NewGraphicID(graphics.AtlasImageKey(1))
	placeTestGraphic(term, atlas, 2)
	term.scrollUp(3) // archive: anchor 2 → -1
	if row, ok := graphicAnchor(term, atlas); !ok || row != -1 {
		t.Fatalf("setup: anchor = (%d,%v), want 2-3 = -1", row, ok)
	}
	term.scrollDown(2)
	if row, ok := graphicAnchor(term, atlas); !ok || row != -1 {
		t.Fatalf("history anchor after scrollDown = (%d,%v), want pinned -1", row, ok)
	}
	term.scrollDown(1) // RI/SED repeats must not accumulate drift either
	if row, ok := graphicAnchor(term, atlas); !ok || row != -1 {
		t.Fatalf("history anchor after second scrollDown = (%d,%v), want pinned -1", row, ok)
	}
	term.scrollUp(1) // archiving still moves it deeper: -1 → -2
	if row, ok := graphicAnchor(term, atlas); !ok || row != -2 {
		t.Fatalf("history anchor after scrollUp = (%d,%v), want -2", row, ok)
	}
}

// EL's erase drops the line's atlas placement; the floating kitty placement persists (atlas-only erase).
func TestClearLineDropsAtlasKittyFloats(t *testing.T) {
	term := New(4, 8, 10, CursorShapeBlock)
	atlas := graphics.NewGraphicID(graphics.AtlasImageKey(1))
	kitty := graphics.NewGraphicID(graphics.KittyImageKey(7))
	placeTestGraphic(term, atlas, 1)
	placeTestGraphic(term, kitty, 1)
	term.grid.SetCursorPos(grid.NewPos(1, 0))
	term.clearLine(LineClearAll, false)
	if _, ok := graphicAnchor(term, atlas); ok {
		t.Fatal("atlas placement survived EL on its row, want dropped")
	}
	if _, ok := graphicAnchor(term, kitty); !ok {
		t.Fatal("kitty placement dropped by EL, want floating (persist)")
	}
}

// ED 2 (ClearAll) wipes the whole viewport: EVERY placement with a placeholder row on screen dies — kitty direct included (ghostty reaps the pins; a full-screen erase is the user's "wipe it all" gesture — leaving kitty floating kept kitty-cat.sh images on the screen after `clear`, painting over the selection bg). An image fully scrolled into history survives (its rows still exist; ESC[3J's purge is the one that takes them).
func TestClearScreenAllDropsAtlasKittyOnScreen(t *testing.T) {
	term := New(4, 8, 10, CursorShapeBlock)
	atlas := graphics.NewGraphicID(graphics.AtlasImageKey(1))
	kitty := graphics.NewGraphicID(graphics.KittyImageKey(7))
	kittyHistory := graphics.NewGraphicID(graphics.KittyImageKey(8))
	placeTestGraphic(term, atlas, 1)
	placeTestGraphic(term, kitty, 2)
	placeTestGraphic(term, kittyHistory, -3)
	term.clearScreen(ClearAll, false)
	if _, ok := graphicAnchor(term, atlas); ok {
		t.Fatal("atlas placement survived ED 2, want dropped")
	}
	if _, ok := graphicAnchor(term, kitty); ok {
		t.Fatal("on-screen kitty placement survived ED 2, want dropped (full wipe)")
	}
	if _, ok := graphicAnchor(term, kittyHistory); !ok {
		t.Fatal("fully-history kitty placement dropped by ED 2, want kept (its rows still exist; ED 3 purges them)")
	}
}

// ED 2's archive shift reaches the history survivors too: ClearViewport moves the content rows up by the archived count, so a placement already living in history follows the same delta or it paints as a ghost offset by that count the next history scroll.
func TestClearScreenAllShiftsHistorySurivors(t *testing.T) {
	term := New(4, 8, 10, CursorShapeBlock)
	feed(term, "a\r\nb\r\nc\r\nd\r\ne\r\nf") // six lines on four rows: two live in history
	placeTestGraphic(term, graphics.NewGraphicID(graphics.AtlasImageKey(2)), 0)
	kittyHistory := graphics.NewGraphicID(graphics.KittyImageKey(9))
	placeTestGraphic(term, kittyHistory, -1)
	term.clearScreen(ClearAll, false)
	if _, ok := graphicAnchor(term, graphics.NewGraphicID(graphics.AtlasImageKey(2))); ok {
		t.Fatal("on-screen atlas survived ED 2, want dropped")
	}
	row, ok := graphicAnchor(term, kittyHistory)
	if !ok {
		t.Fatal("history kitty dropped by ED 2, want shifted with the archive")
	}
	if row != -5 {
		t.Fatalf("history anchor = %d, want -1-4 = -5", row)
	}
}

// ED 3 (ClearSaved) purges the scrollback: every placement fully in history dies — kitty included (ghostty reaps the pins with the rows; a floating kitty placement has no home once the rows are gone either way). The straddling row-0 placement survives (its on-screen half stays; only the history side is conceptually gone).
func TestClearSavedDropsHistoryGraphics(t *testing.T) {
	term := New(4, 8, 10, CursorShapeBlock)
	atlas := graphics.NewGraphicID(graphics.AtlasImageKey(1))
	kitty := graphics.NewGraphicID(graphics.KittyImageKey(7))
	kittyH := graphics.NewGraphicID(graphics.KittyImageKey(9))
	placeTestGraphic(term, atlas, 2)
	placeTestGraphic(term, kitty, 2)
	placeTestGraphic(term, kittyH, -1)
	term.scrollUp(3) // archive the first two to row -1 (one row into history)
	if row, _ := graphicAnchor(term, atlas); row != -1 {
		t.Fatalf("precondition: atlas anchor = %d, want -1", row)
	}
	term.clearScreen(ClearSaved, false)
	if _, ok := graphicAnchor(term, atlas); ok {
		t.Fatal("history-anchored atlas placement survived ED 3, want dropped")
	}
	if _, ok := graphicAnchor(term, kittyH); ok {
		t.Fatal("pre-anchored history kitty placement survived ED 3, want dropped")
	}
}

// RIS clears every placement + the kitty transmit store.
func TestResetStateClearsGraphics(t *testing.T) {
	term := New(4, 8, 10, CursorShapeBlock)
	atlas := graphics.NewGraphicID(graphics.AtlasImageKey(1))
	placeTestGraphic(term, atlas, 1)
	term.ensureKittyStores() // kittyImages map allocated — must be swept too
	term.resetState()
	if len(term.ReadGraphics()) != 0 {
		t.Fatalf("RIS left %d placements, want 0", len(term.ReadGraphics()))
	}
	if term.kittyImages != nil {
		t.Fatal("RIS left the kitty transmit store allocated, want swept")
	}
}

// A geometry change re-anchors the placements onto the re-flowed rows (regridGraphics): a rows grow with scrollback available pulls the anchor out of history together with its content (the abs-row rebase), a shrink that does not touch its row keeps it, an unchanged size keeps it verbatim.
func TestSetSizeKeepsGraphicsAcrossRegrid(t *testing.T) {
	term := New(4, 8, 10, CursorShapeBlock)
	atlas := graphics.NewGraphicID(graphics.AtlasImageKey(1))
	placeTestGraphic(term, atlas, 1)
	term.scrollUp(3)   // archive it; the anchor rides the rows into history
	term.SetSize(6, 8) // rows grow — two history rows re-enter the viewport
	if row, ok := graphicAnchor(term, atlas); !ok || row != 0 {
		t.Fatalf("row grow anchor = (%d, %v), want (0, true) (rebased with the pulled rows)", row, ok)
	}
	term.SetSize(6, 8) // unchanged
	if row, ok := graphicAnchor(term, atlas); !ok || row != 0 {
		t.Fatalf("no-op resize anchor = (%d, %v), want verbatim (0, true)", row, ok)
	}
	term.SetSize(4, 8) // rows shrink — the freed rows are off the anchor's row
	if row, ok := graphicAnchor(term, atlas); !ok || row != 0 {
		t.Fatalf("row shrink anchor = (%d, %v), want (0, true)", row, ok)
	}
}

// A high-cursor shrink trims the VIEWPORT-BOTTOM rows and leaves the ring top (history size, LinesEvicted) untouched — a history-anchored placement keeps its anchor verbatim (there is no unbooked ring-top drift for the frame algebra to fold).
func TestSetSizeShrinkTrimsBottomNotRingTop(t *testing.T) {
	term := New(4, 8, 10, CursorShapeBlock)
	feed(term, "a\r\nb\r\nc\r\nd\r\ne\r\nf\r\ng\r\nh") // eight lines on four rows: four archived
	kittyHistory := graphics.NewGraphicID(graphics.KittyImageKey(9))
	placeTestGraphic(term, kittyHistory, -3) // deep in history, below every surgery
	feed(term, "\x1b[1;1H")                  // park the cursor top: the shrink never pushes
	history, evicted := term.grid.HistorySize(), term.grid.LinesEvicted()
	term.SetSize(2, 8)
	if term.grid.HistorySize() != history || term.grid.LinesEvicted() != evicted {
		t.Fatalf("shrink moved the ring top: history %d→%d evicted %d→%d", history, term.grid.HistorySize(), evicted, term.grid.LinesEvicted())
	}
	if row, ok := graphicAnchor(term, kittyHistory); !ok || row != -3 {
		t.Fatalf("below-band history anchor = (%d, %v), want verbatim (-3, true)", row, ok)
	}
}
