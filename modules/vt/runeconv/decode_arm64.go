//go:build arm64

package runeconv

// AppendValidRunes selects the NEON kernel for 80+ byte inputs.
func AppendValidRunes(dst []rune, b []byte) ([]rune, bool) {
	if len(b) < 80 {
		return AppendValidRunesScalar(dst, b)
	}
	base := len(dst)
	if cap(dst) < base+len(b)+16 {
		nd := make([]rune, base, base+len(b)+16)
		copy(nd, dst)
		dst = nd
	}
	out := dst[:base+len(b)+16]
	used, produced, ok := simdConvertValidRunes(&out[base], &b[0], len(b))
	if ok == 0 {
		return dst[:base], false
	}
	dst = out[:base+produced]
	return appendValidTail(dst, b[used:])
}

// simdConvertValidRunes converts whole 80-byte-or-longer windows and leaves the tail to Go.
//
//go:noescape
func simdConvertValidRunes(dst *rune, src *byte, n int) (used, produced, ok int)
