// Package runeconv decodes valid UTF-8 into runes with AVX2/NEON kernels on amd64/arm64, a wasm SIMD128 kernel on wasm, and a fused scalar decoder elsewhere.
package runeconv

import "unicode/utf8"

var utf8RunLen, utf8ContLo, utf8ContHi = buildUTF8Tables()

var utf8LeadAnd = [5]uint32{0, 0x7f, 0x1f, 0x0f, 0x07}

func buildUTF8Tables() (runLen, contLo, contHi [256]uint8) {
	for i := range 0x80 {
		runLen[i] = 1
		contLo[i], contHi[i] = 0, 0xff
	}
	for i := 0xc2; i <= 0xdf; i++ {
		runLen[i] = 2
		contLo[i], contHi[i] = 0, 0xff
	}
	for i := 0xe0; i <= 0xef; i++ {
		runLen[i] = 3
		contLo[i], contHi[i] = 0, 0xff
	}
	for i := 0xf0; i <= 0xf4; i++ {
		runLen[i] = 4
		contLo[i], contHi[i] = 0, 0xff
	}
	contLo[0xe0], contHi[0xe0] = 0xa0, 0xbf
	contLo[0xed], contHi[0xed] = 0x80, 0x9f
	contLo[0xf0], contHi[0xf0] = 0x90, 0xbf
	contLo[0xf4], contHi[0xf4] = 0x80, 0x8f
	return runLen, contLo, contHi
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

// AppendValidRunesScalar fuses ASCII runs and branchless 2-4 byte decoding; false on any invalid byte.
func AppendValidRunesScalar(dst []rune, b []byte) ([]rune, bool) {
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
		if b1&0xC0 != 0x80 || (b1-utf8ContLo[b0]) > (utf8ContHi[b0]-utf8ContLo[b0]) {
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
