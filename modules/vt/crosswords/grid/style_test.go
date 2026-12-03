package grid

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

func uniqueStyle(i int) Style {
	return Style{FG: Color{Kind: ColorSpec, R: byte(i), G: byte(i >> 8), B: byte(i >> 16)}}
}

// TestStyleKeyRoundTrip pins the packed-key bijection: for each ColorKind only its own payload rides the key (stray fields are kind-foreign, render-invisible, folded), and packing is injective over the folded space.
func TestStyleKeyRoundTrip(t *testing.T) {
	randColor := func(rng *rand.Rand) Color {
		switch ColorKind(rng.Intn(4)) {
		case ColorDefault:
			return Color{}
		case ColorNamed:
			return Color{Kind: ColorNamed, Named: NamedColor(rng.Intn(65536))}
		case ColorIndexed:
			return Color{Kind: ColorIndexed, Index: byte(rng.Intn(256))}
		default:
			return Color{Kind: ColorSpec, R: byte(rng.Intn(256)), G: byte(rng.Intn(256)), B: byte(rng.Intn(256))}
		}
	}
	colors := []Color{
		{}, // default
		{Kind: ColorNamed, Named: 0},
		{Kind: ColorNamed, Named: 268},
		{Kind: ColorNamed, Named: 0xFFFF}, // full uint16 range must survive
		{Kind: ColorIndexed, Index: 0},
		{Kind: ColorIndexed, Index: 255},
		{Kind: ColorSpec, R: 1, G: 2, B: 3},
		{Kind: ColorSpec, R: 255, G: 255, B: 255},
	}
	rng := rand.New(rand.NewSource(1))
	for range 256 {
		colors = append(colors, randColor(rng))
	}
	rng.Shuffle(len(colors), func(i, j int) { colors[i], colors[j] = colors[j], colors[i] })
	// A sampled subset keeps this at ~110K combinations — enough to pin the bijection without an 18M-iteration test.
	if len(colors) > 48 {
		colors = colors[:48]
	}
	seen := make(map[styleKey]Style)
	for _, fg := range colors {
		for _, bg := range colors {
			for _, uc := range colors {
				s := Style{
					FG:             fg,
					BG:             bg,
					UnderlineColor: uc,
					Flags:          CellFlags(rng.Intn(65536)),
				}
				k := packStyle(s)
				if got := unpackStyle(k); got != s {
					t.Fatalf("round trip broken: %+v -> %+v", s, got)
				}
				if prev, dup := seen[k]; dup && prev != s {
					t.Fatalf("packing collision: %+v and %+v share the key", prev, s)
				}
				seen[k] = s
			}
		}
	}
}

// TestStyleKeyFoldsForeignFields pins the fold: a Spec color carrying stray bytes in kind-foreign fields interns to the same id as the clean value (render-identical — every consumer gates on Kind).
func TestStyleKeyFoldsForeignFields(t *testing.T) {
	var ts StyleTable
	clean := Style{FG: Color{Kind: ColorSpec, R: 9, G: 8, B: 7}}
	dirty := Style{FG: Color{Kind: ColorSpec, R: 9, G: 8, B: 7, Named: 0xBEEF}}
	if ts.Alloc(clean) != ts.Alloc(dirty) {
		t.Fatal("kind-foreign field bytes must fold into the same intern id")
	}
}

// TestStylePostSweepReinternCorrect pins post-sweep re-intern correctness: a candidate left by a swept id must verify against the authoritative packed array, and a fresh burst of styles never aliases a dead id.
func TestStylePostSweepReinternCorrect(t *testing.T) {
	var ts StyleTable
	dead := ts.Alloc(uniqueStyle(7))
	live := make([]bool, len(ts.slots))
	ts.SweepUnmarked(live, 0) // frees everything; free list non-empty
	// Re-interning the swept style lands on the map path's answer (a reused slot); id resolution must follow the map path, never a stale cache.
	if again := ts.Alloc(uniqueStyle(7)); ts.get(again) != uniqueStyle(7) {
		t.Fatalf("re-interned swept style resolved wrong content: %+v", ts.get(again))
	}
	// A burst of distinct styles across the whole table must all resolve
	// content-true — stale candidates may cost a miss, never a lie.
	for i := range 4096 {
		s := uniqueStyle(1000 + i)
		if got := ts.get(ts.Alloc(s)); got != s {
			t.Fatalf("style %d aliased after the sweep (dead id %d): %+v", i, dead, got)
		}
	}
}

