package vt

import (
	"testing"
)

// RenderState must refresh the transmit-store snapshot when the store changes.
func TestRenderStateVirtualImagesRefreshOnChange(t *testing.T) {
	s := newTestSurface(t, 8, 4)
	s.Inject([]byte("\x1b_Ga=t,i=1,f=32,s=1,v=1;/wAA/w==\x1b\\"))
	rs := s.NewRenderState()
	rs.Update()
	if got := len(rs.VirtualImages()); got != 1 {
		t.Fatalf("images=%d want 1", got)
	}
	s.Inject([]byte("\x1b_Ga=d,d=A\x1b\\"))
	rs.Update()
	if got := len(rs.VirtualImages()); got != 0 {
		t.Fatalf("images after delete=%d want 0", got)
	}
}

// Dirty rows ping-pong between two buffers instead of allocating every update.
func TestUpdateReusesRowBuffers(t *testing.T) {
	s := newTestSurface(t, 20, 2)
	rs := s.NewRenderState()
	rs.Update()
	first := &rs.rows[0][0]
	s.Inject([]byte("x"))
	rs.Update()
	second := &rs.rows[0][0]
	if first == second {
		t.Fatal("dirty row reused the published buffer")
	}
	s.Inject([]byte("y"))
	rs.Update()
	third := &rs.rows[0][0]
	if third != first {
		t.Fatal("row buffers are not ping-ponging")
	}
}
func TestRenderStateVirtualPlacementsRefreshOnChange(t *testing.T) {
	s := newTestSurface(t, 8, 4)
	s.Inject([]byte("\x1b_Ga=p,U=1,i=1,p=1\x1b\\"))
	rs := s.NewRenderState()
	rs.Update()
	if got := len(rs.VirtualPlacements()); got != 1 {
		t.Fatalf("placements=%d want 1", got)
	}
	s.Inject([]byte("\x1b_Ga=d,d=i,i=1,p=1\x1b\\"))
	rs.Update()
	if got := len(rs.VirtualPlacements()); got != 0 {
		t.Fatalf("placements after delete=%d want 0", got)
	}
}
