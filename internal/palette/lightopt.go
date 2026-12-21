package palette

// lightopt.go applies the light-theme contrast pass.

import (
	"math"

	"github.com/egoist/mygo/style"
)

// lightRGB is the 0..1 float color the contrast math uses.
type lightRGB struct {
	R, G, B, A float32
}

// softBlack replaces near-black inks on light themes.
var softBlack = lightRGB{R: 0x1f / 255.0, G: 0x23 / 255.0, B: 0x28 / 255.0, A: 1}

func nearBlack(c lightRGB) bool {
	const k = 8.0 / 255
	return c.R < k && c.G < k && c.B < k
}

// relLuminance returns WCAG 2.x relative luminance.
func relLuminance(c lightRGB) float64 {
	ch := func(v float32) float64 {
		s := float64(v)
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
}

// contrastRatio returns the WCAG ratio of two colors.
func contrastRatio(a, b lightRGB) float64 {
	la, lb := relLuminance(a), relLuminance(b)
	hi, lo := math.Max(la, lb), math.Min(la, lb)
	return (hi + 0.05) / (lo + 0.05)
}

// isLightBg reports a light background by WCAG luminance.
func isLightBg(c lightRGB) bool { return relLuminance(c) > 0.6 }

// hslFromRgb and rgbFromHsl convert to and from HSL.
func hslFromRgb(c lightRGB) (h, s, l float64) {
	r, g, b := float64(c.R), float64(c.G), float64(c.B)
	mx, mn := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	l = (mx + mn) / 2
	if mx == mn {
		return 0, 0, l
	}
	d := mx - mn
	if l > 0.5 {
		s = d / (2 - mx - mn)
	} else {
		s = d / (mx + mn)
	}
	switch mx {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h / 6, s, l
}

func rgbFromHsl(h, s, l float64) lightRGB {
	if s == 0 {
		return lightRGB{R: float32(l), G: float32(l), B: float32(l), A: 1}
	}
	hue2rgb := func(p, q, t float64) float64 {
		if t < 0 {
			t++
		}
		if t > 1 {
			t--
		}
		switch {
		case t < 1.0/6.0:
			return p + (q-p)*6*t
		case t < 0.5:
			return q
		case t < 2.0/3.0:
			return p + (q-p)*(2.0/3.0-t)*6
		default:
			return p
		}
	}
	var q float64
	if l < 0.5 {
		q = l * (1 + s)
	} else {
		q = l + s - l*s
	}
	p := 2*l - q
	return lightRGB{
		R: float32(hue2rgb(p, q, h+1.0/3.0)),
		G: float32(hue2rgb(p, q, h)),
		B: float32(hue2rgb(p, q, h-1.0/3.0)),
		A: 1,
	}
}

// adjustFg steps lightness, then saturation, until contrast passes.
func adjustFg(fg, bg lightRGB, threshold float64, reduceSaturation bool) (lightRGB, bool) {
	if contrastRatio(fg, bg) >= threshold {
		return lightRGB{}, false
	}
	wantDarker := relLuminance(bg) > 0.5
	h, s, l := hslFromRgb(fg)
	const step = 0.05
	for range 22 {
		if wantDarker {
			l = math.Max(0, l-step)
		} else {
			l = math.Min(1, l+step)
		}
		if cand := rgbFromHsl(h, s, l); contrastRatio(cand, bg) >= threshold {
			return cand, true
		}
	}
	if reduceSaturation {
		for range 10 {
			if s <= 0.02 {
				break
			}
			s = math.Max(0, s-0.08)
			if cand := rgbFromHsl(h, s, l); contrastRatio(cand, bg) >= threshold {
				return cand, true
			}
		}
	}
	black := lightRGB{A: 1}
	white := lightRGB{R: 1, G: 1, B: 1, A: 1}
	if contrastRatio(black, bg) >= contrastRatio(white, bg) {
		return black, true
	}
	return white, true
}

// trueOptCacheMax bounds one verdict-cache generation.
const trueOptCacheMax = 4096

// trueOptKey packs a byte-quantized fg/bg verdict key.
func trueOptKey(fg, bg lightRGB, hasBg bool) uint64 {
	key := uint64(uint8(fg.R*255+0.5))<<40 | uint64(uint8(fg.G*255+0.5))<<32 |
		uint64(uint8(fg.B*255+0.5))<<24 | uint64(uint8(bg.R*255+0.5))<<16 |
		uint64(uint8(bg.G*255+0.5))<<8 | uint64(uint8(bg.B*255+0.5))
	if hasBg { // unfilled cells measure against the theme background
		key |= 1 << 48
	}
	return key
}

// ---- the ui.Color and lightRGB bridge ----

func lighten(c style.Color) lightRGB {
	return lightRGB{R: float32(c.R) / 255, G: float32(c.G) / 255, B: float32(c.B) / 255, A: float32(c.A) / 255}
}

func darken(c lightRGB) style.Color {
	return style.RGB(uint8(c.R*255+0.5), uint8(c.G*255+0.5), uint8(c.B*255+0.5))
}

// ApplyLightOpt bakes the light-theme contrast pass onto the palette.
func (t *Theme) ApplyLightOpt(on bool) {
	t.trueOptOn = false
	if !on {
		return
	}
	bg := lighten(t.BG)
	if !isLightBg(bg) {
		return
	}
	const thr = 4.5
	// a light theme's selection wash eases to 0.28 unless authored
	if !t.SelDeclared {
		t.Sel = t.Sel.Alpha(0.28)
	}
	// pure black folds to soft black; others move only if under threshold
	for _, pick := range []*style.Color{&t.FG, &t.Cursor} {
		c := lighten(*pick)
		if c.A == 0 {
			continue
		}
		if nearBlack(c) {
			*pick = darken(softBlack)
			continue
		}
		if nudged, ok := adjustFg(c, bg, thr, true); ok {
			*pick = darken(nudged)
		}
	}
	// the 16 ANSI slots: deep inks stay deep
	for i := range t.ANSI {
		c := lighten(t.ANSI[i])
		if c.A == 0 {
			continue
		}
		if contrastRatio(c, bg) > 9 {
			continue
		}
		if nudged, ok := adjustFg(c, bg, thr, true); ok {
			t.ANSI[i] = darken(nudged)
		}
	}
	if t.CursorAccent.A != 0 {
		ca := lighten(t.CursorAccent)
		if nearBlack(ca) {
			t.CursorAccent = darken(softBlack)
		} else if nudged, ok := adjustFg(ca, bg, thr, true); ok {
			t.CursorAccent = darken(nudged)
		}
	}
	// the per-cell optimizer fixes only the dire class
	t.trueOptOn = true
	t.trueOptThr = thr
	t.trueOptDire = 2.5
	t.trueOptReduceSat = true
	t.trueOptKeepExact = true
	t.trueOptCache, t.trueOptCachePrev = nil, nil
}

// AdaptTruecolorFg applies the contrast pass to a truecolor foreground.
func (t *Theme) AdaptTruecolorFg(fg, bg style.Color, hasBg bool) (style.Color, bool) {
	if !t.trueOptOn {
		return style.Color{}, false
	}
	key := trueOptKey(lighten(fg), lighten(bg), hasBg)
	if hit, ok := t.trueOptCache[key]; ok {
		return hit, hit.A != 0
	}
	if hit, ok := t.trueOptCachePrev[key]; ok {
		t.putTrueOpt(key, hit)
		return hit, hit.A != 0
	}
	var out style.Color
	var ok bool
	switch {
	case nearBlack(lighten(fg)):
		out, ok = darken(softBlack), true
	default:
		measure := lighten(bg)
		if !hasBg {
			measure = lighten(t.BG)
		}
		ratio := contrastRatio(lighten(fg), measure)
		if ratio >= t.trueOptThr || (t.trueOptKeepExact && ratio >= t.trueOptDire) {
			out, ok = style.Color{}, false
		} else if nudged, nudgedOK := adjustFg(lighten(fg), measure, t.trueOptThr, t.trueOptReduceSat); nudgedOK {
			out, ok = darken(nudged), true
		}
	}
	t.putTrueOpt(key, out)
	return out, ok
}

// putTrueOpt writes a verdict and rotates generations at the cap.
func (t *Theme) putTrueOpt(key uint64, out style.Color) {
	if t.trueOptCache == nil {
		t.trueOptCache = make(map[uint64]style.Color)
	} else if len(t.trueOptCache) >= trueOptCacheMax {
		t.trueOptCachePrev = t.trueOptCache
		t.trueOptCache = make(map[uint64]style.Color)
	}
	t.trueOptCache[key] = out
}

// TrueOptActive reports whether the per-cell pass is live.
func (t *Theme) TrueOptActive() bool { return t.trueOptOn }
