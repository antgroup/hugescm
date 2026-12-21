// graphics_test.go — parity tests for the pkg/graphics value-type leaf, ported
// from rio-graphics/src/lib.rs's `check_opaque_region`. The seam contract
// (IsFilled/ComputeDisplayDimensions/the kitty|atlas disjoint keys) is what the
// renderer + the VT image-protocol layer agree on (parsers live in pkg/vt,
// per rio's crate split), so these lock it.
package graphics

import (
	"math"
	"testing"
	"time"
)

func TestColorConstants(t *testing.T) {
	// The three sentinels the renderer reads for a default clear/fill. A contract:
	// transparent is fully clear, black+white are fully opaque.
	if ColorTransparent.A != 0 {
		t.Errorf("ColorTransparent.A = %v, want 0", ColorTransparent.A)
	}
	if ColorBlack.A != 1 || ColorWhite.A != 1 {
		t.Errorf("black/white A = %v/%v, want 1/1", ColorBlack.A, ColorWhite.A)
	}
	if ColorWhite.R != 1 {
		t.Errorf("ColorWhite.R = %v, want 1", ColorWhite.R)
	}
}

// TestGraphicData_IsFilled ports rio-graphics::GraphicData::is_filled's
// `check_opaque_region`. The opaque-RGB case is short-circuited (no alpha
// scan); the RGBA case plants a 3×3 transparent box at rows 3–5 cols 0–2 and
// asserts the col-0 scan semantics (x only guards, not locates).
func TestGraphicData_IsFilled(t *testing.T) {
	// Case 1 — an opaque RGB 10×10 (every pixel 255); IsFilled short-circuits to
	// true (no transparents possible) unless the region exceeds the image.
	opaqueRGB := GraphicData{
		ID: NewGraphicID(1), Width: 10, Height: 10, ColorType: ColorTypeRGB,
		Pixels: filled(10*10*3, 255), IsOpaque: true, TransmitTime: time.Now(),
	}
	if !opaqueRGB.IsFilled(1, 1, 3, 3) {
		t.Error("opaque RGB IsFilled(1,1,3,3) = false, want true (opaque ⇒ short-circuit)")
	}
	// Region past the right edge ⇒ not filled (x+width=18 ≥ 10).
	if opaqueRGB.IsFilled(8, 8, 10, 10) {
		t.Error("opaque RGB IsFilled(8,8,10,10) = true, want false (region exceeds image)")
	}

	// Case 2 — an RGBA 10×10 with a transparent 3×3 box punched at rows 3–5,
	// cols 0–2 (all four channels zeroed). is_filled scans from column 0, so the
	// box is detected by a region whose row span touches rows 3–5 regardless of
	// the requested x.
	boxedRGBA := GraphicData{
		ID: NewGraphicID(1), Width: 10, Height: 10, ColorType: ColorTypeRGBA,
		IsOpaque: false, TransmitTime: time.Now(),

		Pixels: filled(10*10*4, 255)}
	for y := 3; y < 6; y++ { // rows 3,4,5 ; cols 0,1,2
		for x := range 3 {
			off := (y*10 + x) * 4
			for ch := range 4 {
				boxedRGBA.Pixels[off+ch] = 0
			}
		}
	}
	// Region rows 0–2, cols 0–2: above the box ⇒ filled (the box is at rows 3–5).
	if !boxedRGBA.IsFilled(0, 0, 3, 3) {
		t.Error("boxed RGBA IsFilled(0,0,3,3) = false, want true (box is at rows 3–5)")
	}
	// Region (1,1,4,4) scans rows 1–4 from col 0: rows 3–4 cols 0–2 are the box
	// ⇒ not filled. This is the col-0-scan-sees-the-box semantics the port keeps.
	if boxedRGBA.IsFilled(1, 1, 4, 4) {
		t.Error("boxed RGBA IsFilled(1,1,4,4) = true, want false (col-0 scan hits the box rows 3–4)")
	}
}

