// paint.go is the COLR v1 paint-graph interpreter (RFC 0036 M1): a direct recursive walk over the copied
// table reader that rasterizes solids, gradients, the transform family, clips and composites into a premul
// RGBA8 canvas. Traversal semantics follow ttf-parser/skrifa's event order with Skia/FreeType as corroboration
// and rio's ColorRaster stack shape (sugarloaf colr_raster.rs); the leaf never touches glyf bytes — outlines
// arrive decoded via OutlineSource and colors via Resolver.
package colrv1

import (
	"errors"
	"image"
	"math"

	"golang.org/x/image/vector"
)

// Safety budget (RFC 0036 §7): the paint-time caps are the execution-layer twin of the spec §8.2 wire audit.
const (
	MaxPaintDepth      = 64   // recursion cap on the active paint path
	MaxPaintNodes      = 4096 // node budget per Paint call (LayerList reuse can replay a 64 KiB table unboundedly)
	MaxPaintParseDepth = 128  // copied reader's static nesting cap (7 bytes per level would otherwise nest ~9000 deep)
	MaxOutlinePoints   = 5461 // spec §8.2: 64 KiB ÷ 12 bytes per point
	PointCostBytes     = 12   // spec §8.2 accounting unit
)

// Leaf-side failure vocabulary — fail-closed everywhere, no MAY-degrade path.
var (
	errPaintDepth    = errors.New("colrv1: paint depth cap")
	errPaintNodes    = errors.New("colrv1: paint node budget")
	errPaintCycle    = errors.New("colrv1: colr glyph cycle")
	errPaintSearch   = errors.New("colrv1: colr glyph not in base glyph list")
	errOutlineBudget = errors.New("colrv1: outline over point budget")
	errCompositeMode = errors.New("colrv1: unknown composite mode")
	errPaintChild    = errors.New("colrv1: paint node without child paint")
	errPaintCanvas   = errors.New("colrv1: canvas does not match span")
)

// Point is one outline point in font units, y-up, baseline origin.
type Point struct {
	X, Y float64
	On   bool
}

// Contour is one closed outline contour.
type Contour []Point

// Outline is one glyph: contours in record order.
type Outline []Contour

// OutlineSource supplies one outline by container glyph id; ok=false = paintless wrapper slot (empty record).
type OutlineSource func(gid uint16) (Outline, bool)

// RGBA is a straight-alpha sRGB byte color (the CPAL / PaintSolid wire vocabulary).
type RGBA struct {
	R, G, B, A uint8
}

// Resolver maps a palette index to its straight color; 0xFFFF stays the CALLER's foreground duty.
type Resolver func(paletteIndex uint16) (rgba RGBA, ok bool)

// Matrix is a 2x3 affine in design space: x' = A·x + B·y + TX; y' = C·x + D·y + TY.
type Matrix struct {
	A, B, C, D float64
	TX, TY     float64
}

// Identity is the do-nothing affine.
func Identity() Matrix { return Matrix{A: 1, D: 1} }

// Times returns outer∘inner (inner applied first) — the OpenType nested-transform composition order.
func (outer Matrix) Times(inner Matrix) Matrix {
	return Matrix{
		A:  outer.A*inner.A + outer.B*inner.C,
		B:  outer.A*inner.B + outer.B*inner.D,
		C:  outer.C*inner.A + outer.D*inner.C,
		D:  outer.C*inner.B + outer.D*inner.D,
		TX: outer.A*inner.TX + outer.B*inner.TY + outer.TX,
		TY: outer.C*inner.TX + outer.D*inner.TY + outer.TY,
	}
}

// Spec is one rasterization's full input set.
type Spec struct {
	Table    ColorTable
	Root     uint16 // base glyph id (container rule: gid 0 / first non-empty, decided in the shell)
	Outlines OutlineSource
	Resolve  Resolver
	Base     Matrix // font-unit → canvas, from the shell's spanPlacement
	SpanW    int
	SpanH    int
}

// layerStack is one pushed layer: its fresh premul canvas plus the composite mode applied on pop.
type layerStack struct {
	px   *image.RGBA
	mode CompositeMode
}

// painter holds the traversal state: the layer/clip stacks in lock-step, the CTM stack and the single
// design-space path slot, mirroring rio's ColorRaster (layers/transforms/clips + current path).
type painter struct {
	layers  []layerStack
	clips   []*image.Alpha
	ctms    []Matrix
	path    []Contour
	src     OutlineSource
	resolve Resolver
	table   ColorTable
	budget  paintBudget
}

