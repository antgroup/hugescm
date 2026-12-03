package sprite

// procedural.go rasterizes box, block, braille and powerline sprites.

import "math"

// the procedural sprite family ids
const (
	boxFamilyID       uint64 = 1<<62 + 1
	blockFamilyID     uint64 = 1<<62 + 2
	brailleFamilyID   uint64 = 1<<62 + 3
	powerlineFamilyID uint64 = 1<<62 + 4
)

// Family maps a codepoint to its family and gid.
func Family(cp rune) (faceID uint64, gid uint16, ok bool) {
	switch {
	case cp >= 0x2500 && cp <= 0x257F:
		return boxFamilyID, uint16(cp - 0x2500), true
	case cp >= 0x2580 && cp <= 0x259F:
		return blockFamilyID, uint16(cp - 0x2580), true
	case cp >= 0x2800 && cp <= 0x28FF:
		return brailleFamilyID, uint16(cp - 0x2800), true
	case cp >= 0xE0B0 && cp <= 0xE0D7:
		switch cp {
		case 0xE0B0, 0xE0B1, 0xE0B2, 0xE0B3, 0xE0B8, 0xE0B9,
			0xE0BA, 0xE0BB, 0xE0BC, 0xE0BD, 0xE0BE, 0xE0BF:
			return powerlineFamilyID, uint16(cp - 0xE0B0), true
		}
	}
	return 0, 0, false
}

// FaceID folds the box stroke weight into the family id.
func FaceID(familyBase uint64, light int) uint64 {
	if light < 0 {
		light = 0
	} else if light > 255 {
		light = 255
	}
	return familyBase + uint64(light)<<8
}

// Mask is a full-cell alpha mask.
type Mask struct {
	W, H int
	Data []byte
}

// Draw rasterizes one codepoint into a full-cell mask.
func Draw(cp rune, cW, cH int, light int) (Mask, bool) {
	if cp >= 0x2500 && cp <= 0x257F {
		return DrawBox(cp, cW, cH, light)
	}
	if cW < 1 || cH < 1 {
		return Mask{}, false
	}
	canvas := newR8Canvas(cW, cH)
	var drew bool
	switch {
	case cp >= 0x2580 && cp <= 0x259F:
		drew = drawBlockElement(uint32(cp), canvas)
	case cp >= 0x2800 && cp <= 0x28FF:
		drew = drawBrailleGlyph(uint32(cp), canvas)
	case cp >= 0xE0B0 && cp <= 0xE0D7:
		drew = drawPowerlineGlyph(uint32(cp), canvas)
	}
	if !drew {
		return Mask{}, false
	}
	return Mask{W: cW, H: cH, Data: canvas.data}, true
}

// drawBlockElement draws U+2580..U+259F block elements.
func drawBlockElement(cp uint32, c *r8canvas) bool {
	cw, ch := float64(c.w), float64(c.h)
	fill := func(fx0, fx1, fy0, fy1 float64) {
		c.rect(int(math.Floor(cw*fx0)), int(math.Floor(ch*fy0)), int(math.Ceil(cw*fx1)), int(math.Ceil(ch*fy1)), 0xFF)
	}
	upper := func(f float64) { fill(0, 1, 0, f) }
	lower := func(f float64) { fill(0, 1, 1-f, 1) }
	left := func(f float64) { fill(0, f, 0, 1) }
	right := func(f float64) { fill(1-f, 1, 0, 1) }
	switch cp {
	case 0x2580: // ▀ upper half
		upper(0.5)
	case 0x2581: // ▁ lower eighth (…to the eighth-step lower/upper row bars)
		lower(0.125)
	case 0x2582:
		lower(0.25)
	case 0x2583:
		lower(0.375)
	case 0x2584:
		lower(0.5)
	case 0x2585:
		lower(0.625)
	case 0x2586:
		lower(0.75)
	case 0x2587:
		lower(0.875)
	case 0x2588: // █ full
		fill(0, 1, 0, 1)
	case 0x2589: // ▉ left eighth-step bars …
		left(0.875)
	case 0x258a:
		left(0.75)
	case 0x258b:
		left(0.625)
	case 0x258c: // ▌ left half
		left(0.5)
	case 0x258d:
		left(0.375)
	case 0x258e:
		left(0.25)
	case 0x258f:
		left(0.125)
	case 0x2590: // ▐ right half
		right(0.5)
	case 0x2591: // ░ light shade (25% coverage)
		c.rect(0, 0, c.w, c.h, 0x40)
	case 0x2592: // ▒ medium shade (50%)
		c.rect(0, 0, c.w, c.h, 0x80)
	case 0x2593: // ▓ dark shade (75%)
		c.rect(0, 0, c.w, c.h, 0xBF)
	case 0x2594: // ▔ upper eighth
		upper(0.125)
	case 0x2595: // ▏ left eighth
		left(0.125)
	case 0x2596: // ▖ lower-left quadrant
		fill(0, 0.5, 0.5, 1)
	case 0x2597: // ▗ lower-right quadrant
		fill(0.5, 1, 0.5, 1)
	case 0x2598: // ▘ upper-left quadrant
		fill(0, 0.5, 0, 0.5)
	case 0x2599: // ▙ lower-left + upper-left + lower-right
		fill(0, 0.5, 0, 1)
		fill(0.5, 1, 0.5, 1)
	case 0x259a: // ▚ upper-left + lower-right
		fill(0, 0.5, 0, 0.5)
		fill(0.5, 1, 0.5, 1)
	case 0x259b: // ▛ upper-half + lower-left + lower-right …
		fill(0, 1, 0, 0.5)
		fill(0, 0.5, 0.5, 1)
	case 0x259c: // ▜ upper-half + lower-right
		fill(0, 1, 0, 0.5)
		fill(0.5, 1, 0.5, 1)
	case 0x259d: // ▝ upper-right quadrant
		fill(0.5, 1, 0, 0.5)
	case 0x259e: // ▞ upper-right + lower-left
		fill(0.5, 1, 0, 0.5)
		fill(0, 0.5, 0.5, 1)
	case 0x259f: // ▟ upper-left-slot right-half …
		fill(0.5, 1, 0, 1)
		fill(0, 0.5, 0.5, 1)
	default:
		return false
	}
	return true
}

