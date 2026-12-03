package sprite

// box_drawing.go rasterizes U+2500..U+257F box glyphs.

import "math"

// boxCorner identifies a rounded-corner quadrant (U+256D..=U+2570).
type boxCorner uint8

const (
	cornerTl boxCorner = iota
	cornerTr
	cornerBl
	cornerBr
)

// DrawBox rasterizes one box glyph into a cell mask.
func DrawBox(cp rune, cW, cH int, light int) (Mask, bool) {
	if cW < 1 || cH < 1 || cp < 0x2500 || cp > 0x257F {
		return Mask{}, false
	}
	if light < 1 {
		light = BoxThickness(cH)
	} else if hi := max(2, cH/10); light > hi {
		light = hi // defensive entry clamp; shape code must hold for any input
	}
	canvas := newR8Canvas(cW, cH)
	if !drawBoxDrawing(uint32(cp), canvas, light) {
		return Mask{}, false
	}
	return Mask{W: cW, H: cH, Data: canvas.data}, true
}

// r8canvas is an alpha buffer with max-blend rect and pixel fills.

type r8canvas struct {
	w, h int
	data []byte
}

func newR8Canvas(w, h int) *r8canvas {
	return &r8canvas{w: w, h: h, data: make([]byte, w*h)}
}

// rect fills a half-open rect with shade, max-blended.
func (c *r8canvas) rect(x0, y0, x1, y1 int, shade byte) {
	if x0 < 0 {
		x0 = 0
	} else if x0 > c.w {
		x0 = c.w
	}
	if x1 < 0 {
		x1 = 0
	} else if x1 > c.w {
		x1 = c.w
	}
	if y0 < 0 {
		y0 = 0
	} else if y0 > c.h {
		y0 = c.h
	}
	if y1 < 0 {
		y1 = 0
	} else if y1 > c.h {
		y1 = c.h
	}
	if x1 <= x0 || y1 <= y0 {
		return
	}
	for y := y0; y < y1; y++ {
		row := y * c.w
		for x := x0; x < x1; x++ {
			if shade > c.data[row+x] {
				c.data[row+x] = shade
			}
		}
	}
}

// snapRect fills the pixel-snapped span of a fractional rect.
func (c *r8canvas) snapRect(x, y, w, h float64, shade byte) {
	x0 := max(int(math.Floor(x)), 0)
	y0 := max(int(math.Floor(y)), 0)
	x1 := min(int(math.Ceil(x+w)), c.w)
	y1 := min(int(math.Ceil(y+h)), c.h)
	if x1 <= x0 || y1 <= y0 {
		return
	}
	c.rect(x0, y0, x1, y1, shade)
}

// aaStrokePolyline fills an anti-aliased stroke along one polyline.
func (c *r8canvas) aaStrokePolyline(pts [][2]float32, thick int) {
	c.aaStrokePolylines([][][2]float32{pts}, thick)
}

// aaStrokePolylines strokes several polylines in one coverage pass.
func (c *r8canvas) aaStrokePolylines(polys [][][2]float32, thick int) {
	const taps = 4 // samples per axis → 16 per pixel
	if thick < 1 {
		thick = 1
	}
	half := float32(thick) * 0.5
	type aaSeg struct {
		ax, ay, ux, uy, nx, ny, length float32
	}
	segs := make([]aaSeg, 0)
	var minX, minY, maxX, maxY float32 = 1e9, 1e9, -1e9, -1e9
	for _, pts := range polys {
		for i := 1; i < len(pts); i++ {
			a, b := pts[i-1], pts[i]
			dx, dy := b[0]-a[0], b[1]-a[1]
			length := float32(math.Hypot(float64(dx), float64(dy)))
			if length <= 1e-6 {
				continue
			}
			segs = append(segs, aaSeg{
				ax: a[0], ay: a[1],
				ux: dx / length, uy: dy / length,
				nx: -dy / length, ny: dx / length,
				length: length,
			})
			minX = min(minX, a[0], b[0])
			minY = min(minY, a[1], b[1])
			maxX = max(maxX, a[0], b[0])
			maxY = max(maxY, a[1], b[1])
		}
	}
	if len(segs) == 0 {
		return
	}
	// pad = half + 1 so the stroke walls are not clipped
	pad := half + 1
	x0, y0 := max(int(math.Floor(float64(minX-pad))), 0), max(int(math.Floor(float64(minY-pad))), 0)
	x1, y1 := min(int(math.Ceil(float64(maxX+pad))), c.w), min(int(math.Ceil(float64(maxY+pad))), c.h)
	step := 1.0 / float32(taps)
	for py := y0; py < y1; py++ {
		for px := x0; px < x1; px++ {
			cov := 0
			for sy := range taps {
				syp := float32(py) + (float32(sy)+0.5)*step
			tapsLoop:
				for sx := range taps {
					sxp := float32(px) + (float32(sx)+0.5)*step
					for i := range segs {
						s := &segs[i]
						along := (sxp-s.ax)*s.ux + (syp-s.ay)*s.uy
						if along < 0 || along > s.length {
							continue
						}
						if dist := (sxp-s.ax)*s.nx + (syp-s.ay)*s.ny; dist <= half && dist >= -half {
							cov++
							continue tapsLoop
						}
					}
				}
			}
			if v := cov * 255 / (taps * taps); v > int(c.data[py*c.w+px]) {
				c.data[py*c.w+px] = byte(v)
			}
		}
	}
}

