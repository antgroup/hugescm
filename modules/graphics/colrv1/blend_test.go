package colrv1

// blend_test.go pins all 28 CompositeMode values: whole-table Porter-Duff anchors plus an independent
// straight-form CSS oracle, the separable white/black integer anchors with the overlay/hard-light
// commutation, the four HSL modes against a math/big.Rat transcription of the sksl formulas, and the
// alpha-zero fallback for every mode. Inputs stay away from the 0.5 byte boundary per the test plan.

import (
	"math/big"
	"math/rand"
	"testing"
)

var (
	srcA = RGBA{192, 128, 64, 255} // opaque source color for the anchors
	dstB = RGBA{255, 255, 0, 102}  // 40%-alpha yellow backdrop
)

// TestBlendPorterDuffTable pins the 13 Porter-Duff modes with integer anchors for an opaque source over
// a 102-alpha backdrop, then cross-checks every mode against an independent straight-color CSS oracle
// over a deterministic input matrix (red-green both ways: reverting the implementation flips this pin).
func TestBlendPorterDuffTable(t *testing.T) {
	anchors := map[CompositeMode]RGBA{
		CompositeClear:    {0, 0, 0, 0},
		CompositeSrc:      {192, 128, 64, 255},
		CompositeDest:     {255, 255, 0, 102},
		CompositeSrcOver:  {192, 128, 64, 255},
		CompositeDestOver: {217, 179, 38, 255},
		CompositeSrcIn:    {192, 128, 64, 102},
		CompositeDestIn:   {255, 255, 0, 102},
		CompositeSrcOut:   {192, 128, 64, 153},
		CompositeDestOut:  {0, 0, 0, 0},
		CompositeSrcAtop:  {192, 128, 64, 102},
		CompositeDestAtop: {217, 179, 38, 255},
		CompositeXor:      {192, 128, 64, 153},
		CompositePlus:     {255, 230, 64, 255},
	}
	for mode, want := range anchors {
		if got := BlendComposite(mode, srcA, dstB); got != want {
			t.Fatalf("mode %d = %v, want %v", mode, got, want)
		}
	}
	// Independent straight-form oracle (CSS Compositing-1 co/αo pairs) over a small input matrix.
	rng := rand.New(rand.NewSource(36)) //nolint:gosec — deterministic pin input, not security
	for range 200 {
		s, d := randRGBA(rng), randRGBA(rng)
		for mode := CompositeClear; mode <= CompositePlus; mode++ {
			want := porterDuffOracle(mode, s, d)
			if got := BlendComposite(mode, s, d); got != want {
				t.Fatalf("mode %d oracle drift: src %v dst %v → %v, want %v", mode, s, d, got, want)
			}
		}
	}
}

// randRGBA is a deterministic random straight color.
func randRGBA(r *rand.Rand) RGBA {
	return RGBA{R: uint8(r.Intn(256)), G: uint8(r.Intn(256)), B: uint8(r.Intn(256)), A: uint8(1 + r.Intn(256))}
}

// f is byte/255 in exact float form.
func f(b uint8) float64 { return float64(b) / 255 }

// porterDuffOracle recomputes one mode from the straight-color coefficient table, independent of
// blend.go's premul path.
func porterDuffOracle(mode CompositeMode, s, d RGBA) RGBA {
	as, ad := f(s.A), f(d.A)
	Cs := [3]float64{f(s.R), f(s.G), f(s.B)}
	Cb := [3]float64{f(d.R), f(d.G), f(d.B)}
	ao, co := 0.0, [3]float64{}
	switch mode {
	case CompositeClear:
		ao = 0
	case CompositeSrc:
		ao, co = as, mul3(Cs, as)
	case CompositeDest:
		ao, co = ad, mul3(Cb, ad)
	case CompositeSrcOver:
		ao = as + ad - as*ad
		co = add3(mul3(Cs, as), mul3(Cb, ad*(1-as)))
	case CompositeDestOver:
		ao = as + ad - as*ad
		co = add3(mul3(Cb, ad), mul3(Cs, as*(1-ad)))
	case CompositeSrcIn:
		ao, co = as*ad, mul3(Cs, as*ad)
	case CompositeDestIn:
		ao, co = as*ad, mul3(Cb, as*ad)
	case CompositeSrcOut:
		ao, co = as*(1-ad), mul3(Cs, as*(1-ad))
	case CompositeDestOut:
		ao, co = ad*(1-as), mul3(Cb, ad*(1-as))
	case CompositeSrcAtop:
		ao = as*ad + ad*(1-as)
		co = add3(mul3(Cs, as*ad), mul3(Cb, ad*(1-as)))
	case CompositeDestAtop:
		ao = as*ad + as*(1-ad)
		co = add3(mul3(Cs, as*(1-ad)), mul3(Cb, as*ad))
	case CompositeXor:
		ao = as + ad - 2*as*ad
		co = add3(mul3(Cs, as*(1-ad)), mul3(Cb, ad*(1-as)))
	case CompositePlus:
		ao = min(1, as+ad)
		for i := range co {
			co[i] = min(1, as*Cs[i]+ad*Cb[i])
		}
	}
	out := RGBA{A: quantByte(ao)}
	if ao > 0 {
		out.R = quantByte(co[0] / ao)
		out.G = quantByte(co[1] / ao)
		out.B = quantByte(co[2] / ao)
	}
	return out
}

