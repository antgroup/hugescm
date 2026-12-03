package colrv1

// paint_test.go pins the paint-graph interpreter: solid fills, the y-up orientation, the cycle guard,
// the node/depth budgets, nested clip intersection, the composite layer order and the transform-family
// matrices, plus the Var-folding and foreground-scan contracts. Tables are assembled inline with named
// labels — no font files, no PNGs.

import (
	"image"
	"math"
	"reflect"
	"testing"
)

// tblB assembles a COLR v1 table with named labels and back-patched offsets. Emission must obey the
// wire's unsigned offsets: the header first, then the record lists, then paints parents-before-children
// (every child offset is relative to its parent and must stay non-negative).
type tblB struct {
	buf    []byte
	labels map[string]int
	fix    []tblFix
}

// tblFix is one pending offset: size 3 = Offset24, size 4 = Offset32.
type tblFix struct {
	at       int
	size     int
	to, base string
}

func newTblB() *tblB { return &tblB{labels: map[string]int{}} }

func (b *tblB) label(name string) { b.labels[name] = len(b.buf) }

func (b *tblB) u8(v byte) { b.buf = append(b.buf, v) }

func (b *tblB) u16(v uint16) { b.buf = append(b.buf, byte(v>>8), byte(v)) }

func (b *tblB) u32(v uint32) {
	b.buf = append(b.buf, byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
}

func (b *tblB) i16(v int16)   { b.u16(uint16(v)) }
func (b *tblB) f32(v float32) { b.u32(uint32(int32(v * 65536))) }

// ref reserves an offset field pointing at label to, relative to label base ("" = table start).
func (b *tblB) ref(to, base string, size int) {
	b.fix = append(b.fix, tblFix{at: len(b.buf), size: size, to: to, base: base})
	for range size {
		b.u8(0)
	}
}

// finish resolves the offsets; unfilled optional labels (layerlist/cliplist/varmap/varstore) stay null.
func (b *tblB) finish() []byte {
	optional := map[string]bool{"layerlist": true, "cliplist": true, "varmap": true, "varstore": true}
	for _, f := range b.fix {
		_, ok := b.labels[f.to]
		if !ok && !optional[f.to] && f.to != "" {
			panic("tblB: undefined label " + f.to)
		}
	}
	b.labels[""] = 0
	for _, f := range b.fix {
		to, ok := b.labels[f.to]
		if !ok {
			continue // null offset stays zero
		}
		v := uint32(to - b.labels[f.base])
		for k := 0; k < f.size; k++ {
			b.buf[f.at+k] = byte(v >> (8 * (f.size - 1 - k)))
		}
	}
	return b.buf
}

// colrV1 emits the v1 header (always first — the header's offsets anchor at table position 0).
func (b *tblB) colrV1() {
	b.label("hdr")
	b.u16(1)         // version 1
	b.u16(0)         // no v0 base glyph records
	b.ref("", "", 4) // baseGlyphRecords offset (null)
	b.ref("", "", 4) // layerRecords offset (null)
	b.u16(0)         // numLayerRecords
	b.ref("bgl", "", 4)
	b.ref("layerlist", "", 4)
	b.ref("cliplist", "", 4)
	b.ref("varmap", "", 4)
	b.ref("varstore", "", 4)
}

func (b *tblB) pSolid(node string, idx uint16, alpha int16) {
	b.label(node)
	b.u8(2)
	b.u16(idx)
	b.u16(uint16(alpha))
}

func (b *tblB) pGlyph(node, child string, gid uint16) {
	b.label(node)
	b.u8(10)
	b.ref(child, node, 3)
	b.u16(gid)
}

func (b *tblB) pColrGlyph(node string, gid uint16) {
	b.label(node)
	b.u8(11)
	b.u16(gid)
}

func (b *tblB) pTransform(node, child string, m [6]float32) {
	b.label(node)
	b.u8(12)
	b.ref(child, node, 3)
	b.ref(node+".aff", node, 3)
	b.label(node + ".aff")
	for _, v := range m {
		b.f32(v)
	}
}

func (b *tblB) pTranslate(node, child string, dx, dy int16) {
	b.label(node)
	b.u8(14)
	b.ref(child, node, 3)
	b.i16(dx)
	b.i16(dy)
}

func (b *tblB) pLayers(node string, first uint32, num uint8) {
	b.label(node)
	b.u8(1)
	b.u8(num)
	b.u32(first)
}

func (b *tblB) pComposite(node, src, backdrop string, mode byte) {
	b.label(node)
	b.u8(32)
	b.ref(src, node, 3)
	b.u8(mode)
	b.ref(backdrop, node, 3)
}

// colorLineLit is one stop literal: F2Dot14 offset, palette index, F2Dot14 alpha.
type colorLineLit [3]uint16

func (b *tblB) colorLine(label string, extend byte, stops []colorLineLit) {
	b.label(label)
	b.u8(extend)
	b.u16(uint16(len(stops)))
	for _, s := range stops {
		b.u16(s[0])
		b.u16(s[1])
		b.u16(s[2])
	}
}

func (b *tblB) varColorLine(label string, extend byte, stops []colorLineLit, vb uint32) {
	b.label(label)
	b.u8(extend)
	b.u16(uint16(len(stops)))
	for _, s := range stops {
		b.u16(s[0])
		b.u16(s[1])
		b.u16(s[2])
		b.u32(vb)
	}
}

func (b *tblB) pLinear(node, line string, p [6]int16) {
	b.label(node)
	b.u8(4)
	b.ref(line, node, 3)
	for _, v := range p {
		b.i16(v)
	}
}

func (b *tblB) pRadial(node, line string, c0 [2]int16, r0 uint16, c1 [2]int16, r1 uint16) {
	b.label(node)
	b.u8(6)
	b.ref(line, node, 3)
	b.i16(c0[0])
	b.i16(c0[1])
	b.u16(r0)
	b.i16(c1[0])
	b.i16(c1[1])
	b.u16(r1)
}

func (b *tblB) layersList(label string, kids []string) {
	b.label(label)
	b.u32(uint32(len(kids)))
	for _, k := range kids {
		b.ref(k, label, 4)
	}
}

func (b *tblB) baseGlyphList(label string, recs []bglRec) {
	b.label(label)
	b.u32(uint32(len(recs)))
	for _, r := range recs {
		b.u16(r.gid)
		b.ref(r.paint, label, 4)
	}
}

// bglRec is one BaseGlyphPaintRecord literal.
type bglRec struct {
	gid   uint16
	paint string
}

// square is a four-point axis-aligned font-unit contour.
func square(x0, y0, x1, y1 int) Contour {
	return Contour{
		{X: float64(x0), Y: float64(y0), On: true},
		{X: float64(x1), Y: float64(y0), On: true},
		{X: float64(x1), Y: float64(y1), On: true},
		{X: float64(x0), Y: float64(y1), On: true},
	}
}

// circle approximates a circle with an n-gon (chord error r·(1−cos π/n) is sub-pixel in tests).
func circle(cx, cy, r, n int) Contour {
	c := make(Contour, 0, n)
	for i := range n {
		a := 2 * math.Pi * float64(i) / float64(n)
		c = append(c, Point{X: float64(cx) + float64(r)*math.Cos(a), Y: float64(cy) + float64(r)*math.Sin(a), On: true})
	}
	return c
}

// outlines maps container glyph ids to decoded outlines for OutlineSource.
type outlines map[uint16]Outline

func (o outlines) source(gid uint16) (Outline, bool) {
	out, ok := o[gid]
	return out, ok
}

// testResolve is the standard palette: 0 = red, 1 = blue, 0xFFFF = the caller's fg.
func testResolve(fg RGBA) Resolver {
	return func(idx uint16) (RGBA, bool) {
		switch idx {
		case 0xFFFF:
			return fg, true
		case 0:
			return RGBA{255, 0, 0, 255}, true
		case 1:
			return RGBA{0, 0, 255, 255}, true
		}
		return RGBA{}, false
	}
}

// paintFixture runs Paint over the spec's 20×20 trial canvas.
func paintFixture(t *testing.T, tbl []byte, root uint16, os outlines, resolve Resolver, base Matrix) *image.RGBA {
	t.Helper()
	tab, err := ParseCOLR(tbl)
	if err != nil {
		t.Fatalf("ParseCOLR: %v", err)
	}
	if resolve == nil {
		resolve = testResolve(RGBA{255, 255, 255, 255})
	}
	canvas := image.NewRGBA(image.Rect(0, 0, 20, 20))
	if err := Paint(Spec{Table: &tab, Root: root, Outlines: os.source, Resolve: resolve, Base: base, SpanW: 20, SpanH: 20}, canvas); err != nil {
		t.Fatalf("Paint: %v", err)
	}
	return canvas
}

// pxAt reads one premul pixel from a canvas.
func pxAt(c *image.RGBA, x, y int) [4]uint8 {
	i := c.PixOffset(x, y)
	return [4]uint8{c.Pix[i], c.Pix[i+1], c.Pix[i+2], c.Pix[i+3]}
}

// inkAt reports whether a pixel carries ink.
func inkAt(c *image.RGBA, x, y int) bool { return pxAt(c, x, y)[3] != 0 }

// inkBox reports the min/max ink extent over the canvas (four values; ok=false = no ink at all).
func inkBox(c *image.RGBA) (x0, y0, x1, y1 int, ok bool) {
	b := c.Bounds()
	x0, y0, x1, y1 = b.Max.X, b.Max.Y, b.Min.X, b.Min.Y
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if c.Pix[c.PixOffset(x, y)+3] != 0 {
				ok = true
				x0 = min(x0, x)
				y0 = min(y0, y)
				x1 = max(x1, x)
				y1 = max(y1, y)
			}
		}
	}
	return x0, y0, x1, y1, ok
}