// paintBudget tracks the node budget, the active-path depth and the gids whose PaintColrGlyph frames are open.
type paintBudget struct {
	nodes  int
	depth  int
	active map[uint16]struct{}
}

// Paint fills canvas (SpanW×SpanH, premul RGBA8, must start transparent) with the root glyph's paint graph.
// Structural failure returns error; a valid graph with zero ink returns nil error + empty canvas (the shell's
// trim turns that into ok=false).
func Paint(spec Spec, canvas *image.RGBA) error {
	if spec.Table == nil || spec.Outlines == nil || spec.Resolve == nil {
		return errPaintSearch
	}
	if canvas == nil || spec.SpanW <= 0 || spec.SpanH <= 0 {
		return errPaintCanvas
	}
	if b := canvas.Bounds(); b.Dx() != spec.SpanW || b.Dy() != spec.SpanH {
		return errPaintCanvas
	}
	root, ok := spec.Table.Search(spec.Root)
	if !ok {
		return errPaintSearch
	}
	p := &painter{
		layers:  []layerStack{{px: canvas, mode: CompositeSrcOver}},
		clips:   []*image.Alpha{nil},
		ctms:    []Matrix{spec.Base},
		src:     spec.Outlines,
		resolve: spec.Resolve,
		table:   spec.Table,
		budget:  paintBudget{nodes: MaxPaintNodes, active: map[uint16]struct{}{}},
	}
	// Root-level ClipList box: the base glyph's clip rectangle rasterized under the initial CTM
	// (font-unit floor/ceil applied at the shell, per rio colr_raster.rs bounds rule).
	if x0, y0, x1, y1, hit := spec.Table.ClipBoxFor(spec.Root); hit {
		p.path = Outline{{{X: x0, Y: y0, On: true}, {X: x1, Y: y0, On: true}, {X: x1, Y: y1, On: true}, {X: x0, Y: y1, On: true}}}
		p.pushClip()
		p.path = nil
	}
	return p.paintNode(root)
}

// paintNode interprets one paint table node; error = structural failure, nil = legal (possibly zero-ink) draw.
func (p *painter) paintNode(t PaintTable) error {
	p.budget.nodes--
	if p.budget.nodes < 0 {
		return errPaintNodes
	}
	p.budget.depth++
	if p.budget.depth > MaxPaintDepth {
		p.budget.depth--
		return errPaintDepth
	}
	err := p.paintNodeInner(t)
	p.budget.depth--
	return err
}

// coordF reads a F2Dot14 Coord as float64; f2dot14Alpha clamps it to [0,1] as the paint/check alphas use it.
func coordF(c Coord) float64 { return float64(c) / 16384 }

func f2dot14Alpha(c Coord) float64 { return math.Min(1, math.Max(0, coordF(c))) }

