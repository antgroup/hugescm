package vt

import "testing"

// iterm2_seam_test.go — owner file for the OSC 1337 → Surface → RenderState seam.

func TestITerm2SeamDecodesPixelsAndScrolls(t *testing.T) {
	s := newTestSurface(t, 4, 3)
	rs := s.NewRenderState()
	s.SetCellSize(8, 16, 32, 48, 1)
	s.Inject([]byte("\n\n")) // cursor to bottom row
	s.Inject(iterm2ImageWithCells(8, 16, 2, 2))
	rs.Update()
	overs := rs.Overlays()
	if len(overs) != 1 {
		t.Fatalf("overlays=%d, want 1", len(overs))
	}
	o := overs[0]
	if o.Data.Width != 16 || o.Data.Height != 32 || len(o.Data.Pixels) != 16*32*4 {
		t.Fatalf("decoded image = %dx%d pixels=%d, want 16x32 RGBA", o.Data.Width, o.Data.Height, len(o.Data.Pixels))
	}
	if o.Data.Pixels[0] != 255 || o.Data.Pixels[1] != 255 || o.Data.Pixels[2] != 255 {
		t.Fatalf("first pixel = %v, want white", o.Data.Pixels[:4])
	}
	if o.AnchorCol != 0 {
		t.Fatalf("anchor col = %d, want 0", o.AnchorCol)
	}
	if o.AnchorRow != 0 {
		t.Fatalf("anchor row = %d, want 0 (2-row image scrolled to bottom row)", o.AnchorRow)
	}

	s.Inject([]byte("\n\n\n")) // push placement into scrollback
	rs.Update()
	overs = rs.Overlays()
	if len(overs) != 1 || overs[0].AnchorRow != -3 {
		t.Fatalf("after scroll overlays=%+v, want one anchored at -3", overs)
	}
}