// red/blue/white literals used across the pins.
var (
	red     = [4]uint8{255, 0, 0, 255}
	blue    = [4]uint8{0, 0, 255, 255}
	white   = RGBA{255, 255, 255, 255}
	partial = [4]uint8{128, 0, 0, 128} // premul of straight (255,0,0,128)
)

// trialBase maps the 1000-unit em box onto the 20×20 trial canvas (x = fx/50, y = 20 − fy/50).
var trialBase = Matrix{A: 0.02, D: -0.02, TY: 20}

// TestPaintSolid pins the solid fill path: full fill, alpha modulation and the unresolved-index skip.
func TestPaintSolid(t *testing.T) {
	os := outlines{1: Outline{square(0, 0, 1000, 1000)}}
	build := func(idx uint16, alpha int16) []byte {
		b := newTblB()
		b.colrV1()
		b.baseGlyphList("bgl", []bglRec{{0, "root"}})
		b.pGlyph("root", "s", 1)
		b.pSolid("s", idx, alpha)
		return b.finish()
	}
	c := paintFixture(t, build(0, 16384), 0, os, nil, trialBase)
	if got := pxAt(c, 10, 10); got != red {
		t.Fatalf("solid fill = %v, want %v", got, red)
	}
	// Half alpha: 8192 = 0.5 → straight (255,0,0,128), premul red channel 128.
	c = paintFixture(t, build(0, 8192), 0, os, nil, trialBase)
	if got := pxAt(c, 10, 10); got != partial {
		t.Fatalf("half-alpha fill = %v, want %v", got, partial)
	}
	// An unresolvable palette index skips the fill: nil error, zero ink.
	c = paintFixture(t, build(7, 16384), 0, os, nil, trialBase)
	if _, _, _, _, ok := inkBox(c); ok {
		t.Fatal("unresolved solid painted ink")
	}
}

