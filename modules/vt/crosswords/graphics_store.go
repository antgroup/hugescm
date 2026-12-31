// Inline-image store (OSC 1337 / kitty / sixel placements) on [Crosswords].

package crosswords

import (
	"math"

	"github.com/antgroup/hugescm/modules/graphics"
	"github.com/antgroup/hugescm/modules/vt/grid"
)

// compactSlice clears the unused tail so dropped placements stop pinning their payload buffers.
func compactSlice[T any](kept []T) []T {
	clear(kept[:cap(kept)][len(kept):])
	return kept
}

// nextAtlasGraphicID: fresh sixel/iTerm2 id above kitty's u32 space.
func (t *Crosswords) nextAtlasGraphicID() graphics.GraphicID {
	t.atlasGraphicSeq++
	return graphics.NewGraphicID(graphics.AtlasImageKey(t.atlasGraphicSeq))
}

// filterGraphics keeps matched placements; the pool re-seats the array.
func (t *Crosswords) filterGraphics(keep func(p graphics.PlacedImage) bool) {
	if len(t.graphics) == 0 {
		return
	}
	kept := t.graphics[:0]
	for _, p := range t.graphics {
		if keep(p) {
			kept = append(kept, p)
		}
	}
	if len(kept) != len(t.graphics) {
		t.graphics = compactSlice(kept)
		t.syncPlacementLedger()
		t.reapAnonymousKittyImages()
		t.markFullyDamaged()
	}
}

// isAtlasPlacement reports grid-plane placements; kitty placements float.
func isAtlasPlacement(p graphics.PlacedImage) bool {
	return p.ID.Get() >= uint64(1)<<32
}

// shiftGraphicsAnchors retargets placements after one scroll of the region.
func (t *Crosswords) shiftGraphicsAnchors(rangeTop, rangeBottom grid.Line, delta int32, kittyFollows bool) {
	if delta == 0 || len(t.graphics) == 0 {
		return
	}
	// Mutates anchors in place (filterGraphics passes a value copy).
	topmost := t.grid.TopmostLine()
	kept := t.graphics[:0]
	dropped := false
	for _, p := range t.graphics {
		if !kittyFollows && !isAtlasPlacement(p) {
			kept = append(kept, p) // kitty floats this scroll: pinned to the viewport
			continue
		}
		// rangeTop == 0: archiving-only; scroll-down must not move history.
		// polarity mirrors archiving narrative; De Morgan scrambles the clause
		// nolint:staticcheck // polarity mirrors the archiving narrative
		if !((p.AnchorRow >= int(rangeTop) || (rangeTop == 0 && delta > 0)) && p.AnchorRow < int(rangeBottom)) {
			kept = append(kept, p) // out of region: its cells did not move
			continue
		}
		p.AnchorRow -= int(delta)
		if p.AnchorRow >= int(rangeBottom) {
			dropped = true // scrolled past the region's bottom: discarded
			continue
		}
		if rangeTop != 0 {
			if p.AnchorRow < int(rangeTop) {
				dropped = true // mid-region wipes instead of archiving
				continue
			}
		} else if p.AnchorRow+t.placedFootprintRows(p) <= int(topmost) {
			dropped = true // whole span above the ring's top: history spilled it
			continue
		}
		kept = append(kept, p)
	}
	t.graphics = compactSlice(kept)
	if dropped {
		t.syncPlacementLedger()
		t.reapAnonymousKittyImages()
		t.markFullyDamaged()
	}
}

// dropAtlasGraphicsRows drops atlas placements intersecting [from, to).
func (t *Crosswords) dropAtlasGraphicsRows(from, to int) {
	t.filterGraphics(func(p graphics.PlacedImage) bool {
		if !isAtlasPlacement(p) {
			return true
		}
		span := max(1, t.placedFootprintRows(p))
		return p.AnchorRow >= to || p.AnchorRow+span <= from
	})
}

// dropGraphicsRows drops placements intersecting [from, to) (ED 2).
func (t *Crosswords) dropGraphicsRows(from, to int) {
	t.filterGraphics(func(p graphics.PlacedImage) bool {
		span := max(1, t.placedFootprintRows(p))
		return p.AnchorRow >= to || p.AnchorRow+span <= from
	})
}