// extendStrokeEnds pushes both endpoints outward so butt caps meet borders.
func extendStrokeEnds(pts [][2]float32, e float32) [][2]float32 {
	dx, dy := pts[1][0]-pts[0][0], pts[1][1]-pts[0][1]
	length := float32(math.Hypot(float64(dx), float64(dy)))
	ux, uy := dx/length, dy/length
	return [][2]float32{
		{pts[0][0] - ux*e, pts[0][1] - uy*e},
		{pts[1][0] + ux*e, pts[1][1] + uy*e},
	}
}

// saturatingSub subtracts with a floor at zero.
func saturatingSub(a, b int) int {
	if a > b {
		return a - b
	}
	return 0
}

// ---- style, lines and the join-aware crossing renderer ----

type boxStyle uint8

const (
	boxNone boxStyle = iota
	boxLight
	boxHeavy
	boxDouble
)

type boxLines struct{ up, right, down, left boxStyle }

func newBoxLines(up, right, down, left boxStyle) boxLines {
	return boxLines{up: up, right: right, down: down, left: left}
}

// BoxThickness is the base light-line thickness, about cellH/16.
func BoxThickness(cellH int) int {
	return max(1, int(math.Round(float64(cellH)/16.0)))
}

func lightThickness(base int) int { return max(base, 1) }
func heavyThickness(base int) int { return max(2*base, 1) }

