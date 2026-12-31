// glyph_store.go: per-session Glyph Protocol storage (rio spec).

package crosswords

import (
	"encoding/binary"

	"github.com/antgroup/hugescm/modules/graphics"
)

const (
	// glyphMaxEntries is the §4 capacity: one codepoint = one slot.
	glyphMaxEntries = 1024
	// glyphPointCost is the sec 8.2 per-point accounting unit.
	glyphPointCost = 12
)

var (
	// glyphMaxPayloadBytes: sec 6.1 post-decode wire cap (v1.16 32 KiB); var for tests.
	glyphMaxPayloadBytes = 32 * 1024
	// glyphMaxOutlineBytes: sec 8.2 decoded-outline budget (12B/point).
	glyphMaxOutlineBytes = 64 * 1024
)

// glyphErr is the §6.2 reason table for the register/clear reply machine.
type glyphErr uint8

const (
	glyphErrNone              glyphErr = iota
	glyphErrOutOfNamespace             // cp outside the registration block
	glyphErrComposite                  // record carries composite glyphs
	glyphErrHinting                    // record carries hinting instructions
	glyphErrMalformed                  // payload or sizing param failed parse
	glyphErrPayloadTooLarge            // payload exceeds 32 KiB
	glyphErrOutlineTooLarge            // decoded outline exceeds the §8.2 budget
	glyphErrUnsupportedFormat          // fmt not listed in s
)

// reason returns the wire-format reason name for the register/clear reply.
func (e glyphErr) reason() string {
	switch e {
	case glyphErrOutOfNamespace:
		return "out_of_namespace"
	case glyphErrComposite:
		return "composite_unsupported"
	case glyphErrHinting:
		return "hinting_unsupported"
	case glyphErrPayloadTooLarge:
		return "payload_too_large"
	case glyphErrOutlineTooLarge:
		return "outline_too_large"
	case glyphErrUnsupportedFormat:
		return "unsupported_format"
	default:
		return "malformed_payload"
	}
}

// glyphSizeMode is the §8.5.3 scale policy; contain is the default.
type glyphSizeMode uint8

const (
	glyphSizeContain glyphSizeMode = iota
	glyphSizeHeight
	glyphSizeAdvance
	glyphSizeCover
	glyphSizeStretch
)

// glyphAlignH is the §8.5.4 horizontal alignment within the render span.
type glyphAlignH uint8

const (
	glyphAlignCenterH glyphAlignH = iota
	glyphAlignStartH
	glyphAlignEndH
)

// glyphAlignV: §8.5.4 vertical align; baseline pins y=0 on text line.
type glyphAlignV uint8

const (
	glyphAlignCenterV glyphAlignV = iota
	glyphAlignStartV
	glyphAlignEndV
	glyphAlignBaselineV
)

// glyphPad is the §8.5.2 fractional inset from the render span edges.
type glyphPad struct {
	top, right, bottom, left float64
}

// glyphEntry: one registration; rasterization defers to paint.
type glyphEntry struct {
	fmt    uint8  // payload fmt: glyphFmtGlyf/Colrv0/Colrv1/VG
	record []byte // glyf simple record as sent; nil for color formats
	// colrv0 carries the sec 8.6/8.7 container; Fmt names the version.
	colrv0 glyphColrv0
	// vg carries the parsed fmt=vg payload (fmt=glyphFmtVG).
	vg     *GlyphVector
	upm    uint32 // coordinate space units per em
	aw     uint32 // authored advance width in upm units
	lh     uint32 // authored line height in upm units
	ymin   int32  // authored extent bottom in upm units
	width  uint8  // span in cells 1 or 2 (§6.1); logical stays wcwidth
	size   glyphSizeMode
	alignH glyphAlignH
	alignV glyphAlignV
	pad    glyphPad
	// extentDeclared marks any of aw/lh/ymin sent (sec 8.5.1).
	extentDeclared bool
}

// glyphGlossary: one session's registrations; version drives refresh.
type glyphGlossary struct {
	entries map[uint32]glyphEntry
	order   []uint32 // insertion order, oldest first — the eviction frontier
	version uint64
}

// register validates the registration block and stores; one block cp is one slot, no eviction.
func (g *glyphGlossary) register(cp uint32, entry glyphEntry) glyphErr {
	if !glyphInBlock(cp) {
		return glyphErrOutOfNamespace
	}
	if g.entries == nil {
		g.entries = make(map[uint32]glyphEntry)
	}
	if _, exists := g.entries[cp]; !exists {
		g.order = append(g.order, cp)
	}
	g.entries[cp] = entry
	g.version++
	return glyphErrNone
}

