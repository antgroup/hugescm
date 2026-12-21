package vt

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func kittyTestPNG(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(20 + x), G: uint8(40 + y), B: 90, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

// TestImpliedKittyRefitsAfterLateCellSize pins the attach order: a snapshot lands before the host feeds SetCellSize, so an implied-size kitty image must derive its fit when the metrics arrive.
func TestImpliedKittyRefitsAfterLateCellSize(t *testing.T) {
	payload := kittyTestPNG(t, 40, 30)
	source := stateSurface(t, 80, 24, 1000)
	source.SetCellSize(10, 20, 800, 480, 1)
	source.Inject([]byte("\x1b_Ga=T,f=100,i=42,C=1;" + payload + "\x1b\\"))

	blob := source.StateSnapshot()
	dest := stateSurface(t, 80, 24, 1000)
	dest.Inject(blob)
	dest.SetCellSize(10, 20, 800, 480, 1)

	rs := dest.NewRenderState()
	rs.Update()
	overlays := rs.Overlays()
	if len(overlays) != 1 {
		t.Fatalf("overlays=%d want 1", len(overlays))
	}
	got := overlays[0].Data
	if got.DisplayWidth == nil || got.DisplayHeight == nil || *got.DisplayWidth != 40 || *got.DisplayHeight != 30 {
		t.Fatalf("implied image display=%v,%v want 40,30", got.DisplayWidth, got.DisplayHeight)
	}
}