// TestKeyDisjoint locks the kitty|atlas u64 texture-key invariant: kitty's
// random u32 image ids and atlas (sixel/iTerm2) sequential ids live in disjoint
// ranges so kitten icat can never collide with an atlas texture key.
func TestKeyDisjoint(t *testing.T) {
	maxKitty := KittyImageKey(math.MaxUint32)
	minAtlas := AtlasImageKey(0)
	if maxKitty >= minAtlas {
		t.Errorf("kitty/atlas key ranges collide: maxKitty=%#x ≥ minAtlas=%#x", maxKitty, minAtlas)
	}
	// AtlasImageKey is atlasBase(1<<32) + graphicID, monotone + non-wrapping.
	if got, want := AtlasImageKey(7), uint64(1)<<32+7; got != want {
		t.Errorf("AtlasImageKey(7) = %#x, want %#x", got, want)
	}
	// KittyImageKey is the identity cast (the client's u32 verbatim).
	if got, want := KittyImageKey(0xDEAD_BEEF), uint64(0xDEAD_BEEF); got != want {
		t.Errorf("KittyImageKey = %#x, want %#x", got, want)
	}
}

// TestComputeDisplayDimensions ports rio-graphics::GraphicData::compute_
// display_dimensions's shape across nil/Auto/Auto-derive/preserve/cap.
func TestComputeDisplayDimensions(t *testing.T) {
	orig := GraphicData{ID: NewGraphicID(9), Width: 100, Height: 100, TransmitTime: time.Now()}

	// nil Resize ⇒ display at the original pixel size.
	g := orig
	if w, h := g.ComputeDisplayDimensions(0, 0, 0, 0, 1); w != 100 || h != 100 {
		t.Errorf("nil Resize ⇒ (%d,%d), want (100,100)", w, h)
	}
	// both-Auto ⇒ original (the Auto×Auto special case bails).
	g = orig
	g.Resize = &ResizeCommand{Width: ResizeParameter{Kind: ResizeAuto}, Height: ResizeParameter{Kind: ResizeAuto}}
	if w, h := g.ComputeDisplayDimensions(0, 0, 0, 0, 1); w != 100 || h != 100 {
		t.Errorf("both-Auto ⇒ (%d,%d), want (100,100)", w, h)
	}
	// width=Pixels(50), height=Auto (derived), preserve aspect ⇒ 50×50.
	g = orig
	g.Resize = &ResizeCommand{
		Width:               ResizeParameter{Kind: ResizePixels, N: 50},
		Height:              ResizeParameter{Kind: ResizeAuto},
		PreserveAspectRatio: true,
	}
	if w, h := g.ComputeDisplayDimensions(0, 0, 0, 0, 1); w != 50 || h != 50 {
		t.Errorf("Pixels(50)/Auto/preserve ⇒ (%d,%d), want (50,50)", w, h)
	}
	// width=WindowPercent(50) of a 1000px view, height=Auto derived ⇒ 500×500.
	g = orig
	g.Resize = &ResizeCommand{
		Width:  ResizeParameter{Kind: ResizeWindowPercent, N: 50},
		Height: ResizeParameter{Kind: ResizeAuto},
	}
	if w, h := g.ComputeDisplayDimensions(0, 0, 1000, 0, 1); w != 500 || h != 500 {
		t.Errorf("WindowPercent(50)/Auto view=1000 ⇒ (%d,%d), want (500,500)", w, h)
	}
	// Cell units multiply the FRACTIONAL cell step: 10 rows × 17.5px ⇒ 175, not a truncated 170.
	g = orig
	g.Resize = &ResizeCommand{
		Width:  ResizeParameter{Kind: ResizeCells, N: 10},
		Height: ResizeParameter{Kind: ResizeCells, N: 10},
	}
	if w, h := g.ComputeDisplayDimensions(8, 17.5, 0, 0, 1); w != 80 || h != 175 {
		t.Errorf("Cells(10)/cell 8x17.5 ⇒ (%d,%d), want (80,175)", w, h)
	}
	// Cap at MAX_GRAPHIC_DIMENSIONS (a request far above 4096² clamps).
	g = orig
	g.Resize = &ResizeCommand{
		Width:  ResizeParameter{Kind: ResizePixels, N: 99_999},
		Height: ResizeParameter{Kind: ResizePixels, N: 99_999},
	}
	if w, h := g.ComputeDisplayDimensions(0, 0, 0, 0, 1); w != MAX_GRAPHIC_DIMENSIONS[0] || h != MAX_GRAPHIC_DIMENSIONS[1] {
		t.Errorf("Pixels(99999) ⇒ (%d,%d), want cap (%d,%d)", w, h, MAX_GRAPHIC_DIMENSIONS[0], MAX_GRAPHIC_DIMENSIONS[1])
	}
}

