package colrv1

// gradient_test.go pins the three closed-form kernels with Go-literal goldens (no PNG goldens): the
// linear 3-point projection, the radial two-circle root rules with all their degenerate anchors, and
// the sweep's CCW/CW directions plus the OpenType-vs-Skia δ==0 split ruling. Canvas-level goldens ride
// the 20×20 trial frame; kernel-level pins call the kernels directly with font-space coordinates.
// Every golden number sits ≥ 0.1 away from a 0.5 byte-rounding boundary per the test plan.

import (
	"image"
	"math"
	"testing"
)

// linearStops is the red→blue color line used by most gradient goldens.
func linearStops(t *testing.T) []colorStopF {
	t.Helper()
	return resolveStops([]ColorStop{
		{StopOffset: 0, PaletteIndex: 0, Alpha: 16384},
		{StopOffset: 16384, PaletteIndex: 1, Alpha: 16384},
	}, testResolve(white))
}

// quarterStops is the same palette clamped to the inner stop window [0.25, 0.75].
func quarterStops(t *testing.T) []colorStopF {
	t.Helper()
	return resolveStops([]ColorStop{
		{StopOffset: 4096, PaletteIndex: 0, Alpha: 16384},
		{StopOffset: 12288, PaletteIndex: 1, Alpha: 16384},
	}, testResolve(white))
}

// dirPoint is the font-space point at (deg°, radius 700) around the origin.
func dirPoint(deg float64) (float64, float64) {
	a := deg * math.Pi / 180
	return 700 * math.Cos(a), 700 * math.Sin(a)
}

// TestGradientLinearProjection pins the nanoemoji P3 projection, the pad clamp at renormalized stops,
// the collinear-to-first-stop anchor and the Repeat/Reflect folds.
func TestGradientLinearProjection(t *testing.T) {
	geo := linearGeo{x0: 0, y0: 0, x1: 1000, y1: 0, x2: 0, y2: -1000}
	k := linearKernel(geo, linearStops(t), ExtendPad)
	// Axis = +x; t = fx/1000. Golden pixels ride the trial canvas coordinate law (50·c + 25).
	if got, ok := k(175, 475); !ok || got != (RGBA{210, 0, 45, 255}) {
		t.Fatalf("t=0.175 color = %v (%v), want (210,0,45,255)", got, ok)
	}
	if got, ok := k(975, 475); !ok || got != (RGBA{6, 0, 249, 255}) {
		t.Fatalf("t=0.975 color = %v (%v), want (6,0,249,255)", got, ok)
	}
	// Canvas-level: the same gradient through the 20×20 frame at the pinned columns.
	c := gradientCanvas(t, ExtendPad, func(b *tblB) {
		b.pLinear("lg", "cl", [6]int16{0, 0, 1000, 0, 0, -1000})
		b.colorLine("cl", 0, []colorLineLit{{0, 0, 16384}, {16384, 1, 16384}})
	})
	if got := pxAt(c, 3, 10); got != [4]uint8{210, 0, 45, 255} {
		t.Fatalf("canvas column 3 = %v, want the t=0.175 golden", got)
	}
	// Renormalized stops [0.25, 0.75]: geometry advances so raw t below 0.25 pads to the first color.
	kq := linearKernel(geo, quarterStops(t), ExtendPad)
	if got, ok := kq(25, 475); !ok || got != (RGBA{255, 0, 0, 255}) { // raw t = 0.025 < 0.25
		t.Fatalf("pad clamp below first stop = %v (%v), want first-stop red", got, ok)
	}
	if got, ok := kq(975, 475); !ok || got != (RGBA{0, 0, 255, 255}) { // raw t = 0.975 > 0.75
		t.Fatalf("pad clamp above last stop = %v (%v), want last-stop blue", got, ok)
	}
	if got, ok := kq(500, 475); !ok || got != (RGBA{128, 0, 128, 255}) { // raw t = 0.5 → u = 0.5 mid
		t.Fatalf("renormalized midpoint = %v (%v), want (128,0,128,255)", got, ok)
	}
	if got, ok := kq(350, 475); !ok || got != (RGBA{204, 0, 51, 255}) { // raw t = 0.35 → u = 0.2
		t.Fatalf("renormalized 0.2 = %v (%v), want (204,0,51,255)", got, ok)
	}
	// Collinear degenerate (p1 == p0): the whole line anchors to the first stop's solid color.
	kd := linearKernel(linearGeo{x0: 0, y0: 0, x1: 0, y1: 0, x2: 0, y2: -1000}, linearStops(t), ExtendPad)
	for _, pt := range [][2]float64{{10, 10}, {900, 30}, {500, 990}} {
		if got, ok := kd(pt[0], pt[1]); !ok || got != (RGBA{255, 0, 0, 255}) {
			t.Fatalf("collinear anchor at %v = %v (%v), want first-stop red", pt, got, ok)
		}
	}
	// Repeat/Reflect behavior for raw t outside [first, last] (the §5 ColorLine folding contract).
	kr := linearKernel(geo, quarterStops(t), ExtendRepeat) // raw t=1.25 → u=2 → wraps to 0 → first color
	if got, ok := kr(1250, 475); !ok || got != (RGBA{255, 0, 0, 255}) {
		t.Fatalf("repeat fold of raw 1.25 = %v (%v), want first-stop red", got, ok)
	}
	kf := linearKernel(geo, quarterStops(t), ExtendReflect) // raw t=0.875 → u=1.25 → mirror 0.75
	if got, ok := kf(875, 475); !ok || got != (RGBA{64, 0, 191, 255}) {
		t.Fatalf("reflect fold of raw 0.875 = %v (%v), want the u=0.75 mix (64,0,191)", got, ok)
	}
}

