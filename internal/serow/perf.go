package serow

// perf.go samples the process once a tick for the status bar's readout.

import (
	"time"

	"github.com/antgroup/hugescm/internal/serow/sysmon"
)

// perfEnabled keeps the sampler out of tests; the app samples.
var perfEnabled = true

// perfTick is the sampler's period.
const perfTick = 10 * time.Second

// processReadoutOn reports whether the status bar's readout is wanted. The
// setting is UI-thread state but the sampler goroutine reads it too.
func (a *App) processReadoutOn() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.processReadout
}

// perfSample reads the process and publishes the formatted readout.
// The first sample has no CPU baseline and shows "--".
func (a *App) perfSample() {
	if !a.processReadoutOn() {
		return
	}
	st, ok := sysmon.Read()
	if !ok {
		return
	}
	a.perfMu.Lock()
	now := time.Now()
	pct := -1.0
	if a.perfHave && !a.perfAt.IsZero() {
		cpu := st.CPUTime - a.perfLast.CPUTime
		if wall := now.Sub(a.perfAt); wall > 0 && cpu >= 0 {
			pct = 100 * cpu.Seconds() / wall.Seconds()
		}
	}
	a.perfLast, a.perfAt, a.perfHave = st, now, true
	a.perfText = sysmon.Format(pct, st.RSS)
	a.perfMu.Unlock()
	// The readout is signal-bound now: wake every frame to publish it, and
	// leave the pages standing.
	for _, w := range a.hostWindows() {
		w.wake()
	}
}

// publishPerf carries the sampler's readout into the status bar's signal
// once a frame. Equal strings wake nothing, so the page only repaints
// when the figure actually moved.
func (a *App) publishPerf() {
	if a.perfOut == nil {
		return
	}
	a.perfMu.Lock()
	text := a.perfText
	a.perfMu.Unlock()
	a.perfOut.Set(text)
}

// perfStart begins the shared sampler once for the process.
func (a *App) perfStart() {
	if !perfEnabled {
		return
	}
	a.perfOnce.Do(func() {
		go func() {
			a.perfSample()
			tick := time.NewTicker(perfTick)
			defer tick.Stop()
			for range tick.C {
				a.perfSample()
			}
		}()
	})
}