// TestStylePostTrimAllocBounds pins: allocations after a trailing trim stay in range and never panic.
func TestStylePostTrimAllocBounds(t *testing.T) {
	var ts StyleTable
	for i := range 8 {
		ts.Alloc(uniqueStyle(i))
	}
	live := make([]bool, len(ts.slots))
	live[1] = true // keep only the sentinel-adjacent slot 1 -> 2..8 trailing-freed
	ts.SweepUnmarked(live, 0)
	if len(ts.slots) == len(live) {
		t.Fatal("setup: trim did not pop")
	}
	// Re-intern styles past the trim; no panics, ids valid.
	for i := range 64 {
		if id := ts.Alloc(uniqueStyle(100 + i)); int(id) >= len(ts.slots) {
			t.Fatalf("Alloc returned out-of-range id %d (slots %d)", id, len(ts.slots))
		}
	}
}

// TestStyleFreeReuseVerify pins: free-list reuse lands the CURRENT key in the slot — a reused id inherits the new content, never the old.
func TestStyleFreeReuseVerify(t *testing.T) {
	var ts StyleTable
	a := ts.Alloc(uniqueStyle(1))
	b := ts.Alloc(uniqueStyle(2))
	live := make([]bool, len(ts.slots))
	if int(a) < len(live) && a > 0 {
		live[a] = true
	}
	ts.SweepUnmarked(live, 0) // frees b (packed zeroed, free=[...b])
	// Re-interning b's exact style must resolve to the same id content-wise: the slot exists again with that key, so the map path resolves directly.
	if again := ts.Alloc(uniqueStyle(2)); again != b {
		t.Fatalf("re-interned style must reuse its slot id: %d vs %d", again, b)
	}
	// A distinct style must NOT alias b's (now-reused) slot.
	other := ts.Alloc(uniqueStyle(9))
	if other == b {
		t.Fatal("distinct style aliased a reused slot id")
	}
	if got := ts.get(other); got != uniqueStyle(9) {
		t.Fatalf("distinct style resolved wrong content: %+v", got)
	}
}

// TestStyleCapDropNoPoison pins: interns dropped at the id cap must not leave a memo entry that later satisfies a lookup for a DIFFERENT style.
func TestStyleCapDropNoPoison(t *testing.T) {
	var ts StyleTable
	for i := range maxTableIDs + 4 {
		ts.Alloc(uniqueStyle(i))
	}
	// All dropped interns share already-resolved ids; a fresh high key must keep resolving to 0 (drop) consistently.
	for i := range 64 {
		if id := ts.Alloc(uniqueStyle(maxTableIDs + 100 + i)); id != 0 {
			t.Fatalf("past the cap alloc must drop to 0, got %d", id)
		}
	}
}

