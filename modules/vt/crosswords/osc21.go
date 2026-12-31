package crosswords

import (
	"bytes"
)

// OSC 21 is the kitty color protocol: semicolon-separated key=value requests over palette slots and named special colors.

const kittyColorMaxRequests = (256 + 8) * 2 // ghostty kitty.color.Kind.max * 2

type kittyColorAction uint8

const (
	kittyColorSet kittyColorAction = iota
	kittyColorReset
	kittyColorQuery
)

type kittyColorSpecial uint8

const (
	kittyColorForeground kittyColorSpecial = iota
	kittyColorBackground
	kittyColorSelectionForeground
	kittyColorSelectionBackground
	kittyColorCursor
	kittyColorCursorText
	kittyColorVisualBell
	kittyColorSecondTransparentBackground
)

func (k kittyColorSpecial) keyName() string {
	switch k {
	case kittyColorForeground:
		return "foreground"
	case kittyColorBackground:
		return "background"
	case kittyColorSelectionForeground:
		return "selection_foreground"
	case kittyColorSelectionBackground:
		return "selection_background"
	case kittyColorCursor:
		return "cursor"
	case kittyColorCursorText:
		return "cursor_text"
	case kittyColorVisualBell:
		return "visual_bell"
	case kittyColorSecondTransparentBackground:
		return "second_transparent_background"
	}
	return ""
}

func parseKittyColorSpecial(k []byte) (kittyColorSpecial, bool) {
	switch string(k) {
	case "foreground":
		return kittyColorForeground, true
	case "background":
		return kittyColorBackground, true
	case "selection_foreground":
		return kittyColorSelectionForeground, true
	case "selection_background":
		return kittyColorSelectionBackground, true
	case "cursor":
		return kittyColorCursor, true
	case "cursor_text":
		return kittyColorCursorText, true
	case "visual_bell":
		return kittyColorVisualBell, true
	case "second_transparent_background":
		return kittyColorSecondTransparentBackground, true
	}
	return 0, false
}

func (k kittyColorSpecial) specialColor() SpecialColor {
	switch k {
	case kittyColorForeground:
		return SpecialForeground
	case kittyColorBackground:
		return SpecialBackground
	case kittyColorSelectionForeground:
		return SpecialHighlightForeground
	case kittyColorSelectionBackground:
		return SpecialHighlightBackground
	case kittyColorCursor:
		return SpecialCursor
	case kittyColorCursorText:
		return SpecialCursorText
	case kittyColorVisualBell:
		return SpecialVisualBell
	case kittyColorSecondTransparentBackground:
		return SpecialSecondTransparentBackground
	}
	return SpecialForeground
}

func kittyColorSpecialFor(kind SpecialColor) (kittyColorSpecial, bool) {
	switch kind {
	case SpecialForeground:
		return kittyColorForeground, true
	case SpecialBackground:
		return kittyColorBackground, true
	case SpecialHighlightForeground:
		return kittyColorSelectionForeground, true
	case SpecialHighlightBackground:
		return kittyColorSelectionBackground, true
	case SpecialCursor:
		return kittyColorCursor, true
	case SpecialCursorText:
		return kittyColorCursorText, true
	case SpecialVisualBell:
		return kittyColorVisualBell, true
	case SpecialSecondTransparentBackground:
		return kittyColorSecondTransparentBackground, true
	}
	return 0, false
}

type kittyColorTarget struct {
	palette bool
	index   uint8
	special kittyColorSpecial
}

type kittyColorRequest struct {
	target kittyColorTarget
	action kittyColorAction
	color  ColorRGB
}

func parseKittyColorKey(k []byte) (kittyColorTarget, bool) {
	if special, ok := parseKittyColorSpecial(k); ok {
		return kittyColorTarget{special: special}, true
	}
	idx, ok := parseNumber(k)
	if !ok {
		return kittyColorTarget{}, false
	}
	return kittyColorTarget{palette: true, index: idx}, true
}