// paintNodeInner switches on the concrete paint format; the event order is ttf-parser's. Var variants fold
// onto the plain form (VarIndexBase read and ignored — no variation coordinates, deltas resolve to zero).
func (p *painter) paintNodeInner(t PaintTable) error {
	switch pt := t.(type) {
	case PaintColrLayers:
		kids, err := p.table.LayerPaints(pt)
		if err != nil {
			return err
		}
		for _, kid := range kids {
			if err := p.paintNode(kid); err != nil {
				return err
			}
		}
	case PaintColrLayersResolved:
		// COLR v0 fallback layers: one outline filled solid per layer, painter order.
		for _, l := range pt {
			out, err := p.glyphOutline(l.GlyphID)
			if err != nil {
				return err
			}
			p.path = out
			p.fillSolidColor(l.PaletteIndex, 1)
			p.path = nil
		}
	case PaintSolid:
		return p.fillSolidNode(pt.PaletteIndex, pt.Alpha)
	case PaintVarSolid:
		return p.fillSolidNode(pt.PaletteIndex, pt.Alpha)
	case PaintLinearGradient:
		return p.fillLinear(linearGeo{pt.X0, pt.Y0, pt.X1, pt.Y1, pt.X2, pt.Y2}, pt.ColorLine)
	case PaintVarLinearGradient:
		return p.fillLinear(linearGeo{pt.X0, pt.Y0, pt.X1, pt.Y1, pt.X2, pt.Y2}, foldedLine(pt.ColorLine))
	case PaintRadialGradient:
		return p.fillRadial(radialGeo{pt.X0, pt.Y0, pt.Radius0, pt.X1, pt.Y1, pt.Radius1}, pt.ColorLine)
	case PaintVarRadialGradient:
		return p.fillRadial(radialGeo{pt.X0, pt.Y0, pt.Radius0, pt.X1, pt.Y1, pt.Radius1}, foldedLine(pt.ColorLine))
	case PaintSweepGradient:
		return p.fillSweep(sweepGeo{pt.CenterX, pt.CenterY, pt.StartAngle, pt.EndAngle}, pt.ColorLine)
	case PaintVarSweepGradient:
		return p.fillSweep(sweepGeo{pt.CenterX, pt.CenterY, pt.StartAngle, pt.EndAngle}, foldedLine(pt.ColorLine))
	case PaintGlyph:
		if pt.Paint == nil {
			return errPaintChild
		}
		out, err := p.glyphOutline(pt.GlyphID)
		if err != nil {
			return err
		}
		p.path = out
		if isLeafFill(pt.Paint) {
			err = p.paintNode(pt.Paint)
			p.path = nil
			return err
		}
		p.pushClip() // the Skia branch: a structural child consumes the glyph outline as a clip
		p.path = nil
		err = p.paintNode(pt.Paint)
		p.popClip()
		return err
	case PaintColrGlyph:
		if _, on := p.budget.active[pt.GlyphID]; on {
			return errPaintCycle
		}
		kid, ok := p.table.Search(pt.GlyphID)
		if !ok {
			return errPaintSearch
		}
		p.budget.active[pt.GlyphID] = struct{}{}
		err := p.paintNode(kid)
		delete(p.budget.active, pt.GlyphID)
		return err
	case PaintTransform:
		if pt.Paint == nil {
			return errPaintChild
		}
		return p.pushTransform(affineMatrix(pt.Transform), pt.Paint)
	case PaintVarTransform:
		if pt.Paint == nil {
			return errPaintChild
		}
		return p.pushTransform(affineMatrix(foldedAffine(pt.Transform)), pt.Paint)
	case PaintTranslate:
		if pt.Paint == nil {
			return errPaintChild
		}
		return p.pushTransform(Matrix{A: 1, D: 1, TX: float64(pt.Dx), TY: float64(pt.Dy)}, pt.Paint)
	case PaintVarTranslate:
		if pt.Paint == nil {
			return errPaintChild
		}
		return p.pushTransform(Matrix{A: 1, D: 1, TX: float64(pt.Dx), TY: float64(pt.Dy)}, pt.Paint)
	case PaintScale:
		if pt.Paint == nil {
			return errPaintChild
		}
		return p.pushTransform(scaleMatrix(coordF(pt.ScaleX), coordF(pt.ScaleY), 0, 0), pt.Paint)
	case PaintVarScale:
		if pt.Paint == nil {
			return errPaintChild
		}
		return p.pushTransform(scaleMatrix(coordF(pt.ScaleX), coordF(pt.ScaleY), 0, 0), pt.Paint)
	case PaintScaleAroundCenter:
		if pt.Paint == nil {
			return errPaintChild
		}
		return p.pushTransform(scaleMatrix(coordF(pt.ScaleX), coordF(pt.ScaleY), float64(pt.CenterX), float64(pt.CenterY)), pt.Paint)
	case PaintVarScaleAroundCenter:
		if pt.Paint == nil {
			return errPaintChild
		}
		return p.pushTransform(scaleMatrix(coordF(pt.ScaleX), coordF(pt.ScaleY), float64(pt.CenterX), float64(pt.CenterY)), pt.Paint)
	case PaintScaleUniform:
		if pt.Paint == nil {
			return errPaintChild
		}
		return p.pushTransform(scaleMatrix(coordF(pt.Scale), coordF(pt.Scale), 0, 0), pt.Paint)
	case PaintVarScaleUniform:
		if pt.Paint == nil {
			return errPaintChild
		}
		return p.pushTransform(scaleMatrix(coordF(pt.Scale), coordF(pt.Scale), 0, 0), pt.Paint)
	case PaintScaleUniformAroundCenter:
		if pt.Paint == nil {
			return errPaintChild
		}
		return p.pushTransform(scaleMatrix(coordF(pt.Scale), coordF(pt.Scale), float64(pt.CenterX), float64(pt.CenterY)), pt.Paint)
	case PaintVarScaleUniformAroundCenter:
		if pt.Paint == nil {
			return errPaintChild
		}
		return p.pushTransform(scaleMatrix(coordF(pt.Scale), coordF(pt.Scale), float64(pt.CenterX), float64(pt.CenterY)), pt.Paint)
	case PaintRotate:
		if pt.Paint == nil {
			return errPaintChild
		}
		return p.pushTransform(rotateMatrix(pt.Angle, 0, 0), pt.Paint)
	case PaintVarRotate:
		if pt.Paint == nil {
			return errPaintChild
		}
		return p.pushTransform(rotateMatrix(pt.Angle, 0, 0), pt.Paint)
	case PaintRotateAroundCenter:
		if pt.Paint == nil {
			return errPaintChild
		}
		return p.pushTransform(rotateMatrix(pt.Angle, float64(pt.CenterX), float64(pt.CenterY)), pt.Paint)
	case PaintVarRotateAroundCenter:
		if pt.Paint == nil {
			return errPaintChild
		}
		return p.pushTransform(rotateMatrix(pt.Angle, float64(pt.CenterX), float64(pt.CenterY)), pt.Paint)
	case PaintSkew:
		if pt.Paint == nil {
			return errPaintChild
		}
		return p.pushTransform(skewMatrix(pt.XSkewAngle, pt.YSkewAngle, 0, 0), pt.Paint)
	case PaintVarSkew:
		if pt.Paint == nil {
			return errPaintChild
		}
		return p.pushTransform(skewMatrix(pt.XSkewAngle, pt.YSkewAngle, 0, 0), pt.Paint)
	case PaintSkewAroundCenter:
		if pt.Paint == nil {
			return errPaintChild
		}
		return p.pushTransform(skewMatrix(pt.XSkewAngle, pt.YSkewAngle, float64(pt.CenterX), float64(pt.CenterY)), pt.Paint)
	case PaintVarSkewAroundCenter:
		if pt.Paint == nil {
			return errPaintChild
		}
		return p.pushTransform(skewMatrix(pt.XSkewAngle, pt.YSkewAngle, float64(pt.CenterX), float64(pt.CenterY)), pt.Paint)
	case PaintComposite:
		if pt.SourcePaint == nil || pt.BackdropPaint == nil {
			return errPaintChild
		}
		if pt.CompositeMode > CompositeHslLuminosity {
			return errCompositeMode
		}
		if err := p.paintNode(pt.BackdropPaint); err != nil {
			return err
		}
		p.pushLayer(pt.CompositeMode)
		err := p.paintNode(pt.SourcePaint)
		p.popLayer()
		return err
	default:
		return errCompositeMode
	}
	return nil
}

