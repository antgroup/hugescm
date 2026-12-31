package crosswords

import (
	"bytes"
	"errors"
	"math"
	"strconv"

	"github.com/antgroup/hugescm/modules/graphics"
)

// fmt=vg model types live in modules/graphics; aliases keep the parser and tests on the shared contract.

const (
	GlyphVectorOpFill   = graphics.GlyphVectorOpFill
	GlyphVectorOpStroke = graphics.GlyphVectorOpStroke
	GlyphVectorOpClip   = graphics.GlyphVectorOpClip
)

const (
	GlyphVectorNonZero = graphics.GlyphVectorNonZero
	GlyphVectorEvenOdd = graphics.GlyphVectorEvenOdd
)

const (
	GlyphVectorCapRound  = graphics.GlyphVectorCapRound
	GlyphVectorCapButt   = graphics.GlyphVectorCapButt
	GlyphVectorCapSquare = graphics.GlyphVectorCapSquare
)

const (
	GlyphVectorJoinRound = graphics.GlyphVectorJoinRound
	GlyphVectorJoinBevel = graphics.GlyphVectorJoinBevel
	GlyphVectorJoinMiter = graphics.GlyphVectorJoinMiter
)

const (
	GlyphVectorSpreadPad     = graphics.GlyphVectorSpreadPad
	GlyphVectorSpreadReflect = graphics.GlyphVectorSpreadReflect
	GlyphVectorSpreadRepeat  = graphics.GlyphVectorSpreadRepeat
)

const (
	GlyphVectorColorSolid    = graphics.GlyphVectorColorSolid
	GlyphVectorColorGradient = graphics.GlyphVectorColorGradient
)

const (
	GlyphVectorGradientLinear = graphics.GlyphVectorGradientLinear
	GlyphVectorGradientRadial = graphics.GlyphVectorGradientRadial
)

const (
	GlyphVectorMove  = graphics.GlyphVectorMove
	GlyphVectorLine  = graphics.GlyphVectorLine
	GlyphVectorQuad  = graphics.GlyphVectorQuad
	GlyphVectorCubic = graphics.GlyphVectorCubic
	GlyphVectorClose = graphics.GlyphVectorClose
)

type (
	GlyphVector         = graphics.GlyphVector
	GlyphVectorSegment  = graphics.GlyphVectorSegment
	GlyphVectorSolid    = graphics.GlyphVectorSolid
	GlyphVectorStop     = graphics.GlyphVectorStop
	GlyphVectorGradient = graphics.GlyphVectorGradient
	GlyphVectorColor    = graphics.GlyphVectorColor
	GlyphVectorLayer    = graphics.GlyphVectorLayer
)

const (
	gvMaxSegments      = 2048
	gvMaxLayers        = 128
	gvMaxStops         = 16
	gvMaxExtentMult    = float32(1)
	gvMaxInkMultiple   = float32(64)
	gvMaxMatrixStretch = 4096.0
	gvMaxViewBoxAspect = float32(4096)
	gvMaxViewBoxValue  = float32(1_000_000)
	gvMaxCodepoint     = 32
)

var errGVTooLarge = errors.New("vg too large")

type gvViewBox struct{ x, y, w, h float32 }

func (v gvViewBox) sizeFor(fit uint8) float32 {
	if fit == uint8(glyphSizeCover) || fit == uint8(glyphSizeStretch) {
		if v.w < v.h {
			return v.w
		}
		return v.h
	}
	if v.w > v.h {
		return v.w
	}
	return v.h
}

type gvCursor struct {
	s   []byte
	pos int
}

