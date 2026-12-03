// gradient.go holds the three closed-form gradient kernels (linear / radial / sweep) and the shared color
// line evaluation, all in font space: a pixel's color is the kernel at the CTM-inverse-mapped font point,
// which is exactly Skia's "shader local matrix" semantics and the only shape-preserving reading under
// non-uniform scaling. Stop normalization follows Skia's advance-geometry-then-renormalize recipe, so the
// Pad/Repeat/Reflect extends act uniformly outside the first/last stop window.
package colrv1

import (
	"math"
	"sort"
)

// kernelFn maps a font-space point to its straight color; ok=false leaves the pixel transparent.
type kernelFn func(fx, fy float64) (RGBA, bool)

// colorStopF is one resolved stop: offset on the raw color line plus the straight 0..1 sRGB color.
type colorStopF struct {
	off float64
	col [4]float64 // r, g, b, a
}

// ramp is a color line with offsets renormalized into [0,1]; extend folds evaluation outside that window.
type ramp struct {
	stops  []colorStopF
	extend Extend
}

// makeRamp sorts (callers pre-sort), folds the zero-width cluster and renormalizes offsets; lo/hi are the
// raw first/last offsets the caller uses to advance its geometry. A single stop is a constant color line.
func makeRamp(stops []colorStopF, extend Extend) (r ramp, lo, hi float64) {
	if len(stops) == 0 {
		return ramp{}, 0, 0
	}
	if len(stops) == 1 {
		return ramp{stops: []colorStopF{{off: 0, col: stops[0].col}}, extend: extend}, 0, 1
	}
	lo, hi = stops[0].off, stops[len(stops)-1].off
	if hi == lo {
		// Skia's zero-range cluster rule: repeat/reflect are meaningless → transparent; pad inserts a
		// duplicate fake stop at +1 so first-below/last-above still paint.
		if extend != ExtendPad {
			return ramp{}, lo, hi
		}
		stops = append(append([]colorStopF{}, stops...), colorStopF{off: hi + 1, col: stops[len(stops)-1].col})
		lo, hi = stops[0].off, stops[len(stops)-1].off
	}
	span := hi - lo
	norm := make([]colorStopF, len(stops))
	for i, s := range stops {
		norm[i] = colorStopF{off: (s.off - lo) / span, col: s.col}
	}
	return ramp{stops: norm, extend: extend}, lo, hi
}

// colorAt folds the [0,1]-normalized parameter by the extend mode and lerps the sorted stops (straight α,
// sRGB, per SkGradient::Interpolation{InPremul::kNo, ColorSpace::kSRGB}).
func (r ramp) colorAt(u float64) (RGBA, bool) {
	if len(r.stops) == 0 {
		return RGBA{}, false
	}
	switch r.extend {
	case ExtendRepeat:
		u -= math.Floor(u)
	case ExtendReflect:
		x := math.Mod(u, 2)
		if x < 0 {
			x += 2
		}
		if x > 1 {
			x = 2 - x
		}
		u = x
	default: // ExtendPad and unknown extend bytes both pad (fail-closed lenient end)
		u = math.Min(1, math.Max(0, u))
	}
	stops := r.stops
	if u <= stops[0].off {
		return stopColor(stops[0]), true
	}
	if u >= stops[len(stops)-1].off {
		return stopColor(stops[len(stops)-1]), true
	}
	for i := 0; i+1 < len(stops); i++ {
		a, b := stops[i], stops[i+1]
		if u < b.off {
			t := 0.0
			if span := b.off - a.off; span > 0 {
				t = (u - a.off) / span
			}
			return RGBA{
				R: quantByte(a.col[0] + (b.col[0]-a.col[0])*t),
				G: quantByte(a.col[1] + (b.col[1]-a.col[1])*t),
				B: quantByte(a.col[2] + (b.col[2]-a.col[2])*t),
				A: quantByte(a.col[3] + (b.col[3]-a.col[3])*t),
			}, true
		}
	}
	return stopColor(stops[len(stops)-1]), true
}

