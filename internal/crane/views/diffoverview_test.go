package views

// diffoverview_test.go covers the overview's projection arithmetic.

import (
	"math"
	"testing"
)

// TestOverviewSpanGeometry pins the band a change gets in the track: it
// stays inside the track, is at least four DIPs so a one-line change
// still reads, and keeps the order of the changes it maps.
func TestOverviewSpanGeometry(t *testing.T) {
	o := diffOverview{}
	const height float32 = 300
	const content float64 = 2400
	// Ordered, non-overlapping changes; each must sit above the next.
	changes := [][2]float64{
		{0, 40},      // the first lines
		{500, 540},   // the middle
		{1200, 1201}, // a single line
		{2360, 2400}, // the last lines, at the track's foot
	}
	lastTop := float32(-1)
	for _, c := range changes {
		s := o.span(c[0], c[1], height, content)
		if s.top < 0 || s.bottom > height || s.bottom <= s.top {
			t.Errorf("change %v maps outside the track: %+v", c, s)
		}
		if h := s.bottom - s.top; h < 4 {
			t.Errorf("change %v reads %.1f DIPs high, want at least 4", c, h)
		}
		if s.top < lastTop {
			t.Errorf("change %v maps above the change before it: %.1f < %.1f", c, s.top, lastTop)
		}
		lastTop = s.top
	}
	// A change at the very top starts at the top; one at the very foot
	// ends at the foot.
	if s := o.span(0, 20, height, content); s.top != 0 {
		t.Errorf("the first change starts at %.1f, want 0", s.top)
	}
	if s := o.span(content-20, content, height, content); s.bottom != height {
		t.Errorf("the last change ends at %.1f, want %.1f", s.bottom, height)
	}
	// A change taller than the track fills most of it, still inside.
	if s := o.span(100, 2300, height, content); s.top < 0 || s.bottom > height || s.bottom-s.top < 200 {
		t.Errorf("a change taller than the track maps to %+v, want a clamp inside it", s)
	}
}

// TestOverviewSpanScalesWithContent pins the relative positions: the
// middle of the file maps to the middle of the track.
func TestOverviewSpanScalesWithContent(t *testing.T) {
	o := diffOverview{}
	s := o.span(1200, 1240, 300, 2400)
	if mid := (s.top + s.bottom) / 2; math.Abs(float64(mid-150)) > 6 {
		t.Errorf("a middle change sits at %.1f, want about 150", mid)
	}
}
