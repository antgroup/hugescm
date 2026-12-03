// glyph.go is the Glyph Protocol APC lane (rio specs/glyph-protocol.md).
package crosswords

import (
	"bytes"
	"encoding/base64"
	"strconv"
)

const (
	// glyphID = APC identifier (U+25A1 WHITE SQUARE); else unrouted.
	glyphID = "25a1"
	// glyphReplyAll is the default reply mode: success and failure both emit.
	glyphReplyAll uint8 = 1
	// glyphReplyFailures emits failure replies only.
	glyphReplyFailures uint8 = 2
	// glyphReplyNone suppresses every register reply (§6.1 fire-and-forget).
	glyphReplyNone uint8 = 0
)

// glyphSupportReply: the s answer, glyf + colrv0 + colrv1 (§3.3).
var glyphSupportReply = []byte("\x1b_25a1;s;fmt=glyf,colrv0,colrv1\x1b\\")

// glyphReply frames a glyph APC reply body: ESC _ 25a1 ; <body> ESC \.
func glyphReply(body string) []byte {
	return []byte("\x1b_25a1;" + body + "\x1b\\")
}

// executeGlyphAPC dispatches the verb; malformed headers drop.
func (t *Crosswords) executeGlyphAPC(sub []byte) {
	sub = normalizeGlyphVerb(sub)
	if len(sub) < 2 || sub[1] != ';' {
		return
	}
	switch sub[0] {
	case 's':
		t.writePTY(glyphSupportReply)
	case 'q':
		t.replyGlyphQuery(sub)
	case 'r':
		t.replyGlyphRegister(sub)
	case 'c':
		t.replyGlyphClear(sub)
	}
}

// normalizeGlyphVerb pads a bare verb (s) into the s; form.
func normalizeGlyphVerb(sub []byte) []byte {
	if len(sub) == 1 {
		return []byte{sub[0], ';'}
	}
	return sub
}

// replyGlyphQuery answers the sec 5.2 coverage list; bad cp silent.
func (t *Crosswords) replyGlyphQuery(sub []byte) {
	val, ok := glyphOption(sub[2:], "cp")
	if !ok {
		return
	}
	cp, ok := glyphParseCp(val)
	if !ok {
		return
	}
	status := ""
	if t.glyphSystemProbe != nil && t.glyphSystemProbe(rune(cp)) {
		status = "system"
	}
	if t.glossary.contains(cp) {
		if status != "" {
			status += ","
		}
		status += "glossary"
	}
	t.writePTY(glyphReply("q;cp=" + strconv.FormatUint(uint64(cp), 16) + ";status=" + status))
}

// SetGlyphSystemProbe installs the q system probe; nil = glossary-only.
func (t *Crosswords) SetGlyphSystemProbe(f func(rune) bool) { t.glyphSystemProbe = f }

// replyGlyphRegister parses, audits, stores, then replies.
func (t *Crosswords) replyGlyphRegister(sub []byte) {
	last := bytes.LastIndexByte(sub, ';')
	if last <= 1 {
		return // register needs an option segment pre-payload; silent drop
	}
	region := sub[2:last]
	reply := glyphReplyAll
	if val, ok := glyphOption(region, "reply"); ok {
		if mode, valid := glyphParseReply(val); valid {
			reply = mode
		}
	}
	// cp parses before payload validation; PUA check is last, in register.
	cp, cpOk := glyphParseCpFrom(region)
	var err glyphErr
	var entry glyphEntry
	if cpOk {
		entry, err = parseGlyphEntry(region, sub)
		if err == glyphErrNone {
			err = t.glossary.register(cp, entry)
			if err == glyphErrNone {
				t.markFullyDamaged()
			}
		}
	} else {
		err = glyphErrMalformed
	}
	// The cp echo falls to 0 when the option never parsed (orelse 0).
	cpEcho := uint32(0)
	if cpOk {
		cpEcho = cp
	}
	if reply == glyphReplyNone || (err == glyphErrNone && reply == glyphReplyFailures) {
		return
	}
	body := "r;cp=" + strconv.FormatUint(uint64(cpEcho), 16) + ";status="
	if err != glyphErrNone {
		body += "1;reason=" + err.reason()
	} else {
		body += "0"
	}
	t.writePTY(glyphReply(body))
}

