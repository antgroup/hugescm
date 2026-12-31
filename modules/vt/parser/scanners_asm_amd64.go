//go:build amd64 && (!serow_simd || !goexperiment.simd)

package parser

import "unsafe"

// asciiScanLo/Hi broadcast the printable range bounds to each byte lane.
var (
	//nolint:unused // referenced by build-tagged or assembly code
	asciiScanLo = [16]byte{0x20, 0x20, 0x20, 0x20, 0x20, 0x20, 0x20, 0x20, 0x20, 0x20, 0x20, 0x20, 0x20, 0x20, 0x20, 0x20}
	//nolint:unused // referenced by build-tagged or assembly code
	asciiScanHi = [16]byte{0x7e, 0x7e, 0x7e, 0x7e, 0x7e, 0x7e, 0x7e, 0x7e, 0x7e, 0x7e, 0x7e, 0x7e, 0x7e, 0x7e, 0x7e, 0x7e}
)

// findNonPrintable returns the first byte outside printable ASCII.
func findNonPrintable(b []byte) int {
	return findNonPrintableSSE2(unsafe.SliceData(b), len(b))
}

// findNonPrintableAfterWord scans after a leading printable 8-byte word.
func findNonPrintableAfterWord(b []byte) int {
	return findNonPrintableBlocks(unsafe.SliceData(b), len(b))
}

//go:noescape
func findNonPrintableSSE2(p *byte, n int) int

//go:noescape
func findNonPrintableBlocks(p *byte, n int) int