// linearGeo is the linear gradient geometry (three font-unit points) shared by the Var and plain formats.
type linearGeo struct {
	x0, y0, x1, y1, x2, y2 int16
}

// radialGeo is the radial gradient geometry (two centered circles) shared by the Var and plain formats.
type radialGeo struct {
	x0, y0 int16
	r0     uint16
	x1, y1 int16
	r1     uint16
}

// sweepGeo is the sweep gradient geometry shared by the Var and plain formats.
type sweepGeo struct {
	cx, cy               int16
	startAngle, endAngle Coord
}

// fillSolidNode paints one solid resolved color (alpha clamped from F2Dot14); an unresolved index skips the fill.
func (p *painter) fillSolidNode(idx uint16, alpha Coord) error {
	if _, ok := p.resolve(idx); !ok {
		return nil
	}
	p.fillSolidColor(idx, f2dot14Alpha(alpha))
	return nil
}

// fillSolidColor paints the current path with one straight resolved color at the given alpha factor.
func (p *painter) fillSolidColor(idx uint16, alphaF float64) {
	col, ok := p.resolve(idx)
	if !ok {
		return
	}
	color := RGBA{col.R, col.G, col.B, quantByte(alphaF * float64(col.A) / 255)}
	p.fillKernel(func(float64, float64) (RGBA, bool) { return color, true })
}

// fillLinear / fillRadial / fillSweep resolve the color line first; empty or unresolvable = legal zero-ink fill.
func (p *painter) fillLinear(g linearGeo, line ColorLine) error {
	stops := resolveStops(line.ColorStops, p.resolve)
	if len(stops) == 0 {
		return nil
	}
	p.fillKernel(linearKernel(g, stops, line.Extend))
	return nil
}

func (p *painter) fillRadial(g radialGeo, line ColorLine) error {
	stops := resolveStops(line.ColorStops, p.resolve)
	if len(stops) == 0 {
		return nil
	}
	p.fillKernel(radialKernel(g, stops, line.Extend))
	return nil
}

func (p *painter) fillSweep(g sweepGeo, line ColorLine) error {
	stops := resolveStops(line.ColorStops, p.resolve)
	if len(stops) == 0 {
		return nil
	}
	p.fillKernel(sweepKernel(g, stops, line.Extend))
	return nil
}