// TestPaintYUpOrientation pins the y-up design space: a top-half bar must ink the canvas top rows.
func TestPaintYUpOrientation(t *testing.T) {
	b := newTblB()
	b.colrV1()
	b.baseGlyphList("bgl", []bglRec{{0, "root"}})
	b.pGlyph("root", "s", 1)
	b.pSolid("s", 0, 16384)
	os := outlines{1: Outline{square(0, 500, 1000, 1000)}}
	c := paintFixture(t, b.finish(), 0, os, nil, trialBase)
	if !inkAt(c, 10, 2) {
		t.Fatal("top-half bar missing at the canvas top rows")
	}
	if inkAt(c, 10, 15) {
		t.Fatal("y-flip leaked: bottom rows inked for a top-half bar")
	}
}

// TestPaintColrGlyphRecursionFails pins the active-set cycle guard: the root self-reference must error,
// not recurse (or the node budget would be the only thing saving the stack).
func TestPaintColrGlyphRecursionFails(t *testing.T) {
	b := newTblB()
	b.colrV1()
	b.baseGlyphList("bgl", []bglRec{{0, "root"}})
	b.pColrGlyph("root", 0)
	tab, err := ParseCOLR(b.finish())
	if err != nil {
		t.Fatalf("ParseCOLR: %v", err)
	}
	canvas := image.NewRGBA(image.Rect(0, 0, 20, 20))
	err = Paint(Spec{Table: &tab, Root: 0, Outlines: outlines{}.source, Resolve: testResolve(white), Base: trialBase, SpanW: 20, SpanH: 20}, canvas)
	if err == nil {
		t.Fatal("self-referencing PaintColrGlyph accepted")
	}
}

