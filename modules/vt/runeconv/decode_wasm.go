//go:build wasm && serow_simd

package runeconv

// AppendValidRunes selects the wasm SIMD128 ASCII fast path for 16+ byte inputs.
func AppendValidRunes(dst []rune, b []byte) ([]rune, bool) {
	n := len(b)
	if n < 16 {
		return AppendValidRunesScalar(dst, b)
	}
	base := len(dst)
	if cap(dst) < base+n+16 {
		nd := make([]rune, base, base+n+16)
		copy(nd, dst)
		dst = nd
	}
	out := dst[:base+n]
	w, i := base, 0
	for i < n {
		if i+16 <= n && b[i] < 0x80 {
			used, produced := asciiWidenRun(&out[w], &b[i], n-i)
			if used > 0 {
				w += produced
				i += used
				continue
			}
		}
		b0 := b[i]
		if b0 < 0x80 {
			out[w] = rune(b0)
			w++
			i++
			continue
		}
		size := utf8RunLen[b0]
		if size == 0 || i+int(size) > n {
			res, ok := appendValidTail(out[:w], b[i:])
			if !ok {
				return out[:base], false
			}
			return res, true
		}
		b1 := b[i+1]
		if b1&0xC0 != 0x80 || (b1-utf8ContLo[b0]) > (utf8ContHi[b0]-utf8ContLo[b0]) {
			return out[:base], false
		}
		var cp uint32
		switch size {
		case 2:
			cp = (uint32(b0)&utf8LeadAnd[2])<<6 | uint32(b1)&0x3f
		case 3:
			b2 := b[i+2]
			if b2&0xC0 != 0x80 {
				return out[:base], false
			}
			cp = (uint32(b0)&utf8LeadAnd[3])<<12 | (uint32(b1)&0x3f)<<6 | uint32(b2)&0x3f
		default:
			b2, b3 := b[i+2], b[i+3]
			if b2&0xC0 != 0x80 || b3&0xC0 != 0x80 {
				return out[:base], false
			}
			cp = (uint32(b0)&utf8LeadAnd[4])<<18 | (uint32(b1)&0x3f)<<12 |
				(uint32(b2)&0x3f)<<6 | uint32(b3)&0x3f
		}
		out[w] = rune(cp)
		w++
		i += int(size)
	}
	return out[:w], true
}

// asciiWidenRun consumes whole 16-byte ASCII blocks, widening each to runes.
//
//go:noescape
func asciiWidenRun(dst *rune, src *byte, n int) (used, produced int)