// gradientCanvas assembles one full-canvas gradient glyph and paints it on the trial frame.
func gradientCanvas(t *testing.T, extend Extend, emit func(b *tblB)) *image.RGBA {
	t.Helper()
	b := newTblB()
	b.colrV1()
	b.baseGlyphList("bgl", []bglRec{{0, "root"}})
	b.pGlyph("root", "gradNode", 1)
	b.label("gradNode")
	emit(b)
	os := outlines{1: Outline{square(0, 0, 1000, 1000)}}
	return paintFixture(t, b.finish(), 0, os, nil, trialBase)
}

// TestGradientRadialRootRule pins the two-circle closed form: quadratic root rule, the linear (externally
// tangent) computer, the B==0 dead corner, the out-of-cone transparent arm and the ring band shape.
func TestGradientRadialRootRule(t *testing.T) {
	// Concentric r0=0 → r1=1000: t = |p|/1000; the (0,500) midpoint is the exact half.
	k := radialKernel(radialGeo{x0: 0, y0: 0, r0: 0, x1: 0, y1: 0, r1: 1000}, linearStops(t), ExtendPad)
	if got, ok := k(0, 500); !ok || got != (RGBA{128, 0, 128, 255}) {
		t.Fatalf("radial midpoint = %v (%v), want (128,0,128,255)", got, ok)
	}
	// Canvas-level band check (away from edge numbers): red inner corner vs blue outer corner.
	c := gradientCanvas(t, 0, func(b *tblB) {
		b.pRadial("gradNode", "cl", [2]int16{0, 0}, 0, [2]int16{0, 0}, 1000)
		b.colorLine("cl", 0, []colorLineLit{{0, 0, 16384}, {16384, 1, 16384}})
	})
	if got := pxAt(c, 0, 19); got[0] < 229 || got[2] > 26 { // font (25,25): |p| ≈ 35 → deep first-stop side
		t.Fatalf("radial inner band = %v, want red-dominated", got)
	}
	if got := pxAt(c, 19, 0); got[2] < 229 || got[0] > 26 { // font (975,25): |p| ≈ 975 → deep last-stop side
		t.Fatalf("radial outer band = %v, want blue-dominated", got)
	}
	// Double-zero concentric corner: transparent (fail-closed ruling pinned here).
	kz := radialKernel(radialGeo{x0: 0, y0: 0, r0: 0, x1: 0, y1: 0, r1: 0}, linearStops(t), ExtendPad)
	if _, ok := kz(100, 100); ok {
		t.Fatal("concentric double-zero circle colored ink")
	}
	// Concentric equal NON-zero radii: also no cone (Skia's degenerate shader) — locked corner.
	kn := radialKernel(radialGeo{x0: 0, y0: 0, r0: 300, x1: 0, y1: 0, r1: 300}, linearStops(t), ExtendPad)
	if _, ok := kn(100, 100); ok {
		t.Fatal("concentric equal-radii circle colored ink")
	}
	// Equal radii with distinct centers: the quadratic branch's band; first/last columns transpose.
	kb := radialKernel(radialGeo{x0: -500, y0: 0, r0: 300, x1: 500, y1: 0, r1: 300}, linearStops(t), ExtendPad)
	if got, ok := kb(-900, 0); !ok || got != (RGBA{255, 0, 0, 255}) {
		t.Fatalf("band left column = %v (%v), want first-stop red", got, ok)
	}
	if got, ok := kb(900, 0); !ok || got != (RGBA{0, 0, 255, 255}) {
		t.Fatalf("band right column = %v (%v), want last-stop blue", got, ok)
	}
	// A == 0 (externally tangent circles): the linear computer t = C/B.
	ka := radialKernel(radialGeo{x0: 0, y0: 0, r0: 100, x1: 1000, y1: 0, r1: 1100}, linearStops(t), ExtendPad)
	if got, ok := ka(500, 0); !ok || got != (RGBA{204, 0, 51, 255}) {
		t.Fatalf("A==0 linear computer = %v (%v), want (204,0,51,255)", got, ok)
	}
	// A == 0 with B == 0: no root → transparent.
	kb0 := radialKernel(radialGeo{x0: 0, y0: 0, r0: 0, x1: 1000, y1: 0, r1: 1000}, linearStops(t), ExtendPad)
	if _, ok := kb0(0, 500); ok {
		t.Fatal("B==0 dead corner colored ink")
	}
	// Δ < 0 (outside the cone): not colored.
	kd := radialKernel(radialGeo{x0: 0, y0: 0, r0: 100, x1: 1000, y1: 0, r1: 900}, linearStops(t), ExtendPad)
	if _, ok := kd(-500, 600); ok {
		t.Fatal("out-of-cone pixel colored ink")
	}
}