// TestStylePackedParallelInvariant fuzzes an Alloc/sweep sequence against a reference map: (lookup, slots, packed) must agree slot-for-slot, and every memo hit must equal the map answer.
func TestStylePackedParallelInvariant(t *testing.T) {
	var ts StyleTable
	ref := map[styleKey]uint32{}
	rng := rand.New(rand.NewSource(7))
	var hist []string
	checkFree := func(step int, tag string) {
		seen := map[uint32]bool{}
		var zero Style
		for _, f := range ts.free {
			if int(f) >= len(ts.slots) || ts.slots[f] != zero || seen[f] {
				t.Fatalf("%s step %d: free=%v slots=%d\nhist:\n%s", tag, step, ts.free, len(ts.slots),
					strings.Join(hist[max(0, len(hist)-30):], "\n"))
			}
			seen[f] = true
		}
	}
	snapshot := func(step int) {
		var zero Style
		state := make([]uint8, len(ts.slots))
		for id := range state {
			state[id] = 2
			if ts.slots[id] == zero {
				state[id] = 1
			}
		}
		hist = append(hist, fmt.Sprintf("s%d free=%v slots=%d state=%v", step, ts.free, len(ts.slots), state))
	}
	for step := range 4096 {
		snapshot(step)
		switch {
		case rng.Intn(100) < 70: // intern
			s := uniqueStyle(rng.Intn(512))
			id := ts.Alloc(s)
			k := packStyle(s)
			if s == (Style{}) {
				if id != 0 {
					t.Fatalf("step %d: zero style interned to %d", step, id)
				}
				break
			}
			if want, ok := ref[k]; ok && want != id {
				t.Fatalf("step %d: id drift for key: %d vs %d", step, id, want)
			}
			ref[k] = id
			if ts.slots[id] != s {
				t.Fatalf("step %d: slot out of sync at %d", step, id)
			}
		default: // hand-driven sweep keeping a random-ish live prefix
			entryFree := make([]uint32, len(ts.free))
			copy(entryFree, ts.free)
			live := make([]bool, len(ts.slots))
			for id := range live {
				live[id] = rng.Intn(4) > 0 // ~keep 3/4
			}
			checkFree(step, "entry")
			// Production contract: the sweep only runs with an EMPTY free list (the trailing trim pops the free tail alongside the trailing slot). Fuzz must respect it: consume every hole before driving a sweep.
			for len(ts.free) > 0 {
				ts.Alloc(uniqueStyle(rng.Intn(512) + 10000))
			}
			ts.SweepUnmarked(live, 0)
			checkFree(step, "exit")
			// Rebuild the reference exactly from post-sweep slot state (sweep + trailing trim make incremental updates easy to get wrong).
			newRef := make(map[styleKey]uint32, len(ref))
			for id := 1; id < len(ts.slots); id++ {
				var zero Style
				if ts.slots[id] != zero {
					newRef[packStyle(ts.slots[id])] = uint32(id)
				}
			}
			ref = newRef
			// True live count: slots above the sentinel minus free-list holes (Len counts trim-surviving holes too).
			if n := max(ts.Len(), 0) - len(ts.free); len(ref) != n {
				t.Fatalf("step %d: reference size %d vs table %d", step, len(ref), n)
			}
			// Verify invariant I over every live slot.
			for id := 1; id < len(ts.slots); id++ {
				var zero Style
				if ts.slots[id] == zero {
					continue
				}
				k := packStyle(ts.slots[id])
				if ref[k] != uint32(id) {
					t.Fatalf("step %d: reference disagrees on slot %d after sweep", step, id)
				}
			}
		}
		checkFree(step, "post")
	}
}

// TestStyleInterning pins content interning: equal styles share one id, the zero style pins to the default sentinel, real content can't be interned into the sentinel.
func TestStyleInterning(t *testing.T) {
	var ts StyleTable
	if zero := ts.Alloc(Style{}); zero != 0 {
		t.Fatalf("default style must intern to the 0 sentinel, got %d", zero)
	}
	a := ts.Alloc(Style{FG: Color{Kind: ColorNamed, Named: NamedRed}, Flags: FlagBold})
	b := ts.Alloc(Style{FG: Color{Kind: ColorNamed, Named: NamedRed}, Flags: FlagBold})
	if a != b {
		t.Fatalf("equal styles interned to distinct ids: %d vs %d", a, b)
	}
	c := ts.Alloc(Style{BG: Color{Kind: ColorNamed, Named: NamedRed}})
	if c == a {
		t.Fatal("distinct styles interned to one slot")
	}
	if got := ts.get(a); !got.FG.IsDefault() && got.FG.Kind != ColorNamed {
		t.Fatalf("resolved style mismatch: %+v", got)
	}
	if def := ts.get(0); def != (Style{}) {
		t.Fatalf("sentinel resolved non-default: %+v", def)
	}
}

