package vt

import (
	"fmt"
	"strings"
	"testing"
)

// TestSurfaceResizeColoredEraseShrinkGrow pins the EL-bg shrink fast path and fill tail growth.
func TestSurfaceResizeColoredEraseShrinkGrow(t *testing.T) {
	s := newTestSurfaceWith(t, nil, 20, 4, 1000)
	var b strings.Builder
	for i := range 60 {
		fmt.Fprintf(&b, "\x1b[44mline %02d\x1b[K\x1b[0m\r\n", i)
	}
	s.Inject([]byte(b.String()))
	g := s.term.Grid()
	before := g.TotalLines()
	s.Resize(19, 4, 0, 0)
	if got := g.TotalLines(); got != before {
		t.Fatalf("shrink grew total lines %d -> %d", before, got)
	}
	if got := g.Row(0).At(18); !got.IsBGOnly() {
		t.Fatalf("after shrink col 18 = %+v, want bg fill", got)
	}
	s.Resize(20, 4, 0, 0)
	if got := g.TotalLines(); got != before {
		t.Fatalf("grow changed total lines %d -> %d", before, got)
	}
	if got := g.Row(0).At(19); !got.IsBGOnly() {
		t.Fatalf("after grow col 19 = %+v, want extended bg fill", got)
	}
}