func (c *gvCursor) eof() bool { return c.pos >= len(c.s) }
func (c *gvCursor) peek() (byte, bool) {
	if c.pos >= len(c.s) {
		return 0, false
	}
	return c.s[c.pos], true
}
func (c *gvCursor) skipWSP() {
	for c.pos < len(c.s) && c.s[c.pos] == ' ' {
		c.pos++
	}
}
func (c *gvCursor) skipCommaWSP() {
	c.skipWSP()
	if c.pos < len(c.s) && c.s[c.pos] == ',' {
		c.pos++
		c.skipWSP()
	}
}
func (c *gvCursor) moreArgs() bool {
	c.skipWSP()
	b, ok := c.peek()
	if !ok {
		return false
	}
	if b == ',' {
		c.pos++
		c.skipWSP()
		return true
	}
	return (b >= '0' && b <= '9') || b == '.' || b == '+' || b == '-'
}
func (c *gvCursor) digits() int {
	start := c.pos
	for c.pos < len(c.s) && c.s[c.pos] >= '0' && c.s[c.pos] <= '9' {
		c.pos++
	}
	return c.pos - start
}
func (c *gvCursor) number() (float32, error) {
	start := c.pos
	if c.pos < len(c.s) && (c.s[c.pos] == '+' || c.s[c.pos] == '-') {
		c.pos++
	}
	intDigits := c.digits()
	fracDigits := 0
	if c.pos < len(c.s) && c.s[c.pos] == '.' {
		dot := c.pos
		c.pos++
		fracDigits = c.digits()
		if fracDigits == 0 {
			c.pos = dot
		}
	}
	if intDigits == 0 && fracDigits == 0 {
		return 0, errGlyphVectorMalformed
	}
	if c.pos < len(c.s) && (c.s[c.pos] == 'e' || c.s[c.pos] == 'E') {
		mark := c.pos
		c.pos++
		if c.pos < len(c.s) && (c.s[c.pos] == '+' || c.s[c.pos] == '-') {
			c.pos++
		}
		if c.digits() == 0 {
			c.pos = mark
		}
	}
	text := string(c.s[start:c.pos])
	v, err := strconv.ParseFloat(text, 32)
	if err != nil {
		if math.IsInf(v, 0) {
			return 0, errGVTooLarge
		}
		if errors.Is(err, strconv.ErrRange) {
			return float32(v), nil // underflow to zero
		}
		return 0, errGlyphVectorMalformed
	}
	f := float32(v)
	if math.IsInf(float64(f), 0) || math.IsNaN(float64(f)) {
		return 0, errGVTooLarge
	}
	return f, nil
}
func (c *gvCursor) flag() (bool, error) {
	b, ok := c.peek()
	if !ok {
		return false, errGlyphVectorMalformed
	}
	switch b {
	case '0':
		c.pos++
		return false, nil
	case '1':
		c.pos++
		return true, nil
	}
	return false, errGlyphVectorMalformed
}
func (c *gvCursor) pair() (float64, float64, error) {
	x, err := c.number()
	if err != nil {
		return 0, 0, err
	}
	c.skipCommaWSP()
	y, err := c.number()
	if err != nil {
		return 0, 0, err
	}
	return float64(x), float64(y), nil
}

var errGlyphVectorMalformed = errors.New("malformed glyph vector")

func parseGVViewBox(raw []byte) (gvViewBox, bool) {
	c := gvCursor{s: raw}
	c.skipWSP()
	var values [4]float32
	for i := range values {
		if i > 0 {
			c.skipCommaWSP()
		}
		v, err := c.number()
		if err != nil || float64(absF32(v)) > float64(gvMaxViewBoxValue) {
			return gvViewBox{}, false
		}
		values[i] = v
	}
	c.skipWSP()
	if !c.eof() {
		return gvViewBox{}, false
	}
	x, y, w, h := values[0], values[1], values[2], values[3]
	if !(w > 0 && h > 0 && w <= h*gvMaxViewBoxAspect && h <= w*gvMaxViewBoxAspect) {
		return gvViewBox{}, false
	}
	return gvViewBox{x: x, y: y, w: w, h: h}, true
}

func absF32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

type gvBounds struct {
	x0, y0, x1, y1 float32
}

func newGVBounds(vb gvViewBox, size float32) gvBounds {
	margin := size * gvMaxExtentMult
	return gvBounds{vb.x - margin, vb.y - margin, vb.x + vb.w + margin, vb.y + vb.h + margin}
}

func (b gvBounds) check(x, y float64) (float64, float64, error) {
	xf, yf := float32(x), float32(y)
	if xf >= b.x0 && xf <= b.x1 && yf >= b.y0 && yf <= b.y1 {
		return float64(xf), float64(yf), nil
	}
	return 0, 0, errGVTooLarge
}

type gvBudget struct {
	segments int
	ink      float64
}

type gvPathWriter struct {
	segments           []GlyphVectorSegment
	bounds             gvBounds
	budget             *gvBudget
	strokeWidth        float64
	transform          [6]float64
	hasTransform       bool
	penX, penY         float64
	startX, startY     float64
	startVbX, startVbY float64
	needsMove          bool
}

func gvDistance(ax, ay, bx, by float64) float64 { return math.Hypot(bx-ax, by-ay) }

