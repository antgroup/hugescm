// glyph.go is the Glyph Protocol APC lane (rio specs/glyph-protocol.md v1.22).

package crosswords

import (
	"bytes"
	"encoding/base64"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/antgroup/hugescm/modules/graphics"
)

const (
	// glyphID = APC identifier (U+25A1 WHITE SQUARE); else unrouted.
	glyphID = "25a1"
	// glyphReplyAll is the default reply mode: success and failure both emit.
	glyphReplyAll uint8 = 1
	// glyphReplyFailures emits failure replies only.
	glyphFailures uint8 = 2
	// glyphReplyNone suppresses every reply (§6.1 fire-and-forget).
	glyphReplyNone uint8 = 0
)

// glyphReplyNone, glyphReplyAll, glyphReplyFailures alias for the old spelling.
const glyphReplyFailures = glyphFailures

var glyphFormatNames = [...]string{"glyf", "colrv0", "colrv1", "vg"}

// SetGlyphFormats overrides the s/r format set for this terminal; nil restores the registered Go formats.
func (t *Crosswords) SetGlyphFormats(formats []uint8) {
	if formats == nil {
		t.glyphFormatsOverride = nil
		return
	}
	out := make([]uint8, len(formats))
	copy(out, formats)
	t.glyphFormatsOverride = out
}

func (t *Crosswords) glyphFormats() []uint8 {
	if t.glyphFormatsOverride != nil {
		return t.glyphFormatsOverride
	}
	return graphics.SupportedGlyphFormats()
}

func (t *Crosswords) glyphFormatsList() string {
	formats := t.glyphFormats()
	var out []string
	for i, name := range glyphFormatNames {
		if slices.Contains(formats, uint8(i)) {
			out = append(out, name)
		}
	}
	return strings.Join(out, ",")
}

func (t *Crosswords) glyphFormatSupported(name string) bool {
	id := -1
	for i, n := range glyphFormatNames {
		if n == name {
			id = i
			break
		}
	}
	if id < 0 {
		return false
	}
	return slices.Contains(t.glyphFormats(), uint8(id))
}

const glyphMaxGraphemeCps = 32

// glyphMaxParams caps one APC command's parameter table against hostile key floods.
const glyphMaxParams = 64

// glyphReply frames a glyph APC reply body: ESC _ 25a1 ; <body> ESC \.
func glyphReply(body string) []byte {
	return []byte("\x1b_25a1;" + body + "\x1b\\")
}

type glyphParam struct{ key, val []byte }

func glyphTrimSpace(raw []byte) []byte {
	start, end := 0, len(raw)
	for start < end && (raw[start] == ' ' || raw[start] == '\t' || raw[start] == '\r' || raw[start] == '\n') {
		start++
	}
	for end > start && (raw[end-1] == ' ' || raw[end-1] == '\t' || raw[end-1] == '\r' || raw[end-1] == '\n') {
		end--
	}
	return raw[start:end]
}

func glyphParseParams(data []byte) []glyphParam {
	var out []glyphParam
	for part := range bytes.SplitSeq(data, []byte(";")) {
		part = glyphTrimSpace(part)
		if len(part) == 0 {
			continue
		}
		eq := bytes.IndexByte(part, '=')
		if eq < 0 {
			continue
		}
		key := glyphTrimSpace(part[:eq])
		val := glyphTrimSpace(part[eq+1:])
		found := false
		for i := range out {
			if bytes.Equal(out[i].key, key) {
				out[i].val = val
				found = true
				break
			}
		}
		if !found {
			if len(out) >= glyphMaxParams {
				continue
			}
			out = append(out, glyphParam{key: key, val: val})
		}
	}
	return out
}

func glyphParamGet(params []glyphParam, key string) ([]byte, bool) {
	for _, param := range slices.Backward(params) {
		if string(param.key) == key {
			return param.val, true
		}
	}
	return nil, false
}

func glyphParseReplyMode(params []glyphParam) uint8 {
	raw, ok := glyphParamGet(params, "reply")
	if !ok {
		return glyphReplyAll
	}
	switch string(raw) {
	case "0":
		return glyphReplyNone
	case "2":
		return glyphReplyFailures
	default:
		return glyphReplyAll
	}
}