// dropHistoryGraphics drops placements fully inside history (ED 3).
func (t *Crosswords) dropHistoryGraphics() {
	t.filterGraphics(func(p graphics.PlacedImage) bool {
		span := max(1, t.placedFootprintRows(p))
		return p.AnchorRow+span > 0
	})
}

// ClearGraphicsStore drops placements, sweeps both screens (RIS).
func (t *Crosswords) ClearGraphicsStore() {
	dropped := len(t.graphics) > 0 || t.kittyImages != nil || t.kittyVirtualPlacements != nil || len(t.kittyPendingImages) > 0 || t.kittyChunked != nil || t.kittyAnimations != nil ||
		len(t.inactiveGraphicsScreen.graphics) > 0 || t.inactiveGraphicsScreen.kittyImages != nil || t.inactiveGraphicsScreen.kittyVirtualPlacements != nil
	t.graphicsScreen = graphicsScreen{}
	t.inactiveGraphicsScreen = graphicsScreen{}
	t.kittyTextureContents = nil
	t.kittyPendingImages = nil
	t.kittyVirtualVersion++
	t.kittyImageVersion++
	t.clearKittyChunked()
	t.clearKittyPredecode()
	t.gfxLedger.reset() // store + placements + the stash die with the reset
	if dropped {
		t.markFullyDamaged()
	}
}

// graphicsRegridFrame: grid absolute-row frame around a SetSize reflow.
type graphicsRegridFrame struct {
	lines   int
	history int
	evicted uint64
}

func newGraphicsRegridFrame(g *grid.Grid) graphicsRegridFrame {
	return graphicsRegridFrame{lines: g.ScreenLines(), history: g.HistorySize(), evicted: g.LinesEvicted()}
}

// postFor: subtracts the deficit-scroll skew from evicted after reflow.
func (pre graphicsRegridFrame) postFor(g *grid.Grid, linesAdded int) graphicsRegridFrame {
	post := newGraphicsRegridFrame(g)
	if skew := g.RegridEvictionSkew(linesAdded); skew > 0 {
		if skew > post.evicted-pre.evicted {
			skew = post.evicted - pre.evicted
		}
		post.evicted -= skew
	}
	return post
}

// regridGraphics re-anchors post-SetSize; arm SetTrackReflowRemap first.
func (t *Crosswords) regridGraphics(preActive, preInactive graphicsRegridFrame, activeGrid, parkedGrid *grid.Grid, rowsDelta, cols int) {
	changedActive := remapGraphicsRegrid(&t.graphics, preActive, preActive.postFor(activeGrid, rowsDelta), activeGrid.ReflowRemap(), cols)
	changedInactive := remapGraphicsRegrid(&t.inactiveGraphicsScreen.graphics, preInactive, preInactive.postFor(parkedGrid, rowsDelta), parkedGrid.ReflowRemap(), cols)
	if changedActive {
		t.syncPlacementLedger()
	}
	if changedActive || changedInactive {
		t.markFullyDamaged() // dropped/moved overlays repaint their old cells
	}
}

// remapGraphicsRegrid re-anchors one screen pre->post; true = changed.
func remapGraphicsRegrid(pl *[]graphics.PlacedImage, pre, post graphicsRegridFrame, remap *grid.ReflowRemap, cols int) bool {
	if len(*pl) == 0 {
		return false
	}
	changed := false
	kept := (*pl)[:0]
	for _, p := range *pl {
		if p.AnchorRow < -pre.history {
			// Pre-reflow-expired scrollback: passes through unchanged.
			kept = append(kept, p)
			continue
		}
		abs := pre.evicted + uint64(p.AnchorRow+pre.history)
		if remap != nil {
			mapped, ok := remap.RemapAbs(int64(abs))
			if !ok {
				// Reflow drops dead kitty anchors; demand side floats.
				changed = true // the anchor's row died in the column reflow
				continue
			}
			abs = uint64(mapped)
		}
		// Vertical regrids yield no NewPos; one conversion covers both passes.
		row := int(abs) - int(post.evicted) - post.history
		if row < -post.history || row > post.lines-1 {
			// outside the post-reflow ring window: resize-spill owns nothing.
			changed = true
			continue
		}
		if row != p.AnchorRow {
			p.AnchorRow = row
			changed = true
		}
		if p.AnchorCol >= cols {
			p.AnchorCol = cols - 1
			changed = true
		}
		kept = append(kept, p)
	}
	*pl = compactSlice(kept)
	return changed
}

