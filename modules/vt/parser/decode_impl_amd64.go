//go:build amd64

package parser

// avx2Enabled gates the AVX2 kernel on OS and CPU support.
var avx2Enabled = detectAVX2()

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

// appendValidRunes selects the AVX2 kernel for 80+ byte inputs.
func appendValidRunes(dst []rune, b []byte) ([]rune, bool) {
	if forceScalarUTF8 || !avx2Enabled || len(b) < 80 {
		return appendValidRunesScalar(dst, b)
	}
	if cap(dst) < len(b)+16 {
		dst = make([]rune, 0, len(b)+16)
	}
	dst = dst[:len(b)+16]
	if !simdValidateUTF8(&b[0], len(b)) {
		return dst[:0], false
	}
	used, produced := simdConvertValid(&dst[0], &b[0], len(b))
	dst = dst[:produced]
	return appendValidTail(dst, b[used:])
}

//go:noescape
func cpuid(eaxArg, ecxArg uint32) (eax, ebx, ecx, edx uint32)

//go:noescape
func xgetbv0() (eax, edx uint32)

//go:noescape
func simdValidateUTF8(src *byte, n int) bool

//go:noescape
func simdConvertValid(dst *rune, src *byte, n int) (used, produced int)