// TestPaintNodeBudget pins the node budget: four reused window entries per level over six levels pushes
// 5461 paint nodes through depth 7 — the depth cap alone cannot see this explosion (fan-out, not depth).
func TestPaintNodeBudget(t *testing.T) {
	b := newTblB()
	b.colrV1()
	b.baseGlyphList("bgl", []bglRec{{0, "mid6"}})
	// One LayerList; level k's window [4(k−1), 4(k−1)+3) repeats its downstream node four times.
	kids := []string{}
	for k := 5; k >= 0; k-- {
		name := "leaf"
		if k > 0 {
			name = "mid" + itoa(k)
		}
		kids = append(kids, name, name, name, name)
	}
	b.layersList("ll", kids)
	for k := 1; k <= 6; k++ {
		b.pLayers("mid"+itoa(k), uint32(4*(6-k)), 4)
	}
	b.pSolid("leaf", 0, 16384)
	tab, err := ParseCOLR(b.finish())
	if err != nil {
		t.Fatalf("ParseCOLR: %v", err)
	}
	canvas := image.NewRGBA(image.Rect(0, 0, 20, 20))
	err = Paint(Spec{Table: &tab, Root: 0, Outlines: outlines{1: Outline{square(0, 0, 1000, 1000)}}.source, Resolve: testResolve(white), Base: trialBase, SpanW: 20, SpanH: 20}, canvas)
	if err == nil {
		t.Fatal("layer-list fan-out explosion accepted: node budget did not trip")
	}
}

