package crosswords

import (
	"slices"
	"testing"

	"github.com/antgroup/hugescm/modules/graphics"
)

// The unified graphics pool (graphic_ledger.go): table-driven charge/drop/evictTo coverage — replace arithmetic, the mixed-kind oldest-first LRU, keep protection, the reseat's swap conservation — plus the store-path semantics that ride on it.

// orderTerm is a bare Crosswords: the kitty store paths are nil-tolerant by contract (ensureKittyStores lazy-allocs; markFullyDamaged is a flag store).
func orderTerm() *Crosswords { return &Crosswords{} }

// storeTiny stores a 10-byte image at id and returns the ledger total.
func storeTiny(t *testing.T, term *Crosswords, id uint32) {
	t.Helper()
	term.storeKittyImage(id, 0, graphics.GraphicData{
		ID:     graphics.NewGraphicID(graphics.KittyImageKey(id)),
		Width:  10,
		Height: 1,
		Pixels: make([]byte, 10),
	}, false)
}

// storedIDs snapshots the live store's ids (ascending).
func storedIDs(term *Crosswords) []uint32 {
	ids := make([]uint32, 0, len(term.kittyImages))
	for id := range term.kittyImages {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// ledgerOrder snapshots the pool's eviction order (oldest first).
func ledgerOrder(term *Crosswords) []graphicLedgerKey {
	return slices.Clone(term.gfxLedger.order)
}

// TestGraphicLedgerChargeReplaceDrop pins the account table: replace unloads inside charge, drop returns the freed bytes, order mirrors the account.
func TestGraphicLedgerChargeReplaceDrop(t *testing.T) {
	cases := []struct {
		name  string
		run   func(*graphicLedger)
		total int
		order []graphicLedgerKey
	}{
		{"charge two", func(l *graphicLedger) { l.charge(kittyStoreKey(1), 10); l.charge(kittyStoreKey(2), 20) }, 30,
			[]graphicLedgerKey{kittyStoreKey(1), kittyStoreKey(2)}},
		{"replace halves", func(l *graphicLedger) { l.charge(kittyStoreKey(1), 10); l.charge(kittyStoreKey(1), 4) }, 4,
			[]graphicLedgerKey{kittyStoreKey(1)}},
		{"drop", func(l *graphicLedger) {
			l.charge(kittyStoreKey(1), 10)
			l.charge(kittyStoreKey(2), 20)
			l.drop(kittyStoreKey(1))
		}, 20,
			[]graphicLedgerKey{kittyStoreKey(2)}},
		{"drop absent", func(l *graphicLedger) { l.drop(kittyStoreKey(9)) }, 0, nil},
		{"reset", func(l *graphicLedger) { l.charge(kittyStoreKey(1), 10); l.reset() }, 0, nil},
	}
	for _, tc := range cases {
		var l graphicLedger
		tc.run(&l)
		if l.total != tc.total {
			t.Errorf("%s: total=%d, want %d", tc.name, l.total, tc.total)
		}
		if !slices.Equal(l.order, tc.order) {
			t.Errorf("%s: order=%v, want %v", tc.name, l.order, tc.order)
		}
	}
}

// TestGraphicLedgerMixedKindLRU — store/stash/placement share ONE oldest-first order, no per-kind pools.
func TestGraphicLedgerMixedKindLRU(t *testing.T) {
	var l graphicLedger
	l.charge(kittyStoreKey(1), 10)
	l.charge(kittyStashKey(2), 10)
	l.charge(kittyPlacementKey(3), 10)
	var shed []uint64
	l.evictTo(graphicLedgerKey{}, 15, func(key graphicLedgerKey) {
		shed = append(shed, key.id)
		l.drop(key)
	})
	// 30 bytes → 15: the two oldest (store 1, stash 2) go first across kind lines.
	if !slices.Equal(shed, []uint64{1, 2}) {
		t.Fatalf("shed %v, want [1 2] (oldest-first across kinds)", shed)
	}
	if l.total != 10 || len(l.bytes) != 1 {
		t.Fatalf("total=%d entries=%d, want 10/1", l.total, len(l.bytes))
	}
}

// TestGraphicLedgerKeepProtected — the just-landed entry is exempt even when it is the oldest.
func TestGraphicLedgerKeepProtected(t *testing.T) {
	var l graphicLedger
	l.charge(kittyStoreKey(1), 10)
	l.charge(kittyStoreKey(2), 10)
	l.evictTo(kittyStoreKey(1), 0, func(key graphicLedgerKey) {
		if key == kittyStoreKey(1) {
			t.Fatal("keep was evicted")
		}
		l.drop(key)
	})
	if _, ok := l.bytes[kittyStoreKey(1)]; !ok {
		t.Fatal("keep entry lost")
	}
	if l.total != 10 {
		t.Fatalf("total after keep-exempt shed = %d, want 10", l.total)
	}
}

// TestGraphicLedgerEvictStopsWhenNothingFrees — a shed-less onEvict still terminates: the charge goes with each pass, a no-progress pass stops.
func TestGraphicLedgerEvictStopsWhenNothingFrees(t *testing.T) {
	var l graphicLedger
	l.charge(kittyStoreKey(1), 10)
	l.charge(kittyStoreKey(2), 10)
	calls := 0
	l.evictTo(graphicLedgerKey{}, 0, func(graphicLedgerKey) { calls++ }) // drop-less onEvict: nothing frees
	if calls != 2 {
		t.Fatalf("evictor made %d passes, want exactly one pass per entry", calls)
	}
	if l.total != 0 || len(l.order) != 0 {
		t.Fatalf("account after the no-op shed: total=%d order=%d, want empty", l.total, len(l.order))
	}
}

// TestKittyStoreOrderFloodEvictsOldest — a flood past the target sheds oldest-transmit first, exempting the keep id.
func TestKittyStoreOrderFloodEvictsOldest(t *testing.T) {
	term := orderTerm()
	for id := uint32(1); id <= 300; id++ {
		storeTiny(t, term, id)
	}
	if len(term.kittyImages) != 300 || len(term.gfxLedger.order) != 300 {
		t.Fatalf("setup: store=%d order=%d, want 300/300", len(term.kittyImages), len(term.gfxLedger.order))
	}
	// 300 images × 10 bytes = 3000: shed down to 1000 → the newest 100 survive.
	term.evictKittyStoreTo(0, 1000)
	want := make([]uint32, 0, 100)
	for id := uint32(201); id <= 300; id++ {
		want = append(want, id)
	}
	if got := storedIDs(term); !slices.Equal(got, want) {
		t.Fatalf("evicted %v, want newest 100 %v", got, want)
	}
	if term.gfxLedgerTotal() != 1000 {
		t.Fatalf("ledger after evict = %d, want 1000", term.gfxLedgerTotal())
	}
}

// TestKittyStoreOrderKeepIDExempt — the entry that just landed never sheds, even when it is the oldest-transmit survivor.
func TestKittyStoreOrderKeepIDExempt(t *testing.T) {
	term := orderTerm()
	for id := uint32(1); id <= 12; id++ {
		storeTiny(t, term, id)
	}
	term.evictKittyStoreTo(5, 50) // 120 → 50 bytes: seven 10-byte sheds
	want := []uint32{5, 9, 10, 11, 12}
	if got := storedIDs(term); !slices.Equal(got, want) {
		t.Fatalf("kept %v, want %v (keepID 5 exempt)", got, want)
	}
	if term.gfxLedgerTotal() != 50 {
		t.Fatalf("ledger = %d, want 50", term.gfxLedgerTotal())
	}
}

// TestKittyStoreOrderReStoreMovesToBack — a same-id retransmit re-arms the eviction clock: the re-stored id sheds LAST among its elders.
func TestKittyStoreOrderReStoreMovesToBack(t *testing.T) {
	term := orderTerm()
	for id := uint32(1); id <= 3; id++ {
		storeTiny(t, term, id)
	}
	storeTiny(t, term, 1) // re-store id 1
	if !slices.Equal(ledgerOrder(term), []graphicLedgerKey{kittyStoreKey(2), kittyStoreKey(3), kittyStoreKey(1)}) {
		t.Fatalf("order after re-store = %v, want [2 3 1]", ledgerOrder(term))
	}
	term.evictKittyStoreTo(0, 10) // shed two: 2 then 3 go first
	if got := storedIDs(term); !slices.Equal(got, []uint32{1}) {
		t.Fatalf("kept %v, want [1] (re-stored id sheds last)", got)
	}
}

// TestKittyStoreOrderDeletePrunesIndex — a=d's deleteKittyImages path uncharges the pool with the map, so a deleted id cannot shadow the eviction order.
func TestKittyStoreOrderDeletePrunesIndex(t *testing.T) {
	term := orderTerm()
	for id := uint32(1); id <= 3; id++ {
		storeTiny(t, term, id)
	}
	term.deleteKittyImages(2)
	if !slices.Equal(ledgerOrder(term), []graphicLedgerKey{kittyStoreKey(1), kittyStoreKey(3)}) {
		t.Fatalf("order after delete = %v, want [1 3]", ledgerOrder(term))
	}
	term.evictKittyStoreTo(0, 10)
	if got := storedIDs(term); !slices.Equal(got, []uint32{3}) {
		t.Fatalf("kept %v, want [3]", got)
	}
}

// TestKittyStoreNilTolerantEvict — a bare store (nothing stored) shed-request must be a no-op, not a panic.
func TestKittyStoreNilTolerantEvict(t *testing.T) {
	term := orderTerm()
	term.gfxLedger.charge(kittyStoreKey(7), 10) // a charge with no backing state (drifted ledger)
	term.evictKittyStoreTo(0, 0)
	if len(term.kittyImages) != 0 || term.gfxLedgerTotal() != 0 {
		t.Fatalf("nil store shed %d entries, ledger=%d", len(term.kittyImages), term.gfxLedgerTotal())
	}
}

// TestKittyPoolReseatSwapConservation — an alt-screen swap uncharges the parked screen's store and
// placements and re-charges the incoming screen's one-for-one: the pool's total tracks the ACTIVE
// screen's live bytes, neither dropping nor double-counting across the swap.
func TestKittyPoolReseatSwapConservation(t *testing.T) {
	term := newTerm(4, 8, 10)
	primary, alt := make([]byte, 32), make([]byte, 64)
	storeTiny(t, term, 1)
	term.storeKittyImage(2, 0, graphics.GraphicData{ID: graphics.NewGraphicID(graphics.KittyImageKey(2)), Pixels: primary}, false)
	term.placeInlineImage(graphics.GraphicData{ID: graphics.NewGraphicID(graphics.AtlasImageKey(1)), Pixels: alt}, 1)
	if got := term.gfxLedgerTotal(); got != 10+32+64 {
		t.Fatalf("setup: pool=%d, want 106", got)
	}

	before := term.gfxLedgerTotal()
	term.swapAlt() // ?1049 enter: the alt screen (empty) takes the pool's screen share
	if got := term.gfxLedgerTotal(); got != before-32-64-10 {
		t.Fatalf("after enter: pool=%d, want %d (parked screen unparked from the account)", got, before-32-64-10)
	}
	term.storeKittyImage(3, 0, graphics.GraphicData{ID: graphics.NewGraphicID(graphics.KittyImageKey(3)), Pixels: make([]byte, 128)}, false)
	if got := term.gfxLedgerTotal(); got != 128 {
		t.Fatalf("alt-side store: pool=%d, want 128", got)
	}
	term.swapAlt() // back to the primary: the parked bytes retake their charge
	if got := term.gfxLedgerTotal(); got != 10+32+64 {
		t.Fatalf("after leave: pool=%d, want 106", got)
	}
	if got := storedIDs(term); !slices.Equal(got, []uint32{1, 2}) {
		t.Fatalf("store after swap-back=%v, want [1 2] (nothing evicted by the reseat)", got)
	}
}

// TestKittyPoolReseatOrderDeterministic — the reseat charges unseen ids in ascending order, so the eviction order is identical in every process.
func TestKittyPoolReseatOrderDeterministic(t *testing.T) {
	term := orderTerm()
	term.gfxLedger.reseat(kindStore, map[uint64]int{7: 10, 2: 10, 5: 10})
	got := make([]uint64, 0, len(term.gfxLedger.order))
	for _, k := range term.gfxLedger.order {
		got = append(got, k.id)
	}
	if !slices.Equal(got, []uint64{2, 5, 7}) {
		t.Fatalf("reseat order = %v, want ascending [2 5 7]", got)
	}
}

// TestKittyPlacementPoolEvictsOldest — when a placement tips the pool over the cap, the OLDEST one — even on-screen — disappears with a full damage mark.
func TestKittyPlacementPoolEvictsOldest(t *testing.T) {
	term := newTerm(4, 8, 10)
	place := func(id uint32, pixels []byte) graphics.GraphicID {
		gid := graphics.NewGraphicID(graphics.KittyImageKey(id))
		term.placeInlineImage(graphics.GraphicData{ID: gid, Width: 1, Height: 1, ColorType: graphics.ColorTypeRGBA, Pixels: pixels}, 1)
		return gid
	}
	first := place(1, []byte{1, 1, 1, 255})
	second := place(2, []byte{2, 2, 2, 255})
	// A filler charged AFTER both placements (young on the LRU), sized so the next placement sheds exactly one (4 bytes).
	term.gfxLedger.charge(kittyStashKey(0xFFFFFF00), kittyStoreCapBytes-12)

	term.ConsumeFullDamage()
	third := place(3, make([]byte, 8)) // the tipping placement — exempt from the shed

	if pretty, ok := term.gfxLedger.bytes[kittyPlacementKey(first.Get())]; ok {
		t.Fatalf("the oldest placement survived pool pressure: charged=%d entries=%d", pretty, len(term.gfxLedger.bytes))
	}
	if !term.ConsumeFullDamage() {
		t.Fatal("the evicted on-screen placement never damaged")
	}
	for _, live := range []graphics.GraphicID{second, third} {
		if _, ok := term.gfxLedger.bytes[kittyPlacementKey(live.Get())]; !ok {
			t.Fatalf("placement %d was shed while only the oldest should have gone", live.Get())
		}
	}
	if len(term.gfxLedger.order) != 3 {
		t.Fatalf("pool order=%d, want the filler plus the two survivors", len(term.gfxLedger.order))
	}
}

// TestKittyDisplayLandingRunsEviction — a display landing re-charges then MUST run the eviction, or a landing could park the pool above the cap.
func TestKittyDisplayLandingRunsEviction(t *testing.T) {
	term := newTerm(4, 8, 10)
	term.storeKittyImage(1, 0, graphics.GraphicData{ID: graphics.NewGraphicID(graphics.KittyImageKey(1)), Width: 2, Height: 2, ColorType: graphics.ColorTypeRGBA, Pixels: make([]byte, 10)}, false)
	// A filler charged after the store (younger on the LRU), sized so the landing growth tips the cap.
	term.gfxLedger.charge(kittyStashKey(0xFFFFFF00), kittyStoreCapBytes-10)

	term.ConsumeFullDamage()
	term.landKittyDisplayPixels(1, make([]byte, 32))
	if got := term.gfxLedgerTotal(); got > kittyStoreCapBytes {
		t.Fatalf("landing left the pool at %d, above the cap", got)
	}
	if _, ok := term.kittyImages[1]; !ok {
		t.Fatal("the just-landed image was shed (keep protection lost)")
	}
	if _, ok := term.gfxLedger.bytes[kittyStashKey(0xFFFFFF00)]; ok {
		t.Fatal("the younger filler should have shed before the landed image")
	}
	term.ConsumeFullDamage()
}
