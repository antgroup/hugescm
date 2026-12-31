// glyph_colrv0.go is the fmt=colrv0 payload lane (rio specs/glyph-protocol.md §8.6) and the fmt=colrv1 sibling (§8.7, byte-identical container + the 34-byte v1 header bound check, deep paint-graph checks deferred to render time): the length-prefixed container (outline array + OpenType COLR + CPAL) unwraps and validates at register time — every carried outline re-runs the §8.2 audit, the outline budget sums per registration, and the table structure is checked (spec SHOULD) so a broken table never reaches the rasterizer.

package crosswords

import (
	"encoding/binary"
)

// glyphColrv0MaxGlyphs is the §8.6 container outline cap (one codepoint = one glossary slot regardless of how many outlines ride inside).
const glyphColrv0MaxGlyphs = 1024

// glyphColrv0 is one color registration (fmt=colrv0 or the byte-identical fmt=colrv1 container, §8.6/§8.7): the outline records (glyph ids 0..n-1 index this array) plus the raw COLR and CPAL tables. Slices alias the decoded container; vt swaps entries wholesale, never mutates in place.
type glyphColrv0 struct {
	outlines [][]byte
	colr     []byte
	cpal     []byte
}

// fmt kinds carried by glyphEntry.fmt / GlyphRegistration.Fmt (values spelled out: an implicit repeat inherits the previous line's EXPRESSION 0, not an increment — the unmarked block read mono AND colrv0 both as glyf, flipping the renderer's lane split and faking G1 green; colrv1 joins the same spelled-out rule).
const (
	glyphFmtGlyf   uint8 = 0
	glyphFmtColrv0 uint8 = 1
	glyphFmtColrv1 uint8 = 2
	glyphFmtVG     uint8 = 3
)

// decodeColrv0Container unwraps the §8.6/§8.7 layout — n_glyphs, then glyph records, then COLR (non-empty), then CPAL (may be empty for fg-only layers) — with zero trailing tolerance. The fmt=colrv1 sibling skips the v0 table validation (its gate is validateColrv1Header at the call site; deep checks defer to render time).
func decodeColrv0Container(rec []byte, colrv1 bool) (glyphColrv0, glyphErr) {
	p := 0
	take := func(n int) []byte {
		if len(rec)-p < n {
			p = len(rec) + 1 // poison the cursor so trailing checks fail closed
			return nil
		}
		out := rec[p : p+n]
		p += n
		return out
	}
	if len(rec) < 2 {
		return glyphColrv0{}, glyphErrMalformed
	}
	nGlyphs := int(binary.BigEndian.Uint16(rec))
	if nGlyphs < 1 || nGlyphs > glyphColrv0MaxGlyphs {
		return glyphColrv0{}, glyphErrMalformed
	}
	p = 2
	out := glyphColrv0{outlines: make([][]byte, 0, nGlyphs)}
	decoded := 0
	u16 := func() int {
		b := take(2)
		if len(b) != 2 {
			return -1
		}
		return int(binary.BigEndian.Uint16(b))
	}
	for range nGlyphs {
		n := u16()
		if n < 0 {
			return glyphColrv0{}, glyphErrMalformed
		}
		outline := take(n)
		if len(outline) != n {
			return glyphColrv0{}, glyphErrMalformed
		}
		// An empty outline is a legal paintless wrapper slot (rio's subset base glyphs); anything non-empty must satisfy §8.2.
		if len(outline) > 0 {
			if err := auditGlyfRecord(outline); err != glyphErrNone {
				return glyphColrv0{}, err
			}
			// §8.6: the decoded budget is per outline AND per container in aggregate.
			decoded += glyfDecodedPoints(outline)
			if decoded*glyphPointCost > glyphMaxOutlineBytes {
				return glyphColrv0{}, glyphErrOutlineTooLarge
			}
		}
		out.outlines = append(out.outlines, outline)
	}
	nColr := u16()
	if nColr <= 0 {
		return glyphColrv0{}, glyphErrMalformed
	}
	out.colr = take(nColr)
	if len(out.colr) != nColr {
		return glyphColrv0{}, glyphErrMalformed
	}
	nCpal := u16()
	if nCpal < 0 {
		return glyphColrv0{}, glyphErrMalformed
	}
	out.cpal = take(nCpal)
	if len(out.cpal) != nCpal {
		return glyphColrv0{}, glyphErrMalformed
	}
	if p != len(rec) {
		return glyphColrv0{}, glyphErrMalformed
	}
	if colrv1 {
		return out, glyphErrNone
	}
	if err := validateColrv0Tables(out); err != glyphErrNone {
		return glyphColrv0{}, err
	}
	return out, glyphErrNone
}