// TestStyleSweepMarksLiveAndFreesDead pins the mark-and-sweep core: styles a row references survive reclaimStyles and dead slots recycle (the caller-side trigger is driven directly — the high-water/re-arm policy owns WHEN, this owns correctness).
func TestStyleSweepMarksLiveAndFreesDead(t *testing.T) {
	g := New(4, 8, 10)
	live := g.StyleAlloc(Style{FG: Color{Kind: ColorSpec, R: 1, G: 2, B: 3}})
	row := g.Raw().Row(0)
	row.Put(0, MakeCell('a', live, 0, 0, WideNarrow))
	if !row.Styled {
		t.Fatal("Put with a styled cell must mark the row Styled")
	}
	dead := g.StyleAlloc(Style{FG: Color{Kind: ColorSpec, R: 9, G: 9, B: 9}})
	g.reclaimStyles()
	if got := g.StyleContent(live); got.FG != (Color{Kind: ColorSpec, R: 1, G: 2, B: 3}) {
		t.Fatalf("live style swept (corruption): %+v", got)
	}
	if got := g.StyleContent(dead); got.FG == (Color{Kind: ColorSpec, R: 9, G: 9, B: 9}) {
		t.Fatal("dead style never reclaimed")
	}
}

// TestStyleSweepBoundedUnderUniqueFlood pins the hard ceiling: a unique-style flood in a tiny grid rides the id-space pressure escape so the table never passes maxTableIDs, and marked ids survive everything.
func TestStyleSweepBoundedUnderUniqueFlood(t *testing.T) {
	g := New(4, 8, 10)
	live := g.StyleAlloc(uniqueStyle(0))
	g.Raw().Row(0).Put(0, MakeCell('a', live, 0, 0, WideNarrow))
	for i := 1; i < maxTableIDs+64; i++ {
		_ = g.StyleAlloc(uniqueStyle(i))
	}
	if got := g.StyleContent(live); got != uniqueStyle(0) {
		t.Fatalf("live style lost under flood: %+v", got.FG)
	}
	if n := len(g.styles.slots); n > maxTableIDs+1 {
		t.Fatalf("style table past the id cap: %d slots", n)
	}
	if n := len(g.styles.slots); n > 1024 {
		t.Fatalf("pressure sweeps did not recover the dead spike: %d slots", n)
	}
}

// TestStyleSweepSkipsWhileFreeAvailable pins the free-slot gate: reuse beats a ring walk, even past a bare cadence.
func TestStyleSweepSkipsWhileFreeAvailable(t *testing.T) {
	var ts StyleTable
	for i := range 5 {
		ts.Alloc(uniqueStyle(i))
	}
	live := make([]bool, len(ts.slots))
	live[1] = true
	live[4] = true // keep a right-hand live slot so a middle hole survives the trim
	ts.SweepUnmarked(live, 0)
	// ids 2,3,5 freed; the trim pops only the trailing 5, leaving 2,3 on the free list.
	if len(ts.free) == 0 {
		t.Fatal("setup: sweep freed nothing")
	}
	ts.novelSinceSweep = 10 * styleReclaimCadence
	if ts.shouldReclaim() {
		t.Fatal("free slots available: reuse must beat a walk")
	}
	for len(ts.free) > 0 {
		ts.Alloc(uniqueStyle(100 + len(ts.free)))
	}
	if ts.shouldReclaim() {
		t.Fatal("below the high-water mark a cadence alone must not sweep")
	}
}