// placeInlineImage stores an image at cursor, advances over footprint.
func (t *Crosswords) placeInlineImage(gd graphics.GraphicData, move uint8) {
	t.placeInlineImageLayer(gd, move, 0, graphics.ImageLayerBelowText)
}

// placeInlineImageLayer: + z= + draw tier threaded through.
func (t *Crosswords) placeInlineImageLayer(gd graphics.GraphicData, move uint8, z int32, layer graphics.ImageLayer) {
	t.placeInlineImageLayerOffset(gd, move, z, layer, 0, 0)
}

// placeInlineImageLayerOffset threads the kitty X=/Y= sub-cell offsets (zero everywhere else).
func (t *Crosswords) placeInlineImageLayerOffset(gd graphics.GraphicData, move uint8, z int32, layer graphics.ImageLayer, xOff, yOff uint32) {
	pos := t.grid.CursorPos()
	t.placeInlineImageAtLayerOffset(gd, move, int(pos.Row), int(pos.Col), z, layer, xOff, yOff)
}

// placeInlineImageAt: explicit anchor row/col (sixel ?80).
func (t *Crosswords) placeInlineImageAt(gd graphics.GraphicData, move uint8, anchorRow, anchorCol int) {
	t.placeInlineImageAtLayer(gd, move, anchorRow, anchorCol, 0, graphics.ImageLayerBelowText)
}

// placeInlineImageAtLayer: + z= + draw tier threaded through.
func (t *Crosswords) placeInlineImageAtLayer(gd graphics.GraphicData, move uint8, anchorRow, anchorCol int, z int32, layer graphics.ImageLayer) {
	t.placeInlineImageAtLayerOffset(gd, move, anchorRow, anchorCol, z, layer, 0, 0)
}

// placeInlineImageAtLayerOffset: + the X=/Y= sub-cell pixel offsets.
func (t *Crosswords) placeInlineImageAtLayerOffset(gd graphics.GraphicData, move uint8, anchorRow, anchorCol int, z int32, layer graphics.ImageLayer, xOff, yOff uint32) {
	if t.graphicsDisabled() {
		return // console buffers keep no image ledger; their images are dropped
	}
	// logical display dims match cell footprint; else image ignores DPI.
	advanceRows, advanceCols := 0, 0
	if t.cellWPx > 0 && t.cellHPx > 0 && gd.Width > 0 && gd.Height > 0 {
		viewW, viewH := 0, 0
		if t.viewWPx > 0 && t.viewHPx > 0 {
			viewW, viewH = int(t.viewWPx), int(t.viewHPx)
		}
		// An implied-size image fits the live grid, never a stale SetCellSize view, so booked rows match the drawn size.
		if gd.IsImpliedSize() {
			if gw := int(float64(t.grid.Columns()) * t.cellWPx); gw > 0 {
				viewW = gw
			}
			if gh := int(float64(t.grid.ScreenLines()) * t.cellHPx); gh > 0 {
				viewH = gh
			}
		}
		// device-px -> logical px; &dw escapes so it survives per-placement.
		if dw, dh := gd.ComputeDisplayDimensions(t.cellWPx, t.cellHPx, viewW, viewH, t.gfxScale); dw > 0 && dh > 0 {
			gd.DisplayWidth = &dw
			gd.DisplayHeight = &dh
			if move == cursorRightOfImage || move == cursorBesideImage || move == cursorKittyAdvance {
				advanceRows = int(math.Ceil(float64(dh) / t.cellHPx))
			}
			if move == cursorKittyAdvance {
				advanceCols = int(math.Ceil(float64(dw) / t.cellWPx))
			}
		}
	}
	placed := graphics.PlacedImage{
		AnchorCol:   anchorCol,
		AnchorRow:   anchorRow,
		ID:          gd.ID,
		Data:        gd,
		MoveAfter:   move,
		ZIndex:      z,
		Layer:       layer,
		CellXOffset: xOff,
		CellYOffset: yOff,
	}
	// Dedup-by-ID: a retrotransmit replaces the prior entry in place.
	replaced := false
	for i := range t.graphics {
		if t.graphics[i].ID == gd.ID {
			t.graphics[i] = placed
			replaced = true
			break
		}
	}
	if !replaced {
		t.graphics = append(t.graphics, placed)
	}
	// Placement joins the pool under its GraphicID, then sheds past cap.
	t.gfxLedger.charge(kittyPlacementKey(placed.ID.Get()), len(placed.Data.Pixels))
	t.evictKittyPool(kittyPlacementKey(placed.ID.Get()), kittyStoreCapBytes)
	t.reapAnonymousKittyImages()
	t.markFullyDamaged()
	// Retransmitted id refreshes pixels in place; 2nd advance doubles rows.
	if move == cursorKittyAdvance && advanceRows > 0 && !replaced {
		t.advanceKittyCursor(advanceCols, advanceRows)
	} else if advanceRows > 0 && !replaced {
		t.advanceFootprintRows(advanceRows)
		// ?8452: cursor under the raster's last-right cell, re-read from store.
		if move == cursorBesideImage {
			for _, p := range t.graphics {
				if p.ID != gd.ID {
					continue
				}
				cols := 0
				if t.cellWPx > 0 && gd.DisplayWidth != nil {
					cols = int(math.Ceil(float64(*gd.DisplayWidth) / t.cellWPx))
				}
				if col := p.AnchorCol + cols; col > t.grid.Columns()-1 {
					t.grid.SetCursorPos(grid.NewPos(grid.Line(p.AnchorRow+advanceRows-1), grid.Column(t.grid.Columns()-1)))
				} else {
					t.grid.SetCursorPos(grid.NewPos(grid.Line(p.AnchorRow+advanceRows-1), grid.Column(col)))
				}
				t.grid.SetCursorShouldWrap(false)
				break
			}
		}
	}
}