// drawBoxLines is the join-aware line renderer: stroke ends depend on
// the crossing lines so corners, tees and crosses meet cleanly.
func drawBoxLines(c *r8canvas, light int, lines boxLines) {
	cw, ch := c.w, c.h
	base := max(1, light)
	lightPx := lightThickness(base)
	heavyPx := heavyThickness(base)

	// Horizontal stroke band edges (top/bottom y).
	hLightTop := saturatingSub(ch, lightPx) / 2
	hLightBottom := hLightTop + lightPx
	hHeavyTop := saturatingSub(ch, heavyPx) / 2
	hHeavyBottom := hHeavyTop + heavyPx
	hDoubleTop := saturatingSub(hLightTop, lightPx)
	hDoubleBottom := hLightBottom + lightPx

	// Vertical stroke band edges (left/right x).
	vLightLeft := saturatingSub(cw, lightPx) / 2
	vLightRight := vLightLeft + lightPx
	vHeavyLeft := saturatingSub(cw, heavyPx) / 2
	vHeavyRight := vHeavyLeft + heavyPx
	vDoubleLeft := saturatingSub(vLightLeft, lightPx)
	vDoubleRight := vLightRight + lightPx

	// where each stroke's inner endpoint lands, by crossing style
	upBottom := lcUpBottom(lines, hLightBottom, hLightTop, hHeavyBottom, hDoubleBottom)
	downTop := lcDownTop(lines, hLightBottom, hLightTop, hHeavyTop, hDoubleTop)
	leftRight := lcLeftRight(lines, vLightRight, vLightLeft, vHeavyRight, vDoubleRight)
	rightLeft := lcRightLeft(lines, vLightRight, vLightLeft, vHeavyLeft, vDoubleLeft)

	// up
	switch lines.up {
	case boxNone:
	case boxLight:
		c.rect(vLightLeft, 0, vLightRight, upBottom, 0xFF)
	case boxHeavy:
		c.rect(vHeavyLeft, 0, vHeavyRight, upBottom, 0xFF)
	case boxDouble:
		leftBottom := upBottom
		if lines.left == boxDouble {
			leftBottom = hLightTop
		}
		rightBottom := upBottom
		if lines.right == boxDouble {
			rightBottom = hLightTop
		}
		c.rect(vDoubleLeft, 0, vLightLeft, leftBottom, 0xFF)
		c.rect(vLightRight, 0, vDoubleRight, rightBottom, 0xFF)
	}
	// right
	switch lines.right {
	case boxNone:
	case boxLight:
		c.rect(rightLeft, hLightTop, cw, hLightBottom, 0xFF)
	case boxHeavy:
		c.rect(rightLeft, hHeavyTop, cw, hHeavyBottom, 0xFF)
	case boxDouble:
		topLeft := rightLeft
		if lines.up == boxDouble {
			topLeft = vLightRight
		}
		bottomLeft := rightLeft
		if lines.down == boxDouble {
			bottomLeft = vLightRight
		}
		c.rect(topLeft, hDoubleTop, cw, hLightTop, 0xFF)
		c.rect(bottomLeft, hLightBottom, cw, hDoubleBottom, 0xFF)
	}
	// down
	switch lines.down {
	case boxNone:
	case boxLight:
		c.rect(vLightLeft, downTop, vLightRight, ch, 0xFF)
	case boxHeavy:
		c.rect(vHeavyLeft, downTop, vHeavyRight, ch, 0xFF)
	case boxDouble:
		leftTop := downTop
		if lines.left == boxDouble {
			leftTop = hLightBottom
		}
		rightTop := downTop
		if lines.right == boxDouble {
			rightTop = hLightBottom
		}
		c.rect(vDoubleLeft, leftTop, vLightLeft, ch, 0xFF)
		c.rect(vLightRight, rightTop, vDoubleRight, ch, 0xFF)
	}
	// left
	switch lines.left {
	case boxNone:
	case boxLight:
		c.rect(0, hLightTop, leftRight, hLightBottom, 0xFF)
	case boxHeavy:
		c.rect(0, hHeavyTop, leftRight, hHeavyBottom, 0xFF)
	case boxDouble:
		topRight := leftRight
		if lines.up == boxDouble {
			topRight = vLightLeft
		}
		bottomRight := leftRight
		if lines.down == boxDouble {
			bottomRight = vLightLeft
		}
		c.rect(0, hDoubleTop, topRight, hLightTop, 0xFF)
		c.rect(0, hLightBottom, bottomRight, hDoubleBottom, 0xFF)
	}
}

func lcUpBottom(l boxLines, hLightBottom, hLightTop, hHeavyBottom, hDoubleBottom int) int {
	switch {
	case l.left == boxHeavy || l.right == boxHeavy:
		return hHeavyBottom
	case l.left != l.right || l.down == l.up:
		if l.left == boxDouble || l.right == boxDouble {
			return hDoubleBottom
		}
		return hLightBottom
	case l.left == boxNone && l.right == boxNone:
		return hLightBottom
	default:
		return hLightTop
	}
}

func lcDownTop(l boxLines, hLightBottom, hLightTop, hHeavyTop, hDoubleTop int) int {
	switch {
	case l.left == boxHeavy || l.right == boxHeavy:
		return hHeavyTop
	case l.left != l.right || l.up == l.down:
		if l.left == boxDouble || l.right == boxDouble {
			return hDoubleTop
		}
		return hLightTop
	case l.left == boxNone && l.right == boxNone:
		return hLightTop
	default:
		return hLightBottom
	}
}

func lcLeftRight(l boxLines, vLightRight, vLightLeft, vHeavyRight, vDoubleRight int) int {
	switch {
	case l.up == boxHeavy || l.down == boxHeavy:
		return vHeavyRight
	case l.up != l.down || l.left == l.right:
		if l.up == boxDouble || l.down == boxDouble {
			return vDoubleRight
		}
		return vLightRight
	case l.up == boxNone && l.down == boxNone:
		return vLightRight
	default:
		return vLightLeft
	}
}

func lcRightLeft(l boxLines, vLightRight, vLightLeft, vHeavyLeft, vDoubleLeft int) int {
	switch {
	case l.up == boxHeavy || l.down == boxHeavy:
		return vHeavyLeft
	case l.up != l.down || l.right == l.left:
		if l.up == boxDouble || l.down == boxDouble {
			return vDoubleLeft
		}
		return vLightLeft
	case l.up == boxNone && l.down == boxNone:
		return vLightLeft
	default:
		return vLightRight
	}
}