// TestPaintDepthCap pins the recursion cap boundary: a 63-transform chain passes, 64 errors.
func TestPaintDepthCap(t *testing.T) {
	build := func(n int) []byte {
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
	os := outlines{1: Outline{square(0, 0, 1000, 1000)}}
	paintFixture(t, build(MaxPaintDepth-1), 0, os, nil, trialBase) // 63 transforms + solid = depth 64: passes
	tab, err := ParseCOLR(build(MaxPaintDepth))                    // 64 transforms + solid = depth 65: errors
	if err != nil {
		t.Fatalf("ParseCOLR at the cap boundary: %v", err)
	}
	canvas := image.NewRGBA(image.Rect(0, 0, 20, 20))
	err = Paint(Spec{Table: &tab, Root: 0, Outlines: os.source, Resolve: testResolve(white), Base: trialBase, SpanW: 20, SpanH: 20}, canvas)
	if err == nil {
		t.Fatal("depth cap did not trip at 65 nodes")
	}
}

// TestPaintClipIntersectionNested pins nested clip masks: the fill must respect BOTH the square clip
// and the circle clip, i.e. ink exactly on rect ∩ circle ∩ glyph.
func TestPaintClipIntersectionNested(t *testing.T) {
	b := newTblB()
	b.colrV1()
	b.baseGlyphList("bgl", []bglRec{{0, "root"}})
	b.pGlyph("root", "transl", 3) // square glyph clips (its child is structural)
	b.pTranslate("transl", "circ", 0, 0)
	b.pGlyph("circ", "comp", 4)         // circle glyph clips (its child is structural)
	b.pComposite("comp", "sg", "bg", 1) // Src: the layer replaces the backdrop; clips stay live
	b.pGlyph("sg", "sblue", 5)
	b.pGlyph("bg", "sblue", 5)
	b.pSolid("sblue", 1, 16384)
	os := outlines{
		3: Outline{square(0, 0, 1000, 1000)},
		4: Outline{circle(500, 500, 300, 64)},
		5: Outline{square(300, 300, 700, 700)},
	}
	c := paintFixture(t, b.finish(), 0, os, nil, trialBase)
	if got := pxAt(c, 10, 10); got != blue { // font (500,500): rect ∩ circle ∩ square
		t.Fatalf("intersection center = %v, want %v", got, blue)
	}
	if got := pxAt(c, 10, 13); got != blue { // font (500,350): inside circle and square
		t.Fatalf("inner circle sample = %v, want %v", got, blue)
	}
	if inkAt(c, 3, 10) { // font (150,500): inside rect+square but outside the circle clip
		t.Fatal("circle clip leaked")
	}
	if inkAt(c, 5, 10) { // font (250,500): inside rect+circle but outside the square glyph
		t.Fatal("square glyph bound leaked")
	}
}

// TestPaintCompositeLayerStack pins push/pop order + mode application point: DestIn keeps the backdrop
// only where the source layer has ink, which fails if the backdrop were painted after the source.
func TestPaintCompositeLayerStack(t *testing.T) {
	b := newTblB()
	b.colrV1()
	b.baseGlyphList("bgl", []bglRec{{0, "root"}})
	b.pGlyph("root", "comp", 3)
	b.pComposite("comp", "src", "bd", 6) // DestIn: out = backdrop · source alpha
	b.pGlyph("src", "sblue", 2)
	b.pGlyph("bd", "sred", 1)
	b.pSolid("sblue", 1, 16384)
	b.pSolid("sred", 0, 16384)
	os := outlines{
		1: Outline{square(100, 100, 700, 700)},
		2: Outline{square(200, 200, 500, 500)},
		3: Outline{square(0, 0, 1000, 1000)},
	}
	c := paintFixture(t, b.finish(), 0, os, nil, trialBase)
	// Font (350,500) → px (7,10): inside both squares → red survives.
	if got := pxAt(c, 7, 10); got != red {
		t.Fatalf("DestIn inside both = %v, want %v", got, red)
	}
	// Font (150,500) → px (3,10): backdrop-only region erased by DestIn (αs = 0 there).
	if inkAt(c, 3, 10) {
		t.Fatal("DestIn kept backdrop outside the source footprint (backdrop not painted first)")
	}
	// Font (850,500) → px (17,10): outside both squares.
	if got := pxAt(c, 17, 10); got != [4]uint8{0, 0, 0, 0} {
		t.Fatalf("outside both squares = %v, want transparent", got)
	}
}

// TestPaintSkewBasisNeedle locks the inferred skew matrix against the spec's design-space table:
// a +30° x-skew maps the +y basis to (−tan θ, 1); rotate/scale-around-center get the same treatment.
func TestPaintSkewBasisNeedle(t *testing.T) {
	angle := Coord(2731) // ≈ 30° in F2Dot14 degrees (2731/16384·180°)
	m := skewMatrix(angle, 0, 0, 0)
	theta := float64(angle) / 16384 * math.Pi
	if m.A != 1 || m.D != 1 || m.C != 0 {
		t.Fatalf("x-skew matrix = %+v, want the skew basis form", m)
	}
	if !math.Signbit(m.B) {
		t.Fatal("x-skew must push high-y points toward −x (design-space CCW reading)")
	}
	if math.Abs(-m.B-math.Tan(theta)) > 1e-12 || math.Abs(-m.B-0.5774) > 1e-3 {
		t.Fatalf("x-skew 30° B = %v, want −tan(30°)", m.B)
	}
	// Rotate 90°: 8192 = 0.5 → 90° CCW: the +x basis maps onto +y.
	r := rotateMatrix(8192, 0, 0)
	if math.Abs(r.A) > 1e-9 || math.Abs(r.B+1) > 1e-9 || math.Abs(r.C-1) > 1e-9 || math.Abs(r.D) > 1e-9 {
		t.Fatalf("rotate 90° = %+v, want quarter-turn CCW", r)
	}
	// Scale ×2 around (500,500): the origin maps to (−500,−500).
	sc := scaleMatrix(2, 2, 500, 500)
	if sc.TX != -500 || sc.TY != -500 || sc.A != 2 || sc.D != 2 {
		t.Fatalf("scale-around-center = %+v, want T(500,500)·diag(2,2)·T(−500,−500)", sc)
	}
}

// colrV0 emits a version-0 header (the root of the COLR v0 fallback arm).
func (b *tblB) colrV0(numLayers int) {
	b.label("hdr")
	b.u16(0)
	b.u16(1) // one base glyph record
	b.ref("bgl0", "", 4)
	b.ref("layers", "", 4)
	b.u16(uint16(numLayers))
}

// TestPaintColrV0Layers pins the PaintColrLayersResolved arm: a v0 table renders its layer records in
// painter order (last on top) with one solid fill each, the fg scan sees a 0xFFFF layer and an
// unresolvable palette index skips without erroring.
func TestPaintColrV0Layers(t *testing.T) {
	build := func(topIdx uint16) []byte {
		b := newTblB()
		b.colrV0(2)
		b.label("bgl0")
		b.u16(7) // base glyph id
		b.u16(0) // first layer index
		b.u16(2) // layer count
		b.label("layers")
		b.u16(1) // layer glyph
		b.u16(0) // red
		b.u16(1)
		b.u16(topIdx) // second layer color
		return b.finish()
	}
	os := outlines{1: Outline{square(0, 0, 1000, 1000)}}
	c1 := paintFixture(t, build(1), 7, os, nil, trialBase)
	if got := pxAt(c1, 10, 10); got != blue { // the second layer paints on top
		t.Fatalf("v0 layer stack top = %v, want %v", got, blue)
	}
	if got := pxAt(c1, 3, 3); got != blue {
		t.Fatalf("v0 layer footprint = %v, want %v", got, blue)
	}
	// Unresolvable top palette: only the red layer inks.
	c2 := paintFixture(t, build(9), 7, os, nil, trialBase)
	if got := pxAt(c2, 10, 10); got != red {
		t.Fatalf("v0 unresolved top layer = %v, want the red layer", got)
	}
	// The fg walker covers the resolved arm too: a 0xFFFF layer reports the fg gate.
	fg := newTblB()
	fg.colrV0(1)
	fg.label("bgl0")
	fg.u16(7)
	fg.u16(0)
	fg.u16(1)
	fg.label("layers")
	fg.u16(1)
	fg.u16(0xFFFF)
	if hit, err := UsesForeground(parseB(t, fg), 7); err != nil || !hit {
		t.Fatalf("v0 fg layer: hit=%v err=%v", hit, err)
	}
}

// TestVarFoldingEquivalence pins the Var folding: every geometry field of a Var format equals the
// plain format's; VarIndexBase is the only difference and is ignored.
func TestVarFoldingEquivalence(t *testing.T) {
	// Translate 14 / 15: child paint sits at offset 8 inside both byte strings.
	child := []byte{2, 0, 5, 0x40, 0x00} // PaintSolid idx 5, alpha 0.5
	plain, _, err := ParsePaintTranslate(concat([]byte{14, 0, 0, 8, 0x12, 0x34, 0x00, 0x2A}, child), 0)
	if err != nil {
		t.Fatalf("ParsePaintTranslate: %v", err)
	}
	vr, _, err := ParsePaintVarTranslate(concat([]byte{15, 0, 0, 12, 0x12, 0x34, 0x00, 0x2A, 0, 0, 0, 9}, child), 0)
	if err != nil {
		t.Fatalf("ParsePaintVarTranslate: %v", err)
	}
	if plain.Dx != vr.Dx || plain.Dy != vr.Dy {
		t.Fatalf("translate fold mismatch: %+v vs %+v", plain, vr)
	}
	// Affine2x3 plain (24 B) vs Var (28 B with VarIndexBase).
	aff := []byte{}
	for _, v := range []float32{2, 0, 0.5, 1, 10, -20} {
		aff = append(aff, f32bytes(v)...)
	}
	a1, _, err := ParseAffine2x3(aff)
	if err != nil {
		t.Fatalf("ParseAffine2x3: %v", err)
	}
	a2, _, err := ParseVarAffine2x3(concat(aff, []byte{0, 0, 0, 7}))
	if err != nil {
		t.Fatalf("ParseVarAffine2x3: %v", err)
	}
	if !reflect.DeepEqual(a1, foldedAffine(a2)) {
		t.Fatalf("affine fold mismatch: %+v vs %+v", a1, foldedAffine(a2))
	}
	// ColorLine plain stops vs Var stops.
	b := newTblB()
	b.colorLine("cl", 0, []colorLineLit{{0, 5, 16384}, {16384, 6, 8192}})
	b.varColorLine("clv", 0, []colorLineLit{{0, 5, 16384}, {16384, 6, 8192}}, 3)
	l1, _, err := ParseColorLine(b.buf[b.labels["cl"]:])
	if err != nil {
		t.Fatalf("ParseColorLine: %v", err)
	}
	l2, _, err := ParseVarColorLine(b.buf[b.labels["clv"]:])
	if err != nil {
		t.Fatalf("ParseVarColorLine: %v", err)
	}
	if !reflect.DeepEqual(l1, foldedLine(l2)) {
		t.Fatalf("colorline fold mismatch: %+v vs %+v", l1, foldedLine(l2))
	}
	// Radial geometry fields: [fmt][u24 cl][i16 x0][i16 y0][u16 r0][i16 x1][i16 y1][u16 r1]; the
	// color line (0 stops) sits right behind the 16-byte node.
	rad := concat([]byte{6, 0, 0, 16, 0, 0, 0, 0, 0, 100, 0, 200, 0, 0, 1, 0x2C}, []byte{0, 0, 0})
	r1p, _, err := ParsePaintRadialGradient(rad)
	if err != nil {
		t.Fatalf("ParsePaintRadialGradient: %v", err)
	}
	radv := append([]byte{7}, rad[1:]...)
	radv = append(radv, 0, 0, 0, 4)
	r2, _, err := ParsePaintVarRadialGradient(radv)
	if err != nil {
		t.Fatalf("ParsePaintVarRadialGradient: %v", err)
	}
	if r1p.X0 != r2.X0 || r1p.Y0 != r2.Y0 || r1p.Radius0 != r2.Radius0 ||
		r1p.X1 != r2.X1 || r1p.Y1 != r2.Y1 || r1p.Radius1 != r2.Radius1 {
		t.Fatalf("radial fold mismatch: %+v vs %+v", r1p, r2)
	}
}

// TestUsesForegroundScan pins the static 0xFFFF scan over the root graph.
func TestUsesForegroundScan(t *testing.T) {
	// Solid with the foreground sentinel.
	b := newTblB()
	b.colrV1()
	b.baseGlyphList("bgl", []bglRec{{0, "root"}})
	b.pGlyph("root", "s", 1)
	b.pSolid("s", 0xFFFF, 16384)
	hit, err := UsesForeground(parseB(t, b), 0)
	if err != nil || !hit {
		t.Fatalf("fg solid: hit=%v err=%v", hit, err)
	}
	// Gradient with a foreground stop.
	b2 := newTblB()
	b2.colrV1()
	b2.baseGlyphList("bgl", []bglRec{{0, "root"}})
	b2.pGlyph("root", "lg", 1)
	b2.pLinear("lg", "cl", [6]int16{0, 0, 1000, 0, 0, 0})
	b2.colorLine("cl", 0, []colorLineLit{{0, 0, 16384}, {16384, 0xFFFF, 16384}})
	hit, err = UsesForeground(parseB(t, b2), 0)
	if err != nil || !hit {
		t.Fatalf("fg gradient stop: hit=%v err=%v", hit, err)
	}
	// Palette-only graph: no foreground anywhere.
	b3 := newTblB()
	b3.colrV1()
	b3.baseGlyphList("bgl", []bglRec{{0, "root"}})
	b3.pGlyph("root", "s", 1)
	b3.pSolid("s", 0, 16384)
	hit, err = UsesForeground(parseB(t, b3), 0)
	if err != nil || hit {
		t.Fatalf("palette-only: hit=%v err=%v", hit, err)
	}
	// A root outside the base glyph list is an error, not a silent false.
	if _, err := UsesForeground(parseB(t, b3), 99); err == nil {
		t.Fatal("missing root must error")
	}
}

// TestPaintClipFillGradient pins the Skia paint-through semantics (RFC 0036 M3 review, deviation B-6): a
// structural child under PaintGlyph paints the whole clipped region — the glyph outline acts as a mask and
// a gradient reached through transforms composites through it. This is the U+1F525 graph shape (PaintGlyph →
// Transform → gradient) that rendered blank under the path-clearing reading.
func TestPaintClipFillGradient(t *testing.T) {
	b := newTblB()
	b.colrV1()
	b.baseGlyphList("bgl", []bglRec{{0, "root"}})
	b.pGlyph("root", "transf", 1)
	b.pTransform("transf", "lg", [6]float32{1, 0, 0, 1, 0, 0})
	b.pLinear("lg", "cl", [6]int16{0, 0, 1000, 0, 0, -1000})
	b.colorLine("cl", 0, []colorLineLit{{0, 0, 16384}, {16384, 1, 16384}})
	os := outlines{1: Outline{square(500, 500, 900, 900)}}
	c := paintFixture(t, b.finish(), 0, os, nil, trialBase)
	// Interior pixels: (10.5,5.5) ↔ font (525,700) t=0.525 → (121,0,134); (17.5,5.5) ↔ t=0.875 → (32,0,223).
	if got := pxAt(c, 10, 5); got != [4]uint8{121, 0, 134, 255} {
		t.Fatalf("clip fill at t=0.525 = %v, want the M1 golden shifted to t=0.525", got)
	}
	if got := pxAt(c, 17, 5); got != [4]uint8{32, 0, 223, 255} {
		t.Fatalf("clip fill at t=0.875 = %v, want the gradient tail", got)
	}
	if pxAt(c, 10, 5) == pxAt(c, 17, 5) {
		t.Fatal("gradient flattened through the clip (the U+1F525 repro evidence)")
	}
	// The mask, not the gradient, bounds the ink: samples outside the glyph stay clean.
	if inkAt(c, 2, 5) || inkAt(c, 17, 15) {
		t.Fatal("clip fill leaked outside the glyph mask")
	}
}

// TestPaintClipEmptyGlyphMasksAll pins the amendment's boundary: a PaintGlyph whose outline slot is empty
// masks its subtree out entirely (Skia clipPath of an empty path), never painting through an ancestor clip.
func TestPaintClipEmptyGlyphMasksAll(t *testing.T) {
	b := newTblB()
	b.colrV1()
	b.baseGlyphList("bgl", []bglRec{{0, "root"}})
	b.pGlyph("root", "ll", 1)
	b.pLayers("ll", 0, 1)
	b.layersList("layerlist", []string{"inner"})
	b.pGlyph("inner", "transf", 2)
	b.pTransform("transf", "lg", [6]float32{1, 0, 0, 1, 0, 0})
	b.pLinear("lg", "cl", [6]int16{0, 0, 1000, 0, 0, -1000})
	b.colorLine("cl", 0, []colorLineLit{{0, 0, 16384}, {16384, 1, 16384}})
	os := outlines{1: Outline{square(0, 0, 1000, 1000)}} // gid 2 intentionally has no outline slot
	c := paintFixture(t, b.finish(), 0, os, nil, trialBase)
	if _, _, _, _, ok := inkBox(c); ok {
		t.Fatal("empty-outline PaintGlyph let the gradient paint through the parent clip")
	}
}

// parseB parses one assembled table.
func parseB(t *testing.T, b *tblB) *Table {
	t.Helper()
	p, err := ParseCOLR(b.finish())
	if err != nil {
		t.Fatalf("ParseCOLR: %v", err)
	}
	return &p
}

// itoa keeps the byte-builder names unique without dragging fmt into the test file.
func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var b [8]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b[i:])
}

// f32bytes encodes a float32 as big-endian 16.16 fixed bytes.
func f32bytes(v float32) []byte {
	u := uint32(int32(v * 65536))
	return []byte{byte(u >> 24), byte(u >> 16), byte(u >> 8), byte(u)}
}

// concat joins byte slices for fixture literals.
func concat(parts ...[]byte) []byte {
	out := []byte{}
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}
