//go:build !amd64 && !arm64 && !(wasm && serow_simd)

package runeconv

// AppendValidRunes selects the scalar fused decoder on this build.
func AppendValidRunes(dst []rune, b []byte) ([]rune, bool) {
	return AppendValidRunesScalar(dst, b)
}
