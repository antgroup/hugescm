package crosswords

// glyph_colrv0_test.go pins the fmt=colrv0 register/rasterize lane.

import (
	"encoding/binary"
	"testing"
)

// testColrv0Record: one-contour on-curve rect outline in font units.
func testColrv0Record(x0, y0, x1, y1 int) []byte {
	rec := []byte{0x00, 0x01, 0, 0, 0, 0, 0, 0, 0, 0, 0x00, 0x03, 0x00, 0x00}
	pts := [4][2]int16{{int16(x0), int16(y0)}, {int16(x1), int16(y0)}, {int16(x1), int16(y1)}, {int16(x0), int16(y1)}}
	rec = append(rec, []byte{0x01, 0x01, 0x01, 0x01}...)
	ax := int16(0)
	for _, p := range pts {
		d := p[0] - ax
		ax = p[0]
		rec = binary.BigEndian.AppendUint16(rec, uint16(d))
	}
	ay := int16(0)
	for _, p := range pts {
		d := p[1] - ay
		ay = p[1]
		rec = binary.BigEndian.AppendUint16(rec, uint16(d))
	}
	return rec
}

// testColrv0Container wraps outlines + COLR v0 + CPAL (sec 8.6 layout).
func testColrv0Container(t *testing.T, colrMutate func(colr []byte) []byte, outlineMutate func(o [][]byte) [][]byte) []byte {
	t.Helper()
	outlines := [][]byte{
		testColrv0Record(0, 0, 1000, 1000),
		testColrv0Record(0, 500, 1000, 1000),
		testColrv0Record(200, 200, 800, 800),
	}
	if outlineMutate != nil {
		outlines = outlineMutate(outlines)
	}
	colr := []byte{
		0x00, 0x00, // version 0
		0x00, 0x01, // one base glyph record
		0, 0, 0, 14, // baseGlyphRecordArray at 14
		0, 0, 0, 20, // layerRecordArray at 20
		0x00, 0x02, // two layer records
	}
	colr = append(colr, 0x00, 0x00, 0x00, 0x00, 0x00, 0x02) // base 0, layers 0..1
	colr = append(colr, 0x00, 0x01, 0x00, 0x00)             // glyph 1, pal 0
	colr = append(colr, 0x00, 0x02, 0xFF, 0xFF)             // glyph 2, fg
	if colrMutate != nil {
		colr = colrMutate(colr)
	}
	var out []byte
	if outlineMutate != nil {
		out = binary.BigEndian.AppendUint16(out, uint16(len(outlines)))
	} else {
		out = binary.BigEndian.AppendUint16(out, 3)
	}
	for _, o := range outlines {
		out = binary.BigEndian.AppendUint16(out, uint16(len(o)))
		out = append(out, o...)
	}
	out = binary.BigEndian.AppendUint16(out, uint16(len(colr)))
	out = append(out, colr...)
	cpal := make([]byte, 12, 16)
	binary.BigEndian.PutUint16(cpal[2:4], 1) // numPaletteEntries
	binary.BigEndian.PutUint16(cpal[4:6], 1)
	binary.BigEndian.PutUint16(cpal[6:8], 1)
	binary.BigEndian.PutUint32(cpal[8:12], 14)
	cpal = binary.BigEndian.AppendUint16(cpal, 0) // colorRecordIndices[0]
	cpal = append(cpal, 0x80, 0x40, 0x20, 0xFF)   // BGRA straight
	out = binary.BigEndian.AppendUint16(out, uint16(len(cpal)))
	out = append(out, cpal...)
	return out
}

// encodeTransferB64 is the test-side base64 encoder for protocol payloads.
func encodeTransferB64(raw []byte) string {
	const charset = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	var sb []byte
	for i := 0; i < len(raw); i += 3 {
		var b [3]byte
		copy(b[:], raw[i:])
		n := uint32(b[0])<<16 | uint32(b[1])<<8 | uint32(b[2])
		sb = append(sb, charset[n>>18&0x3F], charset[n>>12&0x3F], charset[n>>6&0x3F], charset[n&0x3F])
	}
	switch len(raw) % 3 {
	case 1:
		sb[len(sb)-2] = '='
		sb[len(sb)-1] = '='
	case 2:
		sb[len(sb)-1] = '='
	}
	return string(sb)
}

