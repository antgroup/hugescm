package xxh3

import "unsafe"

// Scalar-only build: all SIMD accumulators are pinned off.
const (
	hasAVX2   = false
	hasSSE2   = false
	hasAVX512 = false
	hasNEON   = false
)

func accumAVX2(*[8]u64, unsafe.Pointer, unsafe.Pointer, u64)   { panic("unreachable") }
func accumSSE(*[8]u64, unsafe.Pointer, unsafe.Pointer, u64)    { panic("unreachable") }
func accumBlockAVX2(*[8]u64, unsafe.Pointer, unsafe.Pointer)   { panic("unreachable") }
func accumBlockSSE(*[8]u64, unsafe.Pointer, unsafe.Pointer)    { panic("unreachable") }
func accumAVX512(*[8]u64, unsafe.Pointer, unsafe.Pointer, u64) { panic("unreachable") }
func accumBlockAVX512(*[8]u64, unsafe.Pointer, unsafe.Pointer) { panic("unreachable") }
func accumNEON(*[8]u64, unsafe.Pointer, unsafe.Pointer, u64)   { panic("unreachable") }
func accumBlockNEON(*[8]u64, unsafe.Pointer, unsafe.Pointer)   { panic("unreachable") }

func accumBlocksAVX2(*[8]u64, unsafe.Pointer, unsafe.Pointer, u64)   { panic("unreachable") }
func accumBlocksAVX512(*[8]u64, unsafe.Pointer, unsafe.Pointer, u64) { panic("unreachable") }
func accumBlocksSSE(*[8]u64, unsafe.Pointer, unsafe.Pointer, u64)    { panic("unreachable") }
func accumBlocksNEON(*[8]u64, unsafe.Pointer, unsafe.Pointer, u64)   { panic("unreachable") }
