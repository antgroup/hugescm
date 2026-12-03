package parser

import (
	"bytes"
	"unicode/utf8"
	"unsafe"
)

// errorLenTruncated marks an incomplete UTF-8 tail: buffer and retry.
const errorLenTruncated = -1

// decodeChunk bounds decodeBuf growth per chunk; never splits UTF-8.
const decodeChunk = 4096

// validateUTF8 drives reassembly: (validUpTo, errorLen, ok) or truncated.
func validateUTF8(b []byte) (validUpTo, errorLen int, ok bool) {
	if utf8.Valid(b) {
		return len(b), 0, true
	}
	i := 0
	for i < len(b) {
		r, size := utf8.DecodeRune(b[i:])
		if r == utf8.RuneError && size == 1 {
			return i, computeErrorLenLocal(b, i), false
		}
		i += size
	}
	return len(b), 0, true
}

// computeErrorLenLocal mirrors pkg/vt.computeErrorLen; parser stays leaf.
func computeErrorLenLocal(b []byte, validUpTo int) int {
	if validUpTo >= len(b) {
		return errorLenTruncated
	}
	lead := b[validUpTo]

	var expectedLen int
	switch {
	case lead <= 0x7F:
		return 1
	case lead <= 0xBF:
		return 1
	case lead <= 0xC1:
		return 1
	case lead <= 0xDF:
		expectedLen = 2
	case lead <= 0xEF:
		expectedLen = 3
	case lead <= 0xF4:
		expectedLen = 4
	default:
		return 1
	}

	remaining := len(b) - validUpTo
	if remaining < expectedLen {
		for i := 1; i < remaining; i++ {
			if b[validUpTo+i]&0xC0 != 0x80 {
				return i
			}
		}
		return errorLenTruncated
	}

	for i := 1; i < expectedLen; i++ {
		if b[validUpTo+i]&0xC0 != 0x80 {
			return i
		}
	}
	return expectedLen
}

// bytesIndexByteEsc finds next ESC; IndexByte is memchr-backed assembly.
func bytesIndexByteEsc(b []byte) int { return bytes.IndexByte(b, 0x1B) }

// stashPartial appends a valid UTF-8 prefix to the next-Advance stash.
func (pr *Parser) stashPartial(partial []byte) {
	dstStart := pr.partialUTF8Len
	dstEnd := dstStart + len(partial)
	copy(pr.partialUTF8[dstStart:dstEnd], partial)
	pr.partialUTF8Len = dstEnd
}

// advancePartialUTF8 completes a carried-over codepoint; returns consumed.
func (pr *Parser) advancePartialUTF8(p Perform, bytes []byte) int {
	oldBytes := pr.partialUTF8Len
	toCopy := len(bytes)
	if max := len(pr.partialUTF8) - oldBytes; toCopy > max {
		toCopy = max
	}
	copy(pr.partialUTF8[oldBytes:oldBytes+toCopy], bytes[:toCopy])
	pr.partialUTF8Len += toCopy

	buf := pr.partialUTF8[:pr.partialUTF8Len]
	validUpTo, errorLen, ok := validateUTF8(buf)
	if ok {
		// Whole buffer valid: dispatch first codepoint, loop re-parses rest.
		_, size := utf8.DecodeRune(buf)
		pr.decodeCodepoints(buf[:size])
		dispatchCodepoints(p, pr.decodeBuf)
		pr.partialUTF8Len = 0
		return size - oldBytes
	}
	if validUpTo > 0 {
		// Dispatch every complete codepoint; copy may spill past the stash.
		pr.decodeCodepoints(buf[:validUpTo])
		dispatchCodepoints(p, pr.decodeBuf)
		pr.partialUTF8Len = 0
		return validUpTo - oldBytes
	}
	switch errorLen {
	case errorLenTruncated:
		// Still incomplete — wait for more bytes (consume what we copied).
		return toCopy
	default:
		// Definite invalid: emit one U+FFFD like steady-state MSP, drop stash.
		dispatchCodepoints(p, []rune{replacementRune})
		pr.partialUTF8Len = 0
		return errorLen - oldBytes
	}
}

