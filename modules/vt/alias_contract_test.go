package vt

import (
	"bytes"
	"testing"
)

// TestRenderStateImagePixelsImmutable pins the alias contract: a snapshot's Pixels keep pointing
// at immutable bytes after the live store replaces and clears the image.
func TestRenderStateImagePixelsImmutable(t *testing.T) {
	s := newTestSurface(t, 80, 24)
	s.Inject(kittyImageAPC(7, 32, 16))
	rs := s.NewRenderState()
	rs.Update()
	overlays := rs.Overlays()
	if len(overlays) != 1 {
		t.Fatalf("overlays=%d want 1", len(overlays))
	}
	before := append([]byte(nil), overlays[0].Data.Pixels...)
	if len(before) == 0 {
		t.Fatal("snapshot has no pixels")
	}

	s.Inject(kittyImageAPC(7, 8, 8))
	s.Inject([]byte("\x1b_Ga=d,d=A\x1b\\"))
	if !bytes.Equal(overlays[0].Data.Pixels, before) {
		t.Fatal("snapshot pixels changed after the live store replaced and cleared the image")
	}
}
