//go:build amd64 && (!serow_simd || !goexperiment.simd)

package parser

import (
	"encoding/binary"
	"math/bits"
	"unsafe"
)

// asciiScanLo/Hi broadcast the printable range bounds to each byte lane.
var (
	asciiScanLo = [16]byte{0x20, 0x20, 0x20, 0x20, 0x20, 0x20, 0x20, 0x20, 0x20, 0x20, 0x20, 0x20, 0x20, 0x20, 0x20, 0x20} //nolint:unused // referenced from scanners_asm_amd64.s
	asciiScanHi = [16]byte{0x7e, 0x7e, 0x7e, 0x7e, 0x7e, 0x7e, 0x7e, 0x7e, 0x7e, 0x7e, 0x7e, 0x7e, 0x7e, 0x7e, 0x7e, 0x7e} //nolint:unused // referenced from scanners_asm_amd64.s
)

// findNonPrintable checks the first two SWAR words inline, then scans 16-byte blocks with SSE2.
func findNonPrintable(b []byte) int {
	if len(b) >= 8 {
		if stop := swarNonPrintableMask(binary.LittleEndian.Uint64(b)); stop != 0 {
			return bits.TrailingZeros64(stop) / 8
		}
	}
	if len(b) >= 16 {
		if stop := swarNonPrintableMask(binary.LittleEndian.Uint64(b[8:])); stop != 0 {
			return 8 + bits.TrailingZeros64(stop)/8
		}
	}
	if len(b) < 32 {
		return swarFindNonPrintable(b)
	}
	b = b[16:]
	n := len(b) &^ 15
	if off := findNonPrintableSSE2(unsafe.SliceData(b), n); off < n {
		return 16 + off
	}
	return 16 + n + swarFindNonPrintable(b[n:])
}

//go:noescape
func findNonPrintableSSE2(p *byte, n int) int
