package grid

// Style side of cell packing: resolved SGR state in an interned slot table.

// Style is the resolved SGR projection a [Cell.Style] id references.
type Style struct {
	FG, BG, UnderlineColor Color
	Flags                  CellFlags
}

// styleReclaimCadence: cadence floor; sweeps gate a high-water mark.
const styleReclaimCadence = 4096

// styleSweepHighWater: no sweep runs while the table is smaller than this.
const styleSweepHighWater = 32768

// styleKey packs a Style into two words for one 16-byte hash and compare.
type styleKey [2]uint64

func packColor(c Color) uint64 {
	out := uint64(c.Kind) & 3
	switch c.Kind {
	case ColorSpec:
		out |= uint64(c.R)<<2 | uint64(c.G)<<10 | uint64(c.B)<<18
	case ColorIndexed:
		out |= uint64(c.Index) << 2
	case ColorNamed:
		out |= uint64(c.Named) << 2
	}
	return out
}

func unpackColor(w uint64) Color {
	c := Color{Kind: ColorKind(w & 3)}
	switch c.Kind {
	case ColorSpec:
		c.R = byte(w >> 2)
		c.G = byte(w >> 10)
		c.B = byte(w >> 18)
	case ColorIndexed:
		c.Index = byte(w >> 2)
	case ColorNamed:
		c.Named = NamedColor(w >> 2)
	}
	return c
}

func packStyle(s Style) styleKey {
	return styleKey{
		packColor(s.FG) | packColor(s.BG)<<26,
		packColor(s.UnderlineColor) | uint64(s.Flags)<<26,
	}
}

func unpackStyle(k styleKey) Style {
	return Style{
		FG:             unpackColor(k[0] & (1<<26 - 1)),
		BG:             unpackColor(k[0] >> 26),
		UnderlineColor: unpackColor(k[1] & (1<<26 - 1)),
		Flags:          CellFlags(k[1] >> 26),
	}
}

// StyleTable: Grid-owned slot table for Cell.Style; index 0 = default.
type StyleTable struct {
	slots []Style
	// keys is packStyle(slots[id]); allocated on the first occupied-slot probe.
	keys []styleKey
	// index is the open-addressed id table (0 = empty).
	index []uint32
	free  []uint32
	// novelSinceSweep: interning misses since last sweep, cap failures included.
	novelSinceSweep int
	// novelNeeded re-arms post-sweep: max(freed, walked/256, cadence floor).
	novelNeeded int
	// gen invalidates cache entries whenever a sweep frees ids.
	gen   uint32
	cache [styleCacheSize]styleCacheEntry
}

const styleCacheSize = 256

type styleCacheEntry struct {
	key styleKey
	id  uint32
	gen uint32
}

// styleHash mixes both key words; low bits probe index, high bits pick a cache slot.
func styleHash(k styleKey) uint64 {
	x := k[0]*0x9E3779B97F4A7C15 ^ k[1]
	x ^= x >> 32
	x *= 0xD6E8FEB86659FD93
	return x ^ (x >> 32)
}

// styleDefault matches the packed-key zero without touching the 26-byte struct.
func styleDefault(s Style) bool {
	return s.FG.Kind == ColorDefault && s.BG.Kind == ColorDefault &&
		s.UnderlineColor.Kind == ColorDefault && s.Flags == 0
}

// Alloc interns the style value by content; id 0 = default style.
func (st *StyleTable) Alloc(s Style) uint32 {
	if styleDefault(s) {
		return 0
	}
	if st.gen == 0 {
		st.gen = 1
	}
	key := packStyle(s)
	h := styleHash(key)
	slot := &st.cache[h>>32&(styleCacheSize-1)]
	if slot.gen == st.gen && slot.key == key {
		return slot.id
	}
	id := st.allocKey(s, key)
	*slot = styleCacheEntry{key: key, id: id, gen: st.gen}
	return id
}

func (st *StyleTable) allocKey(s Style, key styleKey) uint32 {
	if id, ok := st.lookupKey(key); ok {
		return id
	}
	// count the miss before free-pop and cap check; recovery keeps coming.
	st.novelSinceSweep++
	if st.slots == nil {
		st.slots = make([]Style, 1) // slot 0 = default-style sentinel
	}
	if len(st.slots) > maxTableIDs {
		// 16-bit id space full after caller's pressure reclaim: drop new content.
		return 0
	}
	st.ensureIndex(len(st.slots) - 1 - len(st.free))
	if n := len(st.free); n > 0 {
		id := st.free[n-1]
		st.free = st.free[:n-1]
		st.slots[id] = s
		if st.keys != nil {
			st.keys[id] = key
		}
		st.insertIndex(id, key)
		return id
	}
	id := uint32(len(st.slots))
	st.slots = append(st.slots, s)
	if st.keys != nil {
		st.keys = append(st.keys, key)
		if len(st.slots) > styleKeyMirrorMax {
			st.keys = nil
		}
	}
	st.insertIndex(id, key)
	return id
}

// styleKeyMirrorMax caps the key mirror; past it probes repack the slot.
const styleKeyMirrorMax = 1024

