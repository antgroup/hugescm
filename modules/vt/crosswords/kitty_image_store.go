// Transmit-only kitty image store + virtual-placement machinery: TransmitTime doubles as the texture generation, isKittyUploaded/ensureKittyUpload gate the first virtual placement (re-placing never resends; a retransmit re-queues via the time mismatch), and resolveVirtualPlacement is the id-0 → lowest-id fallback.

package crosswords

import (
	"cmp"
	"slices"
	"time"

	"github.com/antgroup/hugescm/modules/graphics"
)

// ensureKittyStores lazy-allocates the kitty realm maps on the first a=t / a=p,U=1 / a=T,U=1; nil maps are skipped everywhere they are read, so non-kitty Crosswords cost a single nil check.
func (t *Crosswords) ensureKittyStores() {
	if t.kittyImages == nil {
		t.kittyImages = make(map[uint32]graphics.GraphicData)
	}
	if t.kittyImplicit == nil {
		t.kittyImplicit = make(map[uint32]struct{})
	}
	if t.kittyTextureContents == nil {
		t.kittyTextureContents = make(map[uint32]time.Time)
	}
	if t.kittyVirtualPlacements == nil {
		t.kittyVirtualPlacements = make(map[kittyVPKey]kittyVirtualPlacement)
	}
	if t.kittyImageNumbers == nil {
		t.kittyImageNumbers = make(map[uint32]uint32)
	}
}

// kittyStoreCapBytes is the unified graphics pool's byte budget (kitty quotas 256MB too): the
// transmit store, the chunk stash, and the inline placements share it; storing past it evicts
// oldest-charged entries through the same deleteKittyImages path a=d uses, so a store-and-forget
// client cannot pin memory until RIS. Only the active screen's share charges — a parked alt screen
// uncharges for the swap (reseatGraphicsLedger).
const kittyStoreCapBytes = 256 << 20

// kittyVirtualPlacementBytes charges one virtual placement's map/struct overhead against the pool.
const kittyVirtualPlacementBytes = 64

// kittyVirtualPlacementMaxEntries bounds the U+10EEEE registry under a placement flood.
const kittyVirtualPlacementMaxEntries = 4096

// storeKittyImage stores (or replaces) a transmit-only kitty image at imageID — pixels wait for a placement before the GPU; imageNumber rides for d=n deletion, newest-wins. TransmitTime doubles as the texture generation: a re-store of the SAME id must advance strictly past the prior store and recorded upload time or the new pixels never re-upload. The ledger adjusts on replace; the pool evicts oldest-first.
func (t *Crosswords) storeKittyImage(imageID uint32, imageNumber uint32, gd graphics.GraphicData, implicit bool) {
	t.ensureKittyStores()
	if implicit {
		t.kittyImplicit[imageID] = struct{}{}
	} else {
		delete(t.kittyImplicit, imageID)
	}
	// "Now" by default, bumped strictly past any same-or-later stamp; the convergence runs over ALL copies of the id — active store, the global texture record, and the parked screen's store — or a swap-back would serve a stale GPU texture for an id retransmitted on the other screen.
	now := time.Now()
	if prev, ok := t.kittyImages[imageID]; ok && !prev.TransmitTime.Before(now) {
		now = prev.TransmitTime.Add(time.Nanosecond)
	}
	if prev, ok := t.inactiveGraphicsScreen.kittyImages[imageID]; ok && !prev.TransmitTime.Before(now) {
		now = prev.TransmitTime.Add(time.Nanosecond)
	}
	if rec, ok := t.kittyTextureContents[imageID]; ok && !rec.Before(now) {
		now = rec.Add(time.Nanosecond)
	}
	gd.TransmitTime = now
	// A same-id retransmit RESETS the animation (replacing an image drops its frames — the pool
	// re-charges to the bare pixels through chargeKittyImage); the next animation command re-ensures lazily from the fresh pixels.
	t.dropKittyAnimation(imageID)
	// Byte-ledger: charge the new payload (an old charge for the same id is unloaded inside), then evict oldest-charged entries over cap (each eviction sweeps placements via deleteKittyImages).
	t.dropKittyPendingImage(imageID)
	t.kittyImages[imageID] = gd
	t.kittyImageVersion++
	t.chargeKittyImage(imageID)
	if imageNumber > 0 {
		t.kittyImageNumbers[imageNumber] = imageID
	}
	t.evictKittyPool(kittyStoreKey(imageID), kittyStoreCapBytes)
	t.markFullyDamaged()
}