// TestGlyphColrv0Register pins the happy lane, reply literal, export.
func TestGlyphColrv0Register(t *testing.T) {
	term, _, pty := newSpyTerm(2, 20, 0)
	container := testColrv0Container(t, nil, nil)
	feed(term, "\x1b_25a1;r;cp=e0b0;fmt=colrv0;"+encodeTransferB64(container)+"\x1b\\")
	if pty.String() != "\x1b_25a1;r;cp=e0b0;status=0\x1b\\" {
		t.Fatalf("colrv0 register reply = %q", pty.String())
	}
	if !term.glossary.contains(0xE0B0) {
		t.Fatal("colrv0 slot not stored")
	}
	e := term.glossary.entries[0xE0B0]
	if e.fmt != glyphFmtColrv0 || len(e.colrv0.outlines) != 3 || len(e.colrv0.colr) != 28 || len(e.colrv0.cpal) != 18 {
		t.Fatalf("stored container = %+v", e.colrv0)
	}
	list := term.ReadGlossary()
	if list[0].Fmt != GlyphFmtColrv0 || list[0].Colrv0 == nil || len(list[0].Colrv0.Outlines) != 3 || list[0].Colrv0.Outlines[0][0] != 0x00 || list[0].Colrv0.Outlines[0][1] != 0x01 {
		t.Fatalf("snapshot export = %+v", list[0])
	}
}

// TestGlyphColrv0Rejections walks the container rejection face.
func TestGlyphColrv0Rejections(t *testing.T) {
	malformed := "\x1b_25a1;r;cp=e0b0;status=1;reason=malformed_payload\x1b\\"
	cases := []struct {
		name    string
		payload []byte
		want    string
	}{
		{"n_glyphs=0", func() []byte {
			c := testColrv0Container(t, nil, nil)
			c[0], c[1] = 0, 0
			return c
		}(), malformed},
		{"trailing bytes", append(testColrv0Container(t, nil, nil), 0x00), malformed},
		{"colr version 1", testColrv0Container(t, func(colr []byte) []byte { colr[1] = 0x01; return colr }, nil), malformed},
		{"palette OOB", testColrv0Container(t, func(colr []byte) []byte { colr[20+3] = 0x07; return colr }, nil), malformed},
		{"layer glyph OOB", testColrv0Container(t, func(colr []byte) []byte { colr[20] = 0x00; colr[21] = 0x09; return colr }, nil), malformed},
		{"composite outline", testColrv0Container(t, nil, func(o [][]byte) [][]byte { o[0][0], o[0][1] = 0xFF, 0xFF; return o }), "\x1b_25a1;r;cp=e0b0;status=1;reason=composite_unsupported\x1b\\"},
		{"hinted outline", testColrv0Container(t, nil, func(o [][]byte) [][]byte {
			o[0][12] = 0x00
			o[0][13] = 0x01
			return o
		}), "\x1b_25a1;r;cp=e0b0;status=1;reason=hinting_unsupported\x1b\\"},
	}
	for _, tc := range cases {
		term, _, pty := newSpyTerm(2, 20, 0)
		feed(term, "\x1b_25a1;r;cp=e0b0;fmt=colrv0;"+encodeTransferB64(tc.payload)+"\x1b\\")
		if pty.String() != tc.want {
			t.Fatalf("%s: reply = %q, want %q", tc.name, pty.String(), tc.want)
		}
		if term.glossary.contains(0xE0B0) {
			t.Fatalf("%s: rejected container stored", tc.name)
		}
	}
}

