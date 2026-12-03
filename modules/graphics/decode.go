// decode.go is pkg/graphics' codec: a buffer of image data (PNG/JPEG/GIF via
// the stdlib decoder registry) → a [GraphicData]. It is the Go port of
// rio-graphics' `GraphicData::from_dynamic_image` — the only accepted model is
// RGBA8 (the RGB branch in the reference is noted-commented out), so any
// decoded format is converted to straight-alpha RGBA so the IsFilled/
// ComputeDisplayDimensions alpha math is uniform.
//
// rio-graphics gates decode behind the `image` feature (it pulls the `image`
// crate). The Go port uses stdlib registries (image/png, jpeg, gif) registered
// for their init — no extra dep.
package graphics

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"time"

	_ "image/gif"  // register decoder
	_ "image/jpeg" // register decoder
	_ "image/png"  // register decoder
)

// DecodeImage decodes a PNG/JPEG/GIF buffer into a [GraphicData] holding
// straight-alpha RGBA8 pixels. Mirrors rio-graphics::GraphicData::from_dynamic_
// image: RGBA8 only, is_opaque=false (the reference hardcodes false; kept for
// parity — the IsFilled short-circuit is NOT taken). The returned Pixels slice
// is caller-owned (a fresh allocation, not aliased to the decoder's buffer).
func DecodeImage(id GraphicID, data []byte) (GraphicData, error) {
	// Pre-decode dimension cap: DecodeConfig parses ONLY the header (no pixel
	// buffer is allocated — image.Decode distributes w*h*4 on the decoder side
	// and a few-hundred-byte image declaring a huge raster OOM-aborted the
	// process before any post-decode check could run; the wire content is the
	// ssh/pty peer's).
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return GraphicData{}, err
	}
	if cfg.Width > MAX_GRAPHIC_DIMENSIONS[0] || cfg.Height > MAX_GRAPHIC_DIMENSIONS[1] {
		return GraphicData{}, fmt.Errorf("graphics: image %dx%d exceeds the %dx%d cap",
			cfg.Width, cfg.Height, MAX_GRAPHIC_DIMENSIONS[0], MAX_GRAPHIC_DIMENSIONS[1])
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return GraphicData{}, err
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	// At()+NRGBAConvert yields STRAIGHT alpha; dst.Pix is straight RGBA (not
	// premultiplied), the form the renderer's blit + IsFilled expect.
	for y := range h {
		for x := range w {
			// Convert the src coordinate (b.Min-relative) — image.At takes the
			// src bounds' coords.
			c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			off := dst.PixOffset(x, y)
			dst.Pix[off+0] = c.R
			dst.Pix[off+1] = c.G
			dst.Pix[off+2] = c.B
			dst.Pix[off+3] = c.A
		}
	}
	return GraphicData{
		ID:           id,
		Width:        w,
		Height:       h,
		ColorType:    ColorTypeRGBA,
		Pixels:       dst.Pix,
		IsOpaque:     false, // rio's from_dynamic_image hardcodes false; parity
		TransmitTime: time.Now(),
	}, nil
}
