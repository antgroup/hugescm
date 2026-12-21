//go:build amd64

package utf8simd

import "github.com/antgroup/hugescm/modules/vt/internal/cpu"

// AppendValidRunes selects the AVX2 kernel for 80+ byte inputs.
func AppendValidRunes(dst []rune, b []byte) ([]rune, bool) {
	if !cpu.AVX2() || len(b) < 80 {
		return AppendValidRunesScalar(dst, b)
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
func simdValidateUTF8(src *byte, n int) bool

//go:noescape
func simdConvertValid(dst *rune, src *byte, n int) (used, produced int)
