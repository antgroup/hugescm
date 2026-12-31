//go:build !amd64 && (!serow_simd || !goexperiment.simd) && !(wasm && serow_simd)

package parser

// findNonPrintable keeps the scalar scanner on targets without an asm kernel.
func findNonPrintable(b []byte) int { return swarFindNonPrintable(b) }

// findNonPrintableAfterWord scans after a leading printable 8-byte word.
func findNonPrintableAfterWord(b []byte) int { return swarFindNonPrintable(b) }