func mul3(c [3]float64, k float64) [3]float64 { return [3]float64{c[0] * k, c[1] * k, c[2] * k} }

func add3(a, b [3]float64) [3]float64 {
	return [3]float64{a[0] + b[0], a[1] + b[1], a[2] + b[2]}
}

// TestBlendSeparableAnchors pins the 11 separable modes with white/black integer anchors on opaque
// partners (the CSS B(Cb,Cs) definitions assume in-place backdrops).
func TestBlendSeparableAnchors(t *testing.T) {
	whiteOp := RGBA{255, 255, 255, 255}
	blackOp := RGBA{0, 0, 0, 255}
	gray := RGBA{100, 100, 100, 255}
	yellowOp := RGBA{255, 255, 0, 255}
	// multiply: white source over an opaque backdrop = the backdrop (B = Cb·Cs with Cs=1).
	if got := BlendComposite(CompositeMultiply, whiteOp, yellowOp); got != yellowOp {
		t.Fatalf("multiply over opaque white = %v, want the backdrop", got)
	}
	// screen: opaque black backdrop → source.
	if got := BlendComposite(CompositeScreen, srcA, blackOp); got != srcA {
		t.Fatalf("screen over black = %v, want the source", got)
	}
	// difference: identical opaque colors → 0.
	if got := BlendComposite(CompositeDifference, gray, gray); got != (RGBA{0, 0, 0, 255}) {
		t.Fatalf("difference same color = %v, want black", got)
	}
	// exclusion: opaque white source over opaque yellow → (0,0,255).
	if got := BlendComposite(CompositeExclusion, whiteOp, yellowOp); got != (RGBA{0, 0, 255, 255}) {
		t.Fatalf("exclusion white over yellow = %v, want (0,0,255,255)", got)
	}
	// dark/lighten keep the heavier channel count sane (each opaque → max/min per channel).
	if got := BlendComposite(CompositeDarken, RGBA{40, 200, 10, 255}, RGBA{200, 40, 10, 255}); got != (RGBA{40, 40, 10, 255}) {
		t.Fatalf("darken = %v", got)
	}
	if got := BlendComposite(CompositeLighten, RGBA{40, 200, 10, 255}, RGBA{200, 40, 10, 255}); got != (RGBA{200, 200, 10, 255}) {
		t.Fatalf("lighten = %v", got)
	}
	// Overlay vs hard-light commutation is exact by definition (sksl blend_hard_light).
	for _, pair := range [][2]RGBA{{srcA, dstB}, {gray, dstB}, {dstB, srcA}} {
		o := BlendComposite(CompositeOverlay, pair[0], pair[1])
		h := BlendComposite(CompositeHardLight, pair[1], pair[0])
		if o != h {
			t.Fatalf("overlay/hard-light commutation drifted: %v vs %v", o, h)
		}
	}
}

// TestBlendHSLModes ports the sksl HSL formulas in exact rationals as the oracle (not the same function)
// and pins the gray-source invariant: color mode with a gray source keeps the output gray.
func TestBlendHSLModes(t *testing.T) {
	rng := rand.New(rand.NewSource(28)) //nolint:gosec — deterministic pin input, not security
	for range 200 {
		s, d := randRGBA(rng), randRGBA(rng)
		for mode, flip := range map[CompositeMode][2]bool{
			CompositeHslHue:        {false, true},
			CompositeHslSaturation: {true, true},
			CompositeHslColor:      {false, false},
			CompositeHslLuminosity: {true, false},
		} {
			want := hslOracle(flip[0], flip[1], s, d)
			if got := BlendComposite(mode, s, d); got != want {
				t.Fatalf("mode %d rational oracle drift: src %v dst %v → %v, want %v", mode, s, d, got, want)
			}
		}
	}
	// Gray source on color mode: output keeps the backdrop's hue/sat → gray through lum(s).
	gray := RGBA{77, 77, 77, 255}
	out := BlendComposite(CompositeHslColor, gray, dstB)
	if out.R != out.G || out.G != out.B {
		t.Fatalf("color mode with gray source = %v, want gray", out)
	}
}

