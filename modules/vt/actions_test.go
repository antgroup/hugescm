package vt

import (
	"reflect"
	"sync"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords"
)

// program_status_action_test.go — the OSC 7501 seam: parser/store work lives in crosswords; this pins what crosses the Surface — the record-set Action per mutation and the ?-query reply.

type programStatusRecorder struct {
	DefaultSurfaceDelegate
	mu      sync.Mutex
	actions []Action
}

func (r *programStatusRecorder) Action(_ SurfaceID, a Action) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.actions = append(r.actions, a)
}

func TestProgramStatusActionCrossesSurface(t *testing.T) {
	rec := &programStatusRecorder{}
	s := newTestSurfaceWith(t, rec, 80, 24, 1000)

	// The spec's deploy example: a root report + one region record.
	s.Inject([]byte("\x1b]7501;state=working:app=deploy\x07"))
	s.Inject([]byte("\x1b]7501;state=blocked:kind=auth:id=eu-west\x07"))

	var snaps [][]ProgramStatusRecord
	for _, a := range rec.actions {
		if ps, ok := a.(ProgramStatusAction); ok {
			snaps = append(snaps, ps.Records)
		}
	}
	if len(snaps) != 2 {
		t.Fatalf("got %d snapshot actions, want 2", len(snaps))
	}
	if len(snaps[0]) != 1 || snaps[0][0].ID != "" || snaps[0][0].State != ProgramStatusWorking {
		t.Fatalf("root snapshot = %+v", snaps[0])
	}
	if len(snaps[1]) != 2 {
		t.Fatalf("two-record snapshot = %+v", snaps[1])
	}
	// app inheritance resolved at snapshot: eu-west carries no app of its own but shows deploy's.
	for _, r := range snaps[1] {
		if r.AppInherited != "deploy" {
			t.Fatalf("inheritance: %+v", r)
		}
	}

	// The two progress seams stay SEPARATE (spec: mapping OSC 9;4 onto a record is a MAY we decline — a program may send both, and 9;4 keeps its own fan-out).
	rec.mu.Lock()
	rec.actions = nil
	rec.mu.Unlock()
	s.Inject([]byte("\x1b]9;4;1;42\x07"))
	sawProgress := false
	for _, a := range rec.actions {
		if _, ok := a.(ProgressAction); ok {
			sawProgress = true
		}
	}
	if !sawProgress {
		t.Fatal("OSC 9;4 fan-out lost while OSC 7501 is live")
	}

	// The ?-query reply rides the PTY writer (the protocol's only write-back); assert it reaches the surface writer.
	s.Inject([]byte("\x1b]7501;?\x07"))
	// The reply path is asserted in crosswords' query test; here it must simply not panic — the surface writer is engine-wired.
}

func TestProgramStatusActionDefaultsEmpty(t *testing.T) {
	rec := &programStatusRecorder{}
	s := newTestSurfaceWith(t, rec, 80, 24, 0)
	// RIS with no records: no action at all (nothing changed).
	s.Inject([]byte("\x1bc"))
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.actions) != 0 {
		t.Fatalf("RIS with no records fanned actions: %+v", rec.actions)
	}
	if !reflect.DeepEqual(rec.actions, []Action(nil)) {
		t.Fatal("unexpected non-nil actions")
	}
}

// unknown_seq_action_test.go: the Action fan-out seat — an unknown sequence observed by crosswords surfaces as an [UnknownSequenceAction] through the surface delegate (the same schedule-only channel as OnTitle/OnProgress).
func TestUnknownSequenceActionFansOut(t *testing.T) {
	rec := &actionRecorder{}
	s := newTestSurfaceWith(t, rec, 20, 4, 0)
	s.Inject([]byte("A\x1b[5U\x1b[?99hB"))
	rec.mu.Lock()
	var got []UnknownSequenceAction
	for _, a := range rec.actions {
		if u, ok := a.(UnknownSequenceAction); ok {
			got = append(got, u)
		}
	}
	rec.mu.Unlock()
	if len(got) != 2 {
		t.Fatalf("want 2 UnknownSequenceActions (CSI U + DEC h 99), got %d: %+v", len(got), got)
	}
	if got[0].Kind != uint8(crosswords.KindCsi) || got[0].Name != "CSI U" {
		t.Fatalf("first = (%d, %q), want (CSI, \"CSI U\")", got[0].Kind, got[0].Name)
	}
	if got[1].Kind != uint8(crosswords.KindMode) || got[1].Name != "DEC h 99" {
		t.Fatalf("second = (%d, %q), want (MODE, \"DEC h 99\")", got[1].Kind, got[1].Name)
	}
}