func (w *gvPathWriter) spend() error {
	w.budget.segments--
	if w.budget.segments < 0 {
		return errGVTooLarge
	}
	return nil
}
func (w *gvPathWriter) spendInk(length float64) error {
	w.budget.ink -= length + w.strokeWidth
	if w.budget.ink < 0 {
		return errGVTooLarge
	}
	return nil
}
func (w *gvPathWriter) place(x, y float64) (float32, float32, float64, float64, error) {
	vx, vy := x, y
	if w.hasTransform {
		m := w.transform
		vx = m[0]*x + m[2]*y + m[4]
		vy = m[1]*x + m[3]*y + m[5]
	}
	cx, cy, err := w.bounds.check(vx, vy)
	if err != nil {
		return 0, 0, 0, 0, err
	}
	return float32(x), float32(y), cx, cy, nil
}
func (w *gvPathWriter) moveTo(x, y float64) error {
	if err := w.spend(); err != nil {
		return err
	}
	xf, yf, vx, vy, err := w.place(x, y)
	if err != nil {
		return err
	}
	if err := w.spendInk(0); err != nil {
		return err
	}
	w.segments = append(w.segments, GlyphVectorSegment{Op: GlyphVectorMove, X: xf, Y: yf})
	w.startX, w.startY = float64(xf), float64(yf)
	w.startVbX, w.startVbY = vx, vy
	w.penX, w.penY = vx, vy
	w.needsMove = false
	return nil
}
func (w *gvPathWriter) ensureOpen() error {
	if w.needsMove {
		return w.moveTo(w.startX, w.startY)
	}
	return nil
}
func (w *gvPathWriter) lineTo(x, y float64) error {
	if err := w.ensureOpen(); err != nil {
		return err
	}
	if err := w.spend(); err != nil {
		return err
	}
	xf, yf, vx, vy, err := w.place(x, y)
	if err != nil {
		return err
	}
	if err := w.spendInk(gvDistance(w.penX, w.penY, vx, vy)); err != nil {
		return err
	}
	w.penX, w.penY = vx, vy
	w.segments = append(w.segments, GlyphVectorSegment{Op: GlyphVectorLine, X: xf, Y: yf})
	return nil
}
func (w *gvPathWriter) quadTo(cx, cy, x, y float64) error {
	if err := w.ensureOpen(); err != nil {
		return err
	}
	if err := w.spend(); err != nil {
		return err
	}
	cxf, cyf, vcx, vcy, err := w.place(cx, cy)
	if err != nil {
		return err
	}
	xf, yf, vx, vy, err := w.place(x, y)
	if err != nil {
		return err
	}
	if err := w.spendInk(gvDistance(w.penX, w.penY, vcx, vcy) + gvDistance(vcx, vcy, vx, vy)); err != nil {
		return err
	}
	w.penX, w.penY = vx, vy
	w.segments = append(w.segments, GlyphVectorSegment{Op: GlyphVectorQuad, C1X: cxf, C1Y: cyf, X: xf, Y: yf})
	return nil
}
func (w *gvPathWriter) cubicTo(c1x, c1y, c2x, c2y, x, y float64) error {
	if err := w.ensureOpen(); err != nil {
		return err
	}
	if err := w.spend(); err != nil {
		return err
	}
	c1xf, c1yf, vc1x, vc1y, err := w.place(c1x, c1y)
	if err != nil {
		return err
	}
	c2xf, c2yf, vc2x, vc2y, err := w.place(c2x, c2y)
	if err != nil {
		return err
	}
	xf, yf, vx, vy, err := w.place(x, y)
	if err != nil {
		return err
	}
	if err := w.spendInk(gvDistance(w.penX, w.penY, vc1x, vc1y) + gvDistance(vc1x, vc1y, vc2x, vc2y) + gvDistance(vc2x, vc2y, vx, vy)); err != nil {
		return err
	}
	w.penX, w.penY = vx, vy
	w.segments = append(w.segments, GlyphVectorSegment{Op: GlyphVectorCubic, C1X: c1xf, C1Y: c1yf, C2X: c2xf, C2Y: c2yf, X: xf, Y: yf})
	return nil
}
func (w *gvPathWriter) closePath() error {
	if !w.needsMove {
		if err := w.spend(); err != nil {
			return err
		}
		if err := w.spendInk(gvDistance(w.penX, w.penY, w.startVbX, w.startVbY)); err != nil {
			return err
		}
		w.penX, w.penY = w.startVbX, w.startVbY
		w.segments = append(w.segments, GlyphVectorSegment{Op: GlyphVectorClose})
		w.needsMove = true
	}
	return nil
}

type gvLastControl struct {
	kind int // 0 none, 1 cubic, 2 quad
	x, y float64
}

