package graphics

import "sync"

// Glyph is one glyph's rasterized bitmap plus its placement.
type Glyph struct {
	Width  int    // bitmap width in device px (0 = zero-area glyph)
	Height int    // bitmap height in device px (0 = zero-area glyph)
	Left   int    // pen-relative x of the bitmap left edge (px)
	Top    int    // baseline-relative y of the bitmap top edge (px)
	Bytes  []byte // Width*Height*BPP bytes (R8=1; RGBA8 premul=4), row-major
	BPP    int    // bytes per pixel: R8 glyph = 1; RGBA8-premul color glyph = 4
}

// IsColor reports whether this rasterized glyph is a color bitmap.
func (g Glyph) IsColor() bool { return g.BPP == 4 }

// GlyphFormat names one glyph-protocol payload format; explicit values match the wire parser ordinals.
type GlyphFormat = uint8

const (
	GlyphFormatGlyf   GlyphFormat = 0
	GlyphFormatColrv0 GlyphFormat = 1
	GlyphFormatColrv1 GlyphFormat = 2
	GlyphFormatVG     GlyphFormat = 3
)

// Glyph sizing and alignment ordinals shared by the parser, model and rasterizers.
const (
	GlyphSizeContain uint8 = iota
	GlyphSizeHeight
	GlyphSizeAdvance
	GlyphSizeCover
	GlyphSizeStretch
)

const (
	GlyphAlignCenterH uint8 = iota
	GlyphAlignStartH
	GlyphAlignEndH
)

const (
	GlyphAlignCenterV uint8 = iota
	GlyphAlignStartV
	GlyphAlignEndV
	GlyphAlignBaselineV
)

// GlyphVectorLayerOp is what a vg layer does with its path.
const (
	GlyphVectorOpFill uint8 = iota
	GlyphVectorOpStroke
	GlyphVectorOpClip
)

// Fill rules.
const (
	GlyphVectorNonZero uint8 = iota
	GlyphVectorEvenOdd
)

// Stroke caps and joins.
const (
	GlyphVectorCapRound uint8 = iota
	GlyphVectorCapButt
	GlyphVectorCapSquare
)

const (
	GlyphVectorJoinRound uint8 = iota
	GlyphVectorJoinBevel
	GlyphVectorJoinMiter
)

// Gradient spread modes.
const (
	GlyphVectorSpreadPad uint8 = iota
	GlyphVectorSpreadReflect
	GlyphVectorSpreadRepeat
)

// Color kinds.
const (
	GlyphVectorColorSolid uint8 = iota
	GlyphVectorColorGradient
)

// Gradient shapes.
const (
	GlyphVectorGradientLinear uint8 = iota
	GlyphVectorGradientRadial
)

// Path segment ops.
const (
	GlyphVectorMove uint8 = iota
	GlyphVectorLine
	GlyphVectorQuad
	GlyphVectorCubic
	GlyphVectorClose
)

// GlyphVectorSegment is one path command in the layer's own coordinates.
type GlyphVectorSegment struct {
	Op                 uint8
	X, Y               float32
	C1X, C1Y, C2X, C2Y float32
}

// GlyphVectorSolid is a straight sRGB color or the foreground sentinel.
type GlyphVectorSolid struct {
	Foreground bool
	Alpha      uint8
	RGBA       [4]uint8
}

// GlyphVectorStop is one gradient stop.
type GlyphVectorStop struct {
	Offset float32
	Color  GlyphVectorSolid
}

// GlyphVectorGradient is a linear or two-point conical gradient.
type GlyphVectorGradient struct {
	Shape                 uint8
	X1, Y1, X2, Y2        float32
	FX, FY, FR, CX, CY, R float32
	Spread                uint8
	Transform             [6]float32
	Stops                 []GlyphVectorStop
}

// GlyphVectorColor is a solid or gradient paint.
type GlyphVectorColor struct {
	Kind     uint8
	Solid    GlyphVectorSolid
	Gradient GlyphVectorGradient
}

// GlyphVectorLayer is one fill/stroke/clip layer.
type GlyphVectorLayer struct {
	Op           uint8
	Rule         uint8
	ClipCount    int
	Width        float32
	Cap          uint8
	Join         uint8
	MiterLimit   float32
	Color        GlyphVectorColor
	Segments     []GlyphVectorSegment
	Transform    [6]float32
	HasTransform bool
}

