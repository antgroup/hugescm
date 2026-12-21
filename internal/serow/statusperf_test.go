package serow

// statusperf_test.go pins the status bar's process readout. The frame
// benchmarks live in perf_test.go.

import (
	"os"
	"testing"
)

// TestStatusBarPerfHiddenWhenOff pins the process_readout gate: the readout is
// chrome, so off hides it without touching the sampler's value.
func TestStatusBarPerfHiddenWhenOff(t *testing.T) {
	tr, _, _, _ := openFilesFlow(t)
	pump(tr, 6)
	app.perfMu.Lock()
	app.perfText = "1.2% · 84 MiB"
	app.invalidate()
	app.perfMu.Unlock()
	app.mu.Lock()
	app.processReadout = false
	app.mu.Unlock()
	app.invalidate()
	pump(tr, 4)
	if tr.HasText("1.2% · 84 MiB") {
		t.Fatalf("the hidden readout still painted: %v", tr.Texts())
	}
	app.mu.Lock()
	app.processReadout = true
	app.mu.Unlock()
	app.invalidate()
	pump(tr, 4)
	if !tr.HasText("1.2% · 84 MiB") {
		t.Fatalf("the enabled readout never showed: %v", tr.Texts())
	}
}

// TestStatusBarPerfReadout renders a forced readout and checks it lands
// in the status card's faint right edge.
func TestStatusBarPerfReadout(t *testing.T) {
	tr, _, _, _ := openFilesFlow(t)
	pump(tr, 6)
	app.perfMu.Lock()
	app.perfText = "1.2% · 84 MiB"
	app.invalidate()
	app.perfMu.Unlock()
	app.invalidate()
	pump(tr, 4)
	if !tr.HasText("1.2% · 84 MiB") {
		t.Fatalf("the readout never showed: %v", tr.Texts())
	}
	out := "../../bin/serow"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	writeShot(t, out+"/status-perf-dark.png", tr)
	tr.SetDark(false)
	pump(tr, 4)
	writeShot(t, out+"/status-perf-light.png", tr)
}

// TestStatusBarPerfDoesNotRebuild pins the readout as signal-bound: a new
// sample repaints the text alone, so an open diagnostics map is not remounted
// every sampler tick.
func TestStatusBarPerfDoesNotRebuild(t *testing.T) {
	tr, _, _, _ := openFilesFlow(t)
	pump(tr, 6)
	app.perfMu.Lock()
	app.perfText = "3.4% · 128 MiB"
	app.perfMu.Unlock()
	app.rebuildDirty.Store(false)
	app.publishPerf()
	if app.rebuildDirty.Load() {
		t.Fatal("a perf sample asked for a page rebuild")
	}
	tr.Frame()
	if !tr.HasText("3.4% · 128 MiB") {
		t.Fatalf("the signal-bound readout never showed: %v", tr.Texts())
	}
}
