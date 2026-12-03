// blend.go implements all 28 OpenType COLR v1 CompositeMode values (13 Porter-Duff + 11 separable + 4
// non-separable HSL) as a literal port of the math in local Skia src/sksl/sksl_gpu.sksl (functions cited
// per branch below; Skia source is not copied, the formulas are rewritten). Everything computes in
// premultiplied float space — algebraically identical to the CSS Compositing-1 straight form the RFC cites —
// and the caller stores through quantByte's floor(clamp(c,0,1)·255+0.5) rule.
package colrv1

import (
	"image"
	"math"
)

// BlendComposite blends two straight-alpha colors under one CompositeMode (straight in, straight out) — the single-mode arithmetic entry the blend pins drive; the interpreter itself rides the premul layer lane.
func BlendComposite(mode CompositeMode, src, dst RGBA) RGBA {
	o := blendPremulF(mode, premulOf(src), premulOf(dst))
	return straightOf(o)
}

// premulOf converts a straight byte color into premultiplied 0..1 floats.
func premulOf(c RGBA) premulF {
	a := float64(c.A) / 255
	return premulF{float64(c.R) / 255 * a, float64(c.G) / 255 * a, float64(c.B) / 255 * a, a}
}

// straightOf un-premultiplies into straight bytes (all-zero alpha maps to fully transparent).
func straightOf(p premulF) RGBA {
	if p[3] <= 0 {
		return RGBA{}
	}
	return RGBA{
		R: quantByte(p[0] / p[3]), G: quantByte(p[1] / p[3]),
		B: quantByte(p[2] / p[3]), A: quantByte(p[3]),
	}
}

// premulF is one premultiplied color in 0..1 floats (r, g, b, a).
type premulF [4]float64

// blendPremulF applies one CompositeMode to premultiplied inputs and yields premultiplied output.
// Coordinates with sksl_gpu.sksl: porter-duff comment block :66-123, plus :125, :129-296, :300-357.
func blendPremulF(mode CompositeMode, s, d premulF) premulF {
	switch mode {
	case CompositeClear:
		return premulF{}
	case CompositeSrc:
		return s
	case CompositeDest:
		return d
	case CompositeSrcOver:
		return srcOver(s, d)
	case CompositeDestOver:
		return srcOver(d, s)
	case CompositeSrcIn:
		return porterDuff(s, d, 0, 1, 0, 0)
	case CompositeDestIn:
		return porterDuff(s, d, 0, 0, 0, 1)
	case CompositeSrcOut:
		return porterDuff(s, d, 1, -1, 0, 0)
	case CompositeDestOut:
		return porterDuff(s, d, 0, 0, 1, -1)
	case CompositeSrcAtop:
		return porterDuff(s, d, 0, 1, 1, -1)
	case CompositeDestAtop:
		return porterDuff(s, d, 1, -1, 0, 1)
	case CompositeXor:
		return porterDuff(s, d, 1, -1, 1, -1)
	case CompositePlus:
		var o premulF
		for i := range o {
			o[i] = math.Min(s[i]+d[i], 1)
		}
		return o
	case CompositeScreen:
		var o premulF
		for i := range o {
			o[i] = s[i] + (1-s[i])*d[i]
		}
		return o
	case CompositeOverlay:
		return blendOverlay(false, s, d)
	case CompositeDarken:
		return darkenLighten(s, d, false)
	case CompositeLighten:
		return darkenLighten(s, d, true)
	case CompositeColorDodge:
		return componentBlend(colorDodgeComponent, s, d)
	case CompositeColorBurn:
		return componentBlend(colorBurnComponent, s, d)
	case CompositeHardLight:
		return blendOverlay(true, s, d)
	case CompositeSoftLight:
		return blendSoftLight(s, d)
	case CompositeDifference:
		var o premulF
		for i := range [3]int{} {
			o[i] = s[i] + d[i] - 2*math.Min(s[i]*d[3], d[i]*s[3])
		}
		o[3] = s[3] + (1-s[3])*d[3]
		return o
	case CompositeExclusion:
		var o premulF
		for i := range [3]int{} {
			o[i] = d[i] + s[i] - 2*d[i]*s[i]
		}
		o[3] = s[3] + (1-s[3])*d[3]
		return o
	case CompositeMultiply:
		var o premulF
		for i := range [3]int{} {
			o[i] = (1-s[3])*d[i] + (1-d[3])*s[i] + s[i]*d[i]
		}
		o[3] = s[3] + (1-s[3])*d[3]
		return o
	case CompositeHslHue:
		return blendHSLC(false, true, s, d)
	case CompositeHslSaturation:
		return blendHSLC(true, true, s, d)
	case CompositeHslColor:
		return blendHSLC(false, false, s, d)
	case CompositeHslLuminosity:
		return blendHSLC(true, false, s, d)
	default:
		return premulF{}
	}
}

