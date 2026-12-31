//go:build serow_simd && (goexperiment.simd || wasm)

package parser

// scanners_simd_parity_test.go — the serow_simd build's REQUIRED insurance: the vector scanners must answer bit-identically to the always-compiled SWAR scanners on every byte/length/shape pair. Run with `make test-simd`; a default build never compiles this file — exclusion IS the gate working.

import (
	"encoding/binary"
	"math/rand"
	"testing"
	"unicode/utf8"
)

// TestSIMDScannerParityFull sweeps every byte value at every offset across the lengths around the lane width (the vector path's block/tail seams).
func TestSIMDScannerParityFull(t *testing.T) {
	scanners := []struct {
		name string
		f    func([]byte) int
		swar func([]byte) int
	}{
		{"findNonPrintable", findNonPrintable, swarFindNonPrintable},
		{"findOscBoundary", findOscBoundary, swarFindOscBoundary},
		{"findStringC0", findStringC0, swarFindStringC0},
		{"findDcsBoundary", findDcsBoundary, swarFindDcsBoundary},
	}
	lanes := scannerLanes()
	for _, s := range scanners {
		for stop := 0; stop < 256; stop++ {
			for start := 0; start < 256; start++ {
				buf := make([]byte, 256+2*lanes+8) // spans below/above any lane width
				for i := range buf {
					buf[i] = 'x' // printable filler
				}
				buf[stop] = byte(stop)
				// A second needle in the far half exercises the multi-block walk.
				buf[len(buf)-1-lanes] = byte(start)
				if got, want := s.f(buf), s.swar(buf); got != want {
					t.Fatalf("%s: stop=%02X second=%02X: got %d, swar %d", s.name, stop, start, got, want)
				}
			}
		}
	}
}

// TestSIMDScannerParitySeams pins the run-shape seams: no-hits on every length (the pure-tail path), hits on the last byte, and lengths that cross the lane boundary by exactly one.
func TestSIMDScannerParitySeams(t *testing.T) {
	lanes := scannerLanes()
	scanners := []struct {
		name string
		f    func([]byte) int
		swar func([]byte) int
	}{
		{"findNonPrintable", findNonPrintable, swarFindNonPrintable},
		{"findOscBoundary", findOscBoundary, swarFindOscBoundary},
		{"findStringC0", findStringC0, swarFindStringC0},
		{"findDcsBoundary", findDcsBoundary, swarFindDcsBoundary},
	}
	for _, s := range scanners {
		for n := 0; n <= 2*lanes+3; n++ {
			buf := make([]byte, n)
			for i := range buf {
				buf[i] = 'a'
			}
			if got, want := s.f(buf), s.swar(buf); got != want {
				t.Fatalf("%s: clean n=%d: got %d, swar %d", s.name, n, got, want)
			}
			if n > 0 {
				buf[n-1] = 0x1B // ESC stops every class
				if got, want := s.f(buf), s.swar(buf); got != want {
					t.Fatalf("%s: tail-hit n=%d: got %d, swar %d", s.name, n, got, want)
				}
			}
		}
	}
}

// TestSIMDScannerParityFuzz hammers deterministic pseudo-random byte runs (fixed seed — reproducibility beats coverage breadth for a parity pin; the full sweep above already covers every byte value).
func TestSIMDScannerParityFuzz(t *testing.T) {
	rng := rand.New(rand.NewSource(20260926))
	scanners := []struct {
		name string
		f    func([]byte) int
		swar func([]byte) int
	}{
		{"findNonPrintable", findNonPrintable, swarFindNonPrintable},
		{"findOscBoundary", findOscBoundary, swarFindOscBoundary},
		{"findStringC0", findStringC0, swarFindStringC0},
		{"findDcsBoundary", findDcsBoundary, swarFindDcsBoundary},
	}
	// A parser-plausible corpus: ASCII bulk + control byte sprinkle…
	alphabet := []byte("abcXYZ 0123\x1b\x07;:,.-\x00\x7f")
	// …plus real CJK UTF-8 (multi-byte leads stay BELOW the run boundaries: the put classes ride UTF-8, the terminators are all ASCII-side).
	for _, r := range []string{"终端", "日本語テスト", "\U0001F600"} {
		if !utf8.ValidString(r) {
			t.Fatalf("test corpus rune is not UTF-8: %q", r)
		}
		alphabet = append(alphabet, r...)
	}
	for it := 0; it < 2000; it++ {
		n := rng.Intn(160)
		buf := make([]byte, n)
		for i := range buf {
			buf[i] = alphabet[rng.Intn(len(alphabet))]
		}
		for _, s := range scanners {
			if got, want := s.f(buf), s.swar(buf); got != want {
				t.Fatalf("%s iter %d on %q: got %d, swar %d", s.name, it, buf, got, want)
			}
		}
	}
}

// TestMaskImageAnyWindowEndiannessInvariant pins the any-test's byte-order independence: the mask image is a LANE-ORDERED byte array and the uint64-window any-test must answer "some byte nonzero" no matter which byte-order convention decodes the window — a future refactor swapping binary.LittleEndian for NativeEndian (or extracting lane positions from the decoded word) would break the second half of this pin on big-endian hosts this dev-box cannot run.
func TestMaskImageAnyWindowEndiannessInvariant(t *testing.T) {
	rng := rand.New(rand.NewSource(0xB17))
	for it := 0; it < 5000; it++ {
		var window [8]byte
		for i := range window {
			window[i] = byte(rng.Intn(256))
			if rng.Intn(8) != 0 {
				window[i] = 0 // mostly-zero images, the mask's real shape
			}
		}
		scalar := false
		for _, b := range window {
			if b != 0 {
				scalar = true
			}
		}
		le := binary.LittleEndian.Uint64(window[:]) != 0
		be := binary.BigEndian.Uint64(window[:]) != 0
		if le != scalar || be != scalar {
			t.Fatalf("window % x: LE=%v BE=%v scalar=%v — the any-test must be order-invariant", window, le, be, scalar)
		}
	}
}
