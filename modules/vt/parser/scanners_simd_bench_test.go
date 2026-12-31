//go:build serow_simd && (goexperiment.simd || wasm)

package parser

import "testing"

// scanners_simd_bench_test.go — the scanner-level A/B under the serow_simd gate: the vector find* (this build's entry points) against the always-compiled SWAR find* over identical corpora, live (GOEXPERIMENT=simd go test -tags serow_simd -bench 'BenchmarkScannerAB' -benchmem). SetBytes makes the lines MB/s; pair one run with GODEBUG=simd=+512 to see the runtime's 64-lane AVX-512 path against the default 16-lane clamp.

// benchScannerData builds a stop-free printable corpus (the FULL-scan case: both implementations must walk every byte); stops(kib) drops one ESC per the given spacing to measure the exit path separately — a corpus WITH dense stops measures only the head.
func benchScannerData(kib int) []byte {
	seed := uint64(0x2545F4914F6CDD1D)
	next := func() uint64 {
		seed ^= seed << 13
		seed ^= seed >> 7
		seed ^= seed << 17
		return seed
	}
	out := make([]byte, 0, kib<<10)
	want := kib << 10
	for len(out) < want {
		out = append(out, byte('a'+next()%26))
	}
	return out[:want]
}

// stops drops one terminator per spacing KiB (spacing 0 = stop-free).
func stops(kib, spacing int) []byte {
	b := benchScannerData(kib)
	if spacing == 0 {
		return b
	}
	for i := spacing << 10; i < len(b); i += spacing << 10 {
		b[i] = 0x1B
	}
	return b
}

func benchScannerAB(b *testing.B, name string, f, swar func([]byte) int, data []byte) {
	b.Run(name, func(b *testing.B) {
		b.SetBytes(int64(len(data)))
		b.ReportAllocs()
		b.Run("simd", func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				_ = f(data)
			}
		})
		b.Run("swar", func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				_ = swar(data)
			}
		})
	})
}

// BenchmarkScannerAB: the two dominant stop classes stand in for all four scanners (findOscBoundary's table brackets findStringC0's; findNonPrintable's adds only ge80/eq7f; findDcsBoundary is the wide side). Both f and swar run in the SAME build: f = this build's serow_simd entry point (the vector path), swar = the always-compiled baseline.
func BenchmarkScannerAB(b *testing.B) {
	for _, c := range []struct {
		name string
		data []byte
	}{
		{"4KiB-stopfree", stops(4, 0)},
		{"4KiB-1stop", stops(4, 2)},
		{"64KiB-stopfree", stops(64, 0)},
		{"64KiB-1stop", stops(64, 2)},
	} {
		benchScannerAB(b, c.name, findOscBoundary, swarFindOscBoundary, c.data)
	}
}