// glyphOutline fetches one decoded outline (budget-checked); a missing slot is a legal empty path.
func (p *painter) glyphOutline(gid uint16) (Outline, error) {
	out, ok := p.src(gid)
	if !ok || len(out) == 0 {
		return nil, nil
	}
	n := 0
	for _, c := range out {
		n += len(c)
	}
	if n > MaxOutlinePoints {
		return nil, errOutlineBudget
	}
	return out, nil
}

// scaleMatrix is T(cx,cy)·diag(sx,sy)·T(−cx,−cy).
func scaleMatrix(sx, sy, cx, cy float64) Matrix {
	m := Matrix{A: sx, D: sy}
	if cx == 0 && cy == 0 {
		return m
	}
	return Matrix{A: 1, D: 1, TX: cx, TY: cy}.Times(m).Times(Matrix{A: 1, D: 1, TX: -cx, TY: -cy})
}

// rotateMatrix is the CCW design-space rotation θ = F2Dot14·π radians, sandwiched around (cx,cy).
func rotateMatrix(angle Coord, cx, cy float64) Matrix {
	theta := coordF(angle) * math.Pi
	m := Matrix{A: math.Cos(theta), B: -math.Sin(theta), C: math.Sin(theta), D: math.Cos(theta)}
	if cx == 0 && cy == 0 {
		return m
	}
	return Matrix{A: 1, D: 1, TX: cx, TY: cy}.Times(m).Times(Matrix{A: 1, D: 1, TX: -cx, TY: -cy})
}

// skewMatrix is the design-space skew [[1, −tan(θx)], [tan(θy), 1]] (Skia's y-down form conjugated back).
func skewMatrix(xAngle, yAngle Coord, cx, cy float64) Matrix {
	xt, yt := math.Tan(coordF(xAngle)*math.Pi), math.Tan(coordF(yAngle)*math.Pi)
	if math.Abs(xt) < 1e-8 {
		xt = 0
	}
	if math.Abs(yt) < 1e-8 {
		yt = 0
	}
	m := Matrix{A: 1, B: -xt, C: yt, D: 1}
	if cx == 0 && cy == 0 {
		return m
	}
	return Matrix{A: 1, D: 1, TX: cx, TY: cy}.Times(m).Times(Matrix{A: 1, D: 1, TX: -cx, TY: -cy})
}

// affineMatrix reads an Affine2x3 into design space with no y flip (the flip lives in the shell's Base).
func affineMatrix(a Affine2x3) Matrix {
	return Matrix{A: float64(a.Xx), B: float64(a.Xy), C: float64(a.Yx), D: float64(a.Yy), TX: float64(a.Dx), TY: float64(a.Dy)}
}

// pushTransform composes the CTM (inner first) and recurses into the sole child.
func (p *painter) pushTransform(m Matrix, kid PaintTable) error {
	p.ctms = append(p.ctms, p.topCTM().Times(m))
	err := p.paintNode(kid)
	p.ctms = p.ctms[:len(p.ctms)-1]
	return err
}

// isLeafFill reports whether the glyph paint can fill the current path directly (solid / gradient family).
func isLeafFill(t PaintTable) bool {
	switch t.(type) {
	case PaintSolid, PaintVarSolid, PaintLinearGradient, PaintVarLinearGradient,
		PaintRadialGradient, PaintVarRadialGradient, PaintSweepGradient, PaintVarSweepGradient:
		return true
	}
	return false
}

// pushClip rasterizes the current path under the top CTM, intersects it with the parent mask and pushes it;
// an empty path (a missing outline slot) pushes a blank mask — the subtree is masked out, not painted through
// the parent (Skia's clipPath-of-empty-path semantics).
func (p *painter) pushClip() {
	parent := p.topClip()
	if p.pathEmpty() {
		w, h := p.layerSize()
		p.clips = append(p.clips, image.NewAlpha(image.Rect(0, 0, w, h)))
		return
	}
	m := p.topCTM()
	w, h := p.layerSize()
	mask := rasterizePath(p.path, m, w, h)
	if parent != nil {
		intersectMasks(mask, parent)
	}
	p.clips = append(p.clips, mask)
}

// popClip removes the top clip entry.
func (p *painter) popClip() { p.clips = p.clips[:len(p.clips)-1] }

// pushLayer starts a fresh transparent layer for the source side of a PaintComposite; every layer inherits
// the enclosing clip via a matching clip-stack entry (rio's lock-step rule).
func (p *painter) pushLayer(mode CompositeMode) {
	w, h := p.layerSize()
	p.layers = append(p.layers, layerStack{px: image.NewRGBA(image.Rect(0, 0, w, h)), mode: mode})
	p.clips = append(p.clips, p.topClip())
}

