// Unified graphics byte ledger: store, chunk stash, and placements share one 256MB pool under one oldest-first LRU (zero locking, eviction at the existing charge/chunk trigger points).

package crosswords

import (
	"slices"

	"github.com/antgroup/hugescm/modules/graphics"
)

// graphicKind labels one ledger entry kind per id space.
type graphicKind uint8

const (
	// kindStore charges a stored kitty image (pixels + any attached animation frames) under its u32 id.
	kindStore graphicKind = iota
	// kindStash charges a stashed m=1 chunked transmission under its accumulator key.
	kindStash
	// kindPlacement charges one inline placement (kitty a=T/a=p direct + sixel/iTerm2) under its GraphicID.
	kindPlacement
	// kindVirtualPlacement charges one U+10EEEE virtual placement under (imageID<<32 | placementID).
	kindVirtualPlacement
)

// graphicLedgerKey is one charged entry: the kind picks the id space (store/stash = kitty u32 ids and accumulator keys, placement = GraphicID).
type graphicLedgerKey struct {
	kind graphicKind
	id   uint64
}

// graphicLedger is the byte account: total + per-key charges mirrored by an oldest-first eviction order kept in lockstep (stale slots compact lazily, never a live-lock).
type graphicLedger struct {
	total int
	bytes map[graphicLedgerKey]int
	order []graphicLedgerKey
}

// charge records key at n bytes (an existing charge unloads first — replace arithmetic lives here, not in callers) and moves the key to the back of the eviction order.
func (l *graphicLedger) charge(key graphicLedgerKey, n int) {
	l.drop(key)
	if l.bytes == nil {
		l.bytes = make(map[graphicLedgerKey]int)
	}
	l.bytes[key] = n
	l.order = append(l.order, key)
	l.total += n
}

// drop uncharges key, returning the bytes freed (0 when absent — idempotent, safe from inside an eviction callback).
func (l *graphicLedger) drop(key graphicLedgerKey) int {
	n, ok := l.bytes[key]
	if !ok {
		return 0
	}
	delete(l.bytes, key)
	l.total -= n
	for i, k := range l.order {
		if k == key {
			l.order = slices.Delete(l.order, i, i+1)
			break
		}
	}
	return n
}

// reseat re-seats one kind against want (id → bytes): vanished ids unload, unseen ones charge at the back in ascending-id order, matched ids keep their order slot (idempotent, not an LRU touch).
func (l *graphicLedger) reseat(kind graphicKind, want map[uint64]int) {
	for key := range l.bytes {
		if key.kind != kind {
			continue
		}
		if _, ok := want[key.id]; !ok {
			l.drop(key)
		}
	}
	ids := make([]uint64, 0, len(want))
	for id := range want {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		n := want[id]
		key := graphicLedgerKey{kind, id}
		if cur, ok := l.bytes[key]; ok && cur == n {
			continue
		}
		l.charge(key, n)
	}
}

// dropWhere uncharges every entry matching keep (a sweep for a whole kind).
func (l *graphicLedger) dropWhere(keep func(graphicLedgerKey) bool) {
	for key := range l.bytes {
		if keep(key) {
			l.drop(key)
		}
	}
}

// reset uncharges everything (RIS's hard reset).
func (l *graphicLedger) reset() {
	l.total = 0
	l.bytes = nil
	l.order = nil
}

// evictTo sheds oldest-charged entries through onEvict (keep exempt; it frees state, never nets a charge) until total is at target or below — a no-progress pass stops, parking the remainder above target until the next charge.
func (l *graphicLedger) evictTo(keep graphicLedgerKey, target int, onEvict func(graphicLedgerKey)) {
	for l.total > target {
		key, ok := l.nextOldest(keep)
		if !ok {
			return
		}
		before := l.total
		l.drop(key)
		onEvict(key)
		if l.total >= before {
			return
		}
	}
}

// nextOldest pops the oldest live non-keep entry off the order front (O(1) common case); stale slots are skipped and compacted past 2× the account + 64.
func (l *graphicLedger) nextOldest(keep graphicLedgerKey) (graphicLedgerKey, bool) {
	for i, key := range l.order {
		if _, ok := l.bytes[key]; !ok {
			continue
		}
		if key == keep {
			continue
		}
		if i == 0 {
			l.order = l.order[1:]
		} else {
			l.order = slices.Delete(l.order, i, i+1)
		}
		return key, true
	}
	if len(l.order) > 2*len(l.bytes)+64 {
		l.compact()
	}
	return graphicLedgerKey{}, false
}

// compact filters stale ids out of the order in place (a map rebuild would lose the age order).
func (l *graphicLedger) compact() {
	live := l.order[:0]
	for _, key := range l.order {
		if _, ok := l.bytes[key]; ok {
			live = append(live, key)
		}
	}
	l.order = live
}

