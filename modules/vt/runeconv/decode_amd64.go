//go:build amd64

package runeconv

import "github.com/antgroup/hugescm/modules/vt/internal/cpu"

// AppendValidRunes selects the AVX2 kernel for 80+ byte inputs.
func AppendValidRunes(dst []rune, b []byte) ([]rune, bool) {
	if !cpu.AVX2() || len(b) < 80 {
		return AppendValidRunesScalar(dst, b)
	}
	base := len(dst)
	if cap(dst) < base+len(b)+16 {
		nd := make([]rune, base, base+len(b)+16)
		copy(nd, dst)
		dst = nd
	}
	out := dst[:base+len(b)+16]
	if !simdValidateUTF8(&b[0], len(b)) {
		return dst[:base], false
	}
	used, produced := simdConvertValid(&out[base], &b[0], len(b))
	dst = out[:base+produced]
	return appendValidTail(dst, b[used:])
}

//go:noescape
func simdValidateUTF8(src *byte, n int) bool

//go:noescape
func simdConvertValid(dst *rune, src *byte, n int) (used, produced int)