// advanceKittyCursor lands after a direct placement: x+=cols (wrap at the edge) and y+=rows-1, scrolling at the bottom margin.
func (t *Crosswords) advanceKittyCursor(cols, rows int) {
	pos := t.grid.CursorPos()
	targetX := int(pos.Col) + cols
	wraps := targetX >= t.grid.Columns()
	down := rows - 1
	if wraps {
		down++
	}
	// Bound the work like Ghostty: reach the scroll-region bottom, then at most one screen of scroll.
	rowsBefore := 0
	if int(pos.Row) >= int(t.scrollStart) && int(pos.Row) < int(t.scrollEnd) &&
		int(pos.Col) >= int(t.marginLeft) && int(pos.Col) < int(t.marginRightEx) {
		rowsBefore = int(t.scrollEnd) - 1 - int(pos.Row)
	}
	down = min(down, rowsBefore+t.grid.ScreenLines())
	t.damageCursor()
	for range down {
		t.linefeed()
	}
	cursor := t.grid.CursorPos()
	col := targetX
	if wraps {
		col = 0
	}
	t.grid.SetCursorPos(grid.NewPos(cursor.Row, grid.Column(min(col, t.grid.Columns()-1))))
	t.grid.SetCursorShouldWrap(false)
	t.damageCursor()
}

// advanceFootprintRows: LF + CR per row so the footprint is real rows.
func (t *Crosswords) advanceFootprintRows(rows int) {
	for range rows {
		t.linefeed()
	}
	t.carriageReturn()
}

// placedFootprintRows: booked placeholder-row count (ceil of height).
func (t *Crosswords) placedFootprintRows(p graphics.PlacedImage) int {
	if p.Data.DisplayHeight == nil || *p.Data.DisplayHeight <= 0 || t.cellHPx <= 0 {
		return 0
	}
	return int(math.Ceil(float64(*p.Data.DisplayHeight) / t.cellHPx))
}

