package colrv1

// tables_test.go pins the copied reader's fail-closed behavior (truncation, unknown formats, bad
// offsets, over-deep nesting) and the M1 variation trim: the VarIndexMap/ItemVariationStore offsets
// are read but never followed, so a table carrying them still parses and paints at the default instance.

import (
	"image"
	"strings"
	"testing"
)

// TestParseFailClosedTable drives the mutation set: every malformed input errors, none panics.
func TestParseFailClosedTable(t *testing.T) {
	// Truncated table (shorter than the 14-byte header).
	if _, err := ParseCOLR([]byte("short")); err == nil {
		t.Fatal("truncated COLR accepted")
	}
	// Unknown paint format at the root: parse fails, no panic (paints are parsed eagerly).
	b := newTblB()
	b.colrV1()
	b.baseGlyphList("bgl", []bglRec{{0, "root"}})
	b.labels["root"] = len(b.buf)
	b.u8(99)
	b.u16(0)
	if _, err := ParseCOLR(b.finish()); err == nil || !strings.Contains(err.Error(), "unsupported PaintTable format") {
		t.Fatalf("unknown paint format = %v, want a format error", err)
	}
	// Clip record whose box offset runs past the table end (Offset24 sentinel 0xFFFFFF).
	b2 := newTblB()
	b2.colrV1()
	b2.baseGlyphList("bgl", []bglRec{{0, "root"}})
	b2.pSolid("root", 0, 16384)
	b2.label("cliplist")
	b2.u8(1)
	b2.u32(1)
	b2.u16(0)
	b2.u16(0)
	b2.buf = append(b2.buf, 0xFF, 0xFF, 0xFF) // the box offset field, left pointing nowhere
	if _, err := ParseCOLR(b2.finish()); err == nil || !strings.Contains(err.Error(), "Clip") {
		t.Fatalf("out-of-range ClipBox offset = %v, want a clip error", err)
	}
	// Over-deep paint chain: 200 nested PaintTransform tables trip the parse depth cap, not a stack blow-up.
	deep := depthChainTable(200)
	if _, err := ParseCOLR(deep); err == nil {
		t.Fatal("200-deep paint chain accepted by the parser")
	}
	// A chain inside the parse cap parses fine (the paint-time cap is the execution depth test's job).
	if _, err := ParseCOLR(depthChainTable(MaxPaintDepth - 1)); err != nil {
		t.Fatalf("63-deep chain rejected: %v", err)
	}
}

// depthChainTable assembles n nested PaintTransform tables rooted at gid 0.
func depthChainTable(n int) []byte {
	b := newTblB()
	b.colrV1()
	b.baseGlyphList("bgl", []bglRec{{0, "t0"}})
	b.pTransform("t0", "t1", [6]float32{1, 0, 0, 1, 0, 0})
	for i := 1; i < n; i++ {
		b.pTransform("t"+itoa(i), "t"+itoa(i+1), [6]float32{1, 0, 0, 1, 0, 0})
	}
	b.pSolid("t"+itoa(n), 0, 16384)
	return b.finish()
}

// TestVarOffsetsNeverFollowed pins the M1 trim: nonzero VarIndexMap/ItemVariationStore offsets in the
// header neither break the parse nor the paint (delta 0 at the default instance).
func TestVarOffsetsNeverFollowed(t *testing.T) {
	b := newTblB()
	b.colrV1()
	b.baseGlyphList("bgl", []bglRec{{0, "root"}})
	b.pGlyph("root", "s", 1)
	b.pSolid("s", 0, 16384)
	b.label("varmap") // nonzero header offset; contents absent/never followed
	b.u32(0xDEADBEEF) // garbage that must NOT be parsed
	b.label("varstore")
	b.u32(0xFEEDFACE)
	tbl := b.finish()
	tab, err := ParseCOLR(tbl)
	if err != nil {
		t.Fatalf("table with var offsets rejected: %v", err)
	}
	canvas := image.NewRGBA(image.Rect(0, 0, 20, 20))
	err = Paint(Spec{Table: &tab, Root: 0, Outlines: outlines{1: Outline{square(0, 0, 1000, 1000)}}.source, Resolve: testResolve(white), Base: trialBase, SpanW: 20, SpanH: 20}, canvas)
	if err != nil {
		t.Fatalf("paint with var offsets rejected: %v", err)
	}
}

// TestLayerListOutOfBounds pins the paint-time fail-closed arm: a PaintColrLayers window past the
// LayerList bounds resolves to an error, not a panic or a partial paint.
func TestLayerListOutOfBounds(t *testing.T) {
	b := newTblB()
	b.colrV1()
	b.baseGlyphList("bgl", []bglRec{{0, "root"}})
	b.layersList("layerlist", []string{"s"})
	b.pLayers("root", 0, 5)
	b.pSolid("s", 0, 16384)
	tab, err := ParseCOLR(b.finish())
	if err != nil {
		t.Fatalf("ParseCOLR: %v", err)
	}
	canvas := image.NewRGBA(image.Rect(0, 0, 20, 20))
	err = Paint(Spec{Table: &tab, Root: 0, Outlines: outlines{1: Outline{square(0, 0, 1000, 1000)}}.source, Resolve: testResolve(white), Base: trialBase, SpanW: 20, SpanH: 20}, canvas)
	if err == nil {
		t.Fatal("out-of-bounds PaintColrLayers window accepted")
	}
}