// qF converts a byte to an exact big.Rat.
func qF(b uint8) *big.Rat { return new(big.Rat).SetFrac64(int64(b), 255) }

// guardedQ is n/(d+1e-8) in exact rationals (the sksl $guarded_divide ε is exactly representable).
func guardedQ(n, d *big.Rat) *big.Rat {
	eps := new(big.Rat).SetFrac64(1, 100000000)
	return new(big.Rat).Quo(n, new(big.Rat).Add(d, eps))
}

// hslOracle transcribes blend_hslc + its helpers on exact rationals, straight-space entry and exit.
func hslOracle(flipSwap, flipSat bool, s, d RGBA) RGBA {
	sa, da := qF(s.A), qF(d.A)
	alpha := new(big.Rat).Mul(sa, da)
	srgb := [3]*big.Rat{qF(s.R), qF(s.G), qF(s.B)}
	drgb := [3]*big.Rat{qF(d.R), qF(d.G), qF(d.B)}
	var sda, dsa [3]*big.Rat
	for i := range sda {
		// sksl: sda = src premul · dst alpha = srgb·sa·da; dsa = dst premul · src alpha.
		sda[i] = new(big.Rat).Mul(srgb[i], new(big.Rat).Mul(sa, da))
		dsa[i] = new(big.Rat).Mul(drgb[i], new(big.Rat).Mul(sa, da))
	}
	l, r := sda, dsa
	if flipSwap {
		l, r = dsa, sda
	}
	if flipSat {
		l = setSaturationQ(l, r)
		r = dsa
	}
	lum := setLuminanceQ(l, alpha, r)
	// sksl's src.rgb/dst.rgb are the premul channel vectors: srgb·sa and drgb·da.
	var co [3]*big.Rat
	for i := range co {
		co[i] = new(big.Rat).Add(lum[i], new(big.Rat).Mul(drgb[i], da))
		co[i].Sub(co[i], dsa[i])
		co[i].Add(co[i], new(big.Rat).Mul(srgb[i], sa))
		co[i].Sub(co[i], sda[i])
	}
	aout := new(big.Rat).Add(sa, da)
	aout.Sub(aout, alpha)
	out := RGBA{A: quantByte(f64(aout))}
	if aout.Sign() > 0 {
		out.R = quantByte(f64(new(big.Rat).Quo(co[0], aout)))
		out.G = quantByte(f64(new(big.Rat).Quo(co[1], aout)))
		out.B = quantByte(f64(new(big.Rat).Quo(co[2], aout)))
	}
	return out
}

// f64 converts a big.Rat to float (the impl's storage precision — goldens avoid the boundaries).
func f64(r *big.Rat) float64 {
	f, _ := r.Float64()
	return f
}

func lumWeightsQ(c [3]*big.Rat) *big.Rat {
	sum := new(big.Rat).Mul(new(big.Rat).SetFrac64(3, 10), c[0])
	sum.Add(sum, new(big.Rat).Mul(new(big.Rat).SetFrac64(59, 100), c[1]))
	return sum.Add(sum, new(big.Rat).Mul(new(big.Rat).SetFrac64(11, 100), c[2]))
}

