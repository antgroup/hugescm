// Package graphics holds the terminal graphics value types produced by the image protocols (sixel, kitty, iTerm2) and the glyph protocol. The leaf both pkg/vt (the terminal core) and pkg/render (the
// renderer) depend on, so the core can model an image WITHOUT pulling the render stack — the same split
// rio made when it extracted its rio-graphics crate; the types are a 1:1 Go port of rio-graphics/src/lib.rs (upstream: https://github.com/raphamorim/rio; behavior parity matters — the
// value layer is the seam protocols and the renderer agree on). DEPENDENCY RULE: graphics imports only
// the standard library; it MUST NOT depend on pkg/gpu/pkg/render/pkg/vt — that is the whole point of the leaf (a renderer-agnostic core); the renderer converts graphics.Color at the boundary, vt emits
// graphics.GraphicData without a render dep; `go list -deps ./pkg/graphics` asserts it. NOT YET HERE (the "fill protocols later" half): the sixel/kitty/iTerm2 PARSERS, the glyph-protocol decoder
// (glyph/glyf_decode.rs / glyph_registry.rs) and the codec-dependent FromDynamicImage/Resized resize — this package is the CONTRACT those parsers will feed when they land.
package graphics

import (
	"math"
	"time"
)

// Color is a linear-light RGBA color in 0..1. Its f64 fields mirror
// rio-graphics::Color, which in turn mirrors wgpu::Color's shape — so a wgpu
// render path can convert at the boundary with no shape mismatch, and callers
// that aren't the renderer never depend on pkg/gpu. The renderer casts to its
// own float type (render.RGB is float32) at the single seam.
type Color struct {
	R, G, B, A float64
}

// Package-level color constants (Go has no const-struct, so these are vars —
// treat as immutable; the renderer/color rule only reads them).
var (
	ColorTransparent = Color{R: 0, G: 0, B: 0, A: 0}
	ColorBlack       = Color{R: 0, G: 0, B: 0, A: 1}
	ColorWhite       = Color{R: 1, G: 1, B: 1, A: 1}
)

// ColorType is the pixel format of a graphic's pixel buffer.
type ColorType int8

const (
	ColorTypeRGB  ColorType = iota // 3 bytes/pixel (red, green, blue)
	ColorTypeRGBA                  // 4 bytes/pixel (red, green, blue, alpha)
)

// BytesPerPixel is ColorType's stride in the pixel buffer (the IsFilled math).
func (c ColorType) BytesPerPixel() int {
	switch c {
	case ColorTypeRGB:
		return 3
	case ColorTypeRGBA:
		return 4
	default:
		return 4
	}
}

// GraphicID identifies every graphic added to a grid. An id of 0 represents a
// temporary, non-referenceable image (matching kitty's behavior). The full u64
// space belongs to the client; atlas graphics live in a disjoint range above it
// (see KittyImageKey/AtlasImageKey).
type GraphicID uint64

// NewGraphicID wraps a u64 into a GraphicID.
func NewGraphicID(value uint64) GraphicID { return GraphicID(value) }

// Get returns the inner u64.
func (g GraphicID) Get() uint64 { return uint64(g) }

// MAX_GRAPHIC_DIMENSIONS is the hard cap on a single graphic's pixel size (the
// 4096² cap mirrors rio-graphics). A var (a [2]int) — read-only by convention.
var MAX_GRAPHIC_DIMENSIONS = [2]int{4096, 4096}

// KittyImageKey keys a kitty graphic by its protocol id verbatim. The full u32
// space belongs to the client, so atlas (sixel/iTerm2) graphics live in a
// disjoint range above it (see AtlasImageKey) — kitten icat's random u32 ids
// never collide with an atlas texture key.
func KittyImageKey(imageID uint32) uint64 { return uint64(imageID) }

// AtlasImageKey keys an atlas graphic (sixel/iTerm2) by its sequential
// GraphicID, shifted above the kitty u32 id space so the two never collide.
func AtlasImageKey(graphicID uint64) uint64 { return uint64(1)<<32 + graphicID }

// Graphic is a graphic's placement within the cell grid (the offset inside a
// cell cluster — e.g. a graphic spanning a run of cells places at the cluster
// origin + this offset).
type Graphic struct {
	ID      GraphicID
	OffsetX uint16
	OffsetY uint16
}