// replyGlyphClear drops one slot or all and always acks (sec 7.2).
func (t *Crosswords) replyGlyphClear(sub []byte) {
	val, hasCp := glyphOption(sub[2:], "cp")
	if !hasCp {
		t.glossary.clear()
		t.markFullyDamaged()
		t.writePTY(glyphReply("c;status=0"))
		return
	}
	cp, ok := glyphParseCp(val)
	if !ok {
		t.writePTY(glyphReply("c;status=1;reason=malformed_payload"))
		return
	}
	err := t.glossary.delete(cp)
	if err == glyphErrNone {
		t.markFullyDamaged()
		t.writePTY(glyphReply("c;status=0"))
		return
	}
	t.writePTY(glyphReply("c;status=1;reason=" + err.reason()))
}

// parseGlyphEntry builds the entry in ghostty's validation order.
func parseGlyphEntry(region, sub []byte) (glyphEntry, glyphErr) {
	var e glyphEntry
	fmtVal := "glyf"
	if val, ok := glyphOption(region, "fmt"); ok {
		switch string(val) {
		case "glyf":
		case "colrv0":
			fmtVal = "colrv0"
		case "colrv1":
			fmtVal = "colrv1"
		default:
			// Unknown format names reject (§3.3 parser-level malformed).
			return e, glyphErrMalformed
		}
	}
	if val, ok := glyphOption(region, "upm"); ok {
		v, valid := glyphParseU32(val)
		if !valid {
			return e, glyphErrMalformed
		}
		e.upm = v
	} else {
		e.upm = 1000
	}
	if val, ok := glyphOption(region, "aw"); ok {
		v, valid := glyphParseU32(val)
		if !valid {
			return e, glyphErrMalformed
		}
		e.aw = v
		e.extentDeclared = true
	} else {
		e.aw = e.upm
	}
	if val, ok := glyphOption(region, "lh"); ok {
		v, valid := glyphParseU32(val)
		if !valid {
			return e, glyphErrMalformed
		}
		e.lh = v
		e.extentDeclared = true
	} else {
		e.lh = e.upm
	}
	if val, ok := glyphOption(region, "ymin"); ok {
		v, valid := glyphParseI32(val)
		if !valid {
			return e, glyphErrMalformed
		}
		e.ymin = v
		e.extentDeclared = true
	}
	if e.upm == 0 || e.aw == 0 || e.lh == 0 {
		return e, glyphErrMalformed
	}
	e.width = 1
	if val, ok := glyphOption(region, "width"); ok {
		switch {
		case len(val) == 1 && val[0] == '1':
			e.width = 1
		case len(val) == 1 && val[0] == '2':
			e.width = 2
		default:
			return e, glyphErrMalformed
		}
	}
	if val, ok := glyphOption(region, "size"); ok {
		switch string(val) {
		case "contain":
			e.size = glyphSizeContain
		case "height":
			e.size = glyphSizeHeight
		case "advance":
			e.size = glyphSizeAdvance
		case "cover":
			e.size = glyphSizeCover
		case "stretch":
			e.size = glyphSizeStretch
		default:
			return e, glyphErrMalformed
		}
	} // absent size stays contain (v1.12 default)
	e.alignH, e.alignV = glyphAlignCenterH, glyphAlignCenterV
	if val, ok := glyphOption(region, "align"); ok {
		h, v, valid := glyphParseAlign(val)
		if !valid {
			return e, glyphErrMalformed
		}
		e.alignH, e.alignV = h, v
	}
	if val, ok := glyphOption(region, "pad"); ok {
		p, valid := glyphParsePad(val)
		if !valid {
			return e, glyphErrMalformed
		}
		e.pad = p
	}
	if fmtVal == "colrv0" || fmtVal == "colrv1" {
		rec, err := decodeGlyphWirePayload(sub)
		if err != glyphErrNone {
			return e, err
		}
		container, terr := decodeColrv0Container(rec, fmtVal == "colrv1")
		if terr != glyphErrNone {
			return e, terr
		}
		if fmtVal == "colrv1" {
			if terr := validateColrv1Header(container.colr); terr != glyphErrNone {
				return e, terr
			}
		}
		if fmtVal == "colrv0" {
			e.fmt = glyphFmtColrv0
		} else {
			e.fmt = glyphFmtColrv1
		}
		e.colrv0 = container
		return e, glyphErrNone // no mono record; placement uses base outline
	}
	rec, err := decodeGlyfPayload(sub)
	if err != glyphErrNone {
		return e, err
	}
	e.record = rec
	return e, glyphErrNone
}