// stopColor quantizes one resolved stop to straight bytes.
func stopColor(s colorStopF) RGBA {
	return RGBA{
		R: quantByte(s.col[0]), G: quantByte(s.col[1]),
		B: quantByte(s.col[2]), A: quantByte(s.col[3]),
	}
}

// resolveStops reads a plain color line; any unresolvable palette index voids the whole fill (nil).
func resolveStops(stops []ColorStop, resolve Resolver) []colorStopF {
	out := make([]colorStopF, 0, len(stops))
	for _, s := range stops {
		rgba, ok := resolve(s.PaletteIndex)
		if !ok {
			return nil
		}
		a := f2dot14Alpha(s.Alpha) * float64(rgba.A) / 255
		out = append(out, colorStopF{off: coordF(s.StopOffset), col: [4]float64{
			float64(rgba.R) / 255, float64(rgba.G) / 255, float64(rgba.B) / 255, a}})
	}
	sortSliceStable(out)
	return out
}

// sortSliceStable orders stops by offset keeping record order for ties.
func sortSliceStable(stops []colorStopF) {
	sort.SliceStable(stops, func(i, j int) bool { return stops[i].off < stops[j].off })
}

// foldedLine folds a VarColorLine onto the plain ColorLine shape (VarIndexBase ignored, default instance).
func foldedLine(l VarColorLine) ColorLine {
	out := ColorLine{Extend: l.Extend, ColorStops: make([]ColorStop, len(l.ColorStops))}
	for i, s := range l.ColorStops {
		out.ColorStops[i] = ColorStop{StopOffset: s.StopOffset, PaletteIndex: s.PaletteIndex, Alpha: s.Alpha}
	}
	return out
}

// foldedAffine folds a VarAffine2x3 onto the plain Affine2x3 shape (VarIndexBase ignored).
func foldedAffine(a VarAffine2x3) Affine2x3 {
	return Affine2x3{Xx: a.Xx, Yx: a.Yx, Xy: a.Xy, Yy: a.Yy, Dx: a.Dx, Dy: a.Dy}
}

// linearKernel implements §5.1: the three OpenType points project to the two-point axis P0→P3
// (nanoemoji projection, Skia /ports/SkFontHost_FreeType_common.cpp:709-718); collinear/degenerate
// geometries anchor to the first stop's solid color (:704-707).
func linearKernel(g linearGeo, stops []colorStopF, extend Extend) kernelFn {
	x0, y0 := float64(g.x0), float64(g.y0)
	dx0, dy0 := float64(g.x1)-x0, float64(g.y1)-y0 // p1 − p0
	dx2, dy2 := float64(g.x2)-x0, float64(g.y2)-y0 // p2 − p0
	cross := dx0*dy2 - dy0*dx2
	if (dx0 == 0 && dy0 == 0) || (dx2 == 0 && dy2 == 0) || cross == 0 {
		return constKernel(stops[0].col)
	}
	denom := dx2*dx2 + dy2*dy2
	t := (dx0*dx2 + dy0*dy2) / denom
	p3x, p3y := float64(g.x1)-t*dx2, float64(g.y1)-t*dy2
	ax, ay := p3x-x0, p3y-y0
	len2 := ax*ax + ay*ay
	if len2 == 0 {
		return constKernel(stops[0].col)
	}
	r, lo, hi := makeRamp(stops, extend)
	if len(r.stops) == 0 {
		return noKernel
	}
	span := hi - lo
	fx0, fy0 := x0+lo*ax, y0+lo*ay
	return func(fx, fy float64) (RGBA, bool) {
		raw := ((fx-fx0)*ax + (fy-fy0)*ay) / len2
		return r.colorAt(raw / span)
	}
}