// GraphicOverlay is an overlay image placement the renderer draws on top of (or
// behind) terminal content. The renderer keys its per-image texture cache by
// ImageID (KittyImageKey or AtlasImageKey).
type GraphicOverlay struct {
	// ImageID is the texture key (KittyImageKey or AtlasImageKey).
	ImageID uint64
	// X, Y is the screen position in physical pixels.
	X, Y float32
	// Width, Height are the display dimensions in physical pixels.
	Width, Height float32
	// ZIndex is the layering order (behind/atop terminal content).
	ZIndex int32
	// SourceRect is the normalized texture rect [u0, v0, u1, v1]; FullSourceRect
	// draws the whole image. The kitty Unicode-placeholder path draws one slice
	// per placeholder cell.
	SourceRect [4]float32
}

// FullSourceRect draws the whole image (the default source rect).
var FullSourceRect = [4]float32{0, 0, 1, 1}

// PlacedImage is the renderer-ready composite for one placed inline image: the
// cell anchor the image's top-left sits at (viewport line/col) + the decoded
// [GraphicData] + the requested cursor movement (rio insert_graphic: 2
// right-of-image, 1 do-not-move). The core stores them on OSC 1337 and
// surfaces via RenderState; the renderer — which owns the per-cell pixel
// measure — converts anchor cell → pixel rect + ComputeDisplayDimensions and
// blits Data.Pixels. Lives in this leaf so vt/render/cmd share it with no cycle.
type PlacedImage struct {
	// AnchorCol/Row is the viewport cell the image's top-left sits at (placed at
	// the cursor when the OSC 1337 landed).
	AnchorCol int
	AnchorRow int
	// ID is the graphic's id (for the renderer's future per-image texture cache).
	ID GraphicID
	// Data is the decoded pixel source (+ the resize command the protocol sent).
	Data GraphicData
	// MoveAfter is the cursor advance the protocol requested: 2 = right-of-image
	// (cursor on the image's last row, first column after it), 1 = do-not-move.
	MoveAfter uint8
	// ZIndex is the placement's z= draw-order key within its layer (sixel/iTerm2
	// leave 0 — their DEC layer is fixed regardless).
	ZIndex int32
	// Layer is the draw tier the protocol asked for (kitty = ImageLayerFromZ(z);
	// sixel/iTerm2 = ImageLayerBelowText, DEC text-over-image semantics).
	Layer ImageLayer
}

// ImageLayer is the draw tier of an inline image relative to the cell
// background and the text (ghostty terminal/render.zig ImageLayer, the kitty
// spec's ranges). Draw order: BelowBackground → cell bg → BelowText → text →
// AboveText; within a layer, z ascending.
type ImageLayer uint8

const (
	ImageLayerBelowBackground ImageLayer = iota // below the cell background colors
	ImageLayerBelowText                         // above bg, below text (DEC text-over-image)
	ImageLayerAboveText                         // above the text
)

// ImageLayerFromZ maps a kitty z= to its draw tier: below minInt32/2 the image
// sinks under the cell background, negative rides between bg and text, zero
// and up float over the text.
func ImageLayerFromZ(z int32) ImageLayer {
	const belowBgCut = int32(-1) << 30 // minInt32/2
	switch {
	case z < belowBgCut:
		return ImageLayerBelowBackground
	case z < 0:
		return ImageLayerBelowText
	default:
		return ImageLayerAboveText
	}
}

// VirtualPlacement is the metadata-only record a kitty U=1 (unicode
// placeholder) placement registers (a=p;U=1 / a=T;U=1): the image + placement
// ids the U+10EEEE placeholder cells resolve against + the requested geometry.
// The cells themselves carry the ids — fg color (SGR 38) = the image id's low
// 24 bits, underline color (SGR 58) = the placement id, three combining
// diacritics = row / col / image-id-high — and the renderer scans them to
// resolve runs against this record, computing the aspect-fit geometry over the
// stored image's pixels (the rio kitty_virtual.rs port on the render side).
// Columns/SourceW of 0 mean "implied/unbounded" (derived from the image's
// pixel size at render time, rio compute_run_geometry's optional-c/r path —
// yazi's kgp driver omits both).
type VirtualPlacement struct {
	ImageID     uint32
	PlacementID uint32
	// Columns/Rows are the c=/r= cell extent (0 = implied from the crop).
	Columns, Rows uint32
	// SourceX/Y/W/H are the x=/y=/w=/h= pixel crop (0 = the whole image).
	SourceX, SourceY, SourceW, SourceH uint32
	// CellXOffset/CellYOffset are the X=/Y= sub-cell pixel offsets — added to
	// the draw rect's origin, clamped to one cell at READ time (ghostty
	// cellOffset semantics: min(offset, cell-1); stored raw so a shrink-then-
	// grow of the cell size cannot lose the original).
	CellXOffset, CellYOffset uint32
	// ZIndex is the z= draw-order key among overlays (negative = behind
	// z=0 siblings; rendering layering is the renderer's contract, not the
	// core's).
	ZIndex int32
}