// TestGlyphColrv0Budget: sec 8.6 budget; two max outlines cross 64KiB.
func TestGlyphColrv0Budget(t *testing.T) {
	big := glyphPointedRecord([]uint16{0, 5460}) // single-outline ceiling
	container := func(second []byte) []byte {
		var out []byte
		consolidated := [][]byte{big, second}
		out = binary.BigEndian.AppendUint16(out, uint16(len(consolidated)))
		out = binary.BigEndian.AppendUint16(out, uint16(len(big)))
		out = append(out, big...)
		out = binary.BigEndian.AppendUint16(out, uint16(len(second)))
		out = append(out, second...)
		colr := []byte{
			0x00, 0x00,
			0x00, 0x01,
			0, 0, 0, 14,
			0, 0, 0, 20,
			0x00, 0x01,
		}
		colr = append(colr, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01) // base 0 → layer 0
		colr = append(colr, 0x00, 0x01, 0xFF, 0xFF)             // layer glyph 1, fg
		out = binary.BigEndian.AppendUint16(out, uint16(len(colr)))
		out = append(out, colr...)
		out = binary.BigEndian.AppendUint16(out, 0) // no CPAL, fg-only
		return out
	}
	term, _, pty := newSpyTerm(2, 20, 0)
	feed(term, "\x1b_25a1;r;cp=e0b0;fmt=colrv0;"+encodeTransferB64(container([]byte{}))+"\x1b\\")
	if pty.String() != "\x1b_25a1;r;cp=e0b0;status=0\x1b\\" {
		t.Fatalf("legal container rejected: %q", pty.String())
	}
	if !term.glossary.contains(0xE0B0) {
		t.Fatal("legal container not stored")
	}
	term, _, pty = newSpyTerm(2, 20, 0)
	feed(term, "\x1b_25a1;r;cp=e0b0;fmt=colrv0;"+encodeTransferB64(container(big))+"\x1b\\")
	if pty.String() != "\x1b_25a1;r;cp=e0b0;status=1;reason=outline_too_large\x1b\\" {
		t.Fatalf("over-budget container reply = %q", pty.String())
	}
}

// TestGlyphFmtKindsDistinct pins the mono/colrv0/colrv1 lane split.
func TestGlyphFmtKindsDistinct(t *testing.T) {
	if glyphFmtGlyf == glyphFmtColrv0 || glyphFmtColrv0 == glyphFmtColrv1 || glyphFmtGlyf == glyphFmtColrv1 {
		t.Fatalf("fmt kinds collapsed: glyf=%d colrv0=%d colrv1=%d", glyphFmtGlyf, glyphFmtColrv0, glyphFmtColrv1)
	}
	if GlyphFmtGlyf == GlyphFmtColrv0 || GlyphFmtColrv0 == GlyphFmtColrv1 || GlyphFmtGlyf == GlyphFmtColrv1 {
		t.Fatalf("exported fmt kinds collapsed: glyf=%d colrv0=%d colrv1=%d", GlyphFmtGlyf, GlyphFmtColrv0, GlyphFmtColrv1)
	}
	if glyphFmtColrv1 != 2 || GlyphFmtColrv1 != 2 {
		t.Fatalf("colrv1 kind drifted off 2: internal=%d exported=%d", glyphFmtColrv1, GlyphFmtColrv1)
	}
}

// testColrv1Colr returns the stock minimal COLR v1 table (55 bytes).
func testColrv1Colr(cpal bool) []byte {
	colr := []byte{
		0x00, 0x01, // version 1
		0x00, 0x00, // numBaseGlyphRecords = 0
		0, 0, 0, 0, // baseGlyphRecordsOffset null
		0, 0, 0, 0, // layerRecordsOffset null
		0x00, 0x00, // numLayerRecords = 0
		0, 0, 0, 34, // BaseGlyphListOffset = 34
		0, 0, 0, 0, // LayerListOffset null
		0, 0, 0, 0, // ClipListOffset null
		0, 0, 0, 0, // VarIndexMapOffset null
		0, 0, 0, 0, // ItemVariationStoreOffset null
		0, 0, 0, 1, // numBaseGlyphPaintRecords = 1
		0x00, 0x00, // base glyph GID 0
		0, 0, 0, 10, // paintOffset 10 from the BaseGlyphList → 44
		0x0A,             // PaintGlyph format 10
		0x00, 0x00, 0x06, // paintOffset 6 from the PaintGlyph → 50
		0x00, 0x01, // glyphID 1 → outlines[1]
		0x02,       // PaintSolid format 2
		0xFF, 0xFF, // paletteIndex 0xFFFF = foreground
		0x40, 0x00, // alpha 1.0 (F2Dot14)
	}
	if cpal {
		colr[51], colr[52] = 0x00, 0x00 // paletteIndex 0 → the CPAL record answers
	}
	return colr
}