func glyphReplySuccess(mode uint8) bool { return mode == glyphReplyAll }
func glyphReplyError(mode uint8) bool {
	return mode == glyphReplyAll || mode == glyphReplyFailures
}

// executeGlyphAPC dispatches the verb; malformed headers drop.
func (t *Crosswords) executeGlyphAPC(sub []byte) {
	verb, rest := sub, []byte(nil)
	if before, after, ok := bytes.Cut(sub, []byte{';'}); ok {
		verb, rest = before, after
	}
	verb = glyphTrimSpace(verb)
	if len(verb) != 1 {
		return
	}
	switch verb[0] {
	case 's':
		t.glyphSupport()
	case 'q':
		t.glyphQuery(rest)
	case 'r':
		t.glyphRegister(rest)
	case 'c':
		t.glyphClear(rest)
	}
}

func (t *Crosswords) glyphSupport() {
	list := t.glyphFormatsList()
	if list == "" {
		return
	}
	body := "s;fmt=" + list
	if t.glyphGraphemeProbe != nil {
		body += ";cap=grapheme"
	}
	t.writePTY(glyphReply(body))
}

// glyphParseCpStrict decodes a single hex scalar with no trimspaces; callers trim values.
func glyphParseCpStrict(raw []byte) (uint32, bool) {
	if len(raw) == 0 || len(raw) > 6 {
		return 0, false
	}
	var v uint32
	for _, b := range raw {
		var d uint32
		switch {
		case b >= '0' && b <= '9':
			d = uint32(b - '0')
		case b >= 'a' && b <= 'f':
			d = uint32(b-'a') + 10
		case b >= 'A' && b <= 'F':
			d = uint32(b-'A') + 10
		default:
			return 0, false
		}
		v = v<<4 | d
	}
	if v > 0x10FFFF || (v >= 0xD800 && v <= 0xDFFF) {
		return 0, false
	}
	return v, true
}

func (t *Crosswords) glyphWriteQueryMalformed() {
	t.writePTY(glyphReply("q;reason=malformed_query"))
}