// decodeGlyphWirePayload base64-decodes the payload under the sec 6.2 cap.
func decodeGlyphWirePayload(sub []byte) ([]byte, glyphErr) {
	last := bytes.LastIndexByte(sub, ';')
	payload := sub[last+1:]
	if base64.StdEncoding.DecodedLen(len(payload)) > glyphMaxPayloadBytes {
		return nil, glyphErrPayloadTooLarge
	}
	out := make([]byte, base64.StdEncoding.DecodedLen(len(payload)))
	n, err := base64.StdEncoding.Decode(out, payload)
	if err != nil {
		return nil, glyphErrMalformed
	}
	return out[:n], glyphErrNone
}

// decodeGlyfPayload: mono wrapper, cap-gated decode + sec 8.2 audit.
func decodeGlyfPayload(sub []byte) ([]byte, glyphErr) {
	rec, err := decodeGlyphWirePayload(sub)
	if err != glyphErrNone {
		return nil, err
	}
	if err := auditGlyfRecord(rec); err != glyphErrNone {
		return nil, err
	}
	return rec, glyphErrNone
}

// glyphOption: last key=value value; callers pass sub[2:last].
func glyphOption(region []byte, key string) ([]byte, bool) {
	rest := region
	var val []byte
	found := false
	for len(rest) > 0 {
		end := bytes.IndexByte(rest, ';')
		if end < 0 {
			end = len(rest)
		}
		seg := rest[:end]
		if eq := bytes.IndexByte(seg, '='); eq >= 0 && string(seg[:eq]) == key {
			val, found = seg[eq+1:], true
		}
		if end == len(rest) {
			break
		}
		rest = rest[end+1:]
	}
	return val, found
}

// glyphParseCpFrom parses cp; failure echoes cp=0 as malformed.
func glyphParseCpFrom(region []byte) (uint32, bool) {
	val, ok := glyphOption(region, "cp")
	if !ok {
		return 0, false
	}
	return glyphParseCp(val)
}

// glyphParseUint parses val strictly, like stdlib ParseUint.
func glyphParseUint(val []byte, radix int, bits uint) (uint64, bool) {
	if len(val) == 0 {
		return 0, false
	}
	maxv := uint64(1)<<bits - 1
	if uint64(radix) < 2 {
		return 0, false
	}
	var v uint64
	for _, c := range val {
		var d uint64
		switch {
		case c >= '0' && c <= '9':
			d = uint64(c - '0')
		case c >= 'a' && c <= 'f' && radix == 16:
			d = uint64(c-'a') + 10
		case c >= 'A' && c <= 'F' && radix == 16:
			d = uint64(c-'A') + 10
		default:
			return 0, false
		}
		if v > (maxv-d)/uint64(radix) {
			return 0, false
		}
		v = v*uint64(radix) + d
	}
	return v, true
}

// glyphParseCp reads a hex u21 codepoint; surrogates pass like ghostty.
func glyphParseCp(val []byte) (uint32, bool) {
	v, ok := glyphParseUint(val, 16, 21)
	if !ok {
		return 0, false
	}
	return uint32(v), true
}

// glyphParseU32 reads decimal u32; leading '+' ok like zig parseInt.
func glyphParseU32(val []byte) (uint32, bool) {
	if len(val) > 0 && val[0] == '+' {
		val = val[1:]
	}
	v, ok := glyphParseUint(val, 10, 32)
	if !ok {
		return 0, false
	}
	return uint32(v), true
}

