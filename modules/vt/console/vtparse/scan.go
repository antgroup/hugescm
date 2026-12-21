package vtparse

import (
	"encoding/binary"
	"math/bits"
)

// scan.go adds the GROUND text fast path: one 8-byte SWAR test per word for a C0 control, DEL, or ESC; bytes >= 0x80 stay text.

const (
	swarLo = 0x0101010101010101
	swarHi = 0x8080808080808080
)

// forceScalarGround disables the SWAR scanner for A/B tests and benchmarks.
var forceScalarGround bool

// scanGroundText returns the length of the printable run at b's start.
func scanGroundText(b []byte) int {
	if forceScalarGround {
		return scalarGroundText(b)
	}
	i := 0
	n := len(b)
	for i+8 <= n {
		w := binary.LittleEndian.Uint64(b[i : i+8])
		lt20 := (w - swarLo*0x20) &^ w & swarHi
		x := w ^ (swarLo * 0x7f)
		eq7f := (x - swarLo) &^ x & swarHi
		if stop := lt20 | eq7f; stop != 0 {
			return i + bits.TrailingZeros64(stop)/8
		}
		i += 8
	}
	return i + scalarGroundText(b[i:])
}

// scalarGroundText is scanGroundText's tail and parity reference.
func scalarGroundText(b []byte) int {
	for i, c := range b {
		if c < 0x20 || c == 0x7f {
			return i
		}
	}
	return len(b)
}
