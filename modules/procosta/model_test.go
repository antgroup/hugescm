package procosta

import (
	"os"
	"testing"
)

// TestDrainReadsToEOFWithoutSink pins the model-owned lane: the redundant stream is consumed, not parsed.
func TestDrainReadsToEOFWithoutSink(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	if _, err := w.WriteString("hello"); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	done := make(chan struct{})
	Drain(&Session{ptmx: r}, done)
	select {
	case <-done:
	default:
		t.Fatal("Drain returned without closing done")
	}
}
