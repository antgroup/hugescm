package crane

// doctor_wire.go is the doctor view's only wiring point: it snapshots
// the tab's report and verbs into the package's Chrome/Host each frame
// and keeps the report, the loaders and the confirm flow in the app.

import (
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/ui/doctor"
)

// doctorChrome builds the injected rendering for one doctor frame.
func (a *App) doctorChrome(tk theme, sz metrics) doctor.Chrome {
	return doctor.Chrome{
		Theme:    tk,
		Metrics:  sz,
		MonoFont: diffFont,
		MapTheme: doctorBubbleTheme,
	}
}

// doctorHost snapshots one tab's doctor data and verbs for a frame.
func (a *App) doctorHost(t *workspaceTab, tk theme, sz metrics) *doctor.Host {
	t.mu.Lock()
	rep := t.doctorReport
	loaded, busy, failed := t.doctorLoaded, t.doctorBusy, t.doctorFailed
	acting := t.doctorActing
	focus := t.doctorFocusPath
	b := t.backend
	t.mu.Unlock()

	h := &doctor.Host{
		Report:     rep,
		Loaded:     loaded,
		Busy:       busy,
		Failed:     failed,
		Acting:     acting,
		CanAbort:   b != nil && b.CanDoctorAbort(),
		Focus:      focus,
		State:      &t.doctorUI,
		Invalidate: a.invalidate,
		OpenFile: func(path string) {
			a.openCodeTab(t, path)
			a.invalidate()
		},
		SetFocus: func(path string) {
			t.mu.Lock()
			t.doctorFocusPath = path
			t.mu.Unlock()
			a.invalidate()
		},
		AskAction: func(act git.DoctorAction) { a.askDoctorConfirm(act) },
		Rerun:     func() { go t.loadDoctor() },
	}
	if a.errMsg() != "" {
		h.Banner = func(c *ui.Context) { a.errorBanner(c, tk, sz) }
	}
	return h
}

// doctorMiddle renders the workbench's doctor band: the findings column
// while the report has no map, the stage/panel split once it does.
func (a *App) doctorMiddle(c *ui.Context, tk theme, sz metrics, t *workspaceTab, winW float32) {
	doctor.WorkbenchMiddle(c, a.doctorChrome(tk, sz), a.doctorHost(t, tk, sz), winW,
		func() { a.listColumn(c, 0) }) // no pane width: the fallback fills the band
}

// doctorMiddleSurface renders the doctor-only form's split.
func (a *App) doctorMiddleSurface(c *ui.Context, tk theme, sz metrics, t *workspaceTab, winW float32) {
	doctor.SurfaceMiddle(c, a.doctorChrome(tk, sz), a.doctorHost(t, tk, sz), winW)
}

// doctorStagePane is the collapsed-sidebar stage: the map alone, with
// the split's right seam.
func (a *App) doctorStagePane(c *ui.Context, tk theme, sz metrics) {
	t := a.tab()
	if t == nil {
		return
	}
	doctor.CollapsedStage(c, a.doctorChrome(tk, sz), a.doctorHost(t, tk, sz),
		func() { a.listColumn(c, 0) })
}

// doctorBody renders the fallback findings face inside the list column
// and owns the view's lazy sweep.
func (a *App) doctorBody(c *ui.Context, tk theme, sz metrics) {
	t := a.tab()
	if t == nil {
		return
	}
	if t.doctorStart() {
		go t.loadDoctor()
	}
	doctor.Body(c, a.doctorChrome(tk, sz), a.doctorHost(t, tk, sz))
}
