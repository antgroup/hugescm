package vt

import "testing"

// TestSurfaceWindowVisibilityActions pins XTWINOPS 1t/2t crossing the Surface as actions; private forms stay silent.
func TestSurfaceWindowVisibilityActions(t *testing.T) {
	rec := &actionRecorder{}
	s := newTestSurfaceWith(t, rec, 80, 24, 1000)

	s.Inject([]byte("\x1b[2t\x1b[1t\x1b[?2t"))

	var got []WindowVisibilityAction
	for _, a := range rec.actions {
		if v, ok := a.(WindowVisibilityAction); ok {
			got = append(got, v)
		}
	}
	want := []WindowVisibilityAction{{Visible: false}, {Visible: true}}
	if len(got) != len(want) {
		t.Fatalf("WindowVisibilityActions = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("action[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}