func parseGVPathData(raw []byte, bounds gvBounds, budget *gvBudget, strokeWidth float64, transform [6]float32, hasTransform bool) ([]GlyphVectorSegment, error) {
	c := gvCursor{s: raw}
	w := gvPathWriter{bounds: bounds, budget: budget, strokeWidth: strokeWidth, hasTransform: hasTransform}
	if hasTransform {
		for i := range 6 {
			w.transform[i] = float64(transform[i])
		}
	}
	var cx, cy float64
	var last gvLastControl
	c.skipWSP()
	b, ok := c.peek()
	if !ok || (b != 'M' && b != 'm') {
		return nil, errGlyphVectorMalformed
	}
	for {
		c.skipWSP()
		cmd, ok := c.peek()
		if !ok {
			break
		}
		c.pos++
		rel := cmd >= 'a' && cmd <= 'z'
		upper := cmd
		if rel {
			upper = cmd - 'a' + 'A'
		}
		c.skipWSP()
		ox, oy := 0.0, 0.0
		if rel {
			ox, oy = cx, cy
		}
		switch upper {
		case 'M':
			x, y, err := c.pair()
			if err != nil {
				return nil, err
			}
			x, y = ox+x, oy+y
			if err := w.moveTo(x, y); err != nil {
				return nil, err
			}
			cx, cy = x, y
			for c.moreArgs() {
				dx, dy := ox, oy
				if rel {
					dx, dy = cx, cy
				}
				x, y, err := c.pair()
				if err != nil {
					return nil, err
				}
				x, y = dx+x, dy+y
				if err := w.lineTo(x, y); err != nil {
					return nil, err
				}
				cx, cy = x, y
			}
			last = gvLastControl{}
		case 'Z':
			if err := w.closePath(); err != nil {
				return nil, err
			}
			cx, cy = w.startX, w.startY
			last = gvLastControl{}
		case 'L':
			for {
				dx, dy := 0.0, 0.0
				if rel {
					dx, dy = cx, cy
				}
				x, y, err := c.pair()
				if err != nil {
					return nil, err
				}
				x, y = dx+x, dy+y
				if err := w.lineTo(x, y); err != nil {
					return nil, err
				}
				cx, cy = x, y
				last = gvLastControl{}
				if !c.moreArgs() {
					break
				}
			}
		case 'H':
			for {
				val, err := c.number()
				if err != nil {
					return nil, err
				}
				x := float64(val)
				if rel {
					x += cx
				}
				if err := w.lineTo(x, cy); err != nil {
					return nil, err
				}
				cx = x
				last = gvLastControl{}
				if !c.moreArgs() {
					break
				}
			}
		case 'V':
			for {
				val, err := c.number()
				if err != nil {
					return nil, err
				}
				y := float64(val)
				if rel {
					y += cy
				}
				if err := w.lineTo(cx, y); err != nil {
					return nil, err
				}
				cy = y
				last = gvLastControl{}
				if !c.moreArgs() {
					break
				}
			}
		case 'C':
			for {
				dx, dy := 0.0, 0.0
				if rel {
					dx, dy = cx, cy
				}
				x1, y1, err := c.pair()
				if err != nil {
					return nil, err
				}
				c.skipCommaWSP()
				x2, y2, err := c.pair()
				if err != nil {
					return nil, err
				}
				c.skipCommaWSP()
				x, y, err := c.pair()
				if err != nil {
					return nil, err
				}
				x1, y1, x2, y2, x, y = dx+x1, dy+y1, dx+x2, dy+y2, dx+x, dy+y
				if err := w.cubicTo(x1, y1, x2, y2, x, y); err != nil {
					return nil, err
				}
				cx, cy = x, y
				last = gvLastControl{kind: 1, x: x2, y: y2}
				if !c.moreArgs() {
					break
				}
			}
		case 'S':
			for {
				dx, dy := 0.0, 0.0
				if rel {
					dx, dy = cx, cy
				}
				x1, y1 := cx, cy
				if last.kind == 1 {
					x1, y1 = 2*cx-last.x, 2*cy-last.y
				}
				x2, y2, err := c.pair()
				if err != nil {
					return nil, err
				}
				c.skipCommaWSP()
				x, y, err := c.pair()
				if err != nil {
					return nil, err
				}
				x2, y2, x, y = dx+x2, dy+y2, dx+x, dy+y
				if err := w.cubicTo(x1, y1, x2, y2, x, y); err != nil {
					return nil, err
				}
				cx, cy = x, y
				last = gvLastControl{kind: 1, x: x2, y: y2}
				if !c.moreArgs() {
					break
				}
			}
		case 'Q':
			for {
				dx, dy := 0.0, 0.0
				if rel {
					dx, dy = cx, cy
				}
				x1, y1, err := c.pair()
				if err != nil {
					return nil, err
				}
				c.skipCommaWSP()
				x, y, err := c.pair()
				if err != nil {
					return nil, err
				}
				x1, y1, x, y = dx+x1, dy+y1, dx+x, dy+y
				if err := w.quadTo(x1, y1, x, y); err != nil {
					return nil, err
				}
				cx, cy = x, y
				last = gvLastControl{kind: 2, x: x1, y: y1}
				if !c.moreArgs() {
					break
				}
			}
		case 'T':
			for {
				dx, dy := 0.0, 0.0
				if rel {
					dx, dy = cx, cy
				}
				x1, y1 := cx, cy
				if last.kind == 2 {
					x1, y1 = 2*cx-last.x, 2*cy-last.y
				}
				x, y, err := c.pair()
				if err != nil {
					return nil, err
				}
				x, y = dx+x, dy+y
				if err := w.quadTo(x1, y1, x, y); err != nil {
					return nil, err
				}
				cx, cy = x, y
				last = gvLastControl{kind: 2, x: x1, y: y1}
				if !c.moreArgs() {
					break
				}
			}
		case 'A':
			for {
				dx, dy := 0.0, 0.0
				if rel {
					dx, dy = cx, cy
				}
				rx, err := c.number()
				if err != nil {
					return nil, err
				}
				c.skipCommaWSP()
				ry, err := c.number()
				if err != nil {
					return nil, err
				}
				c.skipCommaWSP()
				rot, err := c.number()
				if err != nil {
					return nil, err
				}
				c.skipCommaWSP()
				largeArc, err := c.flag()
				if err != nil {
					return nil, err
				}
				c.skipCommaWSP()
				sweep, err := c.flag()
				if err != nil {
					return nil, err
				}
				c.skipCommaWSP()
				x, y, err := c.pair()
				if err != nil {
					return nil, err
				}
				x, y = dx+x, dy+y
				if err := gvArcTo(&w, cx, cy, float64(rx), float64(ry), float64(rot), largeArc, sweep, x, y); err != nil {
					return nil, err
				}
				cx, cy = x, y
				last = gvLastControl{}
				if !c.moreArgs() {
					break
				}
			}
		default:
			return nil, errGlyphVectorMalformed
		}
	}
	return w.segments, nil
}

