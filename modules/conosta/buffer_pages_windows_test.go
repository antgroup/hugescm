//go:build windows

package conosta

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/console"
)

// TestScreenBufferIdentity pins per-handle page, extent, and mode routing for API buffers.
func TestScreenBufferIdentity(t *testing.T) {
	s := newConsoleState()
	s.outputID = 0x10
	s.addBuffer(0x20, console.Page(2), COORD{X: 6, Y: 8})
	s.addBuffer(0x21, console.Page(3), COORD{})
	s.setOutputModeFor(0x20, 0x4)

	if got := s.pageFor(0x20); got != console.Page(2) {
		t.Fatalf("pageFor(0x20) = %d, want 2", got)
	}
	if got := s.pageFor(0x21); got != console.Page(3) {
		t.Fatalf("pageFor(0x21) = %d, want 3", got)
	}
	if got := s.pageFor(0x99); got != console.PageMain {
		t.Fatalf("unknown handle page = %d, want main", got)
	}
	if got := s.pageFor(0); got != console.PageMain {
		t.Fatalf("zero handle page = %d, want main", got)
	}
	if got := s.sizeFor(0x20); got.X != 6 || got.Y != 8 {
		t.Fatalf("sizeFor(0x20) = %v, want 6x8", got)
	}
	if got := s.outputModeFor(0x20); got != 0x4 {
		t.Fatalf("outputModeFor(0x20) = %#x, want 0x4", got)
	}
	if got := s.kindFromObject(0x20); got != kindAlternateOutput {
		t.Fatalf("kindFromObject(0x20) = %d, want output", got)
	}
	if got := s.kindFromObject(0x99); got != kindUnknown {
		t.Fatalf("kindFromObject(unknown) = %d, want unknown", got)
	}
}
