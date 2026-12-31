package grid

import (
	"strconv"
	"testing"
)

// TestExtrasSweepSoundness pins the mark-and-sweep contract: referenced slots survive every cadence sweep, unreferenced slots recycle (bounded table), and the slot-0 sentinel never aliases a real id.
func TestExtrasSweepSoundness(t *testing.T) {
	g := New(4, 8, 10)

	// A live id: referenced by a cell (Put auto-marks) + NoteExtras (the pointer-write path's belt).
	live := g.ExtrasAlloc(CellExtra{ZeroWidth: string([]rune{0x0301})})
	if live == 0 {
		t.Fatal("first alloc returned the none-sentinel")
	}
	row := g.Raw().Row(0)
	row.Put(0, MakeCell('a', 0, live, 0, WideNarrow))
	g.NoteExtras(0)

	// A dead id: nobody references it.
	dead := g.ExtrasAlloc(CellExtra{ZeroWidth: string([]rune{0x0302})})

	// Push past the reclaim cadence with unique content — the sweep must run
	// (at least twice) and free everything unreferenced.
	for i := range extrasReclaimCadence + 16 {
		_ = g.ExtrasAlloc(CellExtra{ZeroWidth: string([]rune{rune(0x1000 + i)})})
	}
	if g.extras.allocsSinceReclaim >= extrasReclaimCadence {
		t.Fatalf("sweep cadence ran away: %d allocs since reclaim", g.extras.allocsSinceReclaim)
	}

	ex := g.ExtrasContent(live)
	if ex == nil || len([]rune(ex.ZeroWidth)) != 1 || []rune(ex.ZeroWidth)[0] != 0x0301 {
		t.Fatalf("live slot swept (corruption): %+v", ex)
	}
	if ex2 := g.ExtrasContent(dead); ex2 != nil && len([]rune(ex2.ZeroWidth)) == 1 && []rune(ex2.ZeroWidth)[0] == 0x0302 {
		t.Fatalf("dead slot never reclaimed: table %d slots", g.extras.Len())
	}
	if g.extras.Len() > 2*extrasReclaimCadence {
		t.Fatalf("table unbounded: %d slots", g.extras.Len())
	}

	// Free-list reuse must not produce stale content: a fresh alloc resolves.
	fresh := g.ExtrasAlloc(CellExtra{ZeroWidth: string([]rune{0x0404})})
	if fx := g.ExtrasContent(fresh); fx == nil || []rune(fx.ZeroWidth)[0] != 0x0404 {
		t.Fatalf("fresh slot unresolved: id=%d -> %+v", fresh, fx)
	}
	if caught := g.ExtrasContent(0); caught != nil {
		t.Fatal("slot-0 sentinel resolved non-nil")
	}
}

// TestExtrasInterning pins content sharing: identical content yields ONE id, distinct content a new one, empty content the sentinel.
func TestExtrasInterning(t *testing.T) {
	var ts ExtrasTable
	a := ts.Alloc(CellExtra{ZeroWidth: string([]rune{0x0301})})
	b := ts.Alloc(CellExtra{ZeroWidth: string([]rune{0x0301})})
	if a != b || a == 0 {
		t.Fatalf("interning failed: a=%d b=%d", a, b)
	}
	c := ts.Alloc(CellExtra{ZeroWidth: string([]rune{0x0301, 0x0302})})
	if c == a {
		t.Fatal("distinct content interned to one slot")
	}
	if zero := ts.Alloc(CellExtra{}); zero != 0 {
		t.Fatalf("empty content should be the sentinel, got %d", zero)
	}
}

// TestExtrasSlotReuseVisibility pins the reuse contract: a sweep-freed slot's content does NOT resurrect through later lookups, and free-list reuse hands the same id to the new content (no reader may hold a Get pointer across an alloc).
func TestExtrasSlotReuseVisibility(t *testing.T) {
	var ts ExtrasTable
	id := ts.Alloc(CellExtra{ZeroWidth: string([]rune{'x'})})
	// Simulate: unreferenced -> swept; then a different content reuses the id.
	live := make([]bool, len(ts.slots))
	ts.SweepUnmarked(live)
	reused := ts.Alloc(CellExtra{ZeroWidth: string([]rune{'y'})})
	if reused != id {
		t.Fatalf("expected free-list reuse of id %d, got %d", id, reused)
	}
	got := ts.Get(id)
	if len([]rune(got.ZeroWidth)) != 1 || []rune(got.ZeroWidth)[0] != 'y' {
		t.Fatalf("reused slot reads stale content: %+v", got)
	}
	if _, ok := ts.lookup[ExtrasKey{ZW: "x"}]; ok {
		t.Fatal("swept content left an intern entry (would resurrect stale ids)")
	}
}

