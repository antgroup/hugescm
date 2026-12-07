package crane

// doctorload.go owns the doctor sweep's data path: the read-only health
// run and the view's lazy once-guard. The faces live in
// internal/crane/ui/doctor; the app keeps the backend calls.

// loadDoctor runs the read-only health sweep and stores the report.
func (t *workspaceTab) loadDoctor() {
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	b := t.backend
	if b == nil || t.doctorBusy {
		t.mu.Unlock()
		return
	}
	t.doctorBusy = true
	t.mu.Unlock()
	t.invalidate()

	ctx, cancel := t.netCtx()
	rep, err := b.Doctor(ctx)
	cancel()
	t.mu.Lock()
	t.doctorBusy = false
	if err == nil {
		t.doctorReport, t.doctorLoaded, t.doctorFailed = rep, true, false
	} else {
		t.doctorFailed = true
	}
	t.mu.Unlock()
	if err != nil {
		t.repoErr("doctor", err)
	}
	t.invalidate()
}

// doctorStart flips the view's lazy once-guard; true means run.
func (t *workspaceTab) doctorStart() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.doctorRun || t.backend == nil {
		return false
	}
	t.doctorRun = true
	return true
}