// parseKittyColorRequests parses the body after `21;`; malformed entries are skipped, too many requests drop the sequence whole.
func parseKittyColorRequests(body []byte) ([]kittyColorRequest, bool) {
	if len(body) == 0 {
		return nil, true
	}
	var out []kittyColorRequest
	for kv := range bytes.SplitSeq(body, []byte(";")) {
		if len(out) >= kittyColorMaxRequests {
			return nil, false
		}
		key, value, _ := bytes.Cut(kv, []byte("="))
		if len(key) == 0 {
			continue
		}
		target, ok := parseKittyColorKey(key)
		if !ok {
			continue
		}
		value = bytes.Trim(value, " ")
		req := kittyColorRequest{target: target}
		switch {
		case len(value) == 0:
			req.action = kittyColorReset
		case bytes.Equal(value, []byte("?")):
			req.action = kittyColorQuery
		default:
			rgb, ok := parseKittyRGB(value)
			if !ok {
				continue
			}
			req.action = kittyColorSet
			req.color = rgb
		}
		out = append(out, req)
	}
	return out, true
}

func asciiLower(s []byte) []byte {
	out := make([]byte, len(s))
	for i, c := range s {
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		out[i] = c
	}
	return out
}

func kittyHexByte(s []byte) (uint8, bool) {
	if len(s) == 0 || len(s) > 4 {
		return 0, false
	}
	var v uint
	for _, c := range s {
		d := hexDigit(c)
		if d < 0 {
			return 0, false
		}
		v = v<<4 | uint(d)
	}
	var divisor uint
	switch len(s) {
	case 1:
		divisor = 15
	case 2:
		divisor = 255
	case 3:
		divisor = 4095
	case 4:
		divisor = 65535
	}
	return uint8(v * 255 / divisor), true
}

func kittyFraction(s []byte) (float64, bool) {
	if len(s) == 0 {
		return 0, false
	}
	neg := false
	switch s[0] {
	case '+':
		s = s[1:]
	case '-':
		neg = true
		s = s[1:]
	}
	i := 0
	var intPart float64
	for i < len(s) && s[i] != '.' {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
		intPart = intPart*10 + float64(s[i]-'0')
		i++
	}
	digits := i
	var frac uint64
	scale := uint64(1)
	if i < len(s) {
		i++
		for ; i < len(s); i++ {
			if s[i] < '0' || s[i] > '9' {
				return 0, false
			}
			if scale < 1_000_000_000_000_000 {
				frac = frac*10 + uint64(s[i]-'0')
				scale *= 10
			}
			digits++
		}
	}
	if digits == 0 {
		return 0, false
	}
	mag := intPart + float64(frac)/float64(scale)
	val := mag
	if neg {
		val = -mag
	}
	if !(val >= 0 && val <= 1) {
		return 0, false
	}
	return val, true
}

func kittyIntensity(s []byte) (uint8, bool) {
	v, ok := kittyFraction(s)
	if !ok {
		return 0, false
	}
	return uint8(v * 255), true
}