// TestExtrasSweepNoDoubleFree pins the is_some() guard: a sweep over a table that still carries free-list holes must not re-push the same ids (two allocs sharing one id means the second overwrite clobbers the first's COW content while referenced).
func TestExtrasSweepNoDoubleFree(t *testing.T) {
	var t1 ExtrasTable
	uniqueLink := func(i int) CellExtra {
		id := strconv.Itoa(i) // explicit id: auto-ids would make every call a new content
		l := NewHyperlink(&id, "http://u/"+strconv.Itoa(i))
		return CellExtra{Hyperlink: &l}
	}
	// 5000 unique contents, then mass death with sweep; everything is free with holes recorded once.
	for i := range 5000 {
		t1.Alloc(uniqueLink(i))
	}
	live := make([]bool, len(t1.slots))
	t1.SweepUnmarked(live)
	firstFree := make([]uint32, len(t1.free))
	copy(firstFree, t1.free)
	// A second sweep (no intervening allocs) must be a no-op on the free list.
	t1.SweepUnmarked(live)
	seen := map[uint32]bool{}
	for _, f := range t1.free {
		if seen[f] {
			t.Fatalf("duplicate free id %d after consecutive sweeps", f)
		}
		seen[f] = true
		if int(f) >= len(t1.slots) || !t1.slots[f].IsEmpty() {
			t.Fatalf("free id %d out of range or holds content", f)
		}
	}
	if len(t1.free) != len(firstFree) {
		t.Fatalf("second sweep changed the free list: %d -> %d", len(firstFree), len(t1.free))
	}
	// And the pre-existing contract still holds: alloc after churn reuses exactly once, intern dedup intact (ExtrasKey compares *Hyperlink by pointer — spans share link objects by construction — so interning needs the SAME value here).
	same := uniqueLink(9000)
	a := t1.Alloc(same)
	b := t1.Alloc(same)
	if a != b || a == 0 || t1.Get(a) == nil || t1.Get(a).Hyperlink == nil {
		t.Fatalf("interning broken after double-sweep churn: a=%d b=%d", a, b)
	}
}

// TestExtrasSweepEndToEndPinIntact: a live cell's pinned hyperlink survives a mass-collapse + two consecutive sweep windows, and the churn allocs reusing freed ids never clobber it.
func TestExtrasSweepEndToEndPinIntact(t *testing.T) {
	g := New(1200, 8, 0) // 9600 cells
	pin := NewHyperlink(nil, "http://pin")
	g.Raw().Row(0).Put(0, MakeCell('P', 0, g.ExtrasAlloc(CellExtra{Hyperlink: &pin}), 0, WideNarrow))
	for i := range 9000 { // unique links, each owned by its own cell
		l := NewHyperlink(nil, "http://u/"+strconv.Itoa(i))
		row := i / 8
		col := i % 8
		if row == 0 && col == 0 {
			continue
		}
		g.Raw().Row(Line(row)).Put(Column(col), MakeCell('u', 0, g.ExtrasAlloc(CellExtra{Hyperlink: &l}), 0, WideNarrow))
	}
	// Mass death: blank every row but the pin row, then churn past the 4096
	// cadence twice so the sweep windows overlap the freed population.
	for row := 1; row < 1125; row++ {
		g.Raw().Row(Line(row)).Reset(0)
	}
	for i := range 9000 {
		l := NewHyperlink(nil, "http://w/"+strconv.Itoa(i))
		g.ExtrasAlloc(CellExtra{Hyperlink: &l})
	}
	cell := g.Raw().Row(0).At(0)
	got := g.ExtrasContent(cell.ExtrasID())
	if got == nil || got.Hyperlink == nil || got.Hyperlink.URI() != "http://pin" || got.Hyperlink.ID() != pin.ID() {
		t.Fatalf("pinned link destroyed by maneuvering sweeps: %+v", got)
	}
}