func gvArcTo(w *gvPathWriter, x1, y1, rx, ry, rotationDeg float64, largeArc, sweep bool, x2, y2 float64) error {
	if x1 == x2 && y1 == y2 {
		return nil
	}
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx == 0 || ry == 0 {
		return w.lineTo(x2, y2)
	}
	phi := rotationDeg * math.Pi / 180
	sinPhi, cosPhi := math.Sincos(phi)
	hx, hy := (x1-x2)/2, (y1-y2)/2
	x1p := cosPhi*hx + sinPhi*hy
	y1p := -sinPhi*hx + cosPhi*hy
	lambda := (x1p*x1p)/(rx*rx) + (y1p*y1p)/(ry*ry)
	if lambda > 1 {
		s := math.Sqrt(lambda)
		rx *= s
		ry *= s
	}
	rx2, ry2 := rx*rx, ry*ry
	num := rx2*ry2 - rx2*y1p*y1p - ry2*x1p*x1p
	den := rx2*y1p*y1p + ry2*x1p*x1p
	coef := 0.0
	if den > 0 {
		coef = math.Sqrt(math.Max(0, num/den))
	}
	if largeArc == sweep {
		coef = -coef
	}
	cxp := coef * rx * y1p / ry
	cyp := -coef * ry * x1p / rx
	centerX := cosPhi*cxp - sinPhi*cyp + (x1+x2)/2
	centerY := sinPhi*cxp + cosPhi*cyp + (y1+y2)/2
	angle := func(ux, uy, vx, vy float64) float64 {
		return math.Atan2(ux*vy-uy*vx, ux*vx+uy*vy)
	}
	ux, uy := (x1p-cxp)/rx, (y1p-cyp)/ry
	vx, vy := (-x1p-cxp)/rx, (-y1p-cyp)/ry
	theta1 := angle(1, 0, ux, uy)
	delta := math.Mod(angle(ux, uy, vx, vy), 2*math.Pi)
	if !sweep && delta > 0 {
		delta -= 2 * math.Pi
	} else if sweep && delta < 0 {
		delta += 2 * math.Pi
	}
	if math.IsNaN(delta) || math.IsInf(delta, 0) {
		return errGlyphVectorMalformed
	}
	pieces := min(max(int(math.Ceil(math.Abs(delta)/(math.Pi/2))), 1), 4)
	step := delta / float64(pieces)
	kappa := 4.0 / 3.0 * math.Tan(step/4)
	point := func(t float64) (float64, float64) {
		sinT, cosT := math.Sincos(t)
		return centerX + rx*cosT*cosPhi - ry*sinT*sinPhi,
			centerY + rx*cosT*sinPhi + ry*sinT*cosPhi
	}
	tangent := func(t float64) (float64, float64) {
		sinT, cosT := math.Sincos(t)
		return -rx*sinT*cosPhi - ry*cosT*sinPhi,
			-rx*sinT*sinPhi + ry*cosT*cosPhi
	}
	t := theta1
	fromX, fromY := x1, y1
	for i := range pieces {
		next := t + step
		toX, toY := x2, y2
		if i+1 != pieces {
			toX, toY = point(next)
		}
		d1x, d1y := tangent(t)
		d2x, d2y := tangent(next)
		if err := w.cubicTo(fromX+kappa*d1x, fromY+kappa*d1y, toX-kappa*d2x, toY-kappa*d2y, toX, toY); err != nil {
			return err
		}
		fromX, fromY = toX, toY
		t = next
	}
	return nil
}

func gvTrim(raw []byte) []byte {
	start := 0
	for start < len(raw) && raw[start] == ' ' {
		start++
	}
	end := len(raw)
	for end > start && raw[end-1] == ' ' {
		end--
	}
	return raw[start:end]
}

