//go:build !amd64 && (!serow_simd || !goexperiment.simd)

package parser

// findNonPrintable keeps the scalar scanner on targets without an asm kernel.
func findNonPrintable(b []byte) int { return swarFindNonPrintable(b) }
