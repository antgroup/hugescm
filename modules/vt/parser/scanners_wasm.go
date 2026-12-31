//go:build wasm && serow_simd

package parser

import "unsafe"

// findNonPrintable returns the first byte outside printable ASCII.
func findNonPrintable(b []byte) int {
	n := len(b)
	m := n &^ 15
	if m > 0 {
		if i := wasmFindNonPrintable(unsafe.SliceData(b), m); i < m {
			return i
		}
	}
	for i := m; i < n; i++ {
		if c := b[i]; c < 0x20 || c > 0x7e {
			return i
		}
	}
	return n
}

// findNonPrintableAfterWord scans after a leading printable 8-byte word.
func findNonPrintableAfterWord(b []byte) int { return findNonPrintable(b) }

func findOscBoundary(b []byte) int {
	n := len(b)
	m := n &^ 15
	if m > 0 {
		if i := wasmFindOscBoundary(unsafe.SliceData(b), m); i < m {
			return i
		}
	}
	for i := m; i < n; i++ {
		if c := b[i]; c < 0x20 || c == 0x3b {
			return i
		}
	}
	return n
}

func findStringC0(b []byte) int {
	n := len(b)
	m := n &^ 15
	if m > 0 {
		if i := wasmFindStringC0(unsafe.SliceData(b), m); i < m {
			return i
		}
	}
	for i := m; i < n; i++ {
		if c := b[i]; c < 0x20 || c == 0x9c {
			return i
		}
	}
	return n
}

func findDcsBoundary(b []byte) int {
	n := len(b)
	m := n &^ 15
	if m > 0 {
		if i := wasmFindDcsBoundary(unsafe.SliceData(b), m); i < m {
			return i
		}
	}
	for i := m; i < n; i++ {
		switch b[i] {
		case 0x18, 0x1a, 0x1b, 0x7f:
			return i
		}
	}
	return n
}

func scannerLanes() int { return 16 }

//go:noescape
func wasmFindNonPrintable(p *byte, n int) int

//go:noescape
func wasmFindOscBoundary(p *byte, n int) int

//go:noescape
func wasmFindStringC0(p *byte, n int) int

//go:noescape
func wasmFindDcsBoundary(p *byte, n int) int