// parseKittyRGB implements ghostty RGB.parse: #hex, bare hex, rgb:, rgbi:, and X11 names.
func parseKittyRGB(value []byte) (ColorRGB, bool) {
	input := bytes.Trim(value, " \t")
	if len(input) == 0 {
		return ColorRGB{}, false
	}
	if input[0] == '#' {
		switch len(input) {
		case 4:
			r, ok1 := kittyHexByte(input[1:2])
			g, ok2 := kittyHexByte(input[2:3])
			b, ok3 := kittyHexByte(input[3:4])
			return ColorRGB{R: r, G: g, B: b}, ok1 && ok2 && ok3
		case 7:
			r, ok1 := kittyHexByte(input[1:3])
			g, ok2 := kittyHexByte(input[3:5])
			b, ok3 := kittyHexByte(input[5:7])
			return ColorRGB{R: r, G: g, B: b}, ok1 && ok2 && ok3
		case 10:
			r, ok1 := kittyHexByte(input[1:4])
			g, ok2 := kittyHexByte(input[4:7])
			b, ok3 := kittyHexByte(input[7:10])
			return ColorRGB{R: r, G: g, B: b}, ok1 && ok2 && ok3
		case 13:
			r, ok1 := kittyHexByte(input[1:5])
			g, ok2 := kittyHexByte(input[5:9])
			b, ok3 := kittyHexByte(input[9:13])
			return ColorRGB{R: r, G: g, B: b}, ok1 && ok2 && ok3
		default:
			return ColorRGB{}, false
		}
	}
	if c, ok := x11ColorNames[string(input)]; ok {
		return c, true
	}
	if c, ok := x11ColorNames[string(asciiLower(input))]; ok {
		return c, true
	}
	switch len(input) {
	case 3:
		r, ok1 := kittyHexByte(input[0:1])
		g, ok2 := kittyHexByte(input[1:2])
		b, ok3 := kittyHexByte(input[2:3])
		return ColorRGB{R: r, G: g, B: b}, ok1 && ok2 && ok3
	case 6:
		r, ok1 := kittyHexByte(input[0:2])
		g, ok2 := kittyHexByte(input[2:4])
		b, ok3 := kittyHexByte(input[4:6])
		return ColorRGB{R: r, G: g, B: b}, ok1 && ok2 && ok3
	}
	if len(input) < 9 || !bytes.Equal(input[:3], []byte("rgb")) {
		return ColorRGB{}, false
	}
	i := 3
	useIntensity := false
	if input[i] == 'i' {
		useIntensity = true
		i++
	}
	if i >= len(input) || input[i] != ':' {
		return ColorRGB{}, false
	}
	i++
	parseChannel := func(sep byte) (uint8, bool) {
		if i >= len(input) {
			return 0, false
		}
		var slice []byte
		if sep != 0 {
			j := bytes.IndexByte(input[i:], sep)
			if j < 0 {
				return 0, false
			}
			slice = input[i : i+j]
			i += j + 1
		} else {
			slice = input[i:]
			i = len(input)
		}
		if useIntensity {
			return kittyIntensity(slice)
		}
		return kittyHexByte(slice)
	}
	r, ok1 := parseChannel('/')
	g, ok2 := parseChannel('/')
	b, ok3 := parseChannel(0)
	if !ok1 || !ok2 || !ok3 {
		return ColorRGB{}, false
	}
	return ColorRGB{R: r, G: g, B: b}, true
}

func appendKittyColorReply(dst []byte, key string, c ColorRGB) []byte {
	const hexd = "0123456789abcdef"
	dst = append(dst, ';')
	dst = append(dst, key...)
	dst = append(dst, "=rgb:"...)
	dst = append(dst, hexd[c.R>>4], hexd[c.R&0x0f], '/', hexd[c.G>>4], hexd[c.G&0x0f], '/', hexd[c.B>>4], hexd[c.B&0x0f])
	return dst
}

// applyKittyColorRequests executes OSC 21 requests in order and emits query replies in one OSC.
func (t *Crosswords) applyKittyColorRequests(reqs []kittyColorRequest, terminator string) {
	var replies []byte
	for _, req := range reqs {
		if req.target.palette {
			idx := int(req.target.index)
			switch req.action {
			case kittyColorSet:
				t.setColor(idx, req.color)
			case kittyColorReset:
				t.resetColor(idx)
			case kittyColorQuery:
				c := t.paletteGet(idx)
				if c == nil {
					c = t.delegate.OnColorQuery(idx)
				}
				if c != nil {
					replies = appendKittyColorReply(replies, itoaU16(uint16(idx)), *c)
				}
			}
			continue
		}
		kind := req.target.special.specialColor()
		if slot, ok := paletteSlotOfSpecialColor(kind); ok {
			switch req.action {
			case kittyColorSet:
				t.setColor(slot, req.color)
			case kittyColorReset:
				t.resetColor(slot)
			case kittyColorQuery:
				c := t.paletteGet(slot)
				if c == nil {
					c = t.delegate.OnColorQuery(slot)
				}
				if c != nil {
					replies = appendKittyColorReply(replies, req.target.special.keyName(), *c)
				}
			}
			continue
		}
		switch req.action {
		case kittyColorSet:
			t.setSpecialColor(kind, req.color)
		case kittyColorReset:
			t.resetSpecialColor(kind)
		case kittyColorQuery:
			c := t.specialColorGet(kind)
			if c == nil {
				c = t.delegate.OnSpecialColorQuery(kind)
			}
			if c != nil {
				replies = appendKittyColorReply(replies, req.target.special.keyName(), *c)
			}
		}
	}
	if len(replies) == 0 {
		return
	}
	dst := make([]byte, 0, len(replies)+len(terminator)+8)
	dst = append(dst, "\x1b]21"...)
	dst = append(dst, replies...)
	dst = append(dst, terminator...)
	t.writePTY(dst)
}