// drawBrailleGlyph draws U+2800..U+28FF braille patterns.
func drawBrailleGlyph(cp uint32, c *r8canvas) bool {
	if cp < 0x2800 || cp > 0x28FF {
		return false
	}
	bits := cp - 0x2800
	if bits == 0 {
		return true
	}
	dotW := max(1, int(math.Round(float64(c.w)*0.18)))
	dotH := max(1, int(math.Round(float64(c.h)*0.18)))
	colX := [2]float64{
		float64(c.w)*0.25 - float64(dotW)*0.5,
		float64(c.w)*0.75 - float64(dotW)*0.5,
	}
	rowY := [4]float64{
		float64(c.h)*0.125 - float64(dotH)*0.5,
		float64(c.h)*0.375 - float64(dotH)*0.5,
		float64(c.h)*0.625 - float64(dotH)*0.5,
		float64(c.h)*0.875 - float64(dotH)*0.5,
	}
	// [col, row, bit] follows the standard braille dot numbering
	dots := [...][3]uint32{{0, 0, 0x01}, {0, 1, 0x02}, {0, 2, 0x04}, {1, 0, 0x08}, {1, 1, 0x10}, {1, 2, 0x20}, {0, 3, 0x40}, {1, 3, 0x80}}
	for _, d := range dots {
		if bits&d[2] != 0 {
			c.snapRect(colX[d[0]], rowY[d[1]], float64(dotW), float64(dotH), 0xFF)
		}
	}
	return true
}

// powerline wedge modes
const (
	pwRight, pwLeft      = "right", "left"
	pwULlr, pwURll       = "diag_ul_lr", "diag_ur_ll"
	pwULlrInv, pwURllInv = "diag_ul_lr_inv", "diag_ur_ll_inv"
)

// drawPowerlineGlyph draws U+E0B0..U+E0D7 powerline separators.
func drawPowerlineGlyph(cp uint32, c *r8canvas) bool {
	if cp < 0xE0B0 || cp > 0xE0D7 {
		return false
	}
	var mode string
	switch cp {
	case 0xE0B0:
		mode = pwRight
	case 0xE0B2:
		mode = pwLeft
	case 0xE0B8:
		mode = pwULlr
	case 0xE0BA:
		mode = pwURll
	case 0xE0BC:
		mode = pwULlrInv
	case 0xE0BE:
		mode = pwURllInv
	case 0xE0B9, 0xE0BF:
		mode = pwULlr // thin arcs ride the ul_lr diagonal plane
	case 0xE0B1, 0xE0B3, 0xE0BB, 0xE0BD:
		mode = pwURll
	default:
		return false
	}
	w, h := c.w, c.h
	steps := max(2, max(w, h))
	for i := range steps {
		t := float64(i) / float64(steps-1) // steps ≥ 2
		py := t * float64(h)
		x0, x1 := 0.0, float64(w)
		switch mode {
		case pwRight:
			x1 = float64(w) * (1 - math.Abs(t-0.5)*2)
		case pwLeft:
			x0 = float64(w) * (1 - math.Abs(t-0.5)*2)
		case pwULlr:
			x1 = t * float64(w)
		case pwURll:
			x0 = t * float64(w)
		case pwULlrInv:
			x1 = (1 - t) * float64(w)
		case pwURllInv:
			x0 = (1 - t) * float64(w)
		}
		c.snapRect(x0, py, math.Max(1, x1-x0), 1, 0xFF)
	}
	return true
}
