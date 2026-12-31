//go:build serow_simd && goexperiment.simd && !wasm

package parser

import (
	"encoding/binary"
	"simd"
	"unsafe"
)

// OPT-IN vector scanners, bit-identical to SWAR; parity-pinned.

// simdSieveCap bounds the mask-image backer (Len() tops out at 64).
const simdSieveCap = 64

// simdScan walks b in lanes; first stop wins, len(b) if none.
func simdScan(b []byte, lanes int, maskOf func(simd.Uint8s) simd.Mask8s, laneStop func(int8) bool) int {
	if lanes > simdSieveCap {
		lanes = simdSieveCap
	}
	if lanes <= 0 {
		return swarFallbackScan(b, laneStop)
	}
	// imgBytes backs the mask image + any-test windows (one reinterpret).
	var imgBytes [simdSieveCap]byte
	img := unsafe.Slice((*int8)(unsafe.Pointer(&imgBytes[0])), simdSieveCap)
	i := 0
	n := len(b)
	for ; i+lanes <= n; i += lanes {
		maskOf(simd.LoadUint8s(b[i:])).ToInt8s().Store(img[:lanes])
		// Any-test over 8-byte windows: nonzero = some stop bit set.
		hit := false
		for w := 0; w+8 <= lanes; w += 8 {
			if binary.LittleEndian.Uint64(imgBytes[w:]) != 0 {
				hit = true
				break
			}
		}
		for w := lanes &^ 7; !hit && w < lanes; w++ {
			hit = imgBytes[w] != 0
		}
		if hit {
			for j := 0; j < lanes; j++ {
				if imgBytes[j] != 0 {
					return i + j
				}
			}
		}
	}
	for ; i < n; i++ {
		if laneStop(int8(b[i] ^ 0x80)) {
			return i
		}
	}
	return n
}

// swarFallbackScan is simdScan's degenerate-lane scalar tail.
func swarFallbackScan(b []byte, stop func(int8) bool) int {
	for i, c := range b {
		if stop(int8(c ^ 0x80)) {
			return i
		}
	}
	return len(b)
}

// scannerLanes reports the host's runtime lane width once per call.
func scannerLanes() int { return simd.BroadcastInt8s(0).Len() }

// simdOps are shared vector operands, built per call (pkg var = ICE).
type simdOps struct {
	flip, lt20, eq7f, eq3b, eq18, eq1a, eq1b, eq9c, ge80 simd.Int8s
}

func newSimdOps() simdOps {
	return simdOps{
		flip: simd.BroadcastInt8s(int8(-128)),
		lt20: simd.BroadcastInt8s(-96),
		eq7f: simd.BroadcastInt8s(-1),
		eq3b: simd.BroadcastInt8s(-69),
		eq18: simd.BroadcastInt8s(-104),
		eq1a: simd.BroadcastInt8s(-102),
		eq1b: simd.BroadcastInt8s(-101),
		eq9c: simd.BroadcastInt8s(28),
		ge80: simd.BroadcastInt8s(0),
	}
}

// Vector + lane predicates per scanner; OSC keeps high bytes as payload.

func findNonPrintable(bytes []byte) int {
	ops := newSimdOps()
	return simdScan(bytes, scannerLanes(),
		func(v simd.Uint8s) simd.Mask8s {
			x := v.BitsToInt8().Xor(ops.flip)
			return x.Less(ops.lt20).Or(x.Equal(ops.eq7f)).Or(x.GreaterEqual(ops.ge80))
		},
		func(x int8) bool { return x < -96 || x >= 0 || x == -1 })
}

// findNonPrintableAfterWord scans after a leading printable 8-byte word.
func findNonPrintableAfterWord(bytes []byte) int { return findNonPrintable(bytes) }

func findOscBoundary(bytes []byte) int {
	ops := newSimdOps()
	return simdScan(bytes, scannerLanes(),
		func(v simd.Uint8s) simd.Mask8s {
			x := v.BitsToInt8().Xor(ops.flip)
			return x.Less(ops.lt20).Or(x.Equal(ops.eq3b))
		},
		func(x int8) bool { return x < -96 || x == -69 })
}

func findStringC0(bytes []byte) int {
	ops := newSimdOps()
	return simdScan(bytes, scannerLanes(),
		func(v simd.Uint8s) simd.Mask8s {
			x := v.BitsToInt8().Xor(ops.flip)
			return x.Less(ops.lt20).Or(x.Equal(ops.eq9c))
		},
		func(x int8) bool { return x < -96 || x == 28 })
}

func findDcsBoundary(bytes []byte) int {
	ops := newSimdOps()
	return simdScan(bytes, scannerLanes(),
		func(v simd.Uint8s) simd.Mask8s {
			x := v.BitsToInt8().Xor(ops.flip)
			m := x.Equal(ops.eq7f)
			m = m.Or(x.Equal(ops.eq18)).Or(x.Equal(ops.eq1a)).Or(x.Equal(ops.eq1b))
			return m
		},
		func(x int8) bool {
			if x == -1 {
				return true
			}
			c := byte(x ^ int8(-128)) // back to the raw byte for the C0 terminator set
			return c == 0x18 || c == 0x1A || c == 0x1B
		})
}
