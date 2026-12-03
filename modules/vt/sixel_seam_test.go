package vt

// sixel_seam_test.go — the graphics ledger's weak-row closure (RFC 0052 ⑥): a sixel DCS through Surface.Inject lands a placement in RenderState.Overlays with its geometry, pixel content and the DECSDM/cursor-move arms pinned; previously sixel reached ReadGraphics() only by kind-agnostic implication (the iTerm2 store proof).

import (
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/graphics"
)

// sixelSeamBytes: raster attribute 4×12, red register 0, blue register 1, band 0 all red, band 1 all blue.
const sixelSeamBytes = "\x1bP0;1q\"1;1;4;12#0;2;100;0;0#1;2;0;0;100#0~~~~-#1~~~~\x1b\\"

// TestSixelSurfaceSeamLandsRenderState drives the DCS wire bytes through the real parser path and pins the placement the render side consumes.
func TestSixelSurfaceSeamLandsRenderState(t *testing.T) {
	s := newTestSurface(t, 12, 6)
	rs := s.NewRenderState()
	s.SetCellSize(8, 16, 96, 96, 1)

	s.Inject([]byte("ab\r\n"))
	s.Inject([]byte(sixelSeamBytes))
	rs.Update()

	overs := rs.Overlays()
	if len(overs) != 1 {
		t.Fatalf("overlays=%d, want 1 (the Unhook placement)", len(overs))
	}
	o := overs[0]
	if o.AnchorRow != 1 || o.AnchorCol != 0 {
		t.Fatalf("anchor=(%d,%d), want (1,0) — the DCS lands at the cursor", o.AnchorRow, o.AnchorCol)
	}
	gd := o.Data
	if gd.Width != 4 || gd.Height != 12 || len(gd.Pixels) != 4*12*4 {
		t.Fatalf("graphic = %dx%d (%d px bytes), want the 4×12 raster", gd.Width, gd.Height, len(gd.Pixels))
	}
	if o.Layer != graphics.ImageLayerBelowText {
		t.Fatalf("layer=%d, want BelowText (the sixel default tier)", o.Layer)
	}
	// Pixel content: the top band is red, the bottom band blue — registers and band split survive the store.
	for y, wantRed := range []bool{true, true, true, true, true, true, false, false, false, false, false, false} {
		off := (y*4 + 0) * 4
		r, b := gd.Pixels[off], gd.Pixels[off+2]
		if wantRed && (r != 255 || b != 0) {
			t.Fatalf("row %d rgb=(%d,…,%d), want pure red", y, r, b)
		}
		if !wantRed && (r != 0 || b != 255) {
			t.Fatalf("row %d rgb=(%d,…,%d), want pure blue", y, r, b)
		}
	}
	// cursorRightOfImage: the footprint books ceil(12/16) = 1 real row (LF+CR each), so the cursor lands on the row below the raster at col 0.
	if line, col := rs.Cursor(); line != 2 || col != 0 {
		t.Fatalf("cursor=(%d,%d) after the image, want (2,0) — the right-of-image footprint advance", line, col)
	}

	// Content scroll renumbers the anchor with its content: three of the six linefeeds scroll (6-row surface, cursor starts on row 2), so the anchor rides into history at -2; a display-only wheel step does not move it.
	s.Inject([]byte(strings.Repeat("\n", 6)))
	rs.Update()
	if overs = rs.Overlays(); len(overs) != 1 || overs[0].AnchorRow != -2 {
		t.Fatalf("anchor after scroll = %+v, want -2 (rides its content into history)", overs)
	}
	s.Scroll(1)
	rs.Update()
	if off := rs.DisplayOffset(); off != 1 {
		t.Fatalf("displayOffset=%d after one wheel step, want 1", off)
	}
	if overs = rs.Overlays(); len(overs) != 1 || overs[0].AnchorRow != -2 {
		t.Fatalf("anchor drifted on a display-only scroll: %+v", overs)
	}
}

// TestSixelDECSDMAnchorsTopLeft pins the ?80 arm: the raster anchors at the screen's top-left and the cursor stays put.
func TestSixelDECSDMAnchorsTopLeft(t *testing.T) {
	s := newTestSurface(t, 12, 6)
	rs := s.NewRenderState()
	s.SetCellSize(8, 16, 96, 96, 1)

	s.Inject([]byte("ab\r\n"))
	s.Inject([]byte("\x1b[?80h"))
	s.Inject([]byte(sixelSeamBytes))
	rs.Update()

	overs := rs.Overlays()
	if len(overs) != 1 {
		t.Fatalf("overlays=%d, want 1", len(overs))
	}
	if overs[0].AnchorRow != 0 || overs[0].AnchorCol != 0 {
		t.Fatalf("anchor=(%d,%d), want (0,0) — DECSDM pins the screen's top-left", overs[0].AnchorRow, overs[0].AnchorCol)
	}
	if line, col := rs.Cursor(); line != 1 || col != 0 {
		t.Fatalf("cursor=(%d,%d) moved, want (1,0) — DECSDM leaves the cursor put", line, col)
	}
}
