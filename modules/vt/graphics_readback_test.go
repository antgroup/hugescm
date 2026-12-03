// kitty_anim_readback_test.go drives the animation actions through the REAL parser path (Surface.Inject → APC → ApcEnd) and asserts two wire-visible things: the a=f handshake reply — with its r= frame-number key — reaches the host's Output sink, and an a=a c= display switch is visible in the RenderState's kitty image snapshot (fresh pixels + strictly-advanced TransmitTime — the exact pair the renderer's texture cache keys on).

package vt

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

// kittyAnimReadbackSurface builds a surface + a reply/output recorder.
func kittyAnimReadbackSurface(t *testing.T) (*Surface, *outputTesterDelegate) {
	t.Helper()
	d := &outputTesterDelegate{}
	e := NewEngine(d)
	s, err := e.CreateSurface(&SurfaceDesc{Cols: 40, Rows: 8, Scrollback: 100})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	return s, d
}

// kittyInjectAPC sends one APC graphics sequence the way a client would.
func kittyInjectAPC(s *Surface, control, b64 string) {
	s.Inject([]byte("\x1b_G" + control + ";" + b64 + "\x1b\\"))
}

// TestKittyAnimationFrameReplyOnOutput pins the wire shape of an a=f reply: the frame-number key lands as r=<n> in the handshake the host writes back to the child, directly after i=.
func TestKittyAnimationFrameReplyOnOutput(t *testing.T) {
	s, d := kittyAnimReadbackSurface(t)
	rs := NewRenderState(s)

	// Root: 2×1 red|green, transmitted id=7.
	root := []byte{255, 0, 0, 255, 0, 255, 0, 255}
	kittyInjectAPC(s, "a=t,i=7,f=32,s=2,v=1", base64.StdEncoding.EncodeToString(root))
	rs.Update()
	if len(rs.VirtualImages()) != 1 {
		t.Fatalf("setup: %d virtual images, want 1 (the transmit-only store)", len(rs.VirtualImages()))
	}

	// Frame 2: one opaque white pixel at (1,0).
	d.buf.Reset()
	kittyInjectAPC(s, "a=f,i=7,f=32,s=1,v=1,x=1,y=0", base64.StdEncoding.EncodeToString(
		[]byte{255, 255, 255, 255}))
	rs.Update()

	got := string(d.output())
	if want := "\x1b_Gi=7,r=2;OK\x1b\\"; !strings.Contains(got, want) {
		t.Fatalf("a=f reply on Output=%q, want it to contain %q", got, want)
	}
	// Appending a frame must not have touched the display snapshot.
	snapped := rs.VirtualImages()
	if len(snapped) != 1 || !bytes.Equal(snapped[0].Data.Pixels, root) {
		t.Fatalf("a=f append leaked into the display snapshot: %X", snapped[0].Data.Pixels)
	}
}

// TestKittyAnimateDisplayLandsThroughRenderState pins the client-driven animation primitive end to end: a=a c=2 replaces the snapshot's pixel buffer and strictly advances TransmitTime (the texture-cache miss that re-uploads), and c=1 restores the root pixels.
func TestKittyAnimateDisplayLandsThroughRenderState(t *testing.T) {
	s, _ := kittyAnimReadbackSurface(t)
	rs := NewRenderState(s)

	root := []byte{255, 0, 0, 255, 0, 255, 0, 255} // red|green
	kittyInjectAPC(s, "a=t,i=9,f=32,s=2,v=1", base64.StdEncoding.EncodeToString(root))
	rs.Update()
	before := rs.VirtualImages()
	if len(before) != 1 {
		t.Fatalf("setup: %d virtual images, want 1", len(before))
	}
	txRoot := before[0].Data.TransmitTime

	// Frame 2: opaque blue 2×1 (no base frame — the transparent-backfill canvas takes the opaque delta whole).
	kittyInjectAPC(s, "a=f,i=9,f=32,s=2,v=1,x=0,y=0",
		base64.StdEncoding.EncodeToString([]byte{0, 0, 255, 255, 0, 0, 255, 255}))
	kittyInjectAPC(s, "a=a,i=9,c=2", "")
	rs.Update()

	after := rs.VirtualImages()
	if len(after) != 1 {
		t.Fatalf("c=2: %d virtual images, want 1", len(after))
	}
	if want := []byte{0, 0, 255, 255, 0, 0, 255, 255}; !bytes.Equal(after[0].Data.Pixels, want) {
		t.Fatalf("c=2 snapshot pixels=%X, want the landed frame 2 %X", after[0].Data.Pixels, want)
	}
	if !after[0].Data.TransmitTime.After(txRoot) {
		t.Fatal("c=2 did not strictly advance TransmitTime (the texture cache would keep the stale upload)")
	}
	// VirtualImages reuses its backing across Updates — copy what the next Update must not clobber.
	txFrame2 := after[0].Data.TransmitTime

	// Back to frame 1: the root pixels return.
	kittyInjectAPC(s, "a=a,i=9,c=1", "")
	rs.Update()
	restored := rs.VirtualImages()
	if len(restored) != 1 || !bytes.Equal(restored[0].Data.Pixels, root) {
		t.Fatalf("c=1 snapshot pixels=%v, want the root %X", restored, root)
	}
	if !restored[0].Data.TransmitTime.After(txFrame2) {
		t.Fatal("c=1 landing did not strictly advance TransmitTime past the frame-2 stamp")
	}
}

// TestPlaceInlineImageAdvanceNeedsCellSize pins placeInlineImage's cursor-advance contract: the image's cell footprint is only booked when the host fed SetCellSize — zero cell dims degrade the advance to do-not-move and the image overlays its anchor row without taking cells (host-side symptom: no scrollback under the image, newer output overlaps it).
func TestPlaceInlineImageAdvanceNeedsCellSize(t *testing.T) {
	s := newKeySurface(t, &outputTesterDelegate{})

	// Un-fed surface: the 2x1-px payload advances nothing.
	s.Inject(cellsize1337)
	rs := NewRenderState(s)
	rs.Update()
	if line, col := rs.Cursor(); line != 0 || col != 0 {
		t.Fatalf("cursor=(%d,%d) without SetCellSize, want (0,0) (advance degrades to do-not-move)", line, col)
	}
	if len(rs.Overlays()) != 1 {
		t.Fatalf("un-fed surface overlays=%d, want 1 (the image still stores+renders)", len(rs.Overlays()))
	}

	// A fresh surface WITH the geometry fed (8x16 logical cells; the payload's iTerm2 width=2;height=1 defaults to CELLS → 2 cells wide, 1 cell tall; the after-image landing is the row AFTER the image, column 0).
	fed := newKeySurface(t, &outputTesterDelegate{})
	fed.SetCellSize(8, 16, 800, 400, 1)
	fed.Inject(cellsize1337)
	frs := NewRenderState(fed)
	frs.Update()
	if line, col := frs.Cursor(); line != 1 || col != 0 {
		t.Fatalf("cursor=(%d,%d) with SetCellSize, want (1,0) (the imgcat newline-after-image landing)", line, col)
	}
}