// evictKittyStoreTo sheds oldest-charged pool entries until the pool is AT target or below (the
// just-landed image exempt) — the target is a line to run to, not a ceiling; a below-zero target
// sheds everything evictable.
func (t *Crosswords) evictKittyStoreTo(keep uint32, target int) {
	t.evictKittyPool(kittyStoreKey(keep), target)
}

// dropKittyPendingImage discards queued upload entries for imageID — a re-store already superseded their pixels, so letting a stale entry ride would pin the replaced payload outside the byte ledger, unreachable to eviction.
func (t *Crosswords) dropKittyPendingImage(imageID uint32) {
	if len(t.kittyPendingImages) == 0 {
		return
	}
	out := make([]kittyPendingImage, 0, len(t.kittyPendingImages)-1) // fresh array: a reused backing array would pin the dropped payload past the trim
	for _, p := range t.kittyPendingImages {
		if p.imageID != imageID {
			out = append(out, p)
		}
	}
	t.kittyPendingImages = out
}

// ReadKittyVirtualPlacements copies the virtual-placement registry into the renderer-facing read model for the renderer's U+10EEEE placeholder scan; the map never leaves the core, and entries ascend by (imageID, placementID). Call under the Surface lock (RenderState snapshot); nil when nothing is registered.
func (t *Crosswords) ReadKittyVirtualPlacements() []graphics.VirtualPlacement {
	if len(t.kittyVirtualPlacements) == 0 {
		return nil
	}
	keys := make([]kittyVPKey, 0, len(t.kittyVirtualPlacements))
	for k := range t.kittyVirtualPlacements {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b kittyVPKey) int {
		if c := cmp.Compare(a.imageID, b.imageID); c != 0 {
			return c
		}
		return cmp.Compare(a.placementID, b.placementID)
	})
	gs := make([]graphics.VirtualPlacement, 0, len(keys))
	for _, k := range keys {
		p := t.kittyVirtualPlacements[k]
		gs = append(gs, graphics.VirtualPlacement{
			ImageID:     p.imageID,
			PlacementID: p.placementID,
			Columns:     p.columns,
			Rows:        p.rows,
			SourceX:     p.sourceX,
			SourceY:     p.sourceY,
			SourceW:     p.sourceWidth,
			SourceH:     p.sourceHeight,
			CellXOffset: p.cellXOffset,
			CellYOffset: p.cellYOffset,
			ZIndex:      p.zIndex,
		})
	}
	return gs
}