// glyfDecodedPoints reads the record's total point count off the end-point table — the §8.2 accounting unit without expanding points.
func glyfDecodedPoints(rec []byte) int {
	if len(rec) < 12 {
		return 0
	}
	n := int(binary.BigEndian.Uint16(rec[0:2]))
	if n == 0 {
		return 0
	}
	endPts := 10 + 2*n
	if len(rec) < endPts {
		return 0
	}
	return int(binary.BigEndian.Uint16(rec[endPts-2:])) + 1
}

// validateColrv0Tables checks the nested OpenType structure: COLR v0 header + BaseGlyph/Layer record references land inside their arrays, palette indexes resolve against CPAL (0xFFFF = foreground passthrough).
func validateColrv0Tables(e glyphColrv0) glyphErr {
	c := e.colr
	if len(c) < 14 {
		return glyphErrMalformed
	}
	if binary.BigEndian.Uint16(c[0:2]) != 0 {
		return glyphErrMalformed // fmt=colrv0 rides COLR v0 only
	}
	nBase := int(binary.BigEndian.Uint16(c[2:4]))
	offBase := int(binary.BigEndian.Uint32(c[4:8]))
	offLayer := int(binary.BigEndian.Uint32(c[8:12]))
	nLayer := int(binary.BigEndian.Uint16(c[12:14]))
	if offBase+6*nBase > len(c) || offLayer+4*nLayer > len(c) {
		return glyphErrMalformed
	}
	// CPAL-specific limits resolve here; an empty CPAL is legal when every layer paints the foreground.
	maxColor := -1
	if len(e.cpal) > 0 {
		p := e.cpal
		if len(p) < 12 {
			return glyphErrMalformed
		}
		if v := binary.BigEndian.Uint16(p[0:2]); v > 1 {
			return glyphErrMalformed
		}
		nEntries := int(binary.BigEndian.Uint16(p[2:4]))
		nPalettes := int(binary.BigEndian.Uint16(p[4:6]))
		nRecords := int(binary.BigEndian.Uint16(p[6:8]))
		offRecords := int(binary.BigEndian.Uint32(p[8:12]))
		if nPalettes == 0 || len(p) < 12+2*nPalettes || offRecords+4*nRecords > len(p) {
			return glyphErrMalformed
		}
		first := int(binary.BigEndian.Uint16(p[12:]))
		if first+nEntries > nRecords {
			return glyphErrMalformed
		}
		maxColor = nRecords
	}
	for i := range nBase {
		seg := c[offBase+6*i:]
		gid := int(binary.BigEndian.Uint16(seg[0:2]))
		firstLayer := int(binary.BigEndian.Uint16(seg[2:4]))
		count := int(binary.BigEndian.Uint16(seg[4:6]))
		if gid >= len(e.outlines) || firstLayer+count > nLayer {
			return glyphErrMalformed
		}
		for l := range count {
			lr := c[offLayer+4*(firstLayer+l):]
			if int(binary.BigEndian.Uint16(lr[0:2])) >= len(e.outlines) {
				return glyphErrMalformed
			}
			idx := int(binary.BigEndian.Uint16(lr[2:4]))
			if idx != 0xFFFF && idx >= maxColor {
				return glyphErrMalformed
			}
		}
	}
	return glyphErrNone
}

// validateColrv1Header is the cheap fmt=colrv1 register gate: the 34-byte COLR v1 header's version and offset bounds only (no offset chasing) — paint-graph and table-internal structure defer to the render-time fail-closed leaf, whose tofu exits into the renderer's dead memo. The CPAL byte is deliberately unchecked here (optional for v1, resolver already fail-closed).
func validateColrv1Header(c []byte) glyphErr {
	if len(c) < 34 {
		return glyphErrMalformed
	}
	if binary.BigEndian.Uint16(c[0:2]) != 1 {
		return glyphErrMalformed // a v0 table rides fmt=colrv0 (the §3.3 advertise contract's twin)
	}
	nBase := int(binary.BigEndian.Uint16(c[2:4]))
	nLayer := int(binary.BigEndian.Uint16(c[12:14]))
	if off := int(binary.BigEndian.Uint32(c[4:8])); off != 0 && (off > len(c) || 6*nBase > len(c)-off) {
		return glyphErrMalformed
	}
	if off := int(binary.BigEndian.Uint32(c[8:12])); off != 0 && (off > len(c) || 4*nLayer > len(c)-off) {
		return glyphErrMalformed
	}
	// The five v1 list offsets need only their 4-byte count readable: off+4 within the table.
	for _, at := range []int{14, 18, 22, 26, 30} {
		if off := int(binary.BigEndian.Uint32(c[at : at+4])); off != 0 && off+4 > len(c) {
			return glyphErrMalformed
		}
	}
	return glyphErrNone
}
