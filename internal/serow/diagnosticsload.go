package serow

// diagnosticsload.go owns the diagnostics sweep's data path: the read-only health
// run and the view's lazy once-guard. The faces live in
// internal/serow/ui/diagnostics; the app keeps the backend calls.

// loadDiagnostics runs the read-only diagnostics sweep and stores the report.
func (t *workspaceTab) loadDiagnostics() {
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	b := t.backend
	if b == nil || t.diagnosticsBusy {
		t.mu.Unlock()
		return
	}
	t.diagnosticsBusy = true
	t.mu.Unlock()
	// The busy face follows the version, not a page rebuild.
	t.publishDiagnostics()

	ctx, cancel := t.netCtx()
	rep, err := b.Diagnostics(ctx)
	cancel()
	t.mu.Lock()
	t.diagnosticsBusy = false
	if err == nil {
		t.diagnosticsReport, t.diagnosticsLoaded, t.diagnosticsFailed = rep, true, false
	} else {
		t.diagnosticsFailed = true
	}
	t.mu.Unlock()
	if err != nil {
		t.repoErr("diagnostics", err)
	}
	// The landing repaints the band in place; the report is read under the
	// lock by the face that follows the version.
	t.publishDiagnostics()
}

// publishDiagnostics stamps the sweep's version on the frame: the band's
// DynamicOn re-runs and reads the landed report, so neither the busy flip
// nor the landing remakes the page.
func (t *workspaceTab) publishDiagnostics() {
	if t == nil || t.app == nil {
		return
	}
	t.app.postUI(func() {
		t.ensureHistorySignals()
		// A landing on the shown band parks for a frame before it repaints:
		// by then the frame has drawn any press that arrived with it, so
		// the Dynamic remount cannot take the action button hearing the
		// release. A background tab's band is not mounted; bump at once.
		if t != t.app.tab() {
			t.diagnosticsVer.Update(func(v int) int { return v + 1 })
			return
		}
		t.diagnosticsHeld, t.diagnosticsWait = true, false
	})
}

// diagnosticsStart flips the view's lazy once-guard; true means run.
func (t *workspaceTab) diagnosticsStart() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.diagnosticsRun || t.backend == nil {
		return false
	}
	t.diagnosticsRun = true
	return true
}