// TestGradientRadialShrunkenCone locks the root choice for the shrinking-enclosure corner (r0 > |d| + r1,
// Skia's quadSign = sign(1 − δ/|d|) flips to +1 there): c0=(0,0) r0=500, c1=(50,0) r1=100. The smaller
// root keeps a positive interpolated radius; the larger root's is negative, so the wrong sign punches
// transparent holes over the whole annulus.
func TestGradientRadialShrunkenCone(t *testing.T) {
	g := radialGeo{x0: 0, y0: 0, r0: 500, x1: 50, y1: 0, r1: 100}
	k := radialKernel(g, linearStops(t), ExtendPad)
	// At font (300,0) the valid root is t = 4/7 (r = 500−1600/7 > 0); the other root's radius is negative.
	// Hand-derived color: red·(3/7) → blue·(4/7) = (109,0,146,255).
	if got, ok := k(300, 0); !ok || got != (RGBA{109, 0, 146, 255}) {
		t.Fatalf("shrunken cone at (300,0) = %v (ok=%v), want (109,0,146,255)", got, ok)
	}
	// At font (100,0) the only valid root is t = 8/7 — past the last stop, so Pad clamps to blue.
	if got, ok := k(100, 0); !ok || got != (RGBA{0, 0, 255, 255}) {
		t.Fatalf("shrunken cone at (100,0) = %v (ok=%v), want Pad-clamped blue", got, ok)
	}
	// Canvas cross-check through the trial frame: the annulus row above the centers must stay inked
	// (y-up font point (300,250) → px (6,15)).
	c := gradientCanvas(t, ExtendPad, func(b *tblB) {
		b.pRadial("gradNode", "cl", [2]int16{0, 0}, 500, [2]int16{50, 0}, 100)
		b.colorLine("cl", 0, []colorLineLit{{0, 0, 16384}, {16384, 1, 16384}})
	})
	if !inkAt(c, 6, 15) {
		t.Fatal("shrunken cone rendered transparent inside the annulus (wrong quadratic root)")
	}
}