// SetCellSize feeds cell/view px + scale; a metrics change re-fits explicit placements.
func (t *Crosswords) SetCellSize(cellW, cellH, viewW, viewH, scale float64) {
	if scale < 1 {
		scale = 1
	}
	scaleChanged := scale != t.gfxScale
	changed := cellW != t.cellWPx || cellH != t.cellHPx || viewW != t.viewWPx || viewH != t.viewHPx || scaleChanged
	t.cellWPx, t.cellHPx = cellW, cellH
	t.viewWPx, t.viewHPx = viewW, viewH
	t.gfxScale = scale
	if changed {
		t.refitPlacedImages(scaleChanged)
	}
}

// SetViewPixels updates the logical viewport pixel size without touching cell metrics.
func (t *Crosswords) SetViewPixels(viewW, viewH float64) {
	changed := false
	if viewW > 0 && viewW != t.viewWPx {
		t.viewWPx = viewW
		changed = true
	}
	if viewH > 0 && viewH != t.viewHPx {
		t.viewHPx = viewH
		changed = true
	}
	if changed {
		t.refitPlacedImages(false)
	}
}

// refitPlacedImages re-derives explicit cell/percent/px placements; an implied image keeps its placement-time fit unless the device scale changed (then its logical rect recomputes), while a restored one with no fit yet derives it now.
func (t *Crosswords) refitPlacedImages(scaleChanged bool) {
	if t.cellWPx <= 0 || t.cellHPx <= 0 {
		return
	}
	changed := false
	for _, pl := range []*[]graphics.PlacedImage{&t.graphics, &t.inactiveGraphicsScreen.graphics} {
		for i := range *pl {
			p := &(*pl)[i]
			if p.Data.Width <= 0 || p.Data.Height <= 0 {
				continue
			}
			if p.Data.IsImpliedSize() {
				if !scaleChanged && p.Data.DisplayWidth != nil && p.Data.DisplayHeight != nil {
					continue
				}
			} else if p.Data.Resize == nil {
				continue
			}
			viewW, viewH := int(t.viewWPx), int(t.viewHPx)
			if p.Data.IsImpliedSize() {
				// Mirror the placement-time override: an implied image fits the live grid, never a stale viewport metric.
				if gw := int(float64(t.grid.Columns()) * t.cellWPx); gw > 0 {
					viewW = gw
				}
				if gh := int(float64(t.grid.ScreenLines()) * t.cellHPx); gh > 0 {
					viewH = gh
				}
			}
			dw, dh := p.Data.ComputeDisplayDimensions(t.cellWPx, t.cellHPx, viewW, viewH, t.gfxScale)
			if p.Data.DisplayWidth != nil && *p.Data.DisplayWidth == dw &&
				p.Data.DisplayHeight != nil && *p.Data.DisplayHeight == dh {
				continue
			}
			p.Data.DisplayWidth, p.Data.DisplayHeight = &dw, &dh
			changed = true
		}
	}
	if changed {
		t.markFullyDamaged()
	}
}

// ReadGraphics returns the live store view: call under the Surface lock, read-only, never retain past the next Inject.
func (t *Crosswords) ReadGraphics() []graphics.PlacedImage { return t.graphics }

// deleteKittyImages: clears placements + store data by image id.
func (t *Crosswords) deleteKittyImages(imageID uint32) {
	changed := false
	if t.kittyImplicit != nil {
		delete(t.kittyImplicit, imageID)
	}
	if len(t.graphics) > 0 {
		target := graphics.NewGraphicID(graphics.KittyImageKey(imageID))
		out := make([]graphics.PlacedImage, 0, len(t.graphics))
		for _, p := range t.graphics {
			if p.ID == target {
				changed = true
				continue
			}
			out = append(out, p)
		}
		if changed {
			t.graphics = out
		}
	}
	// Sweep: frames, store, uploads, pool, number map for this id.
	t.dropKittyAnimation(imageID) // re-charges store key to bare pixels
	if t.kittyImages != nil {
		if _, ok := t.kittyImages[imageID]; ok {
			delete(t.kittyImages, imageID)
			t.kittyImageVersion++
			t.gfxLedger.drop(kittyStoreKey(imageID)) // pixels + anim died with image
			changed = true
		}
	}
	t.syncPlacementLedger() // the removed placements leave the pool with them
	if t.kittyImageNumbers != nil {
		for number, id := range t.kittyImageNumbers {
			if id == imageID {
				delete(t.kittyImageNumbers, number)
			}
		}
	}
	if t.kittyVirtualPlacements != nil {
		for k := range t.kittyVirtualPlacements {
			if k.imageID == imageID {
				t.dropKittyVirtualPlacement(uint64(k.imageID)<<32 | uint64(k.placementID))
				changed = true
			}
		}
	}
	if t.kittyTextureContents != nil {
		delete(t.kittyTextureContents, imageID)
	}
	if len(t.kittyPendingImages) > 0 {
		out := t.kittyPendingImages[:0]
		for _, p := range t.kittyPendingImages {
			if p.imageID != imageID {
				out = append(out, p)
			} else {
				changed = true
			}
		}
		t.kittyPendingImages = compactSlice(out)
	}
	if changed {
		t.markFullyDamaged()
	}
}

