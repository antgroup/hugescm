package parser

// MaxOscParams caps OSC params (64 absorbs every realistic payload).
const MaxOscParams = 64

// oscFixedLen is the inline OSC capacity; larger payloads spill to overflow.
const oscFixedLen = 2048

// maxOscBytes caps the accumulator; past it bytes drop, truncated latches.
const maxOscBytes = 8 << 20

// oscRetainCap bounds the overflow buffer kept between OSCs; larger spills release.
const oscRetainCap = 256 << 10

// oscBuffer: fixed inline buffer, one heap spill; truncated latches.
type oscBuffer struct {
	fixed     [oscFixedLen]byte
	fixedLen  int
	overflow  []byte
	truncated bool
}

func (b *oscBuffer) len() int {
	if len(b.overflow) == 0 {
		return b.fixedLen
	}
	return len(b.overflow)
}

func (b *oscBuffer) push(byteVal byte) {
	// len() is the right check in both phases (fixedLen pre-spill).
	if b.len() >= maxOscBytes {
		b.truncated = true
		return
	}
	if len(b.overflow) == 0 {
		if b.fixedLen < oscFixedLen {
			b.fixed[b.fixedLen] = byteVal
			b.fixedLen++
			return
		}
		// Spill once: promote contents to the heap, then append.
		b.overflow = append(b.overflow, b.fixed[:b.fixedLen]...)
	}
	b.overflow = append(b.overflow, byteVal)
}

// extendFromSlice: bulk append; past maxOscBytes drops like push.
func (b *oscBuffer) extendFromSlice(bytes []byte) {
	if len(bytes) == 0 {
		return
	}
	if b.len() >= maxOscBytes {
		b.truncated = true
		return
	}
	// Clamp to remaining budget (fixed-fill can't cross the cap alone).
	if n := maxOscBytes - b.len(); n < len(bytes) {
		b.truncated = true
		bytes = bytes[:n]
	}
	if len(b.overflow) == 0 {
		fits := oscFixedLen - b.fixedLen
		if len(bytes) <= fits {
			copy(b.fixed[b.fixedLen:b.fixedLen+len(bytes)], bytes)
			b.fixedLen += len(bytes)
			return
		}
		b.overflow = append(b.overflow, b.fixed[:b.fixedLen]...)
	}
	b.overflow = append(b.overflow, bytes...)
}

func (b *oscBuffer) slice(start, end int) []byte {
	if len(b.overflow) == 0 {
		return b.fixed[start:end:end]
	}
	return b.overflow[start:end:end]
}

// copyRange returns a private copy of [start, end), nil if invalid.
func (b *oscBuffer) copyRange(start, end int) []byte {
	if start < 0 || end < start || end > b.len() {
		return nil
	}
	out := make([]byte, end-start)
	copy(out, b.slice(start, end))
	return out
}

func (b *oscBuffer) clear() bool {
	b.fixedLen = 0
	b.truncated = false
	if cap(b.overflow) > oscRetainCap {
		b.overflow = nil
		return true
	}
	// Keep modest overflow capacity: one paste won't re-allocate next time.
	b.overflow = b.overflow[:0]
	return false
}