// ReadKittyImages copies the transmit-only store as source-only PlacedImages (the renderer's texture cache resolves U+10EEEE runs through it); re-stores replace map values so a snapshot stays stable for a lock-free render; ids ascend for deterministic draw order. Call under the Surface lock; nil when nothing is stored.
func (t *Crosswords) ReadKittyImages() []graphics.PlacedImage {
	if len(t.kittyImages) == 0 {
		return nil
	}
	ids := make([]uint32, 0, len(t.kittyImages))
	for id := range t.kittyImages {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	out := make([]graphics.PlacedImage, 0, len(ids))
	for _, id := range ids {
		out = append(out, graphics.PlacedImage{
			ID:   graphics.NewGraphicID(graphics.KittyImageKey(id)),
			Data: t.kittyImages[id],
		})
	}
	return out
}

// isKittyUploaded reports whether the GPU texture for imageID already holds the stored pixels — the ensureKittyUpload gate; true when TransmitTime matches the recorded upload, false when unstored or retransmitted past it.
func (t *Crosswords) isKittyUploaded(imageID uint32) bool {
	gd, ok := t.kittyImages[imageID]
	if !ok {
		return false
	}
	return t.kittyTextureContents[imageID].Equal(gd.TransmitTime)
}

// IsKittyUploaded is the test seam for the per-image upload gate ("re-placing does not resend", "retransmit re-queues").
func (t *Crosswords) IsKittyUploaded(imageID uint32) bool { return t.isKittyUploaded(imageID) }

// ensureKittyUpload queues the stored pixels for the renderer's texture cache unless the texture already holds them (re-placing does not resend, a retransmit does); uniform across virtual and direct placement kinds.
func (t *Crosswords) ensureKittyUpload(imageID uint32) bool {
	if t.isKittyUploaded(imageID) {
		return false
	}
	gd, ok := t.kittyImages[imageID]
	if !ok {
		return false
	}
	t.ensureKittyStores()
	t.kittyTextureContents[imageID] = gd.TransmitTime
	t.kittyPendingImages = append(t.kittyPendingImages, kittyPendingImage{
		imageID: imageID,
		data:    gd,
	})
	t.markFullyDamaged()
	return true
}

// placeVirtualGraphic registers a metadata-only virtual placement; the renderer scans the U+10EEEE placeholder cells and resolves each via resolveVirtualPlacement. Idempotent in the placement_id.
func (t *Crosswords) placeVirtualGraphic(p kittyVirtualPlacement) {
	t.ensureKittyStores()
	key := kittyVPKey{p.imageID, p.placementID}
	if _, ok := t.kittyVirtualPlacements[key]; !ok && len(t.kittyVirtualPlacements) >= kittyVirtualPlacementMaxEntries {
		for victim := range t.kittyVirtualPlacements {
			t.dropKittyVirtualPlacement(uint64(victim.imageID)<<32 | uint64(victim.placementID))
			break
		}
	}
	t.kittyVirtualPlacements[key] = p
	t.gfxLedger.charge(kittyVirtualPlacementKey(p.imageID, p.placementID), kittyVirtualPlacementBytes)
	t.kittyVirtualVersion++
	t.reapAnonymousKittyImages()
	t.markFullyDamaged()
}

// dropKittyVirtualPlacement removes one registry entry by (imageID<<32 | placementID).
func (t *Crosswords) dropKittyVirtualPlacement(packed uint64) {
	key := kittyVPKey{imageID: uint32(packed >> 32), placementID: uint32(packed)}
	if _, ok := t.kittyVirtualPlacements[key]; !ok {
		return
	}
	delete(t.kittyVirtualPlacements, key)
	t.gfxLedger.drop(kittyVirtualPlacementKey(key.imageID, key.placementID))
	t.kittyVirtualVersion++
	t.markFullyDamaged()
}

// KittyVirtualVersion advances on every virtual-placement mutation.
func (t *Crosswords) KittyVirtualVersion() uint64 { return t.kittyVirtualVersion }

// KittyImageVersion advances on every transmit-store mutation.
func (t *Crosswords) KittyImageVersion() uint64 { return t.kittyImageVersion }

// placeKitty dispatches a=p: fresh pixels are stored first; the virtual path (U=1) runs ensureKittyUpload + placeVirtualGraphic, the direct path inline-places at the cursor. A payload-less re-place uses whatever pixels are CURRENTLY stored, so re-placing after a frame switch re-renders the new frame.
func (t *Crosswords) placeKitty(rsp kittyResponse) {
	if rsp.graphicData != nil {
		t.storeKittyImage(rsp.imageID, rsp.imageNumber, *rsp.graphicData, rsp.anonymous)
	}
	if rsp.virtualPlace {
		t.ensureKittyUpload(rsp.imageID)
		t.placeVirtualGraphic(rsp.placement)
		return
	}
	// Direct placement at the cursor: fresh pixels were stored above; without payload re-place the previously-stored image. The z= rides the same layer table the virtual path renders from.
	if rsp.graphicData != nil {
		t.placeInlineImageLayerOffset(t.placementGD(*rsp.graphicData, rsp.columns, rsp.rows), rsp.cursorMove, rsp.zIndex, graphics.ImageLayerFromZ(rsp.zIndex), rsp.cellXOffset, rsp.cellYOffset)
		return
	}
	t.ensureKittyStores()
	if gd, ok := t.kittyImages[rsp.imageID]; ok {
		t.placeInlineImageLayerOffset(t.placementGD(gd, rsp.columns, rsp.rows), rsp.cursorMove, rsp.zIndex, graphics.ImageLayerFromZ(rsp.zIndex), rsp.cellXOffset, rsp.cellYOffset)
	}
}

// placementGD folds the placement's c=/r= into a copy; the store stays bare and an omitted side derives from the source aspect.
func (t *Crosswords) placementGD(gd graphics.GraphicData, cols, rows uint32) graphics.GraphicData {
	if cols == 0 && rows == 0 {
		return gd
	}
	cellKind := func(n uint32) graphics.ResizeKind {
		if n == 0 {
			return graphics.ResizeAuto
		}
		return graphics.ResizeCells
	}
	gd.Resize = &graphics.ResizeCommand{
		Width:  graphics.ResizeParameter{Kind: cellKind(cols), N: cols},
		Height: graphics.ResizeParameter{Kind: cellKind(rows), N: rows},
	}
	// a stale display size (a re-place of a previously-placed image) must not
	// shadow the fresh resolution
	gd.DisplayWidth, gd.DisplayHeight = nil, nil
	return gd
}

// resolveVirtualPlacement resolves the placement a placeholder run refers to: non-zero ids match exactly; a 0/omitted id (clients omit it routinely) may resolve any virtual placement of the image — (image_id, 0) first, then the lowest id (deterministic, not hash order).
func resolveVirtualPlacement(
	placements map[kittyVPKey]kittyVirtualPlacement,
	imageID uint32,
	placementID uint32,
) (kittyVirtualPlacement, bool) {
	if placementID != 0 {
		vp, ok := placements[kittyVPKey{imageID, placementID}]
		return vp, ok
	}
	if vp, ok := placements[kittyVPKey{imageID, 0}]; ok {
		return vp, true
	}
	var best kittyVirtualPlacement
	found := false
	for k, vp := range placements {
		if k.imageID != imageID {
			continue
		}
		if !found || vp.placementID < best.placementID {
			best = vp
			found = true
		}
	}
	return best, found
}

// ResolveKittyVirtualPlacement is the method seam the renderer-side U+10EEEE scan reaches through the RenderState.
func (t *Crosswords) ResolveKittyVirtualPlacement(imageID, placementID uint32) (kittyVirtualPlacement, bool) {
	t.ensureKittyStores()
	return resolveVirtualPlacement(t.kittyVirtualPlacements, imageID, placementID)
}

// KittyPendingImages is the test seam for the upload queue: a snapshot copy of the queued entries.
func (t *Crosswords) KittyPendingImages() []kittyPendingImage {
	out := make([]kittyPendingImage, len(t.kittyPendingImages))
	copy(out, t.kittyPendingImages)
	return out
}

// ResetKittyPendingImages clears the upload queue (test helper).
func (t *Crosswords) ResetKittyPendingImages() {
	t.kittyPendingImages = compactSlice(t.kittyPendingImages[:0])
}

// kittyImageHasPlacement reports whether an inline or virtual placement still references imageID.
func (t *Crosswords) kittyImageHasPlacement(imageID uint32) bool {
	for i := range t.graphics {
		if t.graphics[i].ID.Get() == uint64(imageID) {
			return true
		}
	}
	for k := range t.kittyVirtualPlacements {
		if k.imageID == imageID {
			return true
		}
	}
	return false
}

// reapAnonymousKittyImages frees anonymous images whose last placement is gone.
func (t *Crosswords) reapAnonymousKittyImages() {
	if len(t.kittyImplicit) == 0 {
		return
	}
	var dead []uint32
	for id := range t.kittyImplicit {
		if _, ok := t.kittyImages[id]; !ok {
			delete(t.kittyImplicit, id)
			continue
		}
		if !t.kittyImageHasPlacement(id) {
			dead = append(dead, id)
		}
	}
	for _, id := range dead {
		t.deleteKittyImages(id)
	}
}

// deleteUnplacedKittyImages frees every stored image with no placement (ED 2 / ED 3).
func (t *Crosswords) deleteUnplacedKittyImages() {
	if len(t.kittyImages) == 0 {
		return
	}
	var dead []uint32
	for id := range t.kittyImages {
		if !t.kittyImageHasPlacement(id) {
			dead = append(dead, id)
		}
	}
	for _, id := range dead {
		t.deleteKittyImages(id)
	}
}