// srcOver is blend_src_over: src + (1 − src.a)·dst.
func srcOver(s, d premulF) premulF {
	return premulF{
		s[0] + d[0]*(1-s[3]), s[1] + d[1]*(1-s[3]), s[2] + d[2]*(1-s[3]),
		s[3] + d[3]*(1-s[3]),
	}
}

// porterDuff is blend_porter_duff: coeff = (C + S·otherAlpha), out = src·coeff.x + dst·coeff.y.
// Arguments carry (C, S) for the source and destination coefficients (sksl comment block :66-123).
func porterDuff(s, d premulF, srcC, srcS, dstC, dstS float64) premulF {
	cx := srcC + srcS*d[3]
	cy := dstC + dstS*s[3]
	return premulF{
		s[0]*cx + d[0]*cy, s[1]*cx + d[1]*cy, s[2]*cx + d[2]*cy,
		s[3]*cx + d[3]*cy,
	}
}

// kMinNormalHalf is the sksl half-float normal floor used as the blend kernels' branch threshold.
const kMinNormalHalf = 1.0 / 16384

// guardedDivide is $guarded_divide: n/(d+ε) with ε = 1e-8 (sksl :66-71).
func guardedDivide(n, d float64) float64 { return n / (d + 1e-8) }

// blendOverlay implements blend_overlay (sksl :130-136); flip swaps the operands for hard-light (:258-260).
func blendOverlay(flip bool, s, d premulF) premulF {
	a, b := s, d
	if flip {
		a, b = d, s
	}
	var o premulF
	for i := range 3 {
		o[i] = overlayComponent(a[i], a[3], b[i], b[3]) + b[i]*(1-a[3]) + a[i]*(1-b[3])
	}
	o[3] = s[3] + (1-s[3])*d[3]
	return o
}

// overlayComponent is $blend_overlay_component on (color, alpha) pairs.
func overlayComponent(sC, sA, dC, dA float64) float64 {
	if 2*dC <= dA {
		return 2 * sC * dC
	}
	return sA*dA - 2*(dA-dC)*(sA-sC)
}

// darkenLighten implements blend_darken/lighten via src-over plus the dst-over color rider (sksl :149-162).
func darkenLighten(s, d premulF, lighter bool) premulF {
	a := srcOver(s, d)
	for i := range 3 {
		b := (1-d[3])*s[i] + d[i]
		if lighter {
			a[i] = math.Max(a[i], b)
		} else {
			a[i] = math.Min(a[i], b)
		}
	}
	return a
}

// componentBlend drives one per-channel separable kernel over the (color, alpha) pairs.
func componentBlend(kern func(sC, sA, dC, dA float64) float64, s, d premulF) premulF {
	var o premulF
	for i := range 3 {
		o[i] = kern(s[i], s[3], d[i], d[3])
	}
	o[3] = s[3] + (1-s[3])*d[3]
	return o
}

// colorDodgeComponent is $color_dodge_component (sksl :192-213) as the single-flow form.
func colorDodgeComponent(sC, sA, dC, dA float64) float64 {
	dxScale := 0.0
	if dC != 0 {
		dxScale = 1
	}
	var delta float64
	if math.Abs(sA-sC) >= kMinNormalHalf {
		delta = dxScale * math.Min(dA, guardedDivide(dC*sA, sA-sC))
	} else {
		delta = dxScale * dA
	}
	return delta*sA + sC*(1-dA) + dC*(1-sA)
}

// colorBurnComponent is $color_burn_component (sksl :222-250) as the single-flow form.
func colorBurnComponent(sC, sA, dC, dA float64) float64 {
	dyTerm := 0.0
	if dA == dC {
		dyTerm = dA
	}
	var delta float64
	if math.Abs(sC) >= kMinNormalHalf {
		delta = dA - math.Min(dA, guardedDivide((dA-dC)*sA, sC))
	} else {
		delta = dyTerm
	}
	return delta*sA + sC*(1-dA) + dC*(1-sA)
}

// blendSoftLight implements blend_soft_light (sksl :262-276); an empty backdrop keeps the source.
func blendSoftLight(s, d premulF) premulF {
	if d[3] == 0 {
		return s
	}
	var o premulF
	for i := range 3 {
		o[i] = softLightComponent(s[i], s[3], d[i], d[3])
	}
	o[3] = s[3] + (1-s[3])*d[3]
	return o
}