// deleteKittyImagesPolicy runs a parsed a=d per the kitty delete matrix.
func (t *Crosswords) deleteKittyImagesPolicy(imageID, imageNumber, placementID uint32, policy kittyDeletePolicy, freed bool) {
	switch policy {
	case kittyDelDefault, kittyDelAll:
		t.dropAllKittyPlacements()
		if freed {
			t.clearKittyStoreData()
		}
		return
	case kittyDelByID:
		t.deleteKittyImageOrPlacement(imageID, placementID)
		return
	case kittyDelByNumber:
		id, ok := t.kittyImageNumberNewest(imageNumber)
		if !ok {
			return // an unknown number deletes nothing (kitty's ENOENT-free posture)
		}
		t.deleteKittyImageOrPlacement(id, placementID)
		return
	case kittyDelGeometry:
		return // sequenced: geometry-scoped deletes need renderer-side rects
	}
}

// clearKittyStoreData: frees the transmit-only store.
func (t *Crosswords) clearKittyStoreData() {
	changed := len(t.kittyImages) > 0 || len(t.kittyPendingImages) > 0 || t.kittyAnimations != nil
	t.kittyImages = nil
	t.kittyImageNumbers = nil
	t.kittyImplicit = nil
	t.kittyTextureContents = nil
	t.kittyPendingImages = nil
	t.kittyAnimations = nil // every animation dies with its image's data
	t.kittyImageVersion++
	t.clearKittyPredecode()
	t.gfxLedger.dropWhere(func(key graphicLedgerKey) bool { return key.kind == kindStore })
	if changed {
		t.markFullyDamaged()
	}
}

// dropAllKittyPlacements removes kitty placements, keeps pixel store.
func (t *Crosswords) dropAllKittyPlacements() {
	changed := len(t.graphics) > 0
	if changed {
		out := make([]graphics.PlacedImage, 0, len(t.graphics))
		for _, p := range t.graphics {
			if isAtlasPlacement(p) {
				out = append(out, p)
			}
		}
		t.graphics = out
		t.syncPlacementLedger()
	}
	if t.kittyVirtualPlacements != nil {
		if len(t.kittyVirtualPlacements) > 0 {
			changed = true
			t.kittyVirtualVersion++
			t.gfxLedger.dropWhere(func(key graphicLedgerKey) bool { return key.kind == kindVirtualPlacement })
		}
		t.kittyVirtualPlacements = nil // re-healed lazily by ensureKittyStores
	}
	// Lowercase d=a kills only placements; d=A takes the pixel store too.
	if changed {
		t.reapAnonymousKittyImages()
		t.markFullyDamaged()
	}
}

// deleteKittyImageOrPlacement: p!=0 deletes the placement, 0 = image.
func (t *Crosswords) deleteKittyImageOrPlacement(imageID, placementID uint32) {
	if placementID != 0 {
		t.dropKittyVirtualPlacement(uint64(imageID)<<32 | uint64(placementID))
		t.reapAnonymousKittyImages()
		return
	}
	t.deleteKittyImages(imageID)
}

// kittyImageNumberNewest: id of the newest image carrying imageNumber.
func (t *Crosswords) kittyImageNumberNewest(imageNumber uint32) (uint32, bool) {
	if t.kittyImageNumbers == nil || imageNumber == 0 {
		return 0, false
	}
	id, ok := t.kittyImageNumbers[imageNumber]
	return id, ok
}
