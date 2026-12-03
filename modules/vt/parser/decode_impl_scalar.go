//go:build !amd64 && !arm64

package parser

// appendValidRunes selects the scalar fused decoder on this build.
func appendValidRunes(dst []rune, b []byte) ([]rune, bool) {
	return appendValidRunesScalar(dst, b)
}