// GraphicData is a single graphic read from the PTY (sixel/kitty/iTerm2). It is
// the plain value the parsers produce and both the renderer's texture cache and
// the grid's graphic list hold.
type GraphicData struct {
	// ID identifies the graphic (0 = temporary, non-referenceable).
	ID GraphicID
	// Width, Height are the pixel dimensions of Pixels.
	Width, Height int
	// ColorType is the pixel format of Pixels.
	ColorType ColorType
	// Pixels is the row-major pixel buffer, Width*Height*BytesPerPixel long.
	Pixels []byte
	// IsOpaque is true when there are guaranteed-no transparent pixels (a
	// shortcut for the alpha-check in MaybeTransparent/IsFilled).
	IsOpaque bool
	// Resize is the optional resize command for display sizing. nil = display
	// at original pixel size.
	Resize *ResizeCommand
	// DisplayWidth/Height, when non-nil, override the display size (set when GPU
	// scaling is used instead of a CPU resize). nil = original pixel size.
	DisplayWidth, DisplayHeight *int
	// TransmitTime is the generation counter for cache invalidation — bumped on
	// a re-transmission with the same ID so the renderer knows to re-upload.
	TransmitTime time.Time
}

// MaybeTransparent reports whether the image may contain transparent pixels. A
// false return is a guarantee there are none (opaque image, or no alpha
// channel).
func (g GraphicData) MaybeTransparent() bool {
	return !g.IsOpaque && g.ColorType == ColorTypeRGBA
}

// IsFilled reports whether all pixels under the region (x,y,width,height) are
// opaque. A region exceeding the image is not-filled. Mirrors
// rio-graphics::GraphicData::is_filled PARITY NOTE: it scans each row from
// column 0 (x is only the boundary guard), a faithful port of the reference's
// semantics — see the parity test.
func (g GraphicData) IsFilled(x, y, width, height int) bool {
	// A region past the image edge is not filled (matches rio's `x+width >=
	// self.width` guard).
	if x+width >= g.Width || y+height >= g.Height {
		return false
	}
	if !g.MaybeTransparent() {
		return true
	}
	// MaybeTransparent ⇒ RGBA, so the stride is BytesPerPixel()==4. At this point
	// the glyph row scan reads the alpha of each pixel under the region.
	bpp := g.ColorType.BytesPerPixel()
	for offY := y; offY < y+height; offY++ {
		// The reference scans from column 0 (off = offY*width*bpp); faithful port.
		off := offY * g.Width * bpp
		for px := range width {
			if g.Pixels[off+px*bpp+3] != 255 { // alpha channel
				return false
			}
		}
	}
	return true
}

// ResizeKind is the unit a ResizeParameter measures in.
type ResizeKind int8

const (
	// ResizeAuto derives the dimension from the original graphic.
	ResizeAuto ResizeKind = iota
	// ResizeCells is a count of grid cells.
	ResizeCells
	// ResizePixels is a count of physical pixels.
	ResizePixels
	// ResizeWindowPercent is a percent of the window's size.
	ResizeWindowPercent
)

// ResizeParameter specifies one dimension of a resize. Kind==ResizeAuto means
// N is ignored (the dimension is derived from the other one + the original
// aspect).
type ResizeParameter struct {
	Kind ResizeKind
	// N is the dimension value for Cells/Pixels/WindowPercent.
	N uint32
}

// ResizeCommand is the dimensions to resize a graphic to.
type ResizeCommand struct {
	Width, Height       ResizeParameter
	PreserveAspectRatio bool
}

// IsImpliedSize reports no explicit c=/r= size (nil Resize or both Auto), so the fit-to-pane law applies.
func (g GraphicData) IsImpliedSize() bool {
	if g.Resize == nil {
		return true
	}
	return g.Resize.Width.Kind == ResizeAuto && g.Resize.Height.Kind == ResizeAuto
}