// TestStyleSweepTrailingTrim pins post-sweep size recovery: trailing freed slots pop off the table and the free list, resized ids resolve default, and fresh interns append past the trim.
func TestStyleSweepTrailingTrim(t *testing.T) {
	var ts StyleTable
	for i := range 5 {
		ts.Alloc(uniqueStyle(i))
	}
	live := make([]bool, len(ts.slots))
	live[1] = true
	ts.SweepUnmarked(live, 0)
	if len(ts.slots) != 2 {
		t.Fatalf("trailing freed slots must trim: len=%d", len(ts.slots))
	}
	if len(ts.free) != 0 {
		t.Fatalf("trimmed ids must leave the free list, got %d", len(ts.free))
	}
	if got := ts.get(1); got != uniqueStyle(0) {
		t.Fatalf("kept slot damaged: %+v", got)
	}
	for id := 2; id < 6; id++ {
		if ts.get(uint32(id)) != (Style{}) {
			t.Fatalf("freed id %d must resolve default", id)
		}
	}
	if id := ts.Alloc(uniqueStyle(50)); id != 2 || ts.get(id) != uniqueStyle(50) {
		t.Fatalf("post-trim alloc landed wrong: id=%d get=%+v", id, ts.get(id))
	}
}

// TestStyleSweepReArmFloor pins the walk-proportional re-arm: a sweep that frees nothing re-arms on the cadence floor and does not re-trigger before it.
func TestStyleSweepReArmFloor(t *testing.T) {
	var ts StyleTable
	for i := range styleSweepHighWater + 2048 {
		ts.Alloc(uniqueStyle(i))
	}
	if !ts.shouldReclaim() {
		t.Fatal("high-water + novel interns must arm a sweep")
	}
	live := make([]bool, len(ts.slots))
	for i := range live {
		live[i] = true
	}
	ts.SweepUnmarked(live, 0)
	if ts.novelNeeded != styleReclaimCadence {
		t.Fatalf("vacant sweep re-arm = cadence floor, got %d", ts.novelNeeded)
	}
	for i := range styleReclaimCadence - 1 {
		ts.Alloc(uniqueStyle(100_000 + i))
	}
	if ts.shouldReclaim() {
		t.Fatal("vacant sweep must not re-trigger before its re-arm floor")
	}
}

// checkStyleKeys pins the packed-key mirror to the live slots.
func checkStyleKeys(t *testing.T, st *StyleTable) {
	t.Helper()
	if st.keys == nil {
		return
	}
	if len(st.keys) != len(st.slots) {
		t.Fatalf("key mirror len %d != slots %d", len(st.keys), len(st.slots))
	}
	var zero Style
	for id := 1; id < len(st.slots); id++ {
		if st.slots[id] == zero {
			continue
		}
		if st.keys[id] != packStyle(st.slots[id]) {
			t.Fatalf("key mirror stale at %d", id)
		}
	}
}

// TestStyleKeyMirrorBoundary pins interning across the key-mirror cap.
func TestStyleKeyMirrorBoundary(t *testing.T) {
	n := styleKeyMirrorMax + 64
	var st StyleTable
	ids := make([]uint32, n)
	for i := range n {
		ids[i] = st.Alloc(uniqueStyle(i))
		if ids[i] == 0 {
			t.Fatalf("alloc %d dropped", i)
		}
		checkStyleKeys(t, &st)
	}
	if st.keys != nil {
		t.Fatal("key mirror must drop past the cap")
	}
	for i := range n {
		if got := st.Alloc(uniqueStyle(i)); got != ids[i] {
			t.Fatalf("reintern %d: id %d != %d", i, got, ids[i])
		}
	}
}

// TestStyleKeyMirrorReconstruct pins ensureKeys rebuilding a dropped mirror.
func TestStyleKeyMirrorReconstruct(t *testing.T) {
	const n = 300
	var st StyleTable
	ids := make([]uint32, n)
	for i := range n {
		ids[i] = st.Alloc(uniqueStyle(i))
	}
	// A probe (not a cache hit) materializes the mirror; drop it like the cap path does.
	if _, ok := st.lookupKey(packStyle(uniqueStyle(0))); !ok {
		t.Fatal("lookup lost a live style")
	}
	if st.keys == nil {
		t.Fatal("probe must materialize the mirror")
	}
	checkStyleKeys(t, &st)
	st.keys = nil
	for i := range n {
		if id, ok := st.lookupKey(packStyle(uniqueStyle(i))); !ok || id != ids[i] {
			t.Fatalf("reconstructed lookup %d: id %d,%v want %d", i, id, ok, ids[i])
		}
	}
	checkStyleKeys(t, &st)
}