// GlyphVector is a validated fmt=vg registration.
type GlyphVector struct {
	ViewBox [4]float32 // x, y, w, h
	Fit     uint8      // GlyphSizeContain / Cover / Stretch
	AlignH  uint8      // GlyphAlign*H
	AlignV  uint8      // GlyphAlign*V (Y-up placement values)
	Layers  []GlyphVectorLayer
}

func (g *GlyphVector) forEachSolid(visit func(GlyphVectorSolid)) {
	if g == nil {
		return
	}
	for i := range g.Layers {
		l := &g.Layers[i]
		if l.Op == GlyphVectorOpClip {
			continue
		}
		if l.Color.Kind == GlyphVectorColorSolid {
			visit(l.Color.Solid)
			continue
		}
		for _, st := range l.Color.Gradient.Stops {
			visit(st.Color)
		}
	}
}

// IsMonochrome reports whether every color and stop is the foreground.
func (g *GlyphVector) IsMonochrome() bool {
	ok := true
	g.forEachSolid(func(s GlyphVectorSolid) {
		if !s.Foreground {
			ok = false
		}
	})
	return ok
}

// UsesForeground reports whether any color or stop is the foreground.
func (g *GlyphVector) UsesForeground() bool {
	hit := false
	g.forEachSolid(func(s GlyphVectorSolid) {
		if s.Foreground {
			hit = true
		}
	})
	return hit
}

// GlyphColrv0Payload is the exported read view of a colrv0/colrv1 container, sec 8.6/8.7.
type GlyphColrv0Payload struct {
	Outlines [][]byte
	Colr     []byte
	Cpal     []byte
}

// GlyphRegistration is one glyph-protocol registration.
type GlyphRegistration struct {
	CP     rune
	Record []byte
	Fmt    GlyphFormat
	// Colrv0 carries the §8.6/§8.7 container when Fmt == Colrv0/Colrv1; else nil.
	Colrv0 *GlyphColrv0Payload
	// VG carries the parsed §8.9 payload when Fmt == VG; else nil.
	VG             *GlyphVector
	UPM            uint32
	AW             uint32
	LH             uint32
	YMin           int32
	Width          int // render span in cells, 1 or 2 (§6.1)
	Size           uint8
	AlignH         uint8
	AlignV         uint8
	Pad            [4]float64 // top, right, bottom, left
	ExtentDeclared bool
}

// GlyphRasterizer renders one glyph registration into the span box.
type GlyphRasterizer func(reg GlyphRegistration, spanW, spanH, baselineY int, fg [4]uint8) (Glyph, bool)

var (
	glyphRasterizersMu sync.RWMutex
	glyphRasterizers   = map[GlyphFormat]GlyphRasterizer{}
)

// glyphFormatOrder is the canonical wire advertisement order.
var glyphFormatOrder = []GlyphFormat{GlyphFormatGlyf, GlyphFormatColrv0, GlyphFormatColrv1, GlyphFormatVG}

// RegisterGlyphRasterizer installs the renderer for format; nil removes it.
func RegisterGlyphRasterizer(format GlyphFormat, r GlyphRasterizer) {
	glyphRasterizersMu.Lock()
	if r == nil {
		delete(glyphRasterizers, format)
	} else {
		glyphRasterizers[format] = r
	}
	glyphRasterizersMu.Unlock()
}

// GlyphFormatSupported reports whether a renderer is registered for format.
func GlyphFormatSupported(format GlyphFormat) bool {
	glyphRasterizersMu.RLock()
	_, ok := glyphRasterizers[format]
	glyphRasterizersMu.RUnlock()
	return ok
}

// SupportedGlyphFormats returns the registered formats in canonical advertisement order.
func SupportedGlyphFormats() []GlyphFormat {
	glyphRasterizersMu.RLock()
	defer glyphRasterizersMu.RUnlock()
	out := make([]GlyphFormat, 0, len(glyphFormatOrder))
	for _, f := range glyphFormatOrder {
		if _, ok := glyphRasterizers[f]; ok {
			out = append(out, f)
		}
	}
	return out
}

// RasterizeGlyph renders reg through the renderer registered for its format.
func RasterizeGlyph(reg GlyphRegistration, spanW, spanH, baselineY int, fg [4]uint8) (Glyph, bool) {
	glyphRasterizersMu.RLock()
	r := glyphRasterizers[reg.Fmt]
	glyphRasterizersMu.RUnlock()
	if r == nil {
		return Glyph{}, false
	}
	return r(reg, spanW, spanH, baselineY, fg)
}