// testColrv1Container wraps outlines + minimal COLR v1 (sec 8.7).
func testColrv1Container(t *testing.T, withCpal bool, colrMutate func(colr []byte) []byte, outlineMutate func(o [][]byte) [][]byte) []byte {
	t.Helper()
	outlines := [][]byte{
		testColrv0Record(0, 0, 1000, 1000),
		testColrv0Record(200, 200, 800, 800),
	}
	if outlineMutate != nil {
		outlines = outlineMutate(outlines)
	}
	colr := testColrv1Colr(withCpal)
	if colrMutate != nil {
		colr = colrMutate(colr)
	}
	var out []byte
	out = binary.BigEndian.AppendUint16(out, uint16(len(outlines)))
	for _, o := range outlines {
		out = binary.BigEndian.AppendUint16(out, uint16(len(o)))
		out = append(out, o...)
	}
	out = binary.BigEndian.AppendUint16(out, uint16(len(colr)))
	out = append(out, colr...)
	if withCpal {
		cpal := make([]byte, 12, 18)
		binary.BigEndian.PutUint16(cpal[2:4], 1) // numPaletteEntries
		binary.BigEndian.PutUint16(cpal[4:6], 1)
		binary.BigEndian.PutUint16(cpal[6:8], 1)
		binary.BigEndian.PutUint32(cpal[8:12], 14)
		cpal = binary.BigEndian.AppendUint16(cpal, 0) // colorRecordIndices[0]
		cpal = append(cpal, 0x80, 0x40, 0x20, 0xFF)   // BGRA straight
		out = binary.BigEndian.AppendUint16(out, uint16(len(cpal)))
		out = append(out, cpal...)
	} else {
		out = binary.BigEndian.AppendUint16(out, 0)
	}
	return out
}

// TestGlyphColrv1Register pins fmt=colrv1 with and without CPAL.
func TestGlyphColrv1Register(t *testing.T) {
	term, _, pty := newSpyTerm(2, 20, 0)
	feed(term, "\x1b_25a1;r;cp=e0b0;fmt=colrv1;"+encodeTransferB64(testColrv1Container(t, true, nil, nil))+"\x1b\\")
	if pty.String() != "\x1b_25a1;r;cp=e0b0;status=0\x1b\\" {
		t.Fatalf("colrv1 register reply = %q", pty.String())
	}
	if !term.glossary.contains(0xE0B0) {
		t.Fatal("colrv1 slot not stored")
	}
	e := term.glossary.entries[0xE0B0]
	if e.fmt != glyphFmtColrv1 || e.record != nil || len(e.colrv0.outlines) != 2 || len(e.colrv0.colr) != 55 || len(e.colrv0.cpal) != 18 {
		t.Fatalf("stored container = fmt %d outlines %d colr %d cpal %d", e.fmt, len(e.colrv0.outlines), len(e.colrv0.colr), len(e.colrv0.cpal))
	}
	list := term.ReadGlossary()
	if list[0].Fmt != GlyphFmtColrv1 || list[0].Colrv0 == nil || len(list[0].Colrv0.Outlines) != 2 {
		t.Fatalf("snapshot export = %+v", list[0])
	}

	term, _, pty = newSpyTerm(2, 20, 0)
	feed(term, "\x1b_25a1;r;cp=e0b1;fmt=colrv1;"+encodeTransferB64(testColrv1Container(t, false, nil, nil))+"\x1b\\")
	if pty.String() != "\x1b_25a1;r;cp=e0b1;status=0\x1b\\" || !term.glossary.contains(0xE0B1) {
		t.Fatalf("cpal-less colrv1 register: reply=%q contains=%v", pty.String(), term.glossary.contains(0xE0B1))
	}
}

