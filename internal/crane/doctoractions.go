package crane

// doctoractions.go owns the doctor verbs' app side: the confirm flow,
// the backend run and the success toast. The rows that offer the verbs
// live in internal/crane/ui/doctor.

import (
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/i18n"
)

// doctorToastWord returns a verb's success toast.
func doctorToastWord(k git.DoctorActionKind) string {
	switch k {
	case git.DoctorActionGC:
		return "Garbage collection finished"
	case git.DoctorActionIgnore:
		return "Added to .gitignore"
	case git.DoctorActionFetch:
		return "Remote fetched"
	case git.DoctorActionAbort:
		return "Leftover state aborted"
	}
	return string(k)
}

// doctorConfirmCopy returns a verb's confirm title, message and button.
func doctorConfirmCopy(k git.DoctorActionKind, target string) (title, msg, verb string) {
	switch k {
	case git.DoctorActionGC:
		return i18n.T("Garbage collection"), i18n.T("Run garbage collection? It packs loose objects and drops unreferenced ones; this can take seconds to minutes."), i18n.T("Clean up")
	case git.DoctorActionIgnore:
		// The pinned ask writes the target with its trailing slash.
		return i18n.T("Ignore directory"), i18n.Sprintf("Add `%v/` to the root .gitignore? Untracked files under it will leave the changes list.", target), i18n.T("Ignore")
	case git.DoctorActionFetch:
		return i18n.T("Fetch"), i18n.T("Fetch from the remote once? This updates the remote-tracking refs."), i18n.T("Fetch")
	case git.DoctorActionAbort:
		return i18n.T("Abort leftover"), i18n.T("Abort the rebase/merge in progress? Its progress is discarded and the worktree returns to the aborted state."), i18n.T("Abort")
	}
	return i18n.T("Action"), i18n.T("Run this action?"), i18n.T("Run")
}

// askDoctorConfirm stages a verb's confirm; a new ask replaces the open
// one.
func (a *App) askDoctorConfirm(act git.DoctorAction) {
	a.mu.Lock()
	a.confirmDoctor, a.confirmDoctorKind, a.confirmDoctorTgt = true, act.Kind, act.Target
	a.mu.Unlock()
	a.invalidate()
}

// runDoctorAction runs one verb, toasts on success and re-runs the sweep.
func (t *workspaceTab) runDoctorAction(kind git.DoctorActionKind, target string) {
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	b := t.backend
	if b == nil || t.doctorActing || t.doctorBusy {
		t.mu.Unlock()
		return
	}
	t.doctorActing = true
	t.mu.Unlock()
	t.invalidate()

	ctx, cancel := t.netCtx()
	var err error
	switch kind {
	case git.DoctorActionGC:
		err = b.DoctorGC(ctx)
	case git.DoctorActionIgnore:
		err = b.DoctorIgnore(ctx, []string{target})
	case git.DoctorActionFetch:
		err = b.DoctorFetch(ctx)
	case git.DoctorActionAbort:
		err = b.DoctorAbort(ctx)
	}
	cancel()
	t.mu.Lock()
	t.doctorActing = false
	t.mu.Unlock()
	if err != nil {
		t.repoErr("doctor action", err)
	} else {
		t.app.toast("success", doctorToastWord(kind))
		// A success re-runs the sweep so the report refreshes itself.
		t.loadDoctor()
	}
	t.invalidate()
}