// hlineMiddleLight and vlineMiddleLight draw a full-cell light line.
// They back the narrow-cell fallback for dashes at the dash's weight.
func hlineMiddleLight(c *r8canvas, light int) {
	ch := c.h
	l := max(1, light)
	top := saturatingSub(ch, l) / 2
	c.rect(0, top, c.w, top+l, 0xFF)
}

func vlineMiddleLight(c *r8canvas, light int) {
	cw := c.w
	l := max(1, light)
	left := saturatingSub(cw, l) / 2
	c.rect(left, 0, left+l, c.h, 0xFF)
}

// dashH and dashV draw dashed lines with an even half-gap each side.
func dashH(c *r8canvas, count, thick, desiredGap int) {
	cw, ch := c.w, c.h
	if cw < count+desiredGap {
		hlineMiddleLight(c, thick)
		return
	}
	gapWidth := desiredGap
	if g := cw / (2 * count); g < gapWidth {
		gapWidth = g
	}
	totalGap := count * gapWidth
	totalDash := cw - totalGap
	segW := totalDash / count
	remaining := totalDash % count
	y := saturatingSub(ch, thick) / 2
	x := gapWidth / 2
	for range count {
		x1 := x + segW
		if remaining > 0 {
			remaining--
			x1++
		}
		c.rect(x, y, x1, y+thick, 0xFF)
		x = x1 + gapWidth
	}
}

func dashV(c *r8canvas, count, thick, desiredGap int) {
	cw, ch := c.w, c.h
	if ch < count+desiredGap {
		vlineMiddleLight(c, thick)
		return
	}
	gapHeight := desiredGap
	if g := ch / (2 * count); g < gapHeight {
		gapHeight = g
	}
	totalGap := count * gapHeight
	totalDash := ch - totalGap
	segH := totalDash / count
	remaining := totalDash % count
	x := saturatingSub(cw, thick) / 2
	y := 0
	for range count {
		y1 := y + segH
		if remaining > 0 {
			remaining--
			y1++
		}
		c.rect(x, y, x+thick, y1, 0xFF)
		y = y1 + gapHeight
	}
}

// arc draws a rounded corner with a tessellated cubic Bezier.
func arc(c *r8canvas, corner boxCorner, light int) {
	cw, ch := c.w, c.h
	thick := max(1, light)
	fw := float32(cw)
	fh := float32(ch)
	ft := float32(thick)
	// integer band start plus half thickness matches the rect path
	centerX := float32(saturatingSub(cw, thick)/2) + ft/2
	centerY := float32(saturatingSub(ch, thick)/2) + ft/2
	r := min(fw, fh) / 2
	s := float32(0.25)

	var pts [][2]float32
	const n = 16 // tessellation segments
	switch corner {
	case cornerTl:
		pts = append(pts, [2]float32{centerX, 0})
		pts = append(pts, [2]float32{centerX, centerY - r})
		pts = append(pts, cubicPts(
			[2]float32{centerX, centerY - r},
			[2]float32{centerX, centerY - s*r},
			[2]float32{centerX - s*r, centerY},
			[2]float32{centerX - r, centerY}, n)...)
		pts = append(pts, [2]float32{0, centerY})
	case cornerTr:
		pts = append(pts, [2]float32{centerX, 0})
		pts = append(pts, [2]float32{centerX, centerY - r})
		pts = append(pts, cubicPts(
			[2]float32{centerX, centerY - r},
			[2]float32{centerX, centerY - s*r},
			[2]float32{centerX + s*r, centerY},
			[2]float32{centerX + r, centerY}, n)...)
		pts = append(pts, [2]float32{fw, centerY})
	case cornerBl:
		pts = append(pts, [2]float32{centerX, fh})
		pts = append(pts, [2]float32{centerX, centerY + r})
		pts = append(pts, cubicPts(
			[2]float32{centerX, centerY + r},
			[2]float32{centerX, centerY + s*r},
			[2]float32{centerX - s*r, centerY},
			[2]float32{centerX - r, centerY}, n)...)
		pts = append(pts, [2]float32{0, centerY})
	case cornerBr:
		pts = append(pts, [2]float32{centerX, fh})
		pts = append(pts, [2]float32{centerX, centerY + r})
		pts = append(pts, cubicPts(
			[2]float32{centerX, centerY + r},
			[2]float32{centerX, centerY + s*r},
			[2]float32{centerX + s*r, centerY},
			[2]float32{centerX + r, centerY}, n)...)
		pts = append(pts, [2]float32{fw, centerY})
	}
	c.aaStrokePolyline(pts, thick)
}