func gvStretch(m [6]float32) (least, most float64) {
	a, b, c, d := float64(m[0]), float64(m[1]), float64(m[2]), float64(m[3])
	sum := a*a + b*b + c*c + d*d
	det := math.Abs(a*d - b*c)
	most = math.Sqrt((sum + math.Sqrt(math.Max(0, sum*sum-4*det*det))) / 2)
	if most > 0 {
		least = det / most
	}
	return
}

func gvScaleOf(m [6]float32, has bool) float64 {
	if !has {
		return 1
	}
	_, most := gvStretch(m)
	return most
}

func gvReadMatrix(c *gvCursor) ([6]float32, error) {
	c.skipWSP()
	var m [6]float32
	for i := range m {
		if i > 0 {
			c.skipCommaWSP()
		}
		v, err := c.number()
		if err != nil {
			return m, err
		}
		m[i] = v
	}
	least, most := gvStretch(m)
	if !(least >= 1/gvMaxMatrixStretch && most <= gvMaxMatrixStretch) {
		return m, errGlyphVectorMalformed
	}
	return m, nil
}

func gvSplitMatrix(rest []byte) ([]byte, [6]float32, bool, error) {
	rest = gvTrim(rest)
	var end int
	if bytes.HasPrefix(rest, []byte("lin(")) || bytes.HasPrefix(rest, []byte("rad(")) {
		i := bytes.IndexByte(rest, ')')
		if i < 0 {
			return nil, [6]float32{}, false, errGlyphVectorMalformed
		}
		end = i + 1
	} else if i := bytes.IndexByte(rest, ','); i >= 0 {
		end = i
	} else {
		end = len(rest)
	}
	value := gvTrim(rest[:end])
	tail := gvTrim(rest[end:])
	if len(tail) == 0 {
		return value, [6]float32{}, false, nil
	}
	if tail[0] != ',' {
		return nil, [6]float32{}, false, errGlyphVectorMalformed
	}
	tail = gvTrim(tail[1:])
	if len(tail) == 0 || tail[0] != 'm' {
		return nil, [6]float32{}, false, errGlyphVectorMalformed
	}
	c := gvCursor{s: tail[1:]}
	m, err := gvReadMatrix(&c)
	if err != nil {
		return nil, m, false, err
	}
	c.skipWSP()
	if !c.eof() {
		return nil, m, false, errGlyphVectorMalformed
	}
	return value, m, true, nil
}

func gvParseFillRule(raw []byte) (uint8, error) {
	switch string(raw) {
	case "nonzero":
		return GlyphVectorNonZero, nil
	case "evenodd":
		return GlyphVectorEvenOdd, nil
	}
	return 0, errGlyphVectorMalformed
}

func gvParseCount(raw []byte) (int, error) {
	if len(raw) == 0 || len(raw) > 4 {
		return 0, errGlyphVectorMalformed
	}
	n := 0
	for _, b := range raw {
		if b < '0' || b > '9' {
			return 0, errGlyphVectorMalformed
		}
		n = n*10 + int(b-'0')
	}
	return n, nil
}

func gvParseWholeNumber(raw []byte) (float32, error) {
	c := gvCursor{s: raw}
	v, err := c.number()
	if err != nil {
		return 0, err
	}
	if !c.eof() {
		return 0, errGlyphVectorMalformed
	}
	return v, nil
}

func gvParseHexColor(hex []byte) ([4]uint8, bool) {
	if len(hex) != 6 && len(hex) != 8 {
		return [4]uint8{}, false
	}
	for _, b := range hex {
		if (b < '0' || b > '9') && (b < 'a' || b > 'f') && (b < 'A' || b > 'F') {
			return [4]uint8{}, false
		}
	}
	out := [4]uint8{0, 0, 0, 0xff}
	for i := 0; i < len(hex); i += 2 {
		v, _ := strconv.ParseUint(string(hex[i:i+2]), 16, 8)
		out[i/2] = uint8(v)
	}
	return out, true
}

func gvParseSolid(raw []byte) (GlyphVectorSolid, error) {
	if string(raw) == "fg" {
		return GlyphVectorSolid{Foreground: true, Alpha: 0xff}, nil
	}
	if bytes.HasPrefix(raw, []byte("fg@")) {
		a, err := gvParseWholeNumber(raw[3:])
		if err != nil {
			return GlyphVectorSolid{}, err
		}
		if a < 0 || a > 1 {
			return GlyphVectorSolid{}, errGlyphVectorMalformed
		}
		return GlyphVectorSolid{Foreground: true, Alpha: uint8(math.Round(float64(a) * 255))}, nil
	}
	if len(raw) == 0 || raw[0] != '#' {
		return GlyphVectorSolid{}, errGlyphVectorMalformed
	}
	rgba, ok := gvParseHexColor(raw[1:])
	if !ok {
		return GlyphVectorSolid{}, errGlyphVectorMalformed
	}
	return GlyphVectorSolid{RGBA: rgba}, nil
}