// ComputeDisplayDimensions computes the (width, height) to display this graphic
// at WITHOUT resampling the pixels, honoring Resize. Returns the original
// (Width, Height) when the graphic needs no resize (Resize==nil, both Auto, or
// a zero dimension). Mirrors rio-graphics::GraphicData::compute_display_
// dimensions (pure math — no codec, so it lives in the leaf).
// ComputeDisplayDimensions computes the (width, height) to display this graphic
// in LOGICAL pixels — the unit [gg.Context.DrawImageEx] takes as a dest rect (gg
// applies the device scale itself to rasterize at physical px). scale is the
// caller's device scale (Retina 2 → 2.0; 1.0 on a non-HiDPI dev-box, where logical
// == physical so scale is identity).
//
// Unit-per-branch: cellW/cellH/viewW/viewH are LOGICAL (the renderer's cell
// geometry), so ResizeCells (N×cell) + ResizeWindowPercent (N×view%) yield
// logical px directly. But ResizePixels (N) + the nil/Auto-Auto bail-out return
// the graphic's ORIGINAL pixel dims — which, per the kitty/iTerm2 inline-image
// protocols, are DEVICE pixels (the on-screen physical px the user asked for).
// Dividing those by `scale` turns them into logical px as a dest rect, so gg
// blits back to exactly N device px on-screen (a Retina 2× request for "50px"
// showed 2× too large before — at scale 2 it had been a 50-logical / 100-device
// blit instead of 25-logical / 50-device). Auto-derivation + preserve-aspect are
// scale-invariant (a g.Width/g.Height ratio cancels the unit), so they need no
// scaling beyond the initial pixel → logical step on the dominant side.
func (g GraphicData) ComputeDisplayDimensions(cellW, cellH, viewW, viewH int, scale float64) (int, int) {
	if scale < 1 {
		scale = 1 // dev-box / unset → identity (logical == physical)
	}
	physToLogical := func(px int) int { return roundF(float64(px) / scale) }
	// The viewport fit (the 2026-11-17 machine call — basco's render is
	// the reference): an IMPLIED-size image (no c=/r=/w=/h= the protocol
	// carried) larger than the pane scales DOWN to contain (aspect kept)
	// so the whole picture is visible without scroll-hunting a band in
	// history. The footprint advance books the fitted rows
	// (placedFootprintRows reads the same dims), so the booked and drawn
	// spans agree by construction. Explicit sizing never clamps: user
	// intent outranks the pane.
	fit := func(dw, dh int) (int, int) {
		if viewW <= 0 || viewH <= 0 || dw <= 0 || dh <= 0 {
			return dw, dh
		}
		s := math.Min(float64(viewW)/float64(dw), float64(viewH)/float64(dh))
		if s >= 1 {
			return dw, dh
		}
		return roundF(float64(dw) * s), roundF(float64(dh) * s)
	}
	if g.IsImpliedSize() || g.Height == 0 || g.Width == 0 {
		return fit(physToLogical(g.Width), physToLogical(g.Height))
	}
	r := *g.Resize
	// Auto seeds at 1 (an intermediate; if this side is Auto it is recomputed
	// below from the other side) — faithful to the reference's match arms.
	width := resizeDim(r.Width, cellW, viewW, scale)
	height := resizeDim(r.Height, cellH, viewH, scale)
	if width == 0 || height == 0 {
		return physToLogical(g.Width), physToLogical(g.Height)
	}
	// Resolve an Auto side from the other side + the original aspect.
	if r.Width.Kind == ResizeAuto {
		width = roundF(float64(g.Width) * float64(height) / float64(g.Height))
	}
	if r.Height.Kind == ResizeAuto {
		height = roundF(float64(g.Height) * float64(width) / float64(g.Width))
	}
	width = min(width, MAX_GRAPHIC_DIMENSIONS[0])
	height = min(height, MAX_GRAPHIC_DIMENSIONS[1])
	if r.PreserveAspectRatio {
		scaleW := float64(width) / float64(g.Width)
		scaleH := float64(height) / float64(g.Height)
		scale := min(scaleW, scaleH)
		width = roundF(float64(g.Width) * scale)
		height = roundF(float64(g.Height) * scale)
	}
	return width, height
}

// resizeDim returns the raw dimension for a ResizeParameter before Auto
// recomputation (Auto→1 placeholder; the caller recomputes Auto from the other
// side + aspect). `scale` only affects ResizePixels: a protocol pixel count N is
// a device-px request, divided down to logical for the dest rect (see
// ComputeDisplayDimensions).
func resizeDim(p ResizeParameter, cell, view int, scale float64) int {
	switch p.Kind {
	case ResizeAuto:
		return 1
	case ResizePixels:
		return roundF(float64(p.N) / scale) // device px → logical
	case ResizeCells:
		return int(p.N) * cell
	case ResizeWindowPercent:
		return int(p.N) * view / 100
	default:
		return 1
	}
}

// roundF rounds a float64 to the nearest int (half away from zero), matching
// Rust's `as usize`-after-`f64::round` (f64::round rounds half away from zero).
func roundF(x float64) int {
	return int(math.Round(x))
}
