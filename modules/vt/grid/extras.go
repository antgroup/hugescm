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

// CellExtra holds zero-width combining marks, hyperlink metadata and text-sizing blocks; fields are immutable once interned.
type CellExtra struct {
	ZeroWidth string
	Hyperlink *Hyperlink
	TextBlock *TextBlock // nil = absent
}

// Block returns the attached OSC 66 text block, zero when absent.
func (e *CellExtra) Block() TextBlock {
	if e == nil || e.TextBlock == nil {
		return TextBlock{}
	}
	return *e.TextBlock
}

// IsEmpty reports whether the extra carries no data.
func (e *CellExtra) IsEmpty() bool {
	if e == nil {
		return true
	}
	return len(e.ZeroWidth) == 0 && e.Hyperlink == nil && e.Block().Scale == 0
}

// CloneCellExtra returns a copy of e; the fields ride immutable strings/pointers.
func CloneCellExtra(e CellExtra) CellExtra { return e }

// ExtrasKey: content identity of a CellExtra; *Hyperlink rides by pointer, TextBlock by value.
type ExtrasKey struct {
	ZW string
	HL *Hyperlink
	TB TextBlock
}

// ExtrasKeyOf reduces a CellExtra to its comparable content identity.
func ExtrasKeyOf(e CellExtra) ExtrasKey {
	return ExtrasKey{ZW: e.ZeroWidth, HL: e.Hyperlink, TB: e.Block()}
}

// extrasReclaimCadence: one mark-and-sweep per this many new allocations.
const extrasReclaimCadence = 4096

// ExtrasTable: Grid-owned slot table for Cell.Extras; 0 = none sentinel.
type ExtrasTable struct {
	slots []CellExtra
	free  []uint32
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
	if id == 0 || int(id) >= len(xt.slots) {
		return ExtrasKey{}, false
	}
	return ExtrasKeyOf(xt.slots[id]), true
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
	xt.free = nil
	xt.lookup = make(map[ExtrasKey]uint32, len(slots))
	xt.appends = nil
	xt.allocsSinceReclaim = 0
	for id := 1; id < len(slots); id++ {
		if !slots[id].IsEmpty() {
			xt.lookup[ExtrasKeyOf(slots[id])] = uint32(id)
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
		return id
	}
	// free-list reuse overwrites in place; only sweep-dead slots land.
	id := uint32(len(xt.slots))
	xt.lookup[key] = id
	xt.slots = append(xt.slots, extras)
	return id
}

// appendKeyRunes is the inline tail width of the append cache; longer tails keep a string.
const appendKeyRunes = 4

// extrasAppendKey identifies one (parent slot, tail) append.
type extrasAppendKey struct {
	long   string
	tail   [appendKeyRunes]rune
	parent uint32
	n      uint8
}

func makeExtrasAppendKey(parent uint32, tail []rune) extrasAppendKey {
	if len(tail) > appendKeyRunes {
		return extrasAppendKey{parent: parent, long: string(tail)}
	}
	key := extrasAppendKey{parent: parent, n: uint8(len(tail))}
	copy(key.tail[:], tail)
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
	ext.ZeroWidth += string(tail)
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

// SweepUnmarked frees slots with live bit unset, trims trailing empty slots and releases oversized cache backing.
func (xt *ExtrasTable) SweepUnmarked(live []bool) {
	xt.allocsSinceReclaim = 0
	xt.appends = nil
	before := len(xt.slots)
	var zero CellExtra
	for id := 1; id < len(xt.slots); id++ {
		if xt.slots[id].IsEmpty() {
			continue // already in the free list
		}
		if id < len(live) && !live[id] {
			delete(xt.lookup, ExtrasKeyOf(xt.slots[id]))
			xt.slots[id] = zero
		}
	}
	n := len(xt.slots)
	for n > 1 && xt.slots[n-1].IsEmpty() {
		n--
	}
	if n < len(xt.slots) {
		clear(xt.slots[n:])
		xt.slots = xt.slots[:n]
	}
	if cap(xt.slots) > 4*len(xt.slots)+64 {
		shrunk := make([]CellExtra, len(xt.slots))
		copy(shrunk, xt.slots)
		xt.slots = shrunk
	}
	xt.free = xt.free[:0]
	for id := 1; id < len(xt.slots); id++ {
		if xt.slots[id].IsEmpty() {
			xt.free = append(xt.free, uint32(id))
		}
	}
	if cap(xt.free) > 4*len(xt.free)+64 {
		shrunk := make([]uint32, len(xt.free))
		copy(shrunk, xt.free)
		xt.free = shrunk
	}
	if len(xt.lookup) == 0 {
		xt.lookup = nil
	} else if before > 4*(len(xt.lookup)+1)+64 {
		fresh := make(map[ExtrasKey]uint32, len(xt.lookup))
		for id := 1; id < len(xt.slots); id++ {
			if !xt.slots[id].IsEmpty() {
				fresh[ExtrasKeyOf(xt.slots[id])] = uint32(id)
			}
		}
		xt.lookup = fresh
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