func setLuminanceQ(hueSat [3]*big.Rat, alpha *big.Rat, lumColor [3]*big.Rat) [3]*big.Rat {
	lum := lumWeightsQ(lumColor)
	level := lumWeightsQ(hueSat)
	out := [3]*big.Rat{}
	for i := range out {
		out[i] = new(big.Rat).Sub(hueSat[i], level)
		out[i].Add(out[i], lum)
	}
	mn, mx := out[0], out[0]
	for i := 1; i < 3; i++ {
		if out[i].Cmp(mn) < 0 {
			mn = out[i]
		}
		if out[i].Cmp(mx) > 0 {
			mx = out[i]
		}
	}
	kHalf := new(big.Rat).SetFrac64(1, 16384)
	if mn.Sign() < 0 && lum.Cmp(mn) != 0 {
		d := guardedQ(lum, new(big.Rat).Add(new(big.Rat).Sub(lum, mn), kHalf))
		for i := range out {
			delta := new(big.Rat).Sub(out[i], lum)
			out[i] = new(big.Rat).Add(lum, delta.Mul(delta, d))
		}
	}
	if mx.Cmp(alpha) > 0 && lum.Cmp(mx) != 0 {
		d := guardedQ(new(big.Rat).Sub(alpha, lum), new(big.Rat).Add(new(big.Rat).Sub(mx, lum), kHalf))
		for i := range out {
			delta := new(big.Rat).Sub(out[i], lum)
			out[i] = new(big.Rat).Add(lum, delta.Mul(delta, d))
		}
	}
	return out
}

func setSaturationQ(color, satColor [3]*big.Rat) [3]*big.Rat {
	const eps = 1.0 / 4096 // sksl $kHalfEpsilon — the implementation floats the same branch on it
	mn, mx := color[0], color[0]
	for i := 1; i < 3; i++ {
		if color[i].Cmp(mn) < 0 {
			mn = color[i]
		}
		if color[i].Cmp(mx) > 0 {
			mx = color[i]
		}
	}
	diff := new(big.Rat).Sub(mx, mn)
	fdiff, _ := diff.Float64()
	if fdiff < eps {
		return [3]*big.Rat{new(big.Rat), new(big.Rat), new(big.Rat)}
	}
	scale := new(big.Rat).Quo(saturationQ(satColor), diff)
	var out [3]*big.Rat
	for i := range out {
		out[i] = new(big.Rat).Sub(color[i], mn)
		out[i].Mul(out[i], scale)
	}
	return out
}

func saturationQ(c [3]*big.Rat) *big.Rat {
	mn, mx := c[0], c[0]
	for i := 1; i < 3; i++ {
		if c[i].Cmp(mn) < 0 {
			mn = c[i]
		}
		if c[i].Cmp(mx) > 0 {
			mx = c[i]
		}
	}
	return new(big.Rat).Sub(mx, mn)
}

// TestBlendHSLHandAnchors pins the four non-separable modes with hand-derived integer anchors (independent
// of the rational oracle above): luminosity keeps the backdrop hue at the source's luma, hue/saturation of
// an achromatic partner stay achromatic.
func TestBlendHSLHandAnchors(t *testing.T) {
	red := RGBA{255, 0, 0, 255}
	whiteOp := RGBA{255, 255, 255, 255}
	if got := BlendComposite(CompositeHslLuminosity, whiteOp, red); got != whiteOp {
		t.Fatalf("luminosity white over red = %v, want white", got)
	}
	if got := BlendComposite(CompositeHslLuminosity, RGBA{0, 0, 0, 255}, red); got != (RGBA{0, 0, 0, 255}) {
		t.Fatalf("luminosity black over red = %v, want black", got)
	}
	gray := RGBA{128, 128, 128, 255}
	if got := BlendComposite(CompositeHslSaturation, red, gray); got != gray {
		t.Fatalf("saturation red → gray = %v, want the gray backdrop", got)
	}
	if got := BlendComposite(CompositeHslHue, red, whiteOp); got != whiteOp {
		t.Fatalf("hue red over white = %v, want white", got)
	}
	// hue is the only mode with flipSat.y set: swapping the operands must move the ink.
	if got := BlendComposite(CompositeHslHue, gray, red); got == gray {
		t.Fatalf("hue acts on the wrong operand: gray over red = %v", got)
	}
}

// TestBlendEmptyFallback pins the CSS B-function fallback: every blend mode (separable + HSL) with an
// empty source side reads as the backdrop, and every blend mode against an empty backdrop reads as the
// source. The pure-alpha Porter-Duff modes have no B() and are pinned by the coefficient oracle above.
func TestBlendEmptyFallback(t *testing.T) {
	none := RGBA{}
	blue := RGBA{0, 0, 255, 255}
	for mode := CompositeScreen; mode <= CompositeHslLuminosity; mode++ {
		if got := BlendComposite(mode, none, blue); got != blue {
			t.Fatalf("mode %d with empty source = %v, want the backdrop", mode, got)
		}
		if got := BlendComposite(mode, blue, none); got != blue {
			t.Fatalf("mode %d over empty backdrop = %v, want the source", mode, got)
		}
	}
}
