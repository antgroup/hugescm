package conosta

import "unicode/utf16"

// encodeReadConsoleLine encodes a cooked line, appends CRLF, and clamps to cap; ANSI routes through encodeOEM.
func encodeReadConsoleLine(line []byte, unicode bool, cp uint32, limit uint32) []byte {
	u16 := utf16.Encode([]rune(string(line)))
	var out []byte
	if unicode {
		out = make([]byte, 0, (len(u16)+2)*2)
		for _, c := range u16 {
			out = append(out, byte(c), byte(c>>8))
		}
		out = append(out, 0x0d, 0x00, 0x0a, 0x00)
	} else {
		out = append(encodeOEM(cp, u16), '\r', '\n')
	}
	if uint32(len(out)) > limit {
		out = out[:limit] // may split a surrogate or multibyte char; accepted
	}
	return out
}

// rawKeytext encodes a raw ReadConsole reply's down-half chars within the byte budget, returning bytes and downs consumed; the rest stays for the next RAW_READ.
func rawKeytext(downs []uint16, unicode bool, cp uint32, limit int) (out []byte, consumedDowns int) {
	if len(downs) == 0 || limit <= 0 {
		return nil, 0
	}
	if unicode {
		maxDowns := min(limit/2, len(downs))
		out = make([]byte, 0, maxDowns*2)
		for _, c := range downs[:maxDowns] {
			out = append(out, byte(c), byte(c>>8))
		}
		return out, maxDowns
	}
	// A split supplementary pair converts its lone half via the default char; more downs ⇒ more bytes, which the binary search relies on.
	full := encodeOEM(cp, downs)
	if len(full) <= limit {
		return full, len(downs)
	}
	lo, hi, best := 0, len(downs), 0
	for lo <= hi {
		mid := (lo + hi) / 2
		var e []byte
		if mid > 0 {
			e = encodeOEM(cp, downs[:mid])
		}
		if len(e) <= limit {
			best, lo = mid, mid+1
		} else {
			hi = mid - 1
		}
	}
	if best == 0 {
		return nil, 0
	}
	return encodeOEM(cp, downs[:best]), best
}
