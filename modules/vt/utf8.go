package vt

import "unicode/utf8"

// errorLenTruncated marks an incomplete UTF-8 sequence at end-of-input: buffer and retry with more bytes rather than emit U+FFFD.
const errorLenTruncated = -1

// ValidateUTF8 validates b as UTF-8 and returns how far the valid prefix ran. ok=true → validUpTo == len(b), errorLen == 0; ok=false → the invalid sequence starts at validUpTo: errorLen > 0 = definite invalid length, else errorLenTruncated (-1) = incomplete, buffer and retry. (validUpTo, errorLen) drives maximal-subpart U+FFFD replacement; errorLen is byte-exact and load-bearing for the replacement length.
func ValidateUTF8(b []byte) (validUpTo, errorLen int, ok bool) {
	if utf8.Valid(b) {
		return len(b), 0, true
	}
	// Scalar path, only entered on the invalid frame: walk to the first invalid rune (DecodeRune returns RuneError + size 1 for any invalid byte), then computeErrorLen derives the parser's skip decision.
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

// computeErrorLen derives the error length the parser depends on: None → errorLenTruncated (unfinished sequence at end-of-input), Some(n) → definite n-byte invalid. The lead byte decides the expected length; the continuation checks report truncated / bad continuation / structurally-valid-but-invalid codepoint (overlong, surrogate, out-of-range).
func computeErrorLen(b []byte, validUpTo int) int {
	if validUpTo >= len(b) {
		return errorLenTruncated
	}
	lead := b[validUpTo]

	var expectedLen int
	switch {
	case lead <= 0x7F: // ASCII lead — unreachable when called via ValidateUTF8
		return 1
	case lead <= 0xBF: // unexpected continuation byte
		return 1
	case lead <= 0xC1: // overlong 2-byte lead (C0/C1)
		return 1
	case lead <= 0xDF:
		expectedLen = 2
	case lead <= 0xEF:
		expectedLen = 3
	case lead <= 0xF4:
		expectedLen = 4
	default: // F5..FF — out-of-range lead
		return 1
	}

	remaining := len(b) - validUpTo
	if remaining < expectedLen {
		// Truncated, or bad continuation within the partial bytes present.
		for i := 1; i < remaining; i++ {
			if b[validUpTo+i]&0xC0 != 0x80 {
				return i
			}
		}
		return errorLenTruncated
	}

	// Full sequence present — find the first non-continuation in the expected range.
	for i := 1; i < expectedLen; i++ {
		if b[validUpTo+i]&0xC0 != 0x80 {
			return i
		}
	}
	// All continuation bytes look right, but the sequence is structurally invalid: overlong, surrogate, or out-of-range codepoint.
	return expectedLen
}
