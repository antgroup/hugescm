package vt

import "testing"

func TestSurfaceResizeWindowActions(t *testing.T) {
	rec := &actionRecorder{}
	s := newTestSurfaceWith(t, rec, 80, 24, 1000)

	s.Inject([]byte("\x1b[?40h\x1b[?3h"))
	s.Inject([]byte("\x1b[?3l"))
	s.Inject([]byte("\x1b[8;30;100t"))
	s.Inject([]byte("\x1b[?40h\x1b[?3h\x1bc"))

	want := []ResizeWindowAction{
		{Rows: 0, Columns: 132},
		{Rows: 0, Columns: 80},
		{Rows: 30, Columns: 100},
		{Rows: 0, Columns: 132},
		{Rows: 0, Columns: 80},
	}
	var got []ResizeWindowAction
	for _, a := range rec.actions {
		if r, ok := a.(ResizeWindowAction); ok {
			got = append(got, r)
		}
	}
	if len(got) != len(want) {
		t.Fatalf("ResizeWindowActions = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("action[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}
