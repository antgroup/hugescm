// scanners.go — the parser's shared scan-and-decode helpers: the byte-class RUN SCANNERS live behind find* entry points provided by scanners_std.go (SWAR, the default) or scanners_simd.go (the serowsimd-gated vector path over the always-compiled swar baseline in scanners_swar.go); this file keeps the UTF-8 machinery both builds share.

package parser

// maximalSubpart returns the length of the maximal valid subpart of a UTF-8 sequence starting at p[0] (Unicode Table 3-7 / W3C "U+FFFD Substitution of Maximal Subparts"); each maximal subpart maps to exactly one U+FFFD when reporting invalid input.
func maximalSubpart(p []byte) int {
	if len(p) == 0 {
		return 0
	}
	b0 := p[0]

	// Continuation bytes, overlong leads, or invalid leads: each is its own 1-byte maximal subpart.
	if b0 < 0xC2 || b0 > 0xF4 {
		return 1
	}

	// Expected sequence length + per-byte continuation ranges, from the lead byte (Unicode Table 3-7).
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
	default: // 0xF4
		seqLen, lo, hi = 4, [3]byte{0x80, 0x80, 0x80}, [3]byte{0x8F, 0xBF, 0xBF}
	}

	valid := 1
	for i := 0; i < seqLen-1; i++ {
		if valid >= len(p) {
			break
		}
		cb := p[valid]
		if cb < lo[i] || cb > hi[i] {
			break
		}
		valid++
	}
	return valid
}

// utf8ExpectedLen returns the sequence length for a valid multi-byte UTF-8 lead, else 1.
func utf8ExpectedLen(lead byte) int {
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

// trimValidPartialUTF8 returns the length of input excluding any trailing valid-so-far UTF-8 sequence. Bytes forming an invalid lead (<0xC2 or >0xF4) at the tail are NOT trimmed — left in place so the MSP-aware decode loop replaces them with U+FFFD.
func trimValidPartialUTF8(input []byte) int {
	if len(input) == 0 {
		return 0
	}

	// A partial trailing sequence is at most 4 bytes (max UTF-8 length).
	checkStart := 0
	if len(input) > 4 {
		checkStart = len(input) - 4
	}
	pos := len(input)
	for pos > checkStart {
		b := input[pos-1]

		// Skip continuation bytes — they could belong to a partial sequence.
		if b&0xC0 == 0x80 {
			pos--
			continue
		}

		// Found a non-continuation byte: only a valid multi-byte lead (0xC2..0xF4) can start a trim-worthy partial sequence.
		if b < 0xC2 || b > 0xF4 {
			return len(input)
		}

		var expected int
		switch {
		case b <= 0xDF:
			expected = 2
		case b <= 0xEF:
			expected = 3
		default:
			expected = 4
		}

		seqRemaining := len(input) - (pos - 1)
		if seqRemaining >= expected {
			// Sequence is structurally complete — let the decoder handle it.
			return len(input)
		}

		seqStart := pos - 1
		subpart := maximalSubpart(input[seqStart:])

		if subpart == seqRemaining {
			// All trailing bytes are part of a valid prefix → trim them.
			return seqStart
		}

		// Sequence is ill-formed; let the MSP-aware decoder replace it.
		return len(input)
	}

	return len(input)
}
