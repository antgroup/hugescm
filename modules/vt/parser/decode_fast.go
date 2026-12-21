package parser

import "github.com/antgroup/hugescm/modules/vt/utf8simd"

// forceScalarUTF8 lets tests A/B the SIMD kernel against the scalar decoder.
var forceScalarUTF8 bool

// decodeCodepointsFast fills decodeBuf when src is entirely valid UTF-8; false defers to the MSP path.
func (pr *Parser) decodeCodepointsFast(src []byte) bool {
	dst := pr.decodeBuf[:0]
	if cap(dst) < len(src)+16 {
		dst = make([]rune, 0, len(src)+16)
	}
	dst, ok := appendValidRunes(dst, src)
	if !ok {
		return false
	}
	pr.decodeBuf = dst
	return true
}

// appendValidRunes selects the scalar decoder for A/B runs, else the arch SIMD kernel.
func appendValidRunes(dst []rune, b []byte) ([]rune, bool) {
	if forceScalarUTF8 {
		return utf8simd.AppendValidRunesScalar(dst, b)
	}
	return utf8simd.AppendValidRunes(dst, b)
}

// appendValidRunesScalar keeps the scalar reference reachable from parser tests.
func appendValidRunesScalar(dst []rune, b []byte) ([]rune, bool) {
	return utf8simd.AppendValidRunesScalar(dst, b)
}
