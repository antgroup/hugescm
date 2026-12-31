package vt

import (
	"errors"
	"sync"
	"testing"
)

// lock_hook_test.go — the SEROW_VT_LOCK_DEBUG re-entrancy witness: delegate callbacks
// fire under Surface.mu, so a callback touching a Surface method deadlocks on the
// non-reentrant mutex; the hook converts that hang into a loud log + bail before Lock.

// reentProbeDelegate hands the Surface to the test and re-enters it from Action.
type reentProbeDelegate struct {
	DefaultSurfaceDelegate
	mu      sync.Mutex
	surface *Surface
	enter   func(s *Surface)
}

func (d *reentProbeDelegate) Action(_ SurfaceID, a Action) {
	d.mu.Lock()
	s, fn := d.surface, d.enter
	d.mu.Unlock()
	if s != nil && fn != nil {
		fn(s)
	}
}

// setLockDebug flips the package gate; package tests run sequentially, so no sync needed.
func setLockDebug(t *testing.T, on bool) {
	t.Helper()
	saved := lockDebugEnabled
	lockDebugEnabled = on
	t.Cleanup(func() { lockDebugEnabled = saved })
}

// newReentSurface builds a Surface whose delegate re-enters `enter` on the first Action.
func newReentSurface(t *testing.T, enter func(s *Surface)) (*Surface, *reentProbeDelegate) {
	t.Helper()
	delegate := &reentProbeDelegate{enter: enter}
	s := newTestSurfaceWith(t, delegate, 80, 24, 100)
	delegate.mu.Lock()
	delegate.surface = s
	delegate.mu.Unlock()
	return s, delegate
}

// TestLockHookCatchesDelegateReentrancy: a delegate Action (fired under Surface.mu by
// the advance path) calling Dims must hit the detection and bail with zero values
// instead of deadlocking at Lock.
func TestLockHookCatchesDelegateReentrancy(t *testing.T) {
	setLockDebug(t, true)
	var gotCols, gotRows int
	s, _ := newReentSurface(t, func(s *Surface) {
		gotCols, gotRows = s.Dims()
	})

	s.Inject([]byte("\x1b]2;hook\x07")) // OSC 2 title → OnTitle → Action under the lock

	if n := s.reent.hits.Load(); n != 1 {
		t.Fatalf("detections = %d, want 1", n)
	}
	if gotCols != 0 || gotRows != 0 {
		t.Fatalf("re-entrant Dims = (%d,%d), want the (0,0) bail", gotCols, gotRows)
	}
	// The surface is healthy after the bail: a clean call sees real dims.
	if cols, rows := s.Dims(); cols != 80 || rows != 24 {
		t.Fatalf("post-inject Dims = (%d,%d), want (80,24)", cols, rows)
	}
}

// TestLockHookDetectsInjectFromCallback covers the Inject entry the same way.
func TestLockHookDetectsInjectFromCallback(t *testing.T) {
	setLockDebug(t, true)
	var injected bool
	s, _ := newReentSurface(t, func(s *Surface) {
		injected = false
		s.Inject([]byte("x")) // detected → bail before Lock; a miss here would hang
		injected = true
	})

	s.Inject([]byte("\x1b]2;hook\x07"))

	if n := s.reent.hits.Load(); n != 1 {
		t.Fatalf("detections = %d, want 1", n)
	}
	if !injected {
		t.Fatal("callback did not return after the detected re-entrant Inject")
	}
}

// TestLockHookInertWhenOff: with the gate off the witness records nothing and detect
// stays false — the control case, exercised via detect directly (a real re-entrant
// call would deadlock exactly as before, which the gate-off contract preserves).
func TestLockHookInertWhenOff(t *testing.T) {
	setLockDebug(t, false)
	var detected bool
	s, _ := newReentSurface(t, func(s *Surface) {
		detected = s.reent.detect("Dims")
	})

	s.Inject([]byte("\x1b]2;hook\x07"))

	if detected {
		t.Fatal("detect fired with the gate off")
	}
	if n := s.reent.hits.Load(); n != 0 {
		t.Fatalf("detections = %d with the gate off, want 0", n)
	}
	if s.reent.holder.Load() != 0 {
		t.Fatal("holder recorded with the gate off")
	}
}