func (t *Crosswords) glyphQuery(rest []byte) {
	params := glyphParseParams(rest)
	cpRaw, hasCp := glyphParamGet(params, "cp")
	grRaw, hasGraph := glyphParamGet(params, "grapheme")
	switch {
	case hasCp && !hasGraph:
		if bytes.ContainsRune(cpRaw, ',') {
			t.glyphWriteQueryMalformed()
			return
		}
		cp, ok := glyphParseCpStrict(cpRaw)
		if !ok {
			t.glyphWriteQueryMalformed()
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
	case hasGraph && !hasCp:
		var cps []rune
		for raw := range bytes.SplitSeq(grRaw, []byte(",")) {
			cp, ok := glyphParseCpStrict(glyphTrimSpace(raw))
			if !ok {
				t.glyphWriteQueryMalformed()
				return
			}
			if len(cps) == glyphMaxGraphemeCps {
				t.glyphWriteQueryMalformed()
				return
			}
			cps = append(cps, rune(cp))
		}
		if len(cps) == 0 {
			t.glyphWriteQueryMalformed()
			return
		}
		echo := glyphGraphemeHex(cps)
		if t.glyphGraphemeProbe == nil {
			t.writePTY(glyphReply("q;grapheme=" + echo + ";reason=unsupported"))
			return
		}
		status := t.glyphGraphemeStatus(cps)
		t.writePTY(glyphReply("q;grapheme=" + echo + ";status=" + status))
	default:
		t.glyphWriteQueryMalformed()
	}
}

func glyphGraphemeHex(cps []rune) string {
	var b []byte
	for i, c := range cps {
		if i > 0 {
			b = append(b, ',')
		}
		b = strconv.AppendUint(b, uint64(c), 16)
	}
	return string(b)
}

func (t *Crosswords) glyphRegisterFail(cp uint32, err glyphErr, reply uint8) {
	if !glyphReplyError(reply) {
		return
	}
	t.writePTY(glyphReply("r;cp=" + strconv.FormatUint(uint64(cp), 16) + ";status=1;reason=" + err.reason()))
}

func (t *Crosswords) glyphRegister(rest []byte) {
	control := rest
	payload := []byte(nil)
	if last := bytes.LastIndexByte(rest, ';'); last >= 0 {
		control, payload = rest[:last], rest[last+1:]
	}
	params := glyphParseParams(control)
	reply := glyphParseReplyMode(params)

	cpRaw, ok := glyphParamGet(params, "cp")
	if !ok || bytes.ContainsRune(cpRaw, ',') {
		return
	}
	cp, ok := glyphParseCpStrict(cpRaw)
	if !ok {
		return
	}
	if !glyphInBlock(cp) {
		t.glyphRegisterFail(cp, glyphErrOutOfNamespace, reply)
		return
	}

	fmtName := "glyf"
	if raw, ok := glyphParamGet(params, "fmt"); ok {
		fmtName = string(raw)
	}
	if !t.glyphFormatSupported(fmtName) {
		t.glyphRegisterFail(cp, glyphErrUnsupportedFormat, reply)
		return
	}

	width := uint8(1)
	if raw, ok := glyphParamGet(params, "width"); ok {
		switch string(raw) {
		case "1":
			width = 1
		case "2":
			width = 2
		default:
			t.glyphRegisterFail(cp, glyphErrMalformed, reply)
			return
		}
	}

	if fmtName == "vg" {
		entry, ok := t.glyphBuildVectorEntry(params, payload, width)
		if !ok {
			t.glyphRegisterFail(cp, entry.err, reply)
			return
		}
		if err := t.glossary.register(cp, entry.entry); err != glyphErrNone {
			t.glyphRegisterFail(cp, err, reply)
			return
		}
		t.markFullyDamaged()
		if glyphReplySuccess(reply) {
			t.writePTY(glyphReply("r;cp=" + strconv.FormatUint(uint64(cp), 16) + ";status=0"))
		}
		return
	}

	entry, err := parseGlyphFont(params, payload, fmtName, width)
	if err != glyphErrNone {
		t.glyphRegisterFail(cp, err, reply)
		return
	}
	if err := t.glossary.register(cp, entry); err != glyphErrNone {
		t.glyphRegisterFail(cp, err, reply)
		return
	}
	t.markFullyDamaged()
	if glyphReplySuccess(reply) {
		t.writePTY(glyphReply("r;cp=" + strconv.FormatUint(uint64(cp), 16) + ";status=0"))
	}
}

type glyphVectorBuild struct {
	entry glyphEntry
	err   glyphErr
}

func (t *Crosswords) glyphBuildVectorEntry(params []glyphParam, payload []byte, width uint8) (glyphVectorBuild, bool) {
	var out glyphVectorBuild
	fit := uint8(glyphSizeContain)
	if raw, ok := glyphParamGet(params, "fit"); ok {
		switch string(raw) {
		case "contain":
			fit = uint8(glyphSizeContain)
		case "cover":
			fit = uint8(glyphSizeCover)
		case "stretch":
			fit = uint8(glyphSizeStretch)
		default:
			out.err = glyphErrMalformed
			return out, false
		}
	}
	alignH, alignV := uint8(glyphAlignCenterH), uint8(glyphAlignCenterV)
	if raw, ok := glyphParamGet(params, "align"); ok {
		parts := bytes.Split(raw, []byte(","))
		if len(parts) != 2 {
			out.err = glyphErrMalformed
			return out, false
		}
		hRaw := gvTrim(parts[0])
		vRaw := gvTrim(parts[1])
		switch string(hRaw) {
		case "start":
			alignH = uint8(glyphAlignStartH)
		case "center":
			alignH = uint8(glyphAlignCenterH)
		case "end":
			alignH = uint8(glyphAlignEndH)
		default:
			out.err = glyphErrMalformed
			return out, false
		}
		switch string(vRaw) {
		case "start":
			alignV = uint8(glyphAlignEndV) // SVG y-down start = top; Y-up End
		case "center":
			alignV = uint8(glyphAlignCenterV)
		case "end":
			alignV = uint8(glyphAlignStartV)
		default:
			out.err = glyphErrMalformed
			return out, false
		}
	}
	vbRaw, ok := glyphParamGet(params, "vb")
	if !ok {
		out.err = glyphErrMalformed
		return out, false
	}
	vb, ok := parseGVViewBox(vbRaw)
	if !ok {
		out.err = glyphErrMalformed
		return out, false
	}
	if len(bytes.Trim(payload, " ")) > glyphMaxPayloadBytes {
		out.err = glyphErrPayloadTooLarge
		return out, false
	}
	vec, err := parseGlyphVector(bytes.Trim(payload, " "), vb, fit)
	if err != nil {
		if errors.Is(err, errGVTooLarge) {
			out.err = glyphErrOutlineTooLarge
		} else {
			out.err = glyphErrMalformed
		}
		return out, false
	}
	vec.Fit, vec.AlignH, vec.AlignV = fit, alignH, alignV
	out.entry = glyphEntry{fmt: glyphFmtVG, vg: vec, upm: 1000, width: width, size: glyphSizeMode(fit), alignH: glyphAlignH(alignH), alignV: glyphAlignV(alignV)}
	return out, true
}

func glyphParseDecU16(raw []byte) (uint32, bool) {
	raw = glyphTrimSpace(raw)
	if len(raw) == 0 {
		return 0, false
	}
	var v uint64
	for _, b := range raw {
		if b < '0' || b > '9' {
			return 0, false
		}
		v = v*10 + uint64(b-'0')
		if v > 0xffff {
			return 0, false
		}
	}
	return uint32(v), true
}

func glyphParseDecI16(raw []byte) (int32, bool) {
	raw = glyphTrimSpace(raw)
	neg := false
	if len(raw) > 0 && raw[0] == '-' {
		neg = true
		raw = raw[1:]
	}
	v, ok := glyphParseDecU16(raw)
	if !ok {
		return 0, false
	}
	if neg {
		if v > 1<<15 {
			return 0, false
		}
		return -int32(v), true
	}
	if v >= 1<<15 {
		return 0, false
	}
	return int32(v), true
}

func parseGlyphFont(params []glyphParam, payload []byte, fmtName string, width uint8) (glyphEntry, glyphErr) {
	var e glyphEntry
	upm := uint32(1000)
	if raw, ok := glyphParamGet(params, "upm"); ok {
		v, valid := glyphParseDecU16(raw)
		if !valid {
			return e, glyphErrMalformed
		}
		upm = v
	}
	if upm == 0 {
		return e, glyphErrMalformed
	}
	e.upm = upm

	declared := false
	aw := upm
	if raw, ok := glyphParamGet(params, "aw"); ok {
		v, valid := glyphParseDecU16(raw)
		if !valid || v == 0 {
			return e, glyphErrMalformed
		}
		aw = v
		declared = true
	}
	lh := upm
	if raw, ok := glyphParamGet(params, "lh"); ok {
		v, valid := glyphParseDecU16(raw)
		if !valid || v == 0 {
			return e, glyphErrMalformed
		}
		lh = v
		declared = true
	}
	var ymin int32
	if raw, ok := glyphParamGet(params, "ymin"); ok {
		v, valid := glyphParseDecI16(raw)
		if !valid {
			return e, glyphErrMalformed
		}
		ymin = v
		declared = true
	}
	e.aw, e.lh, e.ymin, e.extentDeclared = aw, lh, ymin, declared
	e.width = width
	e.size = glyphSizeContain
	if raw, ok := glyphParamGet(params, "size"); ok {
		switch string(raw) {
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
	}
	e.alignH, e.alignV = glyphAlignCenterH, glyphAlignCenterV
	if raw, ok := glyphParamGet(params, "align"); ok {
		h, v, valid := glyphParseAlign(raw)
		if !valid {
			return e, glyphErrMalformed
		}
		e.alignH, e.alignV = h, v
	}
	if raw, ok := glyphParamGet(params, "pad"); ok {
		p, valid := glyphParsePad(raw)
		if !valid {
			return e, glyphErrMalformed
		}
		e.pad = p
	}

	payload = glyphTrimSpace(payload)
	encodedCap := (glyphMaxPayloadBytes + 2) / 3 * 4
	if len(payload) > encodedCap {
		return e, glyphErrPayloadTooLarge
	}
	rawBytes := make([]byte, base64.StdEncoding.DecodedLen(len(payload)))
	n, err := base64.StdEncoding.Decode(rawBytes, payload)
	if err != nil {
		return e, glyphErrMalformed
	}
	raw := rawBytes[:n]
	if len(raw) > glyphMaxPayloadBytes {
		return e, glyphErrPayloadTooLarge
	}
	if len(raw) == 0 {
		return e, glyphErrMalformed
	}
	switch fmtName {
	case "colrv0", "colrv1":
		colrv1 := fmtName == "colrv1"
		container, terr := decodeColrv0Container(raw, colrv1)
		if terr != glyphErrNone {
			return e, terr
		}
		if colrv1 {
			if terr := validateColrv1Header(container.colr); terr != glyphErrNone {
				return e, terr
			}
			e.fmt = glyphFmtColrv1
		} else {
			e.fmt = glyphFmtColrv0
		}
		e.colrv0 = container
		return e, glyphErrNone
	default:
		if err := auditGlyfRecord(raw); err != glyphErrNone {
			return e, err
		}
		e.fmt = glyphFmtGlyf
		e.record = raw
		return e, glyphErrNone
	}
}

func (t *Crosswords) glyphClear(rest []byte) {
	params := glyphParseParams(rest)
	reply := glyphParseReplyMode(params)
	cpRaw, hasCp := glyphParamGet(params, "cp")
	if hasCp {
		if bytes.ContainsRune(cpRaw, ',') {
			return
		}
		cp, ok := glyphParseCpStrict(cpRaw)
		if !ok {
			return
		}
		if !glyphInBlock(cp) {
			if glyphReplyError(reply) {
				t.writePTY(glyphReply("c;cp=" + strconv.FormatUint(uint64(cp), 16) + ";status=1;reason=out_of_namespace"))
			}
			return
		}
		if err := t.glossary.delete(cp); err != glyphErrNone {
			if glyphReplyError(reply) {
				t.writePTY(glyphReply("c;cp=" + strconv.FormatUint(uint64(cp), 16) + ";status=1;reason=" + err.reason()))
			}
			return
		}
		t.markFullyDamaged()
		if glyphReplySuccess(reply) {
			t.writePTY(glyphReply("c;cp=" + strconv.FormatUint(uint64(cp), 16) + ";status=0"))
		}
		return
	}
	t.glossary.clear()
	t.markFullyDamaged()
	if glyphReplySuccess(reply) {
		t.writePTY(glyphReply("c;status=0"))
	}
}

// SetGlyphSystemProbe installs the q system probe; nil = glossary-only.
func (t *Crosswords) SetGlyphSystemProbe(f func(rune) bool) { t.glyphSystemProbe = f }

// SetGlyphGraphemeProbe installs the q;grapheme= system probe; nil omits cap=grapheme and answers unsupported.
func (t *Crosswords) SetGlyphGraphemeProbe(f func([]rune) bool) { t.glyphGraphemeProbe = f }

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

// glyphParseCp reads a hex u21 codepoint; surrogates pass like ghostty (legacy helper).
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

// glyphParseAlign reads h,v; a third comma segment rejects.
func glyphParseAlign(val []byte) (glyphAlignH, glyphAlignV, bool) {
	parts := bytes.Split(val, []byte(","))
	if len(parts) != 2 {
		return 0, 0, false
	}
	h, v := gvTrim(parts[0]), gvTrim(parts[1])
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

func glyphParsePad(val []byte) (glyphPad, bool) {
	parts := bytes.Split(val, []byte(","))
	if len(parts) != 4 {
		return glyphPad{}, false
	}
	var f [4]float64
	for i, part := range parts {
		v, err := strconv.ParseFloat(string(gvTrim(part)), 64)
		if err != nil || v < 0 || v > 1 {
			return glyphPad{}, false
		}
		f[i] = v
	}
	if f[3]+f[1] >= 1 || f[0]+f[2] >= 1 {
		return glyphPad{}, true
	}
	return glyphPad{top: f[0], right: f[1], bottom: f[2], left: f[3]}, true
}
