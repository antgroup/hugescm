//go:build !amd64 && !arm64

package utf8simd

// AppendValidRunes selects the scalar fused decoder on this build.
func AppendValidRunes(dst []rune, b []byte) ([]rune, bool) {
	return AppendValidRunesScalar(dst, b)
}