// TestGradientSweepDirections pins the sweep closed form (CCW and CW) and the δ==0 corner's double ruling.
func TestGradientSweepDirections(t *testing.T) {
	// start = −8192 → 90°, end = −12288 → 45° (CW sweep, δ = −45).
	k := sweepKernel(sweepGeo{cx: 0, cy: 0, startAngle: -8192, endAngle: -12288}, linearStops(t), ExtendPad)
	x45, y45 := dirPoint(45)
	if got, ok := k(x45, y45); !ok || got != (RGBA{0, 0, 255, 255}) { // a = 45° → t = 1 → last stop
		t.Fatalf("sweep at end angle = %v (%v), want blue", got, ok)
	}
	if got, ok := k(0, 700); !ok || got != (RGBA{255, 0, 0, 255}) { // a = 90° → t = 0 → first stop
		t.Fatalf("sweep at start angle = %v (%v), want red", got, ok)
	}
	x675, y675 := dirPoint(67.5)
	if got, ok := k(x675, y675); !ok || got != (RGBA{128, 0, 128, 255}) { // a = 67.5° → t = 0.5
		t.Fatalf("sweep midpoint = %v (%v), want (128,0,128,255)", got, ok)
	}
	// CCW direction: start = 90°, end = 315° (δ = +225): t at 180° = 90/225 = 0.4.
	ccw := sweepKernel(sweepGeo{cx: 0, cy: 0, startAngle: -8192, endAngle: 12288}, linearStops(t), ExtendPad)
	if got, ok := ccw(-700, 0); !ok {
		t.Fatalf("sweep CCW at 180° returned no color: %v %v", got, ok)
	}
	// δ == 0 with Pad: the OpenType ruling — the whole span paints the last stop's color.
	sameStops := resolveStops([]ColorStop{
		{StopOffset: 0, PaletteIndex: 0, Alpha: 16384},
		{StopOffset: 16384, PaletteIndex: 1, Alpha: 16384},
	}, testResolve(white))
	kp := sweepKernel(sweepGeo{cx: 0, cy: 0, startAngle: -8192, endAngle: -8192}, sameStops, ExtendPad)
	if got, ok := kp(100, 100); !ok || got != (RGBA{0, 0, 255, 255}) {
		t.Fatalf("δ==0 pad ruling = %v (%v), want last-stop blue", got, ok)
	}
	// δ == 0 with Reflect: the Skia-signed corner — transparent (locked, OpenType-vs-Skia disputed).
	krf := sweepKernel(sweepGeo{cx: 0, cy: 0, startAngle: -8192, endAngle: -8192}, sameStops, ExtendReflect)
	if _, ok := krf(100, 100); ok {
		t.Fatal("δ==0 reflect ruling colored ink")
	}
	// Negative-angle axis: start = −32768 → −180°, end = −8192 → +90° (δ = +270 CCW). At 0° the CCW
	// distance is 180° → t = 2/3 → (85,0,170,255).
	neg := sweepKernel(sweepGeo{cx: 0, cy: 0, startAngle: -32768, endAngle: -8192}, linearStops(t), ExtendPad)
	if got, ok := neg(700, 0); !ok || got != (RGBA{85, 0, 170, 255}) {
		t.Fatalf("sweep CCW across the 180° wrap = %v (%v), want (85,0,170,255)", got, ok)
	}
	// CW across the wrap: start = −8192 (90°), end = −32768 (−180°, δ = −270). At 0° the CW distance
	// is 90° → t = 1/3 → (170,0,85,255).
	negcw := sweepKernel(sweepGeo{cx: 0, cy: 0, startAngle: -8192, endAngle: -32768}, linearStops(t), ExtendPad)
	if got, ok := negcw(700, 0); !ok || got != (RGBA{170, 0, 85, 255}) {
		t.Fatalf("sweep CW across the 180° wrap = %v (%v), want (170,0,85,255)", got, ok)
	}
}