// TestExtrasTableKeysTrackSlots pins that slot keys stay derivable across alloc, sweep reuse, and load.
func TestExtrasTableKeysTrackSlots(t *testing.T) {
	var xt ExtrasTable
	check := func(label string) {
		t.Helper()
		for id := 1; id < len(xt.slots); id++ {
			if xt.slots[id].IsEmpty() {
				continue
			}
			key, ok := xt.key(uint32(id))
			if !ok || key != ExtrasKeyOf(xt.slots[id]) {
				t.Fatalf("%s: id %d key %v != content %v", label, id, key, ExtrasKeyOf(xt.slots[id]))
			}
		}
	}

	a := xt.Alloc(CellExtra{ZeroWidth: string([]rune{'a', 0x301})})
	xt.Alloc(CellExtra{ZeroWidth: string([]rune{'b'})})
	check("alloc")

	live := make([]bool, len(xt.slots))
	live[a] = true
	xt.SweepUnmarked(live)
	check("sweep")

	xt.Alloc(CellExtra{ZeroWidth: string([]rune{'c'})})
	check("reuse")

	xt.Load([]CellExtra{{}, {ZeroWidth: string([]rune{'x'})}})
	check("load")
}

// TestExtrasSweepTrimsCacheBacking pins cache economy: a sweep drops trailing dead slots, releases oversized slot/free backing, and drops the empty lookup map.
func TestExtrasSweepTrimsCacheBacking(t *testing.T) {
	var xt ExtrasTable
	for i := range 512 {
		xt.Alloc(CellExtra{ZeroWidth: strconv.Itoa(i)})
	}
	if len(xt.slots) < 512 || cap(xt.slots) < 512 {
		t.Fatalf("setup: slots=%d cap=%d", len(xt.slots), cap(xt.slots))
	}
	xt.SweepUnmarked(make([]bool, len(xt.slots)))
	if len(xt.slots) != 1 {
		t.Fatalf("trailing dead slots retained: len=%d want 1", len(xt.slots))
	}
	if cap(xt.slots) > 4*len(xt.slots)+64 {
		t.Fatalf("oversized slot backing retained: cap=%d len=%d", cap(xt.slots), len(xt.slots))
	}
	if len(xt.free) != 0 || xt.free != nil && cap(xt.free) > 64 {
		t.Fatalf("free list retained after trim: len=%d cap=%d", len(xt.free), cap(xt.free))
	}
	if xt.lookup != nil {
		t.Fatalf("empty lookup map retained with %d entries", len(xt.lookup))
	}
	if id := xt.Alloc(CellExtra{ZeroWidth: "again"}); id != 1 {
		t.Fatalf("alloc after trim id=%d want 1", id)
	}
}

// TestExtrasTextBlockInternsByContent pins content identity for pointer-held TextBlocks: distinct pointers with equal fields share one slot and key.
func TestExtrasTextBlockInternsByContent(t *testing.T) {
	a := CellExtra{TextBlock: &TextBlock{Text: "AB", Scale: 2, Width: 2}}
	b := CellExtra{TextBlock: &TextBlock{Text: "AB", Scale: 2, Width: 2}}
	if ExtrasKeyOf(a) != ExtrasKeyOf(b) {
		t.Fatalf("equal TextBlock pointers keyed differently: %+v vs %+v", ExtrasKeyOf(a), ExtrasKeyOf(b))
	}
	var xt ExtrasTable
	idA, idB := xt.Alloc(a), xt.Alloc(b)
	if idA == 0 || idA != idB {
		t.Fatalf("distinct-pointer equal blocks did not intern: %d vs %d", idA, idB)
	}
	if got := xt.Get(idA).Block(); got.Text != "AB" || got.Scale != 2 || got.Width != 2 {
		t.Fatalf("interned block = %+v", got)
	}
}

// TestRowRefResetDropsLineMeta: direct row reset clears console metadata in the extras table.
func TestRowRefResetDropsLineMeta(t *testing.T) {
	s := NewStorage(2, 4)
	r := NewRow(4)
	r.SetLineFlags(LineWrapped)
	r.SetCommandExitCode(7)
	s.setRowFromBuf(Line(0), r)
	ref := s.Row(Line(0))
	if e := s.rowExtras.get(ref.loc()); e.lineFlags != LineWrapped || e.exitCode != 7 {
		t.Fatalf("setup meta = %+v", e)
	}
	ref.Reset(0)
	if e := s.rowExtras.get(s.Row(Line(0)).loc()); e != (rowExtra{}) {
		t.Fatalf("RowRef.Reset left meta %+v", e)
	}
}