// ensureKeys materializes the packed-key mirror after the first occupied probe.
func (st *StyleTable) ensureKeys() {
	if len(st.slots) > styleKeyMirrorMax {
		return
	}
	st.keys = make([]styleKey, len(st.slots))
	for id := 1; id < len(st.slots); id++ {
		if st.slots[id] != (Style{}) {
			st.keys[id] = packStyle(st.slots[id])
		}
	}
}

// keyAt returns the packed key for a live id, using the mirror when present.
func (st *StyleTable) keyAt(id int) styleKey {
	if st.keys != nil {
		return st.keys[id]
	}
	return packStyle(st.slots[id])
}

// lookupKey resolves a packed key to its slot id.
func (st *StyleTable) lookupKey(key styleKey) (uint32, bool) {
	if len(st.index) == 0 {
		return 0, false
	}
	mask := uint32(len(st.index) - 1)
	for i := uint32(styleHash(key)) & mask; ; i = (i + 1) & mask {
		id := st.index[i]
		if id == 0 {
			return 0, false
		}
		if st.keys == nil {
			st.ensureKeys()
		}
		if st.keys != nil {
			if st.keys[id] == key {
				return id, true
			}
		} else if packStyle(st.slots[id]) == key {
			return id, true
		}
	}
}

func (st *StyleTable) insertIndex(id uint32, key styleKey) {
	mask := uint32(len(st.index) - 1)
	i := uint32(styleHash(key)) & mask
	for st.index[i] != 0 {
		i = (i + 1) & mask
	}
	st.index[i] = id
}

// ensureIndex grows the probe table to hold live+1 entries at load <= 1/2.
func (st *StyleTable) ensureIndex(live int) {
	if (live+1)*2 <= len(st.index) {
		return
	}
	size := 32
	for size < (live+1)*4 {
		size <<= 1
	}
	st.index = make([]uint32, size)
	for id := 1; id < len(st.slots); id++ {
		if st.slots[id] != (Style{}) {
			st.insertIndex(uint32(id), st.keyAt(id))
		}
	}
}

// rebuildIndex refills the probe table from live slots after a sweep.
func (st *StyleTable) rebuildIndex() {
	if len(st.index) == 0 {
		return
	}
	live := len(st.slots) - 1 - len(st.free)
	size := 32
	for size < live*4 {
		size <<= 1
	}
	if len(st.index) > size*4 {
		st.index = make([]uint32, size)
	} else {
		clear(st.index)
	}
	for id := 1; id < len(st.slots); id++ {
		if st.slots[id] != (Style{}) {
			st.insertIndex(uint32(id), st.keyAt(id))
		}
	}
}

// get resolves an id to its style value; default for 0 or out-of-range.
func (st *StyleTable) get(id uint32) Style {
	if id == 0 || int(id) >= len(st.slots) {
		return Style{}
	}
	return st.slots[id]
}

// shouldReclaim reports whether a mark-and-sweep should run now.
func (st *StyleTable) shouldReclaim() bool {
	if len(st.free) > 0 {
		return false
	}
	if len(st.slots) >= maxTableIDs {
		return st.novelSinceSweep >= styleReclaimCadence
	}
	needed := max(st.novelNeeded,
		styleReclaimCadence)
	return st.novelSinceSweep >= needed && len(st.slots) >= styleSweepHighWater
}

// SweepUnmarked frees slots with live bit unset; re-arms novelNeeded.
func (st *StyleTable) SweepUnmarked(live []bool, minNovel int) {
	st.novelSinceSweep = 0
	freed := 0
	var zero Style
	for id := 1; id < len(st.slots); id++ {
		if id < len(live) && live[id] {
			continue
		}
		if st.slots[id] == zero {
			// Already freed — double-freeing would duplicate free-list ids.
			continue
		}
		st.slots[id] = zero
		if st.keys != nil {
			st.keys[id] = styleKey{}
		}
		st.free = append(st.free, uint32(id))
		freed++
	}
	if needed := max(freed, minNovel); needed > st.novelNeeded {
		st.novelNeeded = needed
	}
	if st.novelNeeded < styleReclaimCadence {
		st.novelNeeded = styleReclaimCadence
	}
	// Trailing trim pops freed tail slots and their free-list ids.
	for len(st.slots) > 1 && st.slots[len(st.slots)-1] == (Style{}) {
		st.free = st.free[:len(st.free)-1]
		st.slots = st.slots[:len(st.slots)-1]
		if st.keys != nil {
			st.keys = st.keys[:len(st.keys)-1]
		}
	}
	st.gen++
	if st.gen == 0 {
		st.gen = 1
		st.cache = [styleCacheSize]styleCacheEntry{}
	}
	st.rebuildIndex()
}

// Len reports the number of allocated style ids (diagnostics/tests).
func (st *StyleTable) Len() int {
	if len(st.slots) == 0 {
		return 0
	}
	return len(st.slots) - 1
}

// Load installs a serialized slot table (slot 0 = default) and rebuilds the lookup index.
func (st *StyleTable) Load(slots []Style) {
	if len(slots) == 0 {
		slots = []Style{{}}
	}
	st.slots = slots
	st.keys = nil
	st.index = nil
	st.free = nil
	st.gen = 0
	st.novelSinceSweep = 0
	st.ensureIndex(len(slots) - 1)
}
