package parser

import (
	"encoding/binary"
	"math/bits"
)

// SWAR byte-class scanners, always compiled (default build + baseline).
const (
	swarLO uint64 = 0x0101_0101_0101_0101
	swarHI uint64 = 0x8080_8080_8080_8080
)

// swarNonPrintableMask marks each byte outside printable ASCII.
func swarNonPrintableMask(w uint64) uint64 {
	lt20 := (w - swarLO*0x20) & ^w & swarHI
	x := w ^ (swarLO * 0x7F)
	eq7f := (x - swarLO) & ^x & swarHI
	return lt20 | (w & swarHI) | eq7f
}

// swarFindNonPrintable: first byte outside printable ASCII; exact pos.
func swarFindNonPrintable(bytes []byte) int {
	i := 0
	n := len(bytes)
	for i+8 <= n {
		stop := swarNonPrintableMask(binary.LittleEndian.Uint64(bytes[i:]))
		if stop != 0 {
			return i + bits.TrailingZeros64(stop)/8
		}
		i += 8
	}
	for i < n {
		if bytes[i] < 0x20 || bytes[i] > 0x7E {
			return i
		}
		i++
	}
	return n
}

// swarFindOscBoundary: first byte ending an OSC run (any C0 or ';').
func swarFindOscBoundary(bytes []byte) int {
	i := 0
	n := len(bytes)
	for i+8 <= n {
		w := binary.LittleEndian.Uint64(bytes[i : i+8])
		lt20 := (w - swarLO*0x20) & ^w & swarHI
		x := w ^ (swarLO * 0x3B)
		eq3b := (x - swarLO) & ^x & swarHI
		stop := lt20 | eq3b
		if stop != 0 {
			return i + bits.TrailingZeros64(stop)/8
		}
		i += 8
	}
	for i < n {
		if bytes[i] < 0x20 || bytes[i] == 0x3B {
			return i
		}
		i++
	}
	return n
}

// swarFindStringC0: first byte ending APC/SOS/PM run (C0 or 0x9C).
func swarFindStringC0(bytes []byte) int {
	i := 0
	n := len(bytes)
	for i+8 <= n {
		w := binary.LittleEndian.Uint64(bytes[i : i+8])
		lt20 := (w - swarLO*0x20) & ^w & swarHI
		x := w ^ (swarLO * 0x9C)
		eq9c := (x - swarLO) & ^x & swarHI
		if lt20|eq9c != 0 {
			return i + bits.TrailingZeros64(lt20|eq9c)/8
		}
		i += 8
	}
	for i < n {
		if bytes[i] < 0x20 || bytes[i] == 0x9C {
			return i
		}
		i++
	}
	return n
}

// swarFindDcsBoundary returns the first byte ending a DCS passthrough run.
func swarFindDcsBoundary(bytes []byte) int {
	eq := func(w uint64, b byte) uint64 {
		x := w ^ (swarLO * uint64(b))
		return (x - swarLO) & ^x & swarHI
	}

	i := 0
	n := len(bytes)
	for i+8 <= n {
		w := binary.LittleEndian.Uint64(bytes[i : i+8])
		x := w ^ (swarLO * 0x7F)
		eq7f := (x - swarLO) & ^x & swarHI
		stop := eq7f | eq(w, 0x18) | eq(w, 0x1A) | eq(w, 0x1B)
		if stop != 0 {
			return i + bits.TrailingZeros64(stop)/8
		}
		i += 8
	}
	for i < n {
		switch bytes[i] {
		case 0x18, 0x1A, 0x1B, 0x7F:
			return i
		}
		i++
	}
	return n
}