// glyphParseI32 reads decimal i32; one leading '+' drops, one sign.
func glyphParseI32(val []byte) (int32, bool) {
	if len(val) > 0 && val[0] == '+' {
		val = val[1:]
	}
	neg := false
	if len(val) > 0 && (val[0] == '-' || val[0] == '+') {
		neg = val[0] == '-'
		val = val[1:]
	}
	v, ok := glyphParseUint(val, 10, 32)
	if !ok {
		return 0, false
	}
	// Range window [-2147483648, 2147483647]: the sign-fold rejects early.
	if neg {
		if v == 1<<31 {
			return -2147483648, true
		}
		if v < 1<<31 {
			return -int32(v), true
		}
		return 0, false
	}
	if v < 1<<31 {
		return int32(v), true
	}
	return 0, false
}

// glyphParseReply: reply modes 0/1/2; unknown falls back to reply=1.
func glyphParseReply(val []byte) (uint8, bool) {
	if len(val) != 1 {
		return glyphReplyAll, false
	}
	switch val[0] {
	case '0':
		return glyphReplyNone, true
	case '1':
		return glyphReplyAll, true
	case '2':
		return glyphReplyFailures, true
	}
	return glyphReplyAll, false
}

// glyphParseAlign reads h,v; a third comma segment rejects.
func glyphParseAlign(val []byte) (glyphAlignH, glyphAlignV, bool) {
	h, rest, ok := bytes.Cut(val, []byte(","))
	if !ok {
		return 0, 0, false
	}
	v, tail, hasThird := bytes.Cut(rest, []byte(","))
	if hasThird {
		return 0, 0, false
	}
	_ = tail
	var ah glyphAlignH
	switch string(h) {
	case "start":
		ah = glyphAlignStartH
	case "center":
		ah = glyphAlignCenterH
	case "end":
		ah = glyphAlignEndH
	default:
		return 0, 0, false
	}
	var av glyphAlignV
	switch string(v) {
	case "start":
		av = glyphAlignStartV
	case "center":
		av = glyphAlignCenterV
	case "end":
		av = glyphAlignEndV
	case "baseline":
		av = glyphAlignBaselineV
	default:
		return 0, 0, false
	}
	return ah, av, true
}

// glyphParsePad: top,right,bottom,left in [0,1]; degenerates reset.
func glyphParsePad(val []byte) (glyphPad, bool) {
	parts := bytes.Split(val, []byte(","))
	if len(parts) != 4 {
		return glyphPad{}, false
	}
	var f [4]float64
	for i, part := range parts {
		v, ok := glyphParseFraction(part)
		if !ok {
			return glyphPad{}, false
		}
		f[i] = v
	}
	if f[3]+f[1] >= 1 || f[0]+f[2] >= 1 {
		return glyphPad{}, true
	}
	return glyphPad{top: f[0], right: f[1], bottom: f[2], left: f[3]}, true
}

// glyphParseFraction: restricted [0,1] decimal reader, no exponent.
func glyphParseFraction(val []byte) (float64, bool) {
	v := val
	neg := false
	if len(v) > 0 && (v[0] == '+' || v[0] == '-') {
		neg = v[0] == '-'
		v = v[1:]
	}
	var intPart float64
	i := 0
	sawDigit := false
	for i < len(v) && v[i] != '.' {
		d := v[i]
		if d < '0' || d > '9' {
			return 0, false
		}
		intPart = intPart*10 + float64(d-'0')
		sawDigit = true
		i++
	}
	var frac uint64
	var scale uint64 = 1
	if i < len(v) {
		i++ // point itself; trailing digits optional per ghostty ("1." valid)
		for i < len(v) {
			d := v[i]
			if d < '0' || d > '9' {
				return 0, false
			}
			// only the first 15 fractional digits accumulate, rest validate.
			if scale < 1_000_000_000_000_000 {
				frac = frac*10 + uint64(d-'0')
				scale *= 10
			}
			i++
		}
	}
	if !sawDigit {
		return 0, false
	}
	f := intPart + float64(frac)/float64(scale)
	if neg {
		f = -f
	}
	if f < 0 || f > 1 {
		return 0, false
	}
	return f, true
}