// delete drops one slot; absent cp is a no-op.
func (g *glyphGlossary) delete(cp uint32) glyphErr {
	if !glyphInBlock(cp) {
		return glyphErrOutOfNamespace
	}
	if _, exists := g.entries[cp]; exists {
		delete(g.entries, cp)
		g.orderRemove(cp)
		g.version++
	}
	return glyphErrNone
}

// clear drops every slot in the session.
func (g *glyphGlossary) clear() {
	if len(g.entries) == 0 {
		return
	}
	g.entries = nil
	g.order = nil
	g.version++
}

// contains reports a live registration for the codepoint.
func (g *glyphGlossary) contains(cp uint32) bool {
	_, ok := g.entries[cp]
	return ok
}

// orderRemove peels one cp off the FIFO slice; N <= 1024 is cheap.
func (g *glyphGlossary) orderRemove(cp uint32) {
	for i, o := range g.order {
		if o == cp {
			g.order = append(g.order[:i], g.order[i+1:]...)
			return
		}
	}
}

// glyphInBlock reports membership in the registration block U+100000..U+1003FF (sec 4).
func glyphInBlock(cp uint32) bool {
	return cp >= 0x100000 && cp <= 0x1003FF
}

// auditGlyfRecord enforces the sec 8.2 glyph subset on the record.
func auditGlyfRecord(rec []byte) glyphErr {
	if len(rec) < 10 {
		return glyphErrMalformed
	}
	if n := int16(binary.BigEndian.Uint16(rec[0:2])); n < 0 {
		return glyphErrComposite
	}
	nContours := int(binary.BigEndian.Uint16(rec[0:2]))
	if nContours == 0 && len(rec) < 12 {
		return glyphErrNone
	}
	endPts := 10 + 2*nContours
	if len(rec) < endPts+2 {
		return glyphErrMalformed
	}
	last := -1
	for i := range nContours {
		end := int(binary.BigEndian.Uint16(rec[10+2*i:]))
		if end <= last {
			return glyphErrMalformed
		}
		last = end
	}
	if instructions := binary.BigEndian.Uint16(rec[endPts:]); instructions != 0 {
		return glyphErrHinting
	}
	if (last+1)*glyphPointCost > glyphMaxOutlineBytes {
		return glyphErrOutlineTooLarge
	}
	return glyphErrNone
}

// GlyphRegistration/GlyphColrv0Payload are aliases for the shared modules/graphics contract.
type (
	GlyphColrv0Payload = graphics.GlyphColrv0Payload
	GlyphRegistration  = graphics.GlyphRegistration
)

// Fmt kinds exported via GlyphRegistration.Fmt; explicit values.
const (
	GlyphFmtGlyf   = graphics.GlyphFormatGlyf
	GlyphFmtColrv0 = graphics.GlyphFormatColrv0
	GlyphFmtColrv1 = graphics.GlyphFormatColrv1
	GlyphFmtVG     = graphics.GlyphFormatVG
)

// GlossaryVersion: the mutation count; renderer refreshes on change.
func (t *Crosswords) GlossaryVersion() uint64 { return t.glossary.version }

// ReadGlossary copies the slice out; Record/Colrv0 alias immutable vt storage.
func (t *Crosswords) ReadGlossary() []GlyphRegistration {
	if len(t.glossary.order) == 0 {
		return nil
	}
	out := make([]GlyphRegistration, 0, len(t.glossary.order))
	for _, cp := range t.glossary.order {
		e := t.glossary.entries[cp]
		reg := GlyphRegistration{
			CP:             rune(cp),
			Record:         e.record,
			Fmt:            e.fmt,
			UPM:            e.upm,
			AW:             e.aw,
			LH:             e.lh,
			YMin:           e.ymin,
			Width:          int(e.width),
			Size:           uint8(e.size),
			AlignH:         uint8(e.alignH),
			AlignV:         uint8(e.alignV),
			Pad:            [4]float64{e.pad.top, e.pad.right, e.pad.bottom, e.pad.left},
			ExtentDeclared: e.extentDeclared,
		}
		if e.fmt == glyphFmtColrv0 || e.fmt == glyphFmtColrv1 {
			reg.Colrv0 = &GlyphColrv0Payload{Outlines: e.colrv0.outlines, Colr: e.colrv0.colr, Cpal: e.colrv0.cpal}
		}
		if e.fmt == glyphFmtVG {
			reg.VG = e.vg
		}
		out = append(out, reg)
	}
	return out
}