// popLayer blends the pushed layer onto its parent with its composite mode (backdrop already in place).
func (p *painter) popLayer() {
	top := p.layers[len(p.layers)-1]
	p.layers = p.layers[:len(p.layers)-1]
	p.clips = p.clips[:len(p.clips)-1]
	blendPremulLayer(p.layers[len(p.layers)-1].px, top.px, top.mode)
}

// fillMask resolves the region one fill covers: the current path rasterized under the top CTM and clipped,
// or — when the path slot was consumed by a PaintGlyph clip — the clip mask itself (nil clip = zero ink).
func (p *painter) fillMask() *image.Alpha {
	if p.pathEmpty() {
		return p.topClip()
	}
	m := p.topCTM()
	det := m.A*m.D - m.B*m.C
	if math.Abs(det) < minMatrixDet {
		return nil // singular CTM = zero ink (fail-closed)
	}
	w, h := p.layerSize()
	mask := image.NewAlpha(image.Rect(0, 0, w, h))
	rz := vector.NewRasterizer(w, h)
	for _, c := range p.path {
		addContour(rz, c, m)
	}
	rz.Draw(mask, mask.Bounds(), image.Opaque, image.Point{})
	if clip := p.topClip(); clip != nil {
		intersectMasks(mask, clip)
	}
	return mask
}

// fillKernel paints one fill into the top layer: the fill mask's covered pixels get the straight per-pixel
// color premultiplied and src-over'd (compositeColrv0Layer's formula generalized per pixel). With a live
// path the mask is the rasterized path; with a consumed path but a live clip the fill paints THROUGH the
// clip mask (the Skia branch: PaintGlyph turns its outline into a clip and structural children fill the
// clipped region — the U+1F525 gradient-under-transform case).
func (p *painter) fillKernel(kern kernelFn) {
	mask := p.fillMask()
	if mask == nil {
		return
	}
	m := p.topCTM()
	det := m.A*m.D - m.B*m.C
	if math.Abs(det) < minMatrixDet {
		return // singular CTM = zero ink (fail-closed)
	}
	layer := p.topLayer()
	// Inverse CTM per pixel center: font vector = M⁻¹·(px − t).
	ix, iy := m.D/det, -m.B/det
	jx, jy := -m.C/det, m.A/det
	ox, oy := -m.TX, -m.TY
	w, h := p.layerSize()
	for y := range h {
		cy := float64(y) + 0.5
		row := mask.Pix[y*mask.Stride:]
		dst := layer.Pix[y*layer.Stride:]
		for x := range w {
			a := int(row[x])
			if a == 0 {
				continue
			}
			cx := float64(x) + 0.5
			fx := ix*(cx+ox) + iy*(cy+oy)
			fy := jx*(cx+ox) + jy*(cy+oy)
			col, ok := kern(fx, fy)
			if !ok {
				continue
			}
			inv := 255 - a
			i := 4 * x
			// Straight color premultiplied by its own alpha first, then mask-weighted src-over
			// (the compositeColrv0Layer formula with the color-alpha step the v1 vocabulary needs).
			preR := int(col.R) * int(col.A) / 255
			preG := int(col.G) * int(col.A) / 255
			preB := int(col.B) * int(col.A) / 255
			preA := int(col.A)
			dst[i] = uint8((preR*a + int(dst[i])*inv) / 255)
			dst[i+1] = uint8((preG*a + int(dst[i+1])*inv) / 255)
			dst[i+2] = uint8((preB*a + int(dst[i+2])*inv) / 255)
			dst[i+3] = uint8((preA*a + int(dst[i+3])*inv) / 255)
		}
	}
}

// pathEmpty reports a path slot with no geometry (missing outline or already consumed).
func (p *painter) pathEmpty() bool {
	for _, c := range p.path {
		if len(c) != 0 {
			return false
		}
	}
	return true
}

// topCTM is the innermost transform.
func (p *painter) topCTM() Matrix {
	if len(p.ctms) == 0 {
		return Identity()
	}
	return p.ctms[len(p.ctms)-1]
}

// topClip is the innermost clip mask (nil = unclipped).
func (p *painter) topClip() *image.Alpha {
	if len(p.clips) == 0 {
		return nil
	}
	return p.clips[len(p.clips)-1]
}

// layerSize is the canvas size every mask and layer shares.
func (p *painter) layerSize() (int, int) {
	b := p.layers[0].px.Bounds()
	return b.Dx(), b.Dy()
}

