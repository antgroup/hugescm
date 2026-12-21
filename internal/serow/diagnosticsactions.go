package serow

// diagnosticsactions.go owns the diagnostics verbs' app side: the confirm flow,
// the backend run and the success toast. The rows that offer the verbs
// live in internal/serow/ui/diagnostics.

import (
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
)

// diagnosticsToastWord returns a verb's success toast.
func diagnosticsToastWord(k git.DiagnosticActionKind) string {
	switch k {
	case git.DiagnosticActionGC:
		return "Garbage collection finished"
	case git.DiagnosticActionIgnore:
		return "Added to .gitignore"
	case git.DiagnosticActionFetch:
		return "Remote fetched"
	case git.DiagnosticActionAbort:
		return "Leftover state aborted"
	}
	return string(k)
}

// diagnosticsConfirmCopy returns a verb's confirm title, message and button.
func diagnosticsConfirmCopy(k git.DiagnosticActionKind, target string) (title, msg, verb string) {
	switch k {
	case git.DiagnosticActionGC:
		return i18n.T("Garbage collection"), i18n.T("Run garbage collection? It packs loose objects and drops unreferenced ones; this can take seconds to minutes."), i18n.T("Clean up")
	case git.DiagnosticActionIgnore:
		// The pinned ask writes the target with its trailing slash.
		return i18n.T("Ignore directory"), i18n.Sprintf("Add `%v/` to the root .gitignore? Untracked files under it will leave the changes list.", target), i18n.T("Ignore")
	case git.DiagnosticActionFetch:
		return i18n.T("Fetch"), i18n.T("Fetch from the remote once? This updates the remote-tracking refs."), i18n.T("Fetch")
	case git.DiagnosticActionAbort:
		return i18n.T("Abort leftover"), i18n.T("Abort the rebase/merge in progress? Its progress is discarded and the worktree returns to the aborted state."), i18n.T("Abort")
	}
	return i18n.T("Action"), i18n.T("Run this action?"), i18n.T("Run")
}

// askDiagnosticsConfirm stages a verb's confirm; a new ask replaces the open
// one.
func (a *App) askDiagnosticsConfirm(act git.DiagnosticAction) {
	a.mu.Lock()
	a.confirm.diagnosticsKind, a.confirm.diagnosticsTgt = act.Kind, act.Target
	a.confirm.diagnostics.Set(true)
	a.mu.Unlock()
	a.invalidate()
}

// runDiagnosticsAction runs one verb, toasts on success and re-runs the sweep.
func (t *workspaceTab) runDiagnosticsAction(kind git.DiagnosticActionKind, target string) {
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	b := t.backend
	if b == nil || t.diagnosticsActing || t.diagnosticsBusy {
		t.mu.Unlock()
		return
	}
	t.diagnosticsActing = true
	t.mu.Unlock()
	t.invalidate()

	ctx, cancel := t.netCtx()
	var err error
	switch kind {
	case git.DiagnosticActionGC:
		err = b.DiagnosticGC(ctx)
	case git.DiagnosticActionIgnore:
		err = b.DiagnosticIgnore(ctx, []string{target})
	case git.DiagnosticActionFetch:
		err = b.DiagnosticFetch(ctx)
	case git.DiagnosticActionAbort:
		err = b.DiagnosticAbort(ctx)
	}
	cancel()
	t.mu.Lock()
	t.diagnosticsActing = false
	t.mu.Unlock()
	if err != nil {
		t.repoErr("diagnostics action", err)
	} else {
		t.app.toast("success", diagnosticsToastWord(kind))
		// A success re-runs the sweep so the report refreshes itself.
		t.loadDiagnostics()
	}
	t.invalidate()
}
