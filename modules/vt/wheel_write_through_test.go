package vt

// wheel_write_through_test.go — the program-consumed wheel lane writes through WITHOUT the local-input side effects: a mouse-report wheel or an alternate-screen arrow fan forwarded to the child must not snap the user's scrolled-back viewport to the live bottom (the snap is Write's local-input posture, not a forwarding one).

import (
	"bytes"
	"testing"
)

// captureDelegate records the child→host byte stream while delegating the rest to the default shell.
type captureDelegate struct {
	DefaultSurfaceDelegate
	out bytes.Buffer
}

func (d *captureDelegate) Output(id SurfaceID, p []byte) {
	d.out.Write(p)
}

func TestMouseModeWheelReportDoesNotSnapViewport(t *testing.T) {
	d := &captureDelegate{}
	s := newTestSurfaceWith(t, d, 40, 5, 1000)
	fillScrollback(t, s, 100)
	s.Scroll(20) // pin the viewport 20 rows into history
	if got := s.term.Grid().DisplayOffset(); got != 20 {
		t.Fatalf("pre-wheel offset = %d, want 20", got)
	}

	// Grab the mouse: mode 1000. The wheel now becomes a report to the child.
	s.Inject([]byte("\x1b[?1000h"))
	s.ScrollWheel(-2, 5, 1, 0) // wheel down ×2 → two button-65 reports

	if got := s.term.Grid().DisplayOffset(); got != 20 {
		t.Fatalf("mouse-mode wheel snapped the viewport to %d, want 20 (write-through keeps it pinned)", got)
	}
	if got := d.out.String(); bytes.Count([]byte(got), []byte("\x1b[<65;5;1M")) != 2 &&
		bytes.Count([]byte(got), []byte("\x1b[M")) != 2 && !bytes.Contains([]byte(got), []byte("\x1b[M")) {
		t.Fatalf("expected two wheel-down reports in the child stream, got %q", got)
	}
}

func TestAltScreenArrowWheelDoesNotTouchPrimaryOffset(t *testing.T) {
	d := &captureDelegate{}
	s := newTestSurfaceWith(t, d, 40, 5, 1000)
	fillScrollback(t, s, 100)
	s.Scroll(20)
	// Alt screen on + alternate scroll on (the ?1007 default) with cursor-key application mode off → CSI arrows.
	s.Inject([]byte("\x1b[?1049h"))
	s.Inject([]byte("\x1b[?1007h"))
	s.ScrollWheel(1, 5, 1, 0) // wheel up → one arrow-up fan

	// The alt grid has no history, so the meaningful assertion is the round trip: the wheel's arrow fan lands in the child stream and the PRIMARY viewport's 20-row pin survives the alt excursion untouched.
	if got := d.out.String(); !bytes.Contains([]byte(got), []byte("\x1b[A")) {
		t.Fatalf("expected the arrow-up fan in the child stream, got %q", got)
	}
	s.Inject([]byte("\x1b[?1049l"))
	if got := s.term.Grid().DisplayOffset(); got != 20 {
		t.Fatalf("alt excursion left the primary offset at %d, want 20", got)
	}
}

func TestShiftWheelReportsWithShiftBit(t *testing.T) {
	d := &captureDelegate{}
	s := newTestSurfaceWith(t, d, 40, 5, 1000)
	fillScrollback(t, s, 100)
	s.Scroll(20)
	s.Inject([]byte("\x1b[?1000h\x1b[?1006h"))
	// Ruling: a shift+wheel inside a mouse-reporting program is consumed as a report with the +4 shift bit — the LOCAL scrollback is reached by scrolling the viewport itself.
	if consumed := s.ScrollWheel(-3, 5, 1, ModShift); !consumed {
		t.Fatal("shift+wheel must be consumed as a report (modifier-blind)")
	}
	if got := s.term.Grid().DisplayOffset(); got != 20 {
		t.Fatalf("shift+wheel report moved the offset to %d, want 20", got)
	}
	if got := d.out.String(); !bytes.Contains([]byte(got), []byte("\x1b[<69;6;2M")) {
		t.Fatalf("expected an SGR wheel-down+shift report (+4 bit) in the child stream, got %q", got)
	}
}

func TestMouseMotionDoesNotSnapViewportAndCarriesShiftBit(t *testing.T) {
	d := &captureDelegate{}
	s := newTestSurfaceWith(t, d, 40, 5, 1000)
	fillScrollback(t, s, 100)
	s.Scroll(20)
	s.Inject([]byte("\x1b[?1003h\x1b[?1006h"))
	if !s.MouseMotion(5, 1, 0, ModEmpty) {
		t.Fatal("motion must report under 1003")
	}
	if got := s.term.Grid().DisplayOffset(); got != 20 {
		t.Fatalf("motion snapped viewport to %d, want 20 (write-through keeps it pinned)", got)
	}
	if got := d.out.String(); !bytes.Contains([]byte(got), []byte("\x1b[<32;6;2M")) {
		t.Fatalf("expected motion report in child stream, got %q", got)
	}

	d.out.Reset()
	s.Inject([]byte("\x1b[>1s"))
	if !s.MouseMotion(6, 1, 0, ModShift|ModCtrl) {
		t.Fatal("shift motion must report with XTSHIFTESCAPE")
	}
	if got := d.out.String(); !bytes.Contains([]byte(got), []byte("\x1b[<52;7;2M")) {
		t.Fatalf("expected motion+shift+ctrl report (32+4+16), got %q", got)
	}
}
