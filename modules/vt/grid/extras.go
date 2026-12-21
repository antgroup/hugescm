package grid

import "sync/atomic"

// Extras side table: rare per-cell data, COW-interned by content.

// TextBlock is an OSC 66 text-sizing block anchored at its lead cell: the payload renders in a scale*w by scale cell block; followers carry only the marker bits.
type TextBlock struct {
	Text        string
	Scale       uint8 // s: 1..7
	Width       uint8 // w: 0..7; 0 = auto-split (this block spans one grapheme scaled)
	Numerator   uint8 // n: 0-15
	Denominator uint8 // d: 0-15
	VAlign      uint8 // 0 top / 1 bottom / 2 center (meaningful when n < d)
	HAlign      uint8 // 0 left / 1 right / 2 center (meaningful when n < d)
}

// CellExtra holds zero-width combining marks, hyperlink metadata and text-sizing blocks.
type CellExtra struct {
	Zerowidth []rune
	Hyperlink *Hyperlink
	TextBlock TextBlock // Scale 0 = absent
}

// IsEmpty reports whether the extra carries no data.
func (e *CellExtra) IsEmpty() bool {
	if e == nil {
		return true
	}
	return len(e.Zerowidth) == 0 && e.Hyperlink == nil && e.TextBlock.Scale == 0
}

// CloneCellExtra returns a detached copy of e with a fresh Zerowidth array.
func CloneCellExtra(e CellExtra) CellExtra {
	c := e
	if e.Zerowidth != nil {
		c.Zerowidth = append(make([]rune, 0, len(e.Zerowidth)), e.Zerowidth...)
	}
	return c
}

// ExtrasKey: content identity of a CellExtra; *Hyperlink rides by pointer.
type ExtrasKey struct {
	ZW string
	HL *Hyperlink
	TB TextBlock
}

// ExtrasKeyOf reduces a CellExtra to its comparable content identity.
func ExtrasKeyOf(e CellExtra) ExtrasKey {
	return ExtrasKey{ZW: string(e.Zerowidth), HL: e.Hyperlink, TB: e.TextBlock}
}

// extrasReclaimCadence: one mark-and-sweep per this many new allocations.
const extrasReclaimCadence = 4096

// ExtrasTable: Grid-owned slot table for Cell.Extras; 0 = none sentinel.
type ExtrasTable struct {
	slots []CellExtra
	// keys parallels slots: the content identity computed once at Alloc, so snapshots never rebuild it per frame.
	keys []ExtrasKey
	free []uint32
	// lookup interns by content; maintained by Alloc and SweepUnmarked.
	lookup map[ExtrasKey]uint32
	// appends memoizes (parent slot, tail) → child slot; cleared whenever a sweep frees slots.
	appends map[extrasAppendKey]uint32
	// new-content allocations since last sweep; periodic sweep bounds table.
	allocsSinceReclaim int
}

// Get returns the slot holding id; nil for 0/invalid; single-operation use.
func (xt *ExtrasTable) Get(id uint32) *CellExtra {
	if id == 0 || int(id) >= len(xt.slots) {
		return nil
	}
	return &xt.slots[id]
}

// key returns id's content identity; false for 0/invalid.
func (xt *ExtrasTable) key(id uint32) (ExtrasKey, bool) {
	if id == 0 || int(id) >= len(xt.keys) {
		return ExtrasKey{}, false
	}
	return xt.keys[id], true
}

// Len reports the number of allocated slot ids (diagnostics/tests).
func (xt *ExtrasTable) Len() int {
	if len(xt.slots) == 0 {
		return 0
	}
	return len(xt.slots) - 1
}

// Load installs a serialized slot table (slot 0 = none) and rebuilds the content index.
func (xt *ExtrasTable) Load(slots []CellExtra) {
	if len(slots) == 0 {
		slots = []CellExtra{{}}
	}
	xt.slots = slots
	xt.keys = make([]ExtrasKey, len(slots))
	xt.free = nil
	xt.lookup = make(map[ExtrasKey]uint32, len(slots))
	xt.appends = nil
	xt.allocsSinceReclaim = 0
	for id := 1; id < len(slots); id++ {
		if !slots[id].IsEmpty() {
			key := ExtrasKeyOf(slots[id])
			xt.keys[id] = key
			xt.lookup[key] = uint32(id)
		}
	}
}

