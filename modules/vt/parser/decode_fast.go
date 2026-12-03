package parser

import "unicode/utf8"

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

var utf8RunLen [256]uint8
var utf8ContLo, utf8ContHi [256]uint8

var utf8LeadAnd = [5]uint32{0, 0x7f, 0x1f, 0x0f, 0x07}

func init() {
	for i := range 0x80 {
		utf8RunLen[i] = 1
		utf8ContLo[i], utf8ContHi[i] = 0, 0xff
	}
	for i := 0xc2; i <= 0xdf; i++ {
		utf8RunLen[i] = 2
		utf8ContLo[i], utf8ContHi[i] = 0, 0xff
	}
	for i := 0xe0; i <= 0xef; i++ {
		utf8RunLen[i] = 3
		utf8ContLo[i], utf8ContHi[i] = 0, 0xff
	}
	for i := 0xf0; i <= 0xf4; i++ {
		utf8RunLen[i] = 4
		utf8ContLo[i], utf8ContHi[i] = 0, 0xff
	}
	utf8ContLo[0xe0], utf8ContHi[0xe0] = 0xa0, 0xbf
	utf8ContLo[0xed], utf8ContHi[0xed] = 0x80, 0x9f
	utf8ContLo[0xf0], utf8ContHi[0xf0] = 0x90, 0xbf
	utf8ContLo[0xf4], utf8ContHi[0xf4] = 0x80, 0x8f
}

// appendValidTail handles the final <4 bytes with the standard decoder.
func appendValidTail(dst []rune, b []byte) ([]rune, bool) {
	for len(b) > 0 {
		r, size := utf8.DecodeRune(b)
		if r == utf8.RuneError && size == 1 {
			return dst, false
		}
		dst = append(dst, r)
		b = b[size:]
	}
	return dst, true
}

// appendValidRunesScalar fuses ASCII runs and branchless 2-4 byte decoding; false on any invalid byte.
func appendValidRunesScalar(dst []rune, b []byte) ([]rune, bool) {
	n := len(b)
	i := 0
	for i < n {
		for i < n && b[i] < 0x80 {
			dst = append(dst, rune(b[i]))
			i++
		}
		if i >= n {
			break
		}
		b0 := b[i]
		size := utf8RunLen[b0]
		if size == 0 || i+int(size) > n {
			return appendValidTail(dst, b[i:])
		}
		b1 := b[i+1]
		if b1&0xC0 != 0x80 || uint8(b1-utf8ContLo[b0]) > uint8(utf8ContHi[b0]-utf8ContLo[b0]) {
			return dst, false
		}
		var cp uint32
		switch size {
		case 2:
			cp = (uint32(b0)&utf8LeadAnd[2])<<6 | uint32(b1)&0x3f
		case 3:
			b2 := b[i+2]
			if b2&0xC0 != 0x80 {
				return dst, false
			}
			cp = (uint32(b0)&utf8LeadAnd[3])<<12 | (uint32(b1)&0x3f)<<6 | uint32(b2)&0x3f
		default:
			b2, b3 := b[i+2], b[i+3]
			if b2&0xC0 != 0x80 || b3&0xC0 != 0x80 {
				return dst, false
			}
			cp = (uint32(b0)&utf8LeadAnd[4])<<18 | (uint32(b1)&0x3f)<<12 |
				(uint32(b2)&0x3f)<<6 | uint32(b3)&0x3f
		}
		dst = append(dst, rune(cp))
		i += int(size)
	}
	return dst, true
}
