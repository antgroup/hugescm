//go:build arm64

package parser

// appendValidRunes selects the NEON kernel for 80+ byte inputs.
func appendValidRunes(dst []rune, b []byte) ([]rune, bool) {
	if forceScalarUTF8 || len(b) < 80 {
		return appendValidRunesScalar(dst, b)
	}
	if cap(dst) < len(b)+16 {
		dst = make([]rune, 0, len(b)+16)
	}
	dst = dst[:len(b)+16]
	used, produced, ok := simdConvertValidRunes(&dst[0], &b[0], len(b))
	if ok == 0 {
		return dst[:0], false
	}
	dst = dst[:produced]
	return appendValidTail(dst, b[used:])
}

// simdConvertValidRunes converts whole 80-byte-or-longer windows and leaves the tail to Go.
//
//go:noescape
func simdConvertValidRunes(dst *rune, src *byte, n int) (used, produced, ok int)
