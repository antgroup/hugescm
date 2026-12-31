package vt

import "testing"

func TestResetGenAdvancesOnRIS(t *testing.T) {
	s := newKeySurface(t, &outputTesterDelegate{})
	before := s.ResetGen()
	s.Inject([]byte("hello"))
	if got := s.ResetGen(); got != before {
		t.Fatalf("plain output moved reset gen: %d -> %d", before, got)
	}
	s.Inject([]byte("\x1bc"))
	if got := s.ResetGen(); got == before {
		t.Fatalf("RIS did not advance reset gen (%d)", got)
	}
}