// Alloc interns extras by content; returns slot id; 0 for empty content.
func (xt *ExtrasTable) Alloc(extras CellExtra) uint32 {
	if extras.IsEmpty() {
		return 0
	}
	key := ExtrasKeyOf(extras)
	if xt.lookup == nil {
		xt.lookup = make(map[ExtrasKey]uint32)
	}
	if id, ok := xt.lookup[key]; ok {
		return id
	}
	if xt.slots == nil {
		// Slot 0 = "no extras" sentinel; non-zero id means "has extras".
		xt.slots = make([]CellExtra, 1)
		xt.keys = make([]ExtrasKey, 1)
	}
	if len(xt.slots) > maxTableIDs {
		// id space full despite reclaim: burst of unique content drops its entry.
		return 0
	}
	xt.allocsSinceReclaim++
	if n := len(xt.free); n > 0 {
		id := xt.free[n-1]
		xt.free = xt.free[:n-1]
		xt.lookup[key] = id
		xt.slots[id] = extras
		xt.keys[id] = key
		return id
	}
	// free-list reuse overwrites in place; only sweep-dead slots land.
	id := uint32(len(xt.slots))
	xt.lookup[key] = id
	xt.slots = append(xt.slots, extras)
	xt.keys = append(xt.keys, key)
	return id
}

// appendKeyRunes is the inline tail width of the append cache; longer tails keep a string.
const appendKeyRunes = 4

// extrasAppendKey identifies one (parent slot, tail) append.
type extrasAppendKey struct {
	parent uint32
	n      int
	tail   [appendKeyRunes]rune
	long   string
}

func makeExtrasAppendKey(parent uint32, tail []rune) extrasAppendKey {
	key := extrasAppendKey{parent: parent, n: len(tail)}
	if len(tail) <= appendKeyRunes {
		copy(key.tail[:], tail)
	} else {
		key.long = string(tail)
	}
	return key
}

// allocAppend interns parent's extras with tail appended, reusing a prior identical append without allocating.
func (xt *ExtrasTable) allocAppend(parent uint32, tail []rune) uint32 {
	if len(tail) == 0 {
		return parent
	}
	key := makeExtrasAppendKey(parent, tail)
	if id, ok := xt.appends[key]; ok {
		return id
	}
	var ext CellExtra
	if old := xt.Get(parent); old != nil {
		ext = CloneCellExtra(*old)
	}
	ext.Zerowidth = append(ext.Zerowidth, tail...)
	id := xt.Alloc(ext)
	if id == 0 {
		return 0
	}
	if xt.appends == nil {
		xt.appends = make(map[extrasAppendKey]uint32)
	}
	xt.appends[key] = id
	return id
}

// shouldReclaim reports whether a mark-and-sweep should run now.
func (xt *ExtrasTable) shouldReclaim() bool {
	return xt.allocsSinceReclaim >= extrasReclaimCadence ||
		(len(xt.slots) >= maxTableIDs && len(xt.free) < 256)
}

// SweepUnmarked frees slots with live bit unset; skips already-free slots.
func (xt *ExtrasTable) SweepUnmarked(live []bool) {
	xt.allocsSinceReclaim = 0
	xt.appends = nil
	var zero CellExtra
	for id := 1; id < len(xt.slots); id++ {
		if xt.slots[id].IsEmpty() {
			continue // already in the free list
		}
		if id < len(live) && !live[id] {
			delete(xt.lookup, xt.keys[id])
			xt.slots[id] = zero
			xt.keys[id] = ExtrasKey{}
			xt.free = append(xt.free, uint32(id))
		}
	}
}

// hyperlinkIDCounter: assigns IDs to hyperlinks without one; atomic.
var hyperlinkIDCounter atomic.Uint32

// Hyperlink is a shared immutable hyperlink compared by pointer identity.
type Hyperlink struct {
	inner *hyperlinkInner
}

type hyperlinkInner struct {
	id  string
	uri string
}

// NewHyperlink creates a hyperlink; nil/empty id gets a "_basco" id.
func NewHyperlink[T ~string](id *T, uri T) Hyperlink {
	var idStr string
	if id != nil && *id != "" {
		idStr = string(*id)
	} else {
		idStr = strconvU32(hyperlinkIDCounter.Add(1)) + "_basco"
	}
	return Hyperlink{inner: &hyperlinkInner{id: idStr, uri: string(uri)}}
}

// ID returns the hyperlink id.
func (h Hyperlink) ID() string {
	if h.inner == nil {
		return ""
	}
	return h.inner.id
}

// URI returns the hyperlink uri.
func (h Hyperlink) URI() string {
	if h.inner == nil {
		return ""
	}
	return h.inner.uri
}

// strconvU32 formats n in base 10 without importing strconv.
func strconvU32(n uint32) string {
	if n == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