// advanceGround consumes ground in one stop-class pass; peel gates stash.
func (pr *Parser) advanceGround(p Perform, bytes []byte) int {
	numBytes := len(bytes)
	peel := trimValidPartialUTF8(bytes)
	armed := peel == numBytes || bytesIndexByteEsc(bytes[peel:]) < 0
	// PrintStr runs are scan-verified printable-ASCII; bulk takes the view.
	bulk, hasBulk := p.(bulkPrintStr)
	crlf, hasCRLF := p.(crlfExec)
	printStr := func(v string) {
		if hasBulk {
			bulk.PrintStrASCII(v)
			return
		}
		p.PrintStr(v)
	}
	i := 0
	for i < numBytes {
		if armed && i >= peel {
			// Control at peel cut: everything from here is stashed partial.
			pr.stashPartial(bytes[peel:])
			return numBytes
		}
		stop := i
		if x := bytes[i]; x >= 0x20 && x <= 0x7E {
			stop += findNonPrintable(bytes[i:])
		}
		if armed && stop >= peel {
			// Scan hit peel cut: print run whole, stash, end like old flow.
			if stop > i {
				printStr(unsafe.String(&bytes[i], stop-i))
			}
			pr.stashPartial(bytes[peel:])
			return numBytes
		}
		if stop == numBytes {
			// Unreachable under armed gate; no-panic fallback shape.
			if stop > i {
				printStr(unsafe.String(&bytes[i], stop-i))
			}
			return numBytes
		}
		s := bytes[stop]
		if s == 0x1B {
			// Dispatch printable run before ESC transition, like old flow.
			if stop > i {
				printStr(unsafe.String(&bytes[i], stop-i))
			}
			if stop+1 < numBytes && bytes[stop+1] == 0x5B {
				// Fuse ESC '[' with the CSI body: same handlers the Advance loop would call.
				pr.state = stateCsiEntry
				pr.resetParams()
				next := stop + 2 + pr.advanceCsiFromEntry(p, bytes[stop+2:])
				if pr.state == stateGround {
					i = next
					continue
				}
				return next
			}
			pr.state = stateEscape
			pr.resetParams()
			return stop + 1
		}
		if stop > i {
			if s >= 0xC2 {
				// Run-lead handoff: run's last byte joins lead's grapheme decode.
				if stop-1 > i {
					printStr(unsafe.String(&bytes[i], stop-1-i))
				}
				i = pr.decodeGroundRun(p, bytes, stop-1, peel, armed)
				continue
			}
			printStr(unsafe.String(&bytes[i], stop-i))
		}
		if s < 0xA0 {
			if hasCRLF && s == 0x0D && stop+1 < numBytes && bytes[stop+1] == 0x0A {
				crlf.ExecuteCRLF()
				i = stop + 2
				continue
			}
			// C0/DEL and bare C1 execute raw (legacy emits C1 as raw bytes).
			p.Execute(s)
			i = stop + 1
			continue
		}
		// Any byte ≥ 0xA0: valid lead, or invalid 0xA0..0xBF via MSP decode.
		i = pr.decodeGroundRun(p, bytes, stop, peel, armed)
	}
	return numBytes
}

// decodeGroundRun decodes the run from j; returns the next loop index.
func (pr *Parser) decodeGroundRun(p Perform, bytes []byte, j, peel int, armed bool) int {
	numBytes := len(bytes)
	windowEnd := min(j+decodeChunk, numBytes)
	if e := bytesIndexByteEsc(bytes[j:windowEnd]); e >= 0 {
		// ESC inside window: [j, j+e) is the old decode span, no backoff.
		pr.decodeCodepoints(bytes[j : j+e])
		dispatchCodepoints(p, pr.decodeBuf)
		return j + e
	}
	if armed && peel <= windowEnd {
		// Peel inside window: cap at the peel cut; gate stashes the rest.
		pr.decodeCodepoints(bytes[j:peel])
		dispatchCodepoints(p, pr.decodeBuf)
		return peel
	}
	// Otherwise the cap is the chunk bound with the backoff.
	end := windowEnd
	if end < numBytes {
		probe := end
		for end > j && bytes[end]&0xC0 == 0x80 {
			end--
		}
		if end == j {
			end = probe
		}
	}
	pr.decodeCodepoints(bytes[j:end])
	dispatchCodepoints(p, pr.decodeBuf)
	return end
}

// appendRunesTo appends a valid UTF-8 run; range-decode via unsafe.String.
func appendRunesTo(dst []rune, b []byte) []rune {
	if len(b) == 0 {
		return dst
	}
	for _, r := range unsafe.String(&b[0], len(b)) {
		dst = append(dst, r)
	}
	return dst
}

// decodeCodepoints transcodes to decodeBuf; max-subpart U+FFFD, lone C1.
func (pr *Parser) decodeCodepoints(src []byte) {
	if pr.decodeCodepointsFast(src) {
		return
	}
	pr.decodeCodepointsSlow(src)
}

// decodeCodepointsSlow is the MSP fallback for invalid or truncated runs.
func (pr *Parser) decodeCodepointsSlow(src []byte) {
	pr.decodeBuf = pr.decodeBuf[:0]
	if cap(pr.decodeBuf) < len(src) {
		pr.decodeBuf = make([]rune, 0, len(src))
	}

	consumed := 0
	for consumed < len(src) {
		validUpTo, _, ok := validateUTF8(src[consumed:])
		if ok {
			// Whole rest valid — append every rune and return.
			pr.decodeBuf = appendRunesTo(pr.decodeBuf, src[consumed:])
			return
		}

		end := consumed + validUpTo
		// Valid prefix → append its runes.
		pr.decodeBuf = appendRunesTo(pr.decodeBuf, src[consumed:end])

		subpart := maximalSubpart(src[end:])
		if subpart == 1 && src[end] >= 0x80 && src[end] <= 0x9F {
			pr.decodeBuf = append(pr.decodeBuf, rune(src[end]))
		} else {
			pr.decodeBuf = append(pr.decodeBuf, replacementRune)
		}
		consumed = end + subpart
	}
}

// dispatchCodepoints splits C0/DEL/C1 (Execute) vs printable runs.
func dispatchCodepoints(p Perform, codepoints []rune) {
	start := 0
	for i, cp := range codepoints {
		if cp < 0x20 || cp == 0x7F || (cp >= 0x80 && cp <= 0x9F) {
			if start < i {
				p.PrintCodepoints(codepoints[start:i])
			}
			p.Execute(byte(cp))
			start = i + 1
		}
	}
	if start < len(codepoints) {
		p.PrintCodepoints(codepoints[start:])
	}
}
