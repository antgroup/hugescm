package sysmon

import (
	"runtime"
	"testing"
	"time"
)

func TestFormat(t *testing.T) {
	cases := []struct {
		cpu  float64
		rss  uint64
		want string
	}{
		{-1, 84 << 20, "-- · 84 MiB"},
		{1.24, 84 << 20, "1.2% · 84 MiB"},
		{12.0, 0, "12.0% · 0 MiB"},
		{3.5, 2 << 30, "3.5% · 2.0 GiB"},
		{0, 1536 << 20, "0.0% · 1.5 GiB"},
	}
	for _, c := range cases {
		if got := Format(c.cpu, c.rss); got != c.want {
			t.Errorf("Format(%v, %d) = %q, want %q", c.cpu, c.rss, got, c.want)
		}
	}
}

// TestReadSamplesThisProcess checks the platform read on the platforms
// that have one.
func TestReadSamplesThisProcess(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("no process reading on this platform")
	}
	a, ok := Read()
	if !ok {
		t.Fatal("Read failed on a supported platform")
	}
	if a.RSS == 0 {
		t.Errorf("RSS reads zero")
	}
	// Burn a moment of CPU and see the cumulative time advance.
	deadline := time.Now().Add(50 * time.Millisecond)
	x := 0
	for time.Now().Before(deadline) {
		x++
	}
	_ = x
	b, ok := Read()
	if !ok || b.CPUTime < a.CPUTime {
		t.Errorf("CPU time went backwards: %v then %v", a.CPUTime, b.CPUTime)
	}
}
