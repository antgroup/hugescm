package vt

import (
	"sync"
	"testing"
)

type shellStatusRecorder struct {
	mu      sync.Mutex
	actions []ShellStatusAction
}

func (r *shellStatusRecorder) Wakeup(SurfaceID)                                {}
func (r *shellStatusRecorder) ClipboardWrite(SurfaceID, ClipboardKind, string) {}
func (r *shellStatusRecorder) CloseSurface(SurfaceID)                          {}
func (r *shellStatusRecorder) Output(SurfaceID, []byte)                        {}
func (r *shellStatusRecorder) Action(_ SurfaceID, a Action) {
	if st, ok := a.(ShellStatusAction); ok {
		r.mu.Lock()
		r.actions = append(r.actions, st)
		r.mu.Unlock()
	}
}

func TestSurfaceShellStatusActionAndAccessor(t *testing.T) {
	r := &shellStatusRecorder{}
	e := NewEngine(r)
	s, err := e.CreateSurface(&SurfaceDesc{Cols: 20, Rows: 4, Scrollback: 0})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	s.Inject([]byte("\x1b]133;C\x07\x1b]133;D;3\x07"))
	got := s.ShellStatus()
	if got.Phase != ShellIdle || !got.HasExitCode || got.ExitCode != 3 {
		t.Fatalf("ShellStatus = %+v, want idle/3", got)
	}
	r.mu.Lock()
	n := len(r.actions)
	r.mu.Unlock()
	if n < 2 {
		t.Fatalf("ShellStatusAction count = %d, want running + idle", n)
	}
	if last := r.actions[n-1].Status; last.Phase != ShellIdle || last.ExitCode != 3 {
		t.Fatalf("last action = %+v", last)
	}
}

func TestSurfaceShellStatusRestoresFromBinarySnapshot(t *testing.T) {
	r := &shellStatusRecorder{}
	e := NewEngine(r)
	src, err := e.CreateSurface(&SurfaceDesc{Cols: 20, Rows: 4, Scrollback: 0})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	src.Inject([]byte("\x1b]133;C\x07\x1b]133;D;5\x07"))
	want := src.ShellStatus()
	if want.Phase != ShellIdle || !want.HasExitCode || want.ExitCode != 5 {
		t.Fatalf("source ShellStatus = %+v, want idle/5", want)
	}
	blob, ok := src.StateSnapshotBinary()
	if !ok {
		t.Fatal("StateSnapshotBinary refused")
	}
	split, prefixLen, ok := src.StateSnapshotBinarySplit()
	if !ok || prefixLen <= 0 || prefixLen > len(split) {
		t.Fatalf("StateSnapshotBinarySplit = len %d prefix %d ok %v", len(split), prefixLen, ok)
	}
	for _, tc := range []struct {
		name  string
		apply func(*Surface) error
	}{
		{"full", func(s *Surface) error { return s.ApplyStateBinary(blob) }},
		{"screen", func(s *Surface) error { return s.ApplyStateBinaryScreen(blob) }},
		{"prefix", func(s *Surface) error { return s.ApplyStateBinaryScreenPrefix(split[:prefixLen]) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dst, err := e.CreateSurface(&SurfaceDesc{Cols: 20, Rows: 4, Scrollback: 0})
			if err != nil {
				t.Fatalf("CreateSurface: %v", err)
			}
			if err := tc.apply(dst); err != nil {
				t.Fatalf("apply: %v", err)
			}
			if got := dst.ShellStatus(); got != want {
				t.Fatalf("restored ShellStatus = %+v, want %+v", got, want)
			}
		})
	}
}