// softLightComponent is $soft_light_component.
func softLightComponent(sC, sA, dC, dA float64) float64 {
	switch {
	case 2*sC <= sA:
		return guardedDivide(dC*dC*(sA-2*sC), dA) + (1-dA)*sC + dC*(-sA+2*sC+1)
	case 4*dC <= dA:
		dSqd := dC * dC
		dCub := dSqd * dC
		daSqd := dA * dA
		daCub := daSqd * dA
		return guardedDivide(
			daSqd*(sC-dC*(3*sA-6*sC-1))+12*dA*dSqd*(sA-2*sC)-16*dCub*(sA-2*sC)-daCub*sC,
			daSqd)
	default:
		return dC*(sA-2*sC+1) + sC - math.Sqrt(dA*dC)*(sA-2*sC) - dA*sC
	}
}

// blendHSLC is blend_hslc (sksl :329-341); the flip flags are per mode: hue (0,1), saturation (1,1),
// color (0,0), luminosity (1,0) from the four wrapper functions.
func blendHSLC(flipSwap, flipSat bool, s, d premulF) premulF {
	alpha := d[3] * s[3]
	var sda, dsa [3]float64
	for i := range sda {
		sda[i] = s[i] * d[3]
		dsa[i] = d[i] * s[3]
	}
	l, r := sda, dsa
	if flipSwap {
		l, r = dsa, sda
	}
	if flipSat {
		l = setColorSaturation(l, r)
		r = dsa
	}
	lum := setColorLuminance(l, alpha, r)
	var o premulF
	for i := range 3 {
		o[i] = lum[i] + d[i] - dsa[i] + s[i] - sda[i]
	}
	o[3] = s[3] + d[3] - alpha
	return o
}

// colorLuminance is $blend_color_luminance (luma weights 0.3/0.59/0.11 per CSS Compositing).
func colorLuminance(c [3]float64) float64 {
	return 0.3*c[0] + 0.59*c[1] + 0.11*c[2]
}

// setColorLuminance is $blend_set_color_luminance (sksl :300-313): clamp-shifted HSL luminance move.
func setColorLuminance(hueSat [3]float64, alpha float64, lumColor [3]float64) [3]float64 {
	lum := colorLuminance(lumColor)
	var result [3]float64
	delta := lum - colorLuminance(hueSat)
	for i := range result {
		result[i] = hueSat[i] + delta
	}
	minComp, maxComp := result[0], result[0]
	for i := 1; i < 3; i++ {
		minComp = math.Min(minComp, result[i])
		maxComp = math.Max(maxComp, result[i])
	}
	if minComp < 0 && lum != minComp {
		d := guardedDivide(lum, (lum-minComp)+kMinNormalHalf)
		for i := range result {
			result[i] = lum + (result[i]-lum)*d
		}
	}
	if maxComp > alpha && maxComp != lum {
		d := guardedDivide((alpha - lum), (maxComp-lum)+kMinNormalHalf)
		for i := range result {
			result[i] = lum + (result[i]-lum)*d
		}
	}
	return result
}

// colorSaturation is $blend_color_saturation (sksl :315-327).
func colorSaturation(c [3]float64) float64 {
	return math.Max(math.Max(c[0], c[1]), c[2]) - math.Min(math.Min(c[0], c[1]), c[2])
}

// setColorSaturation is $blend_set_color_saturation: scale one color's saturation onto another's.
func setColorSaturation(color [3]float64, satColor [3]float64) [3]float64 {
	mn := math.Min(math.Min(color[0], color[1]), color[2])
	mx := math.Max(math.Max(color[0], color[1]), color[2])
	diff := mx - mn
	if diff < 1.0/(1<<12) {
		return [3]float64{}
	}
	scale := colorSaturation(satColor) / diff
	var out [3]float64
	for i := range out {
		out[i] = (color[i] - mn) * scale
	}
	return out
}

// blendPremulLayer composites one premul RGBA8 layer onto another under a composite mode, storing each
// channel through quantByte (the RFC's single storage rounding rule).
func blendPremulLayer(dst, src *image.RGBA, mode CompositeMode) {
	b := dst.Bounds()
	for y := 0; y < b.Dy(); y++ {
		d := dst.Pix[y*dst.Stride:]
		s := src.Pix[y*src.Stride:]
		for x := 0; x < b.Dx(); x++ {
			i := 4 * x
			var sp, dp premulF
			for k := range 4 {
				sp[k] = float64(s[i+k]) / 255
				dp[k] = float64(d[i+k]) / 255
			}
			o := blendPremulF(mode, sp, dp)
			for k := range 4 {
				d[i+k] = quantByte(o[k])
			}
		}
	}
}