// TestComputeDisplayDimensionsViewportFit pins the implied-image fit: a larger-than-pane implied image scales down to contain, explicit sizes never clamp.
func TestComputeDisplayDimensionsViewportFit(t *testing.T) {
	orig := GraphicData{ID: NewGraphicID(9), Width: 800, Height: 700, TransmitTime: time.Now()}

	// nil Resize, larger than the view ⇒ aspect-kept contain.
	if w, h := orig.ComputeDisplayDimensions(0, 0, 160, 144, 1); w != 160 || h != 140 {
		t.Errorf("implied 800x700 in 160x144 ⇒ (%d,%d), want (160,140)", w, h)
	}
	// Both-Auto is implied too.
	g := orig
	g.Resize = &ResizeCommand{Width: ResizeParameter{Kind: ResizeAuto}, Height: ResizeParameter{Kind: ResizeAuto}}
	if w, h := g.ComputeDisplayDimensions(0, 0, 160, 144, 1); w != 160 || h != 140 {
		t.Errorf("both-Auto 800x700 in 160x144 ⇒ (%d,%d), want (160,140)", w, h)
	}
	// An implied image already fitting the view keeps its size.
	g = orig
	g.Width, g.Height = 100, 100
	if w, h := g.ComputeDisplayDimensions(0, 0, 400, 400, 1); w != 100 || h != 100 {
		t.Errorf("implied 100x100 in 400x400 ⇒ (%d,%d), want (100,100)", w, h)
	}
	// Explicit sizing outranks the pane (user intent).
	g = orig
	g.Width, g.Height = 100, 100
	g.Resize = &ResizeCommand{
		Width:  ResizeParameter{Kind: ResizePixels, N: 200},
		Height: ResizeParameter{Kind: ResizePixels, N: 200},
	}
	if w, h := g.ComputeDisplayDimensions(0, 0, 50, 50, 1); w != 200 || h != 200 {
		t.Errorf("explicit 200x200 in 50x50 ⇒ (%d,%d), want (200,200)", w, h)
	}
}

// TestGraphicDataIsImpliedSize pins the shared predicate the fit-to-pane path keys on.
func TestGraphicDataIsImpliedSize(t *testing.T) {
	g := GraphicData{}
	if !g.IsImpliedSize() {
		t.Error("nil Resize should be implied")
	}
	g.Resize = &ResizeCommand{Width: ResizeParameter{Kind: ResizeAuto}, Height: ResizeParameter{Kind: ResizeAuto}}
	if !g.IsImpliedSize() {
		t.Error("both-Auto should be implied")
	}
	g.Resize = &ResizeCommand{Width: ResizeParameter{Kind: ResizePixels, N: 10}, Height: ResizeParameter{Kind: ResizeAuto}}
	if g.IsImpliedSize() {
		t.Error("one explicit side should not be implied")
	}
}

// filled returns a byte slice of length n filled with v (a test buffer helper).
func filled(n int, v byte) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = v
	}
	return b
}

// TestImageLayerFromZ pins the kitty tier table (ghostty imageLayerFromZ, the spec's ranges): deep-negative sinks under the cell background, negative rides between bg and text, zero and up float over the text.
func TestImageLayerFromZ(t *testing.T) {
	for _, tc := range []struct {
		z    int32
		want ImageLayer
	}{
		{math.MinInt32, ImageLayerBelowBackground},
		{math.MinInt32/2 - 1, ImageLayerBelowBackground},
		{math.MinInt32 / 2, ImageLayerBelowText},
		{-1, ImageLayerBelowText},
		{0, ImageLayerAboveText},
		{3, ImageLayerAboveText},
		{math.MaxInt32, ImageLayerAboveText},
	} {
		if got := ImageLayerFromZ(tc.z); got != tc.want {
			t.Errorf("ImageLayerFromZ(%d) = %d, want %d", tc.z, got, tc.want)
		}
	}
}