// cubicPts returns n+1 points along a cubic Bezier.
func cubicPts(p0, p1, p2, p3 [2]float32, n int) [][2]float32 {
	if n < 1 {
		n = 1
	}
	out := make([][2]float32, n+1)
	for i := 0; i <= n; i++ {
		t := float32(i) / float32(n)
		u := 1 - t
		a := u * u * u
		b := 3 * u * u * t
		cc := 3 * u * t * t
		d := t * t * t
		out[i] = [2]float32{
			a*p0[0] + b*p1[0] + cc*p2[0] + d*p3[0],
			a*p0[1] + b*p1[1] + cc*p2[1] + d*p3[1],
		}
	}
	return out
}

// diagonalURLL = '╱' (upper-right to lower-left).
func diagonalURLL(c *r8canvas, light int) {
	fw, fh := float32(c.w), float32(c.h)
	slopeX := min(fw/fh, 1)
	slopeY := min(fh/fw, 1)
	thick := max(1, light)
	c.aaStrokePolyline(extendStrokeEnds([][2]float32{
		{fw + 0.5*slopeX, -0.5 * slopeY},
		{-0.5 * slopeX, fh + 0.5*slopeY},
	}, float32(thick)*0.5), thick)
}

// diagonalCross draws both strokes in one shared-coverage pass.
func diagonalCross(c *r8canvas, light int) {
	fw, fh := float32(c.w), float32(c.h)
	slopeX := min(fw/fh, 1)
	slopeY := min(fh/fw, 1)
	thick := max(1, light)
	e := float32(thick) * 0.5
	c.aaStrokePolylines([][][2]float32{
		extendStrokeEnds([][2]float32{{fw + 0.5*slopeX, -0.5 * slopeY}, {-0.5 * slopeX, fh + 0.5*slopeY}}, e),
		extendStrokeEnds([][2]float32{{-0.5 * slopeX, -0.5 * slopeY}, {fw + 0.5*slopeX, fh + 0.5*slopeY}}, e),
	}, thick)
}

// diagonalULLR = '╲' (upper-left to lower-right).
func diagonalULLR(c *r8canvas, light int) {
	fw, fh := float32(c.w), float32(c.h)
	slopeX := min(fw/fh, 1)
	slopeY := min(fh/fw, 1)
	thick := max(1, light)
	c.aaStrokePolyline(extendStrokeEnds([][2]float32{
		{-0.5 * slopeX, -0.5 * slopeY},
		{fw + 0.5*slopeX, fh + 0.5*slopeY},
	}, float32(thick)*0.5), thick)
}

