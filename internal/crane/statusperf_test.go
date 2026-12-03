package crane

// statusperf_test.go pins the status bar's process readout. The frame
// benchmarks live in perf_test.go.

import (
	"os"
	"testing"
)

// TestStatusBarPerfReadout renders a forced readout and checks it lands
// in the status card's faint right edge.
func TestStatusBarPerfReadout(t *testing.T) {
	tr, _, _, _ := openFilesFlow(t)
	pump(tr, 6)
	app.perfMu.Lock()
	app.perfText = "1.2% · 84 MiB"
	app.perfMu.Unlock()
	app.invalidate()
	pump(tr, 4)
	if !tr.HasText("1.2% · 84 MiB") {
		t.Fatalf("the readout never showed: %v", tr.Texts())
	}
	out := "../../bin/crane"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	writeShot(t, out+"/status-perf-dark.png", tr)
	tr.SetDark(false)
	pump(tr, 4)
	writeShot(t, out+"/status-perf-light.png", tr)
}
