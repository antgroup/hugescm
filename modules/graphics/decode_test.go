package graphics

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"strings"
	"testing"
)

// TestDecodeImage_PNGRoundTrip encodes a tiny 2×2 NRGBA (straight alpha) PNG
// and decodes it back via DecodeImage, asserting the RGBA pixels land
// verbatim (PNG is lossless + stores straight alpha) + the rio-parity flags
// (ColorType RGBA, IsOpaque false).
func TestDecodeImage_PNGRoundTrip(t *testing.T) {
	const w, h = 2, 2
	src := image.NewNRGBA(image.Rect(0, 0, w, h))
	red := color.NRGBA{R: 0xFF, A: 0xFF}   // cell 0,0
	transp := color.NRGBA{A: 0x00}         // cell 1,0 (transparent black)
	green := color.NRGBA{G: 0x80, A: 0x80} // cell 0,1 (half-transparent)
	blue := color.NRGBA{B: 0xFF, A: 0xFF}  // cell 1,1
	src.SetNRGBA(0, 0, red)
	src.SetNRGBA(1, 0, transp)
	src.SetNRGBA(0, 1, green)
	src.SetNRGBA(1, 1, blue)

	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatalf("png encode: %v", err)
	}

	gd, err := DecodeImage(NewGraphicID(42), buf.Bytes())
	if err != nil {
		t.Fatalf("DecodeImage: %v", err)
	}
	if gd.Width != w || gd.Height != h {
		t.Fatalf("dims=%dx%d want %dx%d", gd.Width, gd.Height, w, h)
	}
	if gd.ColorType != ColorTypeRGBA {
		t.Errorf("ColorType=%v, want RGBA", gd.ColorType)
	}
	if gd.IsOpaque != false {
		t.Errorf("IsOpaque=%v, want false (rio from_dynamic_image parity)", gd.IsOpaque)
	}
	if gd.ID.Get() != 42 {
		t.Errorf("ID=%d, want 42", gd.ID.Get())
	}
	if gd.MaybeTransparent() != true {
		t.Error("MaybeTransparent=false, want true (IsOpaque false + RGBA)")
	}

	wantPixel(t, gd, 0, 0, red)
	wantPixel(t, gd, 1, 0, transp)
	wantPixel(t, gd, 0, 1, green)
	wantPixel(t, gd, 1, 1, blue)
}

// TestDecodeImage_DimensionCapBeforeDecode pins the pre-decode cap: DecodeImage
// parses ONLY the header (image.DecodeConfig — no pixels allocated) and
// rejects a declared raster above MAX_GRAPHIC_DIMENSIONS before image.Decode
// could distribute w*h*4 bytes off the header alone (a few-hundred-byte image
// declaring a huge raster OOM-killed the process before any post-decode check
// could run; the wire bytes come from the ssh/pty peer).
func TestDecodeImage_DimensionCapBeforeDecode(t *testing.T) {
	// Minimal GIF with a REWRITTEN logical-screen header: dims live at offset
	// 6..9 (little-endian) and carry no checksum (unlike PNG's CRC'd IHDR), so
	// a lying header stays parseable — the body keeps its 1×1 bytes.
	var buf bytes.Buffer
	if err := gif.Encode(&buf, image.NewPaletted(image.Rect(0, 0, 1, 1), palette1px()), nil); err != nil {
		t.Fatalf("gif encode: %v", err)
	}
	g := buf.Bytes()
	const lyingW = 30000 // over MAX_GRAPHIC_DIMENSIONS[0]; height stays honest — width alone must trip
	g[6], g[7] = byte(lyingW&0xFF), byte(lyingW>>8)

	// The cap error (not some downstream decode failure): the body's bytes
	// complete fine for the honest 1×1 raster, so absent the cap a decoder
	// would happily allocate-down the lying width instead.
	_, err := DecodeImage(0, g)
	if err == nil {
		t.Fatal("DecodeImage accepted a 30000-wide header, want the dimension-cap error")
	}
	if !strings.Contains(err.Error(), "cap") {
		t.Fatalf("DecodeImage err = %q, want the dimension-cap rejection", err)
	}
}

// palette1px is the 1-color palette gif.Encode needs.
func palette1px() color.Palette {
	return color.Palette{color.NRGBA{R: 0xFF, A: 0xFF}}
}

// wantPixel asserts gd.Pixels at (x,y) equals the straight NRGBA.
func wantPixel(t *testing.T, gd GraphicData, x, y int, want color.NRGBA) {
	t.Helper()
	off := (y*gd.Width + x) * 4
	if off+4 > len(gd.Pixels) {
		t.Fatalf("pixel (%d,%d) out of range: off=%d len=%d", x, y, off, len(gd.Pixels))
	}
	got := color.NRGBA{R: gd.Pixels[off], G: gd.Pixels[off+1], B: gd.Pixels[off+2], A: gd.Pixels[off+3]}
	if got != want {
		t.Errorf("pixel (%d,%d) = %+v, want %+v", x, y, got, want)
	}
}