// TestGlyphColrv1Rejections pins the colrv1 register rejection face.
func TestGlyphColrv1Rejections(t *testing.T) {
	malformed := "\x1b_25a1;r;cp=e0b0;status=1;reason=malformed_payload\x1b\\"
	cases := []struct {
		name    string
		payload []byte
		want    string
	}{
		{"colr version 0", testColrv1Container(t, true, func(colr []byte) []byte { colr[1] = 0x00; return colr }, nil), malformed},
		{"colr shorter than 34", testColrv1Container(t, true, func(colr []byte) []byte { return colr[:30] }, nil), malformed},
		{"BaseGlyphListOffset out of table", testColrv1Container(t, true, func(colr []byte) []byte { colr[17] = 0x40; return colr }, nil), malformed},
		{"colr_len=0", testColrv1Container(t, true, func(colr []byte) []byte { return colr[:0] }, nil), malformed},
		{"n_glyphs=0", func() []byte { c := testColrv1Container(t, true, nil, nil); c[0], c[1] = 0, 0; return c }(), malformed},
		{"trailing bytes", append(testColrv1Container(t, true, nil, nil), 0x00), malformed},
		{"composite outline", testColrv1Container(t, true, nil, func(o [][]byte) [][]byte { o[0][0], o[0][1] = 0xFF, 0xFF; return o }), "\x1b_25a1;r;cp=e0b0;status=1;reason=composite_unsupported\x1b\\"},
		{"hinted outline", testColrv1Container(t, true, nil, func(o [][]byte) [][]byte {
			o[0][12] = 0x00
			o[0][13] = 0x01
			return o
		}), "\x1b_25a1;r;cp=e0b0;status=1;reason=hinting_unsupported\x1b\\"},
		// byte-plausible junk registers (status=0) and fails at rasterize time.
		{"paintOffset into the BaseGlyphList body", testColrv1Container(t, true, func(colr []byte) []byte { colr[41], colr[42], colr[43] = 0x00, 0x00, 0x02; return colr }, nil), "\x1b_25a1;r;cp=e0b0;status=0\x1b\\"},
		{"LayerListOffset at a junk count", testColrv1Container(t, true, func(colr []byte) []byte { colr[18], colr[19], colr[20], colr[21] = 0, 0, 0, 38; return colr }, nil), "\x1b_25a1;r;cp=e0b0;status=0\x1b\\"},
	}
	for _, tc := range cases {
		term, _, pty := newSpyTerm(2, 20, 0)
		feed(term, "\x1b_25a1;r;cp=e0b0;fmt=colrv1;"+encodeTransferB64(tc.payload)+"\x1b\\")
		if pty.String() != tc.want {
			t.Fatalf("%s: reply = %q, want %q", tc.name, pty.String(), tc.want)
		}
		if tc.want != "\x1b_25a1;r;cp=e0b0;status=0\x1b\\" && term.glossary.contains(0xE0B0) {
			t.Fatalf("%s: rejected container stored", tc.name)
		}
	}
}

// TestGlyphColrv1Budget pins the sec 8.2 outline budget on fmt=colrv1.
func TestGlyphColrv1Budget(t *testing.T) {
	big := glyphPointedRecord([]uint16{0, 5460}) // single-outline ceiling
	container := func(second []byte) []byte {
		colr := testColrv1Colr(false)
		out := binary.BigEndian.AppendUint16(nil, 2)
		for _, o := range [][]byte{big, second} {
			out = binary.BigEndian.AppendUint16(out, uint16(len(o)))
			out = append(out, o...)
		}
		out = binary.BigEndian.AppendUint16(out, uint16(len(colr)))
		out = append(out, colr...)
		out = binary.BigEndian.AppendUint16(out, 0) // no CPAL, fg-only
		return out
	}
	term, _, pty := newSpyTerm(2, 20, 0)
	feed(term, "\x1b_25a1;r;cp=e0b0;fmt=colrv1;"+encodeTransferB64(container([]byte{}))+"\x1b\\")
	if pty.String() != "\x1b_25a1;r;cp=e0b0;status=0\x1b\\" {
		t.Fatalf("legal container rejected: %q", pty.String())
	}
	if !term.glossary.contains(0xE0B0) {
		t.Fatal("legal container not stored")
	}
	term, _, pty = newSpyTerm(2, 20, 0)
	feed(term, "\x1b_25a1;r;cp=e0b0;fmt=colrv1;"+encodeTransferB64(container(big))+"\x1b\\")
	if pty.String() != "\x1b_25a1;r;cp=e0b0;status=1;reason=outline_too_large\x1b\\" {
		t.Fatalf("over-budget container reply = %q", pty.String())
	}
}
