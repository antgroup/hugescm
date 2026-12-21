//go:build amd64

package cpu

// avx2Enabled caches the OS+CPU AVX2 verdict.
var avx2Enabled = detectAVX2()

// AVX2 reports whether AVX2 instructions are safe to execute.
func AVX2() bool { return avx2Enabled }

// SSE41 reports whether the SSE4.1 instruction set is available.
func SSE41() bool { return sse41Enabled }

var sse41Enabled = func() bool {
	_, _, c1, _ := cpuid(1, 0)
	return c1&(1<<19) != 0
}()

func detectAVX2() bool {
	maxLeaf, _, _, _ := cpuid(0, 0)
	if maxLeaf < 7 {
		return false
	}
	_, _, c1, _ := cpuid(1, 0)
	if c1&(1<<27) == 0 || c1&(1<<28) == 0 { // OSXSAVE, AVX
		return false
	}
	eax, _ := xgetbv0()
	if eax&0x6 != 0x6 { // XMM and YMM state
		return false
	}
	_, b7, _, _ := cpuid(7, 0)
	return b7&(1<<5) != 0
}

//go:noescape
func cpuid(eaxArg, ecxArg uint32) (eax, ebx, ecx, edx uint32)

//go:noescape
func xgetbv0() (eax, edx uint32)