// drawBoxDrawing draws one box glyph into the canvas.
func drawBoxDrawing(cp uint32, c *r8canvas, light int) bool {
	base := max(1, light)
	l := lightThickness(base)
	h := heavyThickness(base)
	switch cp {
	// ─ light/heavy single line/dash ─
	case 0x2500:
		drawBoxLines(c, base, newBoxLines(boxNone, boxLight, boxNone, boxLight))
	case 0x2501:
		drawBoxLines(c, base, newBoxLines(boxNone, boxHeavy, boxNone, boxHeavy))
	case 0x2502:
		drawBoxLines(c, base, newBoxLines(boxLight, boxNone, boxLight, boxNone))
	case 0x2503:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxNone, boxHeavy, boxNone))
	case 0x2504:
		dashH(c, 3, l, max(l, 4))
	case 0x2505:
		dashH(c, 3, h, max(l, 4))
	case 0x2506:
		dashV(c, 3, l, max(l, 4))
	case 0x2507:
		dashV(c, 3, h, max(l, 4))
	case 0x2508:
		dashH(c, 4, l, max(l, 4))
	case 0x2509:
		dashH(c, 4, h, max(l, 4))
	case 0x250a:
		dashV(c, 4, l, max(l, 4))
	case 0x250b:
		dashV(c, 4, h, max(l, 4))
	// ─ corners ┌┍┎┏ ┐┑┒┓ └┕┖┗ ┘┙┚┛ ─
	case 0x250c:
		drawBoxLines(c, base, newBoxLines(boxNone, boxLight, boxLight, boxNone))
	case 0x250d:
		drawBoxLines(c, base, newBoxLines(boxNone, boxHeavy, boxLight, boxNone))
	case 0x250e:
		drawBoxLines(c, base, newBoxLines(boxNone, boxLight, boxHeavy, boxNone))
	case 0x250f:
		drawBoxLines(c, base, newBoxLines(boxNone, boxHeavy, boxHeavy, boxNone))
	case 0x2510:
		drawBoxLines(c, base, newBoxLines(boxNone, boxNone, boxLight, boxLight))
	case 0x2511:
		drawBoxLines(c, base, newBoxLines(boxNone, boxNone, boxLight, boxHeavy))
	case 0x2512:
		drawBoxLines(c, base, newBoxLines(boxNone, boxNone, boxHeavy, boxLight))
	case 0x2513:
		drawBoxLines(c, base, newBoxLines(boxNone, boxNone, boxHeavy, boxHeavy))
	case 0x2514:
		drawBoxLines(c, base, newBoxLines(boxLight, boxLight, boxNone, boxNone))
	case 0x2515:
		drawBoxLines(c, base, newBoxLines(boxLight, boxHeavy, boxNone, boxNone))
	case 0x2516:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxLight, boxNone, boxNone))
	case 0x2517:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxHeavy, boxNone, boxNone))
	case 0x2518:
		drawBoxLines(c, base, newBoxLines(boxLight, boxNone, boxNone, boxLight))
	case 0x2519:
		drawBoxLines(c, base, newBoxLines(boxLight, boxNone, boxNone, boxHeavy))
	case 0x251a:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxNone, boxNone, boxLight))
	case 0x251b:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxNone, boxNone, boxHeavy))
	// ─ tees ├┝┞┟ ┠┡┢┣ ┤┥┦┧┨┩┪┫ ─
	case 0x251c:
		drawBoxLines(c, base, newBoxLines(boxLight, boxLight, boxLight, boxNone))
	case 0x251d:
		drawBoxLines(c, base, newBoxLines(boxLight, boxHeavy, boxLight, boxNone))
	case 0x251e:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxLight, boxLight, boxNone))
	case 0x251f:
		drawBoxLines(c, base, newBoxLines(boxLight, boxLight, boxHeavy, boxNone))
	case 0x2520:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxLight, boxHeavy, boxNone))
	case 0x2521:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxHeavy, boxLight, boxNone))
	case 0x2522:
		drawBoxLines(c, base, newBoxLines(boxLight, boxHeavy, boxHeavy, boxNone))
	case 0x2523:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxHeavy, boxHeavy, boxNone))
	case 0x2524:
		drawBoxLines(c, base, newBoxLines(boxLight, boxNone, boxLight, boxLight))
	case 0x2525:
		drawBoxLines(c, base, newBoxLines(boxLight, boxNone, boxLight, boxHeavy))
	case 0x2526:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxNone, boxLight, boxLight))
	case 0x2527:
		drawBoxLines(c, base, newBoxLines(boxLight, boxNone, boxHeavy, boxLight))
	case 0x2528:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxNone, boxHeavy, boxLight))
	case 0x2529:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxNone, boxLight, boxHeavy))
	case 0x252a:
		drawBoxLines(c, base, newBoxLines(boxLight, boxNone, boxHeavy, boxHeavy))
	case 0x252b:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxNone, boxHeavy, boxHeavy))
	case 0x252c:
		drawBoxLines(c, base, newBoxLines(boxNone, boxLight, boxLight, boxLight))
	case 0x252d:
		drawBoxLines(c, base, newBoxLines(boxNone, boxLight, boxLight, boxHeavy))
	case 0x252e:
		drawBoxLines(c, base, newBoxLines(boxNone, boxHeavy, boxLight, boxLight))
	case 0x252f:
		drawBoxLines(c, base, newBoxLines(boxNone, boxHeavy, boxLight, boxHeavy))
	case 0x2530:
		drawBoxLines(c, base, newBoxLines(boxNone, boxLight, boxHeavy, boxLight))
	case 0x2531:
		drawBoxLines(c, base, newBoxLines(boxNone, boxLight, boxHeavy, boxHeavy))
	case 0x2532:
		drawBoxLines(c, base, newBoxLines(boxNone, boxHeavy, boxHeavy, boxLight))
	case 0x2533:
		drawBoxLines(c, base, newBoxLines(boxNone, boxHeavy, boxHeavy, boxHeavy))
	case 0x2534:
		drawBoxLines(c, base, newBoxLines(boxLight, boxLight, boxNone, boxLight))
	case 0x2535:
		drawBoxLines(c, base, newBoxLines(boxLight, boxLight, boxNone, boxHeavy))
	case 0x2536:
		drawBoxLines(c, base, newBoxLines(boxLight, boxHeavy, boxNone, boxLight))
	case 0x2537:
		drawBoxLines(c, base, newBoxLines(boxLight, boxHeavy, boxNone, boxHeavy))
	case 0x2538:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxLight, boxNone, boxLight))
	case 0x2539:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxLight, boxNone, boxHeavy))
	case 0x253a:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxHeavy, boxNone, boxLight))
	case 0x253b:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxHeavy, boxNone, boxHeavy))
	case 0x253c:
		drawBoxLines(c, base, newBoxLines(boxLight, boxLight, boxLight, boxLight))
	case 0x253d:
		drawBoxLines(c, base, newBoxLines(boxLight, boxLight, boxLight, boxHeavy))
	case 0x253e:
		drawBoxLines(c, base, newBoxLines(boxLight, boxHeavy, boxLight, boxLight))
	case 0x253f:
		drawBoxLines(c, base, newBoxLines(boxLight, boxHeavy, boxLight, boxHeavy))
	// ─ plus-shaped + mixed heavy ─
	case 0x2540:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxLight, boxLight, boxLight))
	case 0x2541:
		drawBoxLines(c, base, newBoxLines(boxLight, boxLight, boxHeavy, boxLight))
	case 0x2542:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxLight, boxHeavy, boxLight))
	case 0x2543:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxLight, boxLight, boxHeavy))
	case 0x2544:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxHeavy, boxLight, boxLight))
	case 0x2545:
		drawBoxLines(c, base, newBoxLines(boxLight, boxLight, boxHeavy, boxHeavy))
	case 0x2546:
		drawBoxLines(c, base, newBoxLines(boxLight, boxHeavy, boxHeavy, boxLight))
	case 0x2547:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxHeavy, boxLight, boxHeavy))
	case 0x2548:
		drawBoxLines(c, base, newBoxLines(boxLight, boxHeavy, boxHeavy, boxHeavy))
	case 0x2549:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxLight, boxHeavy, boxHeavy))
	case 0x254a:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxHeavy, boxHeavy, boxLight))
	case 0x254b:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxHeavy, boxHeavy, boxHeavy))
	case 0x254c:
		dashH(c, 2, l, l)
	case 0x254d:
		dashH(c, 2, h, h)
	case 0x254e:
		dashV(c, 2, l, h)
	case 0x254f:
		dashV(c, 2, h, h)
	// ─ double-line set ═║╒… ─
	case 0x2550:
		drawBoxLines(c, base, newBoxLines(boxNone, boxDouble, boxNone, boxDouble))
	case 0x2551:
		drawBoxLines(c, base, newBoxLines(boxDouble, boxNone, boxDouble, boxNone))
	case 0x2552:
		drawBoxLines(c, base, newBoxLines(boxNone, boxDouble, boxLight, boxNone))
	case 0x2553:
		drawBoxLines(c, base, newBoxLines(boxNone, boxLight, boxDouble, boxNone))
	case 0x2554:
		drawBoxLines(c, base, newBoxLines(boxNone, boxDouble, boxDouble, boxNone))
	case 0x2555:
		drawBoxLines(c, base, newBoxLines(boxNone, boxNone, boxLight, boxDouble))
	case 0x2556:
		drawBoxLines(c, base, newBoxLines(boxNone, boxNone, boxDouble, boxLight))
	case 0x2557:
		drawBoxLines(c, base, newBoxLines(boxNone, boxNone, boxDouble, boxDouble))
	case 0x2558:
		drawBoxLines(c, base, newBoxLines(boxLight, boxDouble, boxNone, boxNone))
	case 0x2559:
		drawBoxLines(c, base, newBoxLines(boxDouble, boxLight, boxNone, boxNone))
	case 0x255a:
		drawBoxLines(c, base, newBoxLines(boxDouble, boxDouble, boxNone, boxNone))
	case 0x255b:
		drawBoxLines(c, base, newBoxLines(boxLight, boxNone, boxNone, boxDouble))
	case 0x255c:
		drawBoxLines(c, base, newBoxLines(boxDouble, boxNone, boxNone, boxLight))
	case 0x255d:
		drawBoxLines(c, base, newBoxLines(boxDouble, boxNone, boxNone, boxDouble))
	case 0x255e:
		drawBoxLines(c, base, newBoxLines(boxLight, boxDouble, boxLight, boxNone))
	case 0x255f:
		drawBoxLines(c, base, newBoxLines(boxDouble, boxLight, boxDouble, boxNone))
	case 0x2560:
		drawBoxLines(c, base, newBoxLines(boxDouble, boxDouble, boxDouble, boxNone))
	case 0x2561:
		drawBoxLines(c, base, newBoxLines(boxLight, boxNone, boxLight, boxDouble))
	case 0x2562:
		drawBoxLines(c, base, newBoxLines(boxDouble, boxNone, boxDouble, boxLight))
	case 0x2563:
		drawBoxLines(c, base, newBoxLines(boxDouble, boxNone, boxDouble, boxDouble))
	case 0x2564:
		drawBoxLines(c, base, newBoxLines(boxNone, boxDouble, boxLight, boxDouble))
	case 0x2565:
		drawBoxLines(c, base, newBoxLines(boxNone, boxLight, boxDouble, boxLight))
	case 0x2566:
		drawBoxLines(c, base, newBoxLines(boxNone, boxDouble, boxDouble, boxDouble))
	case 0x2567:
		drawBoxLines(c, base, newBoxLines(boxLight, boxDouble, boxNone, boxDouble))
	case 0x2568:
		drawBoxLines(c, base, newBoxLines(boxDouble, boxLight, boxNone, boxLight))
	case 0x2569:
		drawBoxLines(c, base, newBoxLines(boxDouble, boxDouble, boxNone, boxDouble))
	case 0x256a:
		drawBoxLines(c, base, newBoxLines(boxLight, boxDouble, boxLight, boxDouble))
	case 0x256b:
		drawBoxLines(c, base, newBoxLines(boxDouble, boxLight, boxDouble, boxLight))
	case 0x256c:
		drawBoxLines(c, base, newBoxLines(boxDouble, boxDouble, boxDouble, boxDouble))
	// ─ rounded corners + diagonals ─
	case 0x256d:
		arc(c, cornerBr, l)
	case 0x256e:
		arc(c, cornerBl, l)
	case 0x256f:
		arc(c, cornerTl, l)
	case 0x2570:
		arc(c, cornerTr, l)
	case 0x2571:
		diagonalURLL(c, l)
	case 0x2572:
		diagonalULLR(c, l)
	case 0x2573:
		diagonalCross(c, l)
	// ─ half-lines / stubs (one arm, none else) ─
	case 0x2574:
		drawBoxLines(c, base, newBoxLines(boxNone, boxNone, boxNone, boxLight))
	case 0x2575:
		drawBoxLines(c, base, newBoxLines(boxLight, boxNone, boxNone, boxNone))
	case 0x2576:
		drawBoxLines(c, base, newBoxLines(boxNone, boxLight, boxNone, boxNone))
	case 0x2577:
		drawBoxLines(c, base, newBoxLines(boxNone, boxNone, boxLight, boxNone))
	case 0x2578:
		drawBoxLines(c, base, newBoxLines(boxNone, boxNone, boxNone, boxHeavy))
	case 0x2579:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxNone, boxNone, boxNone))
	case 0x257a:
		drawBoxLines(c, base, newBoxLines(boxNone, boxHeavy, boxNone, boxNone))
	case 0x257b:
		drawBoxLines(c, base, newBoxLines(boxNone, boxNone, boxHeavy, boxNone))
	case 0x257c:
		drawBoxLines(c, base, newBoxLines(boxNone, boxHeavy, boxNone, boxLight))
	case 0x257d:
		drawBoxLines(c, base, newBoxLines(boxLight, boxNone, boxHeavy, boxNone))
	case 0x257e:
		drawBoxLines(c, base, newBoxLines(boxNone, boxLight, boxNone, boxHeavy))
	case 0x257f:
		drawBoxLines(c, base, newBoxLines(boxHeavy, boxNone, boxLight, boxNone))
	default:
		return false
	}
	return true
}
