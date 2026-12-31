package vt

import (
	"bytes"
	"sync"
	"testing"
)

func TestMouseMotionModifierSaturatesWithoutWrap(t *testing.T) {
	if got := xtermModifierBits(240, ModShift|ModAlt|ModCtrl); got != 268 {
		t.Fatalf("xtermModifierBits(240) = %d, want 268", got)
	}
	d := &captureDelegate{}
	s := newTestSurfaceWith(t, d, 40, 5, 1000)
	s.Inject([]byte("\x1b[?1003h\x1b[?1006h"))
	if !s.MouseMotion(1, 1, 240, ModAlt|ModCtrl) {
		t.Fatal("MouseMotion not consumed")
	}
	if got := d.out.String(); !bytes.Contains([]byte(got), []byte("\x1b[<255;2;2M")) {
		t.Fatalf("saturated motion report missing, got %q", got)
	}
}

// blockingMotionDelegate parks the first Output so a second motion can race the first before its cell is committed.
type blockingMotionDelegate struct {
	DefaultSurfaceDelegate
	entered chan struct{}
	release chan struct{}
	mu      sync.Mutex
	calls   int
}

func (d *blockingMotionDelegate) Output(SurfaceID, []byte) {
	d.mu.Lock()
	d.calls++
	n := d.calls
	d.mu.Unlock()
	if n == 1 {
		close(d.entered)
		<-d.release
	}
}

func (d *blockingMotionDelegate) count() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.calls
}

// TestMouseMotionDedupeIsAtomic pins the dedupe commit before the report write: a concurrent same-cell motion returning while the first is still in Output must dedupe instead of emitting a duplicate report.
func TestMouseMotionDedupeIsAtomic(t *testing.T) {
	d := &blockingMotionDelegate{entered: make(chan struct{}), release: make(chan struct{})}
	s := newTestSurfaceWith(t, d, 40, 5, 100)
	s.Inject([]byte("\x1b[?1003h\x1b[?1006h"))
	done := make(chan bool, 1)
	go func() { done <- s.MouseMotion(2, 2, 0, 0) }()
	<-d.entered
	if s.MouseMotion(2, 2, 0, 0) {
		t.Error("concurrent duplicate motion reported")
	}
	close(d.release)
	if !<-done {
		t.Error("first motion not reported")
	}
	if got := d.count(); got != 1 {
		t.Fatalf("output calls = %d, want 1", got)
	}
}
