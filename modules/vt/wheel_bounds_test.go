package vt

import (
	"math"
	"testing"
)

func TestWheelDeltaOverflowIsBounded(t *testing.T) {
	d := &captureDelegate{}
	s := newTestSurfaceWith(t, d, 40, 5, 1000)
	s.Inject([]byte("\x1b[?1000h\x1b[?1006h"))
	for _, delta := range []int32{math.MinInt32, math.MaxInt32, -1 << 20, 1 << 20} {
		d.out.Reset()
		if !s.ScrollWheel(delta, 5, 1, 0) {
			t.Fatalf("wheel delta %d was not consumed in mouse mode", delta)
		}
		if n := d.out.Len(); n == 0 || n > maxWheelBurst*21 {
			t.Fatalf("wheel delta %d produced %d bytes, want 1..%d", delta, n, maxWheelBurst*21)
		}
		d.out.Reset()
		if !s.ScrollWheelH(delta, 5, 1, 0) {
			t.Fatalf("horizontal wheel delta %d was not consumed in mouse mode", delta)
		}
		if n := d.out.Len(); n == 0 || n > maxWheelBurst*21 {
			t.Fatalf("horizontal wheel delta %d produced %d bytes, want 1..%d", delta, n, maxWheelBurst*21)
		}
	}

	// Alternate-scroll arrow fan uses the same bound.
	d2 := &captureDelegate{}
	s2 := newTestSurfaceWith(t, d2, 40, 5, 100)
	s2.Inject([]byte("\x1b[?1049h\x1b[?1007h"))
	if !s2.ScrollWheel(math.MinInt32, 5, 1, 0) {
		t.Fatal("alt-scroll wheel was not consumed")
	}
	if n := d2.out.Len(); n == 0 || n > maxWheelBurst*3 {
		t.Fatalf("alt-scroll arrow burst = %d bytes, want 1..%d", n, maxWheelBurst*3)
	}
}
