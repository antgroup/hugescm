package serow

// diagnostics_wire.go is the diagnostics view's only wiring point: it snapshots
// the tab's report and verbs into the package's Chrome/Host each frame
// and keeps the report, the loaders and the confirm flow in the app.

import (
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/ui/diagnostics"
)

// diagnosticsChrome builds the injected rendering for one diagnostics frame.
func (a *App) diagnosticsChrome(tk theme, sz metrics) diagnostics.Chrome {
	return diagnostics.Chrome{
		Theme:    tk,
		Metrics:  sz,
		MonoFont: diffFont,
		MapTheme: diagnosticsBubbleTheme,
	}
}

// diagnosticsHost snapshots one tab's diagnostics data and verbs for a frame.
func (a *App) diagnosticsHost(t *workspaceTab, tk theme, sz metrics) *diagnostics.Host {
	t.mu.Lock()
	rep := t.diagnosticsReport
	loaded, busy, failed := t.diagnosticsLoaded, t.diagnosticsBusy, t.diagnosticsFailed
	acting := t.diagnosticsActing
	focus := t.diagnosticsFocusPath
	b := t.backend
	t.mu.Unlock()

	h := &diagnostics.Host{
		Report:     rep,
		Loaded:     loaded,
		Busy:       busy,
		Failed:     failed,
		Acting:     acting,
		CanAbort:   b != nil && b.CanDiagnosticAbort(),
		Focus:      focus,
		State:      &t.diagnosticsUI,
		Invalidate: a.invalidate,
		OpenFile: func(path string) {
			a.openCodeTab(t, path)
			a.invalidate()
		},
		SetFocus: func(path string) {
			t.mu.Lock()
			moved := t.diagnosticsFocusPath != path
			t.diagnosticsFocusPath = path
			t.mu.Unlock()
			if moved {
				// A new folder's list opens at its head.
				t.diagnosticsUI.LargestScroll.ScrollTo(0, 0)
			}
			a.invalidate()
		},
		AskAction: func(act git.DiagnosticAction) { a.askDiagnosticsConfirm(act) },
		Rerun:     func() { go t.loadDiagnostics() },
	}
	if a.errMsg() != "" {
		h.Banner = func() { a.errorBanner(tk, sz) }
	}
	if a.surface == surfaceFull {
		h.OpenWindow = a.openDiagnosticsWindow
	}
	return h
}

// diagnosticsMiddle renders the workbench's diagnostics band: the findings column
// while the report has no map, the stage/panel split once it does.
func (a *App) diagnosticsMiddle(tk theme, sz metrics, t *workspaceTab, winW float32) {
	if t == nil {
		return
	}
	t.ensureHistorySignals()
	// The band follows the sweep's version: a busy flip or a landing
	// repaints it in place, and the page (its hover, the rail) stands.
	ui.DynamicOn(t.diagnosticsVer.Get, func(int) {
		diagnostics.WorkbenchMiddle(a.diagnosticsChrome(tk, sz), a.diagnosticsHost(t, tk, sz), winW,
			func() { a.listColumn(0) }) // no pane width: the fallback fills the band
	})
}

// diagnosticsMiddleSurface renders the diagnostics-only form's split.
func (a *App) diagnosticsMiddleSurface(tk theme, sz metrics, t *workspaceTab, winW float32) {
	if t == nil {
		return
	}
	t.ensureHistorySignals()
	ui.DynamicOn(t.diagnosticsVer.Get, func(int) {
		diagnostics.SurfaceMiddle(a.diagnosticsChrome(tk, sz), a.diagnosticsHost(t, tk, sz), winW)
	})
}

// diagnosticsStagePane is the collapsed-sidebar stage: the map alone, with
// the split's right seam.
func (a *App) diagnosticsStagePane(tk theme, sz metrics) {
	t := a.tab()
	if t == nil {
		return
	}
	t.ensureHistorySignals()
	ui.DynamicOn(t.diagnosticsVer.Get, func(int) {
		diagnostics.CollapsedStage(a.diagnosticsChrome(tk, sz), a.diagnosticsHost(t, tk, sz),
			func() { a.listColumn(0) })
	})
}

// diagnosticsBody renders the fallback findings face inside the list column
// and owns the view's lazy sweep.
func (a *App) diagnosticsBody(tk theme, sz metrics) {
	t := a.tab()
	if t == nil {
		return
	}
	if t.diagnosticsStart() {
		go t.loadDiagnostics()
	}
	t.ensureHistorySignals()
	ui.DynamicOn(t.diagnosticsVer.Get, func(int) {
		diagnostics.Body(a.diagnosticsChrome(tk, sz), a.diagnosticsHost(t, tk, sz))
	})
}