func gvParseColor(raw []byte) (GlyphVectorColor, error) {
	if bytes.HasPrefix(raw, []byte("lin(")) {
		g, err := gvParseGradient(raw, false)
		return GlyphVectorColor{Kind: GlyphVectorColorGradient, Gradient: g}, err
	}
	if bytes.HasPrefix(raw, []byte("rad(")) {
		g, err := gvParseGradient(raw, true)
		return GlyphVectorColor{Kind: GlyphVectorColorGradient, Gradient: g}, err
	}
	s, err := gvParseSolid(raw)
	return GlyphVectorColor{Kind: GlyphVectorColorSolid, Solid: s}, err
}

func gvParseGradient(raw []byte, radial bool) (GlyphVectorGradient, error) {
	var g GlyphVectorGradient
	if len(raw) == 0 || raw[len(raw)-1] != ')' {
		return g, errGlyphVectorMalformed
	}
	prefixLen := 4
	if radial {
		prefixLen = 4
	}
	body := raw[prefixLen : len(raw)-1]
	parts := bytes.Split(body, []byte("/"))
	c := gvCursor{s: parts[0]}
	c.skipWSP()
	n := 4
	if radial {
		n = 6
	}
	var geom [6]float32
	for i := 0; i < n; i++ {
		if i > 0 {
			c.skipCommaWSP()
		}
		v, err := c.number()
		if err != nil {
			return g, err
		}
		geom[i] = v
	}
	if radial {
		if geom[2] < 0 || geom[5] < 0 {
			return g, errGlyphVectorMalformed
		}
		g.Shape = GlyphVectorGradientRadial
		g.FX, g.FY, g.FR, g.CX, g.CY, g.R = geom[0], geom[1], geom[2], geom[3], geom[4], geom[5]
	} else {
		g.Shape = GlyphVectorGradientLinear
		g.X1, g.Y1, g.X2, g.Y2 = geom[0], geom[1], geom[2], geom[3]
	}
	c.skipWSP()
	g.Spread = GlyphVectorSpreadPad
	for _, kv := range []struct {
		word string
		mode uint8
	}{{"pad", GlyphVectorSpreadPad}, {"reflect", GlyphVectorSpreadReflect}, {"repeat", GlyphVectorSpreadRepeat}} {
		rest := c.s[c.pos:]
		if bytes.HasPrefix(rest, []byte(kv.word)) && (len(rest) == len(kv.word) || rest[len(kv.word)] == ' ') {
			c.pos += len(kv.word)
			g.Spread = kv.mode
			break
		}
	}
	c.skipWSP()
	g.Transform = [6]float32{1, 0, 0, 1, 0, 0}
	if b, ok := c.peek(); ok && b == 'm' {
		c.pos++
		m, err := gvReadMatrix(&c)
		if err != nil {
			return g, err
		}
		g.Transform = m
	}
	c.skipWSP()
	if !c.eof() {
		return g, errGlyphVectorMalformed
	}
	last := float32(0)
	stops := parts[1:]
	if len(stops) > gvMaxStops {
		return g, errGVTooLarge
	}
	if len(stops) < 2 {
		return g, errGlyphVectorMalformed
	}
	for _, rawStop := range stops {
		rawStop = gvTrim(rawStop)
		sc := gvCursor{s: rawStop}
		offset, err := sc.number()
		if err != nil {
			return g, err
		}
		if offset < last || offset > 1 {
			return g, errGlyphVectorMalformed
		}
		last = offset
		b, ok := sc.peek()
		if !ok || b != ' ' {
			return g, errGlyphVectorMalformed
		}
		color, err := gvParseSolid(gvTrim(rawStop[sc.pos:]))
		if err != nil {
			return g, err
		}
		g.Stops = append(g.Stops, GlyphVectorStop{Offset: offset, Color: color})
	}
	return g, nil
}

func gvParseStrokeStyle(parts [][]byte) (capMode, join uint8, miter float32, err error) {
	var capSet, joinSet bool
	rounds := 0
	capMode = GlyphVectorCapRound
	join = GlyphVectorJoinRound
	miter = 4
	for _, part := range parts {
		switch string(part) {
		case "round":
			rounds++
		case "butt":
			if capSet {
				return 0, 0, 0, errGlyphVectorMalformed
			}
			capMode = GlyphVectorCapButt
			capSet = true
		case "square":
			if capSet {
				return 0, 0, 0, errGlyphVectorMalformed
			}
			capMode = GlyphVectorCapSquare
			capSet = true
		case "bevel":
			if joinSet {
				return 0, 0, 0, errGlyphVectorMalformed
			}
			join = GlyphVectorJoinBevel
			miter = 4
			joinSet = true
		default:
			if !bytes.HasPrefix(part, []byte("miter")) {
				return 0, 0, 0, errGlyphVectorMalformed
			}
			if joinSet {
				return 0, 0, 0, errGlyphVectorMalformed
			}
			limit := float32(4)
			if len(part) > 5 {
				v, e := gvParseWholeNumber(part[5:])
				if e != nil {
					return 0, 0, 0, e
				}
				limit = v
			}
			if limit < 1 || limit > 1000 {
				return 0, 0, 0, errGlyphVectorMalformed
			}
			join = GlyphVectorJoinMiter
			miter = limit
			joinSet = true
		}
	}
	free := 0
	if !capSet {
		free++
	}
	if !joinSet {
		free++
	}
	if rounds > free {
		return 0, 0, 0, errGlyphVectorMalformed
	}
	return capMode, join, miter, nil
}