// kittyStoreKey is the ledger key of one stored kitty image id.
func kittyStoreKey(imageID uint32) graphicLedgerKey {
	return graphicLedgerKey{kindStore, uint64(imageID)}
}

// kittyStashKey is the ledger key of one stashed chunked transmission.
func kittyStashKey(key uint32) graphicLedgerKey { return graphicLedgerKey{kindStash, uint64(key)} }

// kittyPlacementKey is the ledger key of one inline placement's GraphicID.
func kittyPlacementKey(id uint64) graphicLedgerKey { return graphicLedgerKey{kindPlacement, id} }

// kittyVirtualPlacementKey is the ledger key of one U+10EEEE virtual placement.
func kittyVirtualPlacementKey(imageID, placementID uint32) graphicLedgerKey {
	return graphicLedgerKey{kindVirtualPlacement, uint64(imageID)<<32 | uint64(placementID)}
}

// gfxLedgerTotal is the pool's byte total — also the assertion seam for the ledger tests.
func (t *Crosswords) gfxLedgerTotal() int { return t.gfxLedger.total }

// chargeKittyImage re-charges one stored image's pool footprint (pixels + attached animation, one entry so they evict together); no-op for an unknown id.
func (t *Crosswords) chargeKittyImage(imageID uint32) {
	gd, ok := t.kittyImages[imageID]
	if !ok {
		return
	}
	n := len(gd.Pixels)
	if anim := t.kittyAnimations[imageID]; anim != nil {
		n += anim.ledgerBytes()
	}
	t.gfxLedger.charge(kittyStoreKey(imageID), n)
}

// evictKittyPool sheds oldest-charged entries (one mixed LRU over store/stash/placements) until the pool is at target: a stored image dies whole, a stash loses its transmission, an on-screen placement disappears (damage marks it).
func (t *Crosswords) evictKittyPool(keep graphicLedgerKey, target int) {
	t.gfxLedger.evictTo(keep, target, func(key graphicLedgerKey) {
		switch key.kind {
		case kindStore:
			t.deleteKittyImages(uint32(key.id))
		case kindStash:
			t.dropKittyChunk(uint32(key.id))
		case kindPlacement:
			t.dropKittyPlacement(key.id)
		case kindVirtualPlacement:
			t.dropKittyVirtualPlacement(key.id)
		}
	})
}

// dropKittyPlacement removes one inline placement by GraphicID and damages (the pool entry already unloaded; this is the eviction callback's live half).
func (t *Crosswords) dropKittyPlacement(id uint64) {
	target := graphics.NewGraphicID(id)
	for i, p := range t.graphics {
		if p.ID != target {
			continue
		}
		t.graphics = slices.Delete(t.graphics, i, i+1)
		t.markFullyDamaged()
		return
	}
}

// syncPlacementLedger re-seats the placement half against t.graphics: out-of-band frees (scroll/erase/regrid/delete) unload, unseen ones charge at the back.
func (t *Crosswords) syncPlacementLedger() {
	want := make(map[uint64]int, len(t.graphics))
	for _, p := range t.graphics {
		want[p.ID.Get()] = len(p.Data.Pixels)
	}
	t.gfxLedger.reseat(kindPlacement, want)
}

// reseatGraphicsLedger re-seats the pool's screen share around an alt-screen swap: the parked screen uncharges, the incoming one retakes (no eviction — a swap moves no bytes).
func (t *Crosswords) reseatGraphicsLedger() {
	store := make(map[uint64]int, len(t.kittyImages))
	for id, gd := range t.kittyImages {
		n := len(gd.Pixels)
		if anim := t.kittyAnimations[id]; anim != nil {
			n += anim.ledgerBytes()
		}
		store[uint64(id)] = n
	}
	place := make(map[uint64]int, len(t.graphics))
	for _, p := range t.graphics {
		place[p.ID.Get()] = len(p.Data.Pixels)
	}
	stash := make(map[uint64]int, len(t.kittyChunked))
	for key, tr := range t.kittyChunked {
		stash[uint64(key)] = len(tr.cmd.payload) + kittyChunkEntryBytes
	}
	virtual := make(map[uint64]int, len(t.kittyVirtualPlacements))
	for key := range t.kittyVirtualPlacements {
		virtual[uint64(key.imageID)<<32|uint64(key.placementID)] = kittyVirtualPlacementBytes
	}
	t.gfxLedger.reseat(kindStore, store)
	t.gfxLedger.reseat(kindStash, stash)
	t.gfxLedger.reseat(kindPlacement, place)
	t.gfxLedger.reseat(kindVirtualPlacement, virtual)
}
