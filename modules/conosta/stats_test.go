package conosta

import "testing"

// TestStatsByteAccounting pins shell/emitted/pre-spawn counters.
func TestStatsByteAccounting(t *testing.T) {
	out := make(chan []byte, 1)
	s := newOutputSink(out, make(chan struct{}), false)
	if err := s.writeOut([]byte("boot")); err != nil {
		t.Fatal(err)
	}
	s.flush()
	<-out
	st := s.stats.snapshot()
	if st.ShellBytes != 4 || st.PreSpawn != 4 || st.EmittedBytes != 4 {
		t.Fatalf("stats = %+v", st)
	}
}
