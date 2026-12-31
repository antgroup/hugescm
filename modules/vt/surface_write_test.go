package vt

import "testing"

// TestEmptyWriteKeepsViewportAndSelection pins Write's empty-input no-op: a zero-byte write must not snap the viewport or drop the selection.
func TestEmptyWriteKeepsViewportAndSelection(t *testing.T) {
	s := newTestSurface(t, 20, 3)
	fillScrollback(t, s, 20)
	s.Scroll(5)
	s.SelectionBegin(0, 0, SelectionSimple, SideLeft)
	s.SelectionUpdate(1, 4, SideRight)
	before := s.SelectionText()
	if before == "" {
		t.Fatal("setup: empty selection")
	}
	s.Write(nil)
	s.Write([]byte{})
	if off, _, _ := s.ViewportScroll(); off != 5 {
		t.Fatalf("empty Write snapped viewport to %d, want 5", off)
	}
	if got := s.SelectionText(); got != before {
		t.Fatalf("empty Write changed selection: %q -> %q", before, got)
	}
}