// topLayer is the layer currently being painted into.
func (p *painter) topLayer() *image.RGBA {
	return p.layers[len(p.layers)-1].px
}

// minMatrixDet is the CTM invertibility floor; below it a fill is skipped as zero-ink.
const minMatrixDet = 1e-12

// quantByte is the engine's only rounding rule: floor(clamp(c,0,1)·255 + 0.5).
func quantByte(c float64) uint8 {
	if c < 0 {
		c = 0
	}
	if c > 1 {
		c = 1
	}
	return uint8(math.Floor(c*255 + 0.5))
}

// rasterizePath fills closed paths under an affine into a fresh A8 mask (winding rule, x/image/vector AA).
func rasterizePath(path []Contour, m Matrix, w, h int) *image.Alpha {
	mask := image.NewAlpha(image.Rect(0, 0, w, h))
	rz := vector.NewRasterizer(w, h)
	for _, c := range path {
		addContour(rz, c, m)
	}
	rz.Draw(mask, mask.Bounds(), image.Opaque, image.Point{})
	return mask
}

// intersectMasks multiplies two A8 masks in place: dst = dst·src/255 (rio intersect_masks).
func intersectMasks(dst, src *image.Alpha) {
	for y := 0; y < dst.Bounds().Dy(); y++ {
		d := dst.Pix[y*dst.Stride:]
		s := src.Pix[y*src.Stride:]
		for x := 0; x < dst.Bounds().Dx(); x++ {
			d[x] = uint8(int(d[x]) * int(s[x]) / 255)
		}
	}
}

// addContour replays one TrueType contour through the affine: two on-curve points make a line, an off-curve
// between two on-curves a quadratic, consecutive off-curves implied midpoints (spec §8.3).
func addContour(rz *vector.Rasterizer, c Contour, m Matrix) {
	n := len(c)
	if n == 0 {
		return
	}
	pt := func(q Point) (float32, float32) {
		return float32(m.A*q.X + m.B*q.Y + m.TX), float32(m.C*q.X + m.D*q.Y + m.TY)
	}
	start := -1
	for i, q := range c {
		if q.On {
			start = i
			break
		}
	}
	var seq Contour
	var pen Point
	if start < 0 {
		pen = Point{X: (c[n-1].X + c[0].X) / 2, Y: (c[n-1].Y + c[0].Y) / 2, On: true}
		seq = append(append(Contour{}, c...), pen)
	} else {
		pen = c[start]
		seq = append(append(Contour{}, c[start+1:]...), c[:start+1]...)
	}
	x0, y0 := pt(pen)
	rz.MoveTo(x0, y0)
	i := 0
	for i < len(seq) {
		q := seq[i]
		if q.On {
			x, y := pt(q)
			rz.LineTo(x, y)
			i++
			continue
		}
		j := i
		for j < len(seq) && !seq[j].On {
			j++
		}
		t := i
		// Each run of k off-curve points carries k−1 implied on-curve midpoints; the final control
		// targets the next on-curve point.
		for t+1 < j {
			mx := (seq[t].X + seq[t+1].X) / 2
			my := (seq[t].Y + seq[t+1].Y) / 2
			cx, cy := pt(seq[t])
			qx, qy := pt(Point{X: mx, Y: my, On: true})
			rz.QuadTo(cx, cy, qx, qy)
			t++
		}
		cx, cy := pt(seq[t])
		qx, qy := pt(seq[j])
		rz.QuadTo(cx, cy, qx, qy)
		i = j + 1
	}
}

// UsesForeground reports whether any solid or color-stop under the root graph resolves 0xFFFF — the
// render-cache fg-key gate (rio payload_uses_foreground contract; a static scan, no dual-bitmap check).
func UsesForeground(t ColorTable, root uint16) (bool, error) {
	if t == nil {
		return false, errPaintSearch
	}
	paint, ok := t.Search(root)
	if !ok {
		return false, errPaintSearch
	}
	w := fgWalker{table: t, active: map[uint16]struct{}{}}
	return w.scanPaint(paint)
}

// fgWalker scans a paint subgraph statically for the 0xFFFF foreground sentinel.
type fgWalker struct {
	table  ColorTable
	active map[uint16]struct{}
	nodes  int
}