func gvParseHeader(raw []byte, size float32) (GlyphVectorLayer, error) {
	var l GlyphVectorLayer
	raw = gvTrim(raw)
	comma := bytes.IndexByte(raw, ',')
	if comma < 0 {
		return l, errGlyphVectorMalformed
	}
	paintRaw := gvTrim(raw[:comma])
	rest, transform, has, err := gvSplitMatrix(gvTrim(raw[comma+1:]))
	if err != nil {
		return l, err
	}
	l.Transform = transform
	l.HasTransform = has
	switch {
	case bytes.HasPrefix(paintRaw, []byte("fill=")):
		rule, err := gvParseFillRule(paintRaw[5:])
		if err != nil {
			return l, err
		}
		color, err := gvParseColor(rest)
		if err != nil {
			return l, err
		}
		l.Op = GlyphVectorOpFill
		l.Rule = rule
		l.Color = color
		return l, nil
	case bytes.HasPrefix(paintRaw, []byte("clip=")):
		count, err := gvParseCount(paintRaw[5:])
		if err != nil || count == 0 || count >= gvMaxLayers {
			return l, errGlyphVectorMalformed
		}
		rule, err := gvParseFillRule(rest)
		if err != nil {
			return l, err
		}
		l.Op = GlyphVectorOpClip
		l.Rule = rule
		l.ClipCount = count
		return l, nil
	case bytes.HasPrefix(paintRaw, []byte("stroke=")):
		spec := paintRaw[7:]
		parts := bytes.Split(spec, []byte("/"))
		width, err := gvParseWholeNumber(parts[0])
		if err != nil {
			return l, err
		}
		scaled := float64(width) * gvScaleOf(transform, has)
		if !(width > 0 && scaled <= float64(size)) {
			return l, errGlyphVectorMalformed
		}
		capMode, join, miter, err := gvParseStrokeStyle(parts[1:])
		if err != nil {
			return l, err
		}
		color, err := gvParseColor(rest)
		if err != nil {
			return l, err
		}
		l.Op = GlyphVectorOpStroke
		l.Width = width
		l.Cap = capMode
		l.Join = join
		l.MiterLimit = miter
		l.Color = color
		return l, nil
	}
	return l, errGlyphVectorMalformed
}

func gvCheckClips(layers []GlyphVectorLayer) error {
	clippedLeft := 0
	for i, l := range layers {
		if l.Op == GlyphVectorOpClip {
			if clippedLeft > 0 || i+l.ClipCount >= len(layers) {
				return errGlyphVectorMalformed
			}
			clippedLeft = l.ClipCount
		} else if clippedLeft > 0 {
			clippedLeft--
		}
	}
	return nil
}

// parseGlyphVector validates a vg payload against its viewBox; fit is glyphSizeContain/Cover/Stretch.
func parseGlyphVector(payload []byte, vb gvViewBox, fit uint8) (*GlyphVector, error) {
	if len(payload) == 0 {
		return nil, errGlyphVectorMalformed
	}
	for _, b := range payload {
		if b < 0x20 || b > 0x7e {
			return nil, errGlyphVectorMalformed
		}
	}
	size := vb.sizeFor(fit)
	bounds := newGVBounds(vb, size)
	budget := gvBudget{segments: gvMaxSegments, ink: float64(size) * float64(gvMaxInkMultiple)}
	var layers []GlyphVectorLayer
	for rawLayer := range bytes.SplitSeq(payload, []byte("|")) {
		if len(layers) == gvMaxLayers {
			return nil, errGVTooLarge
		}
		before, after, ok := bytes.Cut(rawLayer, []byte{':'})
		if !ok {
			return nil, errGlyphVectorMalformed
		}
		layer, err := gvParseHeader(before, size)
		if err != nil {
			return nil, err
		}
		strokeWidth := 0.0
		if layer.Op == GlyphVectorOpStroke {
			strokeWidth = float64(layer.Width) * gvScaleOf(layer.Transform, layer.HasTransform)
		}
		segments, err := parseGVPathData(after, bounds, &budget, strokeWidth, layer.Transform, layer.HasTransform)
		if err != nil {
			return nil, err
		}
		layer.Segments = segments
		layers = append(layers, layer)
	}
	if err := gvCheckClips(layers); err != nil {
		return nil, err
	}
	return &GlyphVector{ViewBox: [4]float32{vb.x, vb.y, vb.w, vb.h}, Layers: layers}, nil
}