// radialKernel implements §5.2's two-circle closed form (the Skia conical layout with the quadSign rule):
// Δ<0 → transparent, A≠0 → (B+sign(1−δ/|d|)√Δ)/2A (Skia sign(1−dRadius) in the unit-distance frame — it
// equals sign(A) except in the shrinking-enclosure corner δ<−|d|, where it picks the smaller root), A==0
// (externally tangent circles) → the linear computer C/B, liveness = t·δ+r0 > 0. Radii are u16
// (non-negative), so Skia's negative-radius arm is unreachable here.
func radialKernel(g radialGeo, stops []colorStopF, extend Extend) kernelFn {
	cx, cy := float64(g.x0), float64(g.y0)
	dx := float64(g.x1) - cx
	dy := float64(g.y1) - cy
	delta := float64(g.r1) - float64(g.r0)
	concentric := dx == 0 && dy == 0
	r, lo, hi := makeRamp(stops, extend)
	if len(r.stops) == 0 {
		return noKernel
	}
	r0 := float64(g.r0)
	span := hi - lo
	if concentric {
		if delta == 0 {
			// Skia's degenerate concentric-equal-radius shader: no cone at all → no ink (fail-closed
			// corner: true for the double-zero case and the equal-nonzero case alike).
			return noKernel
		}
		return func(fx, fy float64) (RGBA, bool) {
			raw := (math.Hypot(fx-cx, fy-cy) - r0) / delta
			return r.colorAt((raw - lo) / span)
		}
	}
	length2 := dx*dx + dy*dy
	a := length2 - delta*delta
	// Skia's quadSign = sign(1 − δ/|d|): the shrinking-enclosure corner flips it in front of sign(A).
	sign := 1.0
	if delta > math.Sqrt(length2) {
		sign = -1.0
	}
	return func(fx, fy float64) (RGBA, bool) {
		qx, qy := fx-cx, fy-cy
		b := 2 * (qx*dx + qy*dy + r0*delta)
		c := qx*qx + qy*qy - r0*r0
		var raw float64
		switch {
		case a != 0:
			disc := b*b - 4*a*c
			if disc < 0 {
				return RGBA{}, false // outside the cone: not colored (Skia isValid arm)
			}
			raw = (b + sign*math.Sqrt(disc)) / (2 * a)
		default:
			if b == 0 {
				return RGBA{}, false // the linear computer's B==0 arm
			}
			raw = c / b
		}
		if raw*delta+r0 <= 0 {
			return RGBA{}, false // interpolated radius must be positive
		}
		return r.colorAt((raw - lo) / span)
	}
}

// sweepKernel implements §5.3 in full: angles are F2Dot14 via deg(v) = (v/16384+1)·180, CCW from +x on the
// y-up design grid; δ>0 counts CCW, δ<0 CW (u = the raw-frame angular distance from the start), and the
// δ==0 corner carries the OpenType-vs-Skia split ruling (pad → last stop solid, repeat/reflect → transparent).
func sweepKernel(g sweepGeo, stops []colorStopF, extend Extend) kernelFn {
	start := (coordF(g.startAngle) + 1) * 180
	end := (coordF(g.endAngle) + 1) * 180
	delta := end - start
	if delta == 0 {
		if extend != ExtendPad || len(stops) == 0 {
			return noKernel
		}
		return constKernel(stops[len(stops)-1].col)
	}
	r, lo, hi := makeRamp(stops, extend)
	if len(r.stops) == 0 {
		return noKernel
	}
	span := hi - lo
	centerX, centerY := float64(g.cx), float64(g.cy)
	return func(fx, fy float64) (RGBA, bool) {
		deg := math.Atan2(fy-centerY, fx-centerX) * 180 / math.Pi
		if deg < 0 {
			deg += 360
		}
		var raw float64
		if delta > 0 {
			raw = mod360(deg-start) / delta
		} else {
			raw = mod360(start-deg) / -delta
		}
		return r.colorAt((raw - lo) / span)
	}
}

// mod360 folds a degree value into [0, 360).
func mod360(d float64) float64 {
	m := math.Mod(d, 360)
	if m < 0 {
		m += 360
	}
	return m
}

// constKernel anchors a degenerate geometry to one solid color (fail-closed corner: first/last stop).
func constKernel(col [4]float64) kernelFn {
	c := RGBA{R: quantByte(col[0]), G: quantByte(col[1]), B: quantByte(col[2]), A: quantByte(col[3])}
	return func(float64, float64) (RGBA, bool) { return c, true }
}

// noKernel colors nothing; the fill still runs but every pixel stays transparent.
func noKernel(float64, float64) (RGBA, bool) { return RGBA{}, false }
