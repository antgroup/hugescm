// osc66.go is the kitty text-sizing protocol (OSC 66) at ghostty parser parity; serow lands frames as multicell grid blocks (textblock.go), ghostty drops them stream-side.

package crosswords

import (
	"strconv"
	"strings"
)

// osc66MaxPayload caps the text payload (ghostty max_payload_length).
const osc66MaxPayload = 4096

// osc66Frame is one parsed text-sizing frame; the renderer seam is unlanded at ghostty parity, so the type stays internal until a host consumes it.
type osc66Frame struct {
	Scale       uint8 // 1-7 (s=)
	Width       uint8 // 0-7, 0 = default (w=)
	Numerator   uint8 // n= (0-15)
	Denominator uint8 // d= (0-15)
	VAlign      uint8 // 0 top / 1 bottom / 2 center (v=)
	HAlign      uint8 // 0 left / 1 right / 2 center (h=)
	Text        string
}

// parseOSC66 mirrors ghostty's parse: ':'-joined single-char-key metadata then ';'-terminated payload, malformed frames invalid and dropped; ghostty posture kept over kitty's clamp-and-strip (screen.c:1751-1767).
func parseOSC66(body []byte) (osc66Frame, bool) {
	var out osc66Frame
	sep := -1
	for i, b := range body {
		if b == ';' {
			sep = i
			break
		}
	}
	if sep < 0 {
		// missing semicolon before payload: whole frame invalid
		return out, false
	}
	out.Scale = 1
	// v/h enum indices follow kitty's spec order: 1 = bottom / right, 2 = center.
	for kv := range strings.SplitSeq(string(body[:sep]), ":") {
		before, after, ok := strings.Cut(kv, "=")
		if !ok {
			continue // missing '=': dropped option
		}
		key, value := before, after
		if len(key) != 1 {
			continue // key must be a single character
		}
		// every field is numeric; Go's ParseUint rejects '_' digit separators
		v, err := strconv.ParseUint(value, 10, 8)
		if err != nil || v > 15 {
			continue // invalid or out of u4 range: option stays default
		}
		switch key[0] {
		case 's':
			if v == 0 || v > 7 {
				continue // scale is 1-7; zero and overflow keep the default
			}
			out.Scale = uint8(v)
		case 'w':
			if v > 7 {
				continue
			}
			out.Width = uint8(v)
		case 'n':
			out.Numerator = uint8(v)
		case 'd':
			out.Denominator = uint8(v)
		case 'v':
			if v > 2 {
				continue
			}
			out.VAlign = uint8(v)
		case 'h':
			if v > 2 {
				continue
			}
			out.HAlign = uint8(v)
		default:
			continue // unknown key: dropped
		}
	}
	payload := body[sep+1:]
	if len(payload) > osc66MaxPayload {
		return out, false
	}
	if !osc99IsSafeUtf8(payload) {
		return out, false
	}
	out.Text = string(payload)
	return out, true
}