// TestLockHookHolderIsGoroutineScoped: detection keys on the goroutine identity, so
// another goroutine contending normally is not flagged, and release disarms the witness.
func TestLockHookHolderIsGoroutineScoped(t *testing.T) {
	setLockDebug(t, true)
	var w reentWatch
	release := w.hold()

	other := make(chan bool)
	go func() { other <- w.detect("FromOtherGoroutine") }()
	if <-other {
		t.Fatal("detect fired for a goroutine that does not hold the lock")
	}
	if !w.detect("FromHolder") {
		t.Fatal("detect missed the holder goroutine")
	}
	if n := w.hits.Load(); n != 1 {
		t.Fatalf("detections = %d, want 1", n)
	}
	release()
	if w.detect("AfterRelease") {
		t.Fatal("detect fired after release")
	}
	if w.holder.Load() != 0 {
		t.Fatal("holder not cleared by release")
	}
}

func TestLockHookCatchesReadOnlyAndInputEntries(t *testing.T) {
	setLockDebug(t, true)
	var sel string
	var hist int
	var mouse bool
	var returned bool
	s, _ := newReentSurface(t, func(s *Surface) {
		sel = s.SelectionText()
		hist = s.HistorySize()
		mouse = s.MouseButton(0, 0, 0, true, 0)
		s.Write([]byte("x"))
		returned = true
	})

	s.Inject([]byte("\x1b]2;hook\x07"))

	if !returned {
		t.Fatal("re-entrant entries deadlocked")
	}
	if sel != "" || hist != 0 || mouse {
		t.Fatalf("bail values = sel %q hist %d mouse %v, want zero values", sel, hist, mouse)
	}
	if n := s.reent.hits.Load(); n != 4 {
		t.Fatalf("detections = %d, want 4", n)
	}
}

func TestSurfaceMutexTracksHolderOnNonAdvanceLock(t *testing.T) {
	setLockDebug(t, true)
	s, _ := newReentSurface(t, nil)
	s.mu.Lock()
	if got := s.reent.holder.Load(); got == 0 {
		t.Fatal("non-advance lock did not record holder")
	}
	if !s.reent.detect("Resize") {
		t.Fatal("holder witness missed re-entrant call under non-advance lock")
	}
	s.mu.Unlock()
	if got := s.reent.holder.Load(); got != 0 {
		t.Fatalf("holder not cleared after unlock: %d", got)
	}
	s.Resize(90, 30, 0, 0)
	if got := s.reent.holder.Load(); got != 0 {
		t.Fatalf("Resize left holder set: %d", got)
	}
}

func TestLockHookReentrantLockDoesNotDeadlock(t *testing.T) {
	setLockDebug(t, true)
	var w reentWatch
	m := surfaceMutex{watch: &w}
	m.Lock()
	if !w.detect("outer") {
		t.Fatal("outer lock not marked")
	}
	m.Lock() // re-entrant unguarded acquisition must return, not hang
	if n := w.hits.Load(); n != 2 {
		t.Fatalf("hits=%d, want 2", n)
	}
	m.Unlock()
	if w.holder.Load() == 0 {
		t.Fatal("inner unlock released outer hold")
	}
	m.Unlock()
	if w.holder.Load() != 0 {
		t.Fatal("outer unlock left holder")
	}
}

func TestLockHookReentrantApplyStateBinaryReturnsError(t *testing.T) {
	setLockDebug(t, true)
	var err error
	ran := false
	s, _ := newReentSurface(t, func(s *Surface) {
		err = s.ApplyStateBinary([]byte("KSS1"))
		ran = true
	})
	s.Inject([]byte("\x1b]2;hook\x07"))
	if !ran {
		t.Fatal("re-entrant ApplyStateBinary deadlocked")
	}
	if !errors.Is(err, ErrReentrantSurfaceCall) {
		t.Fatalf("ApplyStateBinary err=%v, want ErrReentrantSurfaceCall", err)
	}
	if n := s.reent.hits.Load(); n != 1 {
		t.Fatalf("detections = %d, want 1", n)
	}
}

func TestLockHookCatchesNewlyGuardedEntries(t *testing.T) {
	setLockDebug(t, true)
	returned := false
	s, _ := newReentSurface(t, func(s *Surface) {
		s.Scroll(1)
		s.DragLeave()
		s.NotificationClosed("n")
		s.SetColorScheme(true)
		s.FlushSync()
		returned = true
	})
	s.Inject([]byte("\x1b]2;hook\x07"))
	if !returned {
		t.Fatal("re-entrant entries deadlocked")
	}
	if n := s.reent.hits.Load(); n != 5 {
		t.Fatalf("detections = %d, want 5", n)
	}
}