func (w *fgWalker) scanPaint(t PaintTable) (bool, error) {
	w.nodes++
	if w.nodes > MaxPaintNodes {
		return false, errPaintNodes
	}
	switch pt := t.(type) {
	case PaintColrLayers:
		kids, err := w.table.LayerPaints(pt)
		if err != nil {
			return false, err
		}
		for _, kid := range kids {
			hit, err := w.scanPaint(kid)
			if hit || err != nil {
				return hit, err
			}
		}
	case PaintColrLayersResolved:
		for _, l := range pt {
			if l.PaletteIndex == foregroundPaletteIndex {
				return true, nil
			}
		}
	case PaintSolid:
		return pt.PaletteIndex == foregroundPaletteIndex, nil
	case PaintVarSolid:
		return pt.PaletteIndex == foregroundPaletteIndex, nil
	case PaintLinearGradient:
		return lineUsesForeground(pt.ColorLine), nil
	case PaintVarLinearGradient:
		return lineUsesForeground(foldedLine(pt.ColorLine)), nil
	case PaintRadialGradient:
		return lineUsesForeground(pt.ColorLine), nil
	case PaintVarRadialGradient:
		return lineUsesForeground(foldedLine(pt.ColorLine)), nil
	case PaintSweepGradient:
		return lineUsesForeground(pt.ColorLine), nil
	case PaintVarSweepGradient:
		return lineUsesForeground(foldedLine(pt.ColorLine)), nil
	case PaintGlyph:
		if pt.Paint == nil {
			return false, errPaintChild
		}
		return w.scanPaint(pt.Paint)
	case PaintColrGlyph:
		if _, on := w.active[pt.GlyphID]; on {
			return false, errPaintCycle
		}
		kid, ok := w.table.Search(pt.GlyphID)
		if !ok {
			return false, errPaintSearch
		}
		w.active[pt.GlyphID] = struct{}{}
		hit, err := w.scanPaint(kid)
		delete(w.active, pt.GlyphID)
		return hit, err
	case PaintTransform:
		if pt.Paint == nil {
			return false, errPaintChild
		}
		return w.scanPaint(pt.Paint)
	case PaintVarTransform:
		if pt.Paint == nil {
			return false, errPaintChild
		}
		return w.scanPaint(pt.Paint)
	case PaintTranslate:
		return w.scanChildCheck(pt.Paint)
	case PaintVarTranslate:
		return w.scanChildCheck(pt.Paint)
	case PaintScale:
		return w.scanChildCheck(pt.Paint)
	case PaintVarScale:
		return w.scanChildCheck(pt.Paint)
	case PaintScaleAroundCenter:
		return w.scanChildCheck(pt.Paint)
	case PaintVarScaleAroundCenter:
		return w.scanChildCheck(pt.Paint)
	case PaintScaleUniform:
		return w.scanChildCheck(pt.Paint)
	case PaintVarScaleUniform:
		return w.scanChildCheck(pt.Paint)
	case PaintScaleUniformAroundCenter:
		return w.scanChildCheck(pt.Paint)
	case PaintVarScaleUniformAroundCenter:
		return w.scanChildCheck(pt.Paint)
	case PaintRotate:
		return w.scanChildCheck(pt.Paint)
	case PaintVarRotate:
		return w.scanChildCheck(pt.Paint)
	case PaintRotateAroundCenter:
		return w.scanChildCheck(pt.Paint)
	case PaintVarRotateAroundCenter:
		return w.scanChildCheck(pt.Paint)
	case PaintSkew:
		return w.scanChildCheck(pt.Paint)
	case PaintVarSkew:
		return w.scanChildCheck(pt.Paint)
	case PaintSkewAroundCenter:
		return w.scanChildCheck(pt.Paint)
	case PaintVarSkewAroundCenter:
		return w.scanChildCheck(pt.Paint)
	case PaintComposite:
		if pt.SourcePaint == nil || pt.BackdropPaint == nil {
			return false, errPaintChild
		}
		hit, err := w.scanPaint(pt.BackdropPaint)
		if hit || err != nil {
			return hit, err
		}
		return w.scanPaint(pt.SourcePaint)
	default:
		return false, errCompositeMode
	}
	return false, nil
}

// scanChildCheck guards nil single-child paints before descending.
func (w *fgWalker) scanChildCheck(kid PaintTable) (bool, error) {
	if kid == nil {
		return false, errPaintChild
	}
	return w.scanPaint(kid)
}

// lineUsesForeground scans one color line for the 0xFFFF sentinel.
func lineUsesForeground(line ColorLine) bool {
	for _, s := range line.ColorStops {
		if s.PaletteIndex == foregroundPaletteIndex {
			return true
		}
	}
	return false
}

// foregroundPaletteIndex is the OpenType 0xFFFF foreground sentinel.
const foregroundPaletteIndex = 0xFFFF
