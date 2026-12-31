package vt

import "unicode/utf8"

// errorLenTruncated marks an incomplete UTF-8 sequence at end-of-input: buffer and retry with more bytes rather than emit U+FFFD.
const errorLenTruncated = -1

// ValidateUTF8 validates b as UTF-8 and returns how far the valid prefix ran. ok=true -> validUpTo == len(b), errorLen == 0; ok=false -> the invalid sequence starts at validUpTo: errorLen > 0 is the maximal-subpart length to replace with one U+FFFD, else errorLenTruncated (-1) = incomplete, buffer and retry.
func ValidateUTF8(b []byte) (validUpTo, errorLen int, ok bool) {
	if utf8.Valid(b) {
		return len(b), 0, true
	}
	i := 0
	for i < len(b) {
		r, size := utf8.DecodeRune(b[i:])
		if r == utf8.RuneError && size == 1 {
			return i, computeErrorLen(b, i), false
		}
		i += size
	}
	return len(b), 0, true
}

// maximalSubpart returns the length of the maximal valid subpart of a UTF-8 sequence starting at p[0] (Unicode Table 3-7).
func maximalSubpart(p []byte) int {
	if len(p) == 0 {
		return 0
	}
	b0 := p[0]
	if b0 < 0xC2 || b0 > 0xF4 {
		return 1
	}
	var seqLen int
	var lo, hi [3]byte
	switch {
	case b0 <= 0xDF:
		seqLen, lo, hi = 2, [3]byte{0x80, 0, 0}, [3]byte{0xBF, 0, 0}
	case b0 == 0xE0:
		seqLen, lo, hi = 3, [3]byte{0xA0, 0x80, 0}, [3]byte{0xBF, 0xBF, 0}
	case b0 <= 0xEC:
		seqLen, lo, hi = 3, [3]byte{0x80, 0x80, 0}, [3]byte{0xBF, 0xBF, 0}
	case b0 == 0xED:
		seqLen, lo, hi = 3, [3]byte{0x80, 0x80, 0}, [3]byte{0x9F, 0xBF, 0}
	case b0 <= 0xEF:
		seqLen, lo, hi = 3, [3]byte{0x80, 0x80, 0}, [3]byte{0xBF, 0xBF, 0}
	case b0 == 0xF0:
		seqLen, lo, hi = 4, [3]byte{0x90, 0x80, 0x80}, [3]byte{0xBF, 0xBF, 0xBF}
	case b0 <= 0xF3:
		seqLen, lo, hi = 4, [3]byte{0x80, 0x80, 0x80}, [3]byte{0xBF, 0xBF, 0xBF}
	default:
		seqLen, lo, hi = 4, [3]byte{0x80, 0x80, 0x80}, [3]byte{0x8F, 0xBF, 0xBF}
	}
	valid := 1
	for i := 0; i < seqLen-1; i++ {
		if valid >= len(p) {
			break
		}
		if cb := p[valid]; cb < lo[i] || cb > hi[i] {
			break
		}
		valid++
	}
	return valid
}

// utf8SeqLen returns the expected sequence length for a multi-byte lead, else 1.
func utf8SeqLen(lead byte) int {
	switch {
	case lead >= 0xC2 && lead <= 0xDF:
		return 2
	case lead >= 0xE0 && lead <= 0xEF:
		return 3
	case lead >= 0xF0 && lead <= 0xF4:
		return 4
	default:
		return 1
	}
}

// computeErrorLen returns errorLenTruncated for an incomplete valid prefix, else the maximal-subpart byte count.
func computeErrorLen(b []byte, validUpTo int) int {
	if validUpTo >= len(b) {
		return errorLenTruncated
	}
	p := b[validUpTo:]
	sub := maximalSubpart(p)
	if sub == len(p) && sub < utf8SeqLen(p[0]) {
		return errorLenTruncated
	}
	return sub
}
