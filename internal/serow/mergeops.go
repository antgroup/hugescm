package serow

// mergeops.go owns the initiation of merge / rebase / cherry-pick /
// revert from the UI: the attached-branch and idle-operation gates, the
// dirty-tree stash confirm, and the off-frame verb with its conflict
// landing onto the shared conflict surface.

import (
	"errors"
	"strings"

	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/egoist/mygo/ui"
)

// opStashLabel names the dirty-tree confirm's stash button for one verb.
func opStashLabel(op string) string {
	switch op {
	case "merge":
		return i18n.T("Stash and merge")
	case "rebase":
		return i18n.T("Stash and rebase")
	case "cherry-pick":
		return i18n.T("Stash and cherry-pick")
	case "revert":
		return i18n.T("Stash and revert")
	}
	return i18n.T("Stash and continue")
}

// startMergeOp gates and starts one history operation on the tab.
func (a *App) startMergeOp(t *workspaceTab, op, rev, label string) {
	if t == nil || rev == "" {
		return
	}
	a.ensureDialogSignals()
	if st := t.mergeSnapshot(); st.Active() {
		a.toast("error", i18n.T("Finish the current operation first"))
		return
	}
	if placeholderBranch(t.branchName()) {
		a.toast("error", i18n.T("Check out a branch first"))
		return
	}
	if t.conflictsDirty() {
		a.toast("error", i18n.T("Save or close unsaved files first"))
		return
	}
	staged, unstaged := t.stagedSnapshot(), t.unstagedSnapshot()
	if dirty := len(files.MergeChanges(staged, unstaged)); dirty > 0 {
		if label == "" {
			label = rev
		}
		a.mu.Lock()
		if a.confirm.mergeStart.Peek() {
			a.mu.Unlock()
			return
		}
		a.confirm.mergeStartOp = op
		a.confirm.mergeStartRev = rev
		a.confirm.mergeStartLabel = label
		a.confirm.mergeStartCount = dirty
		a.confirm.mergeStart.Set(true)
		a.mu.Unlock()
		a.invalidate()
		return
	}
	go t.startOperation(op, rev)
}

// mergeStartDialog draws the dirty-tree confirm for a history operation.
func (a *App) mergeStartDialog() {
	if a.confirm.mergeStart == nil || !a.confirm.mergeStart.Peek() {
		return
	}
	op := a.confirm.mergeStartOp
	rev := a.confirm.mergeStartRev
	label := a.confirm.mergeStartLabel
	count := a.confirm.mergeStartCount
	kind := mergeKindLabel(op)
	msg := i18n.Sprintf("Your working set has %d changed file%s. Stash them and %s %s?",
		count, pluralSuffix(count), strings.ToLower(kind), label)
	ui.AlertDialog(a.confirm.mergeStart, kind, msg,
		ui.AlertButton{Label: opStashLabel(op), OnClick: func() {
			if t := a.tab(); t != nil {
				go t.stashAndStartOperation(op, rev)
			}
		}},
		ui.AlertButton{Label: i18n.T("Cancel")})
}

// stashAndStartOperation stashes the dirty set, then starts the verb.
func (t *workspaceTab) stashAndStartOperation(op, rev string) {
	b := t.remoteBackend()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.StashCreate(ctx, "auto-stash before "+op)
	cancel()
	if err != nil {
		t.repoErr("stash before "+op, err)
		return
	}
	t.startOperation(op, rev)
}

// startOperation runs one history verb and lands its outcome: a clean
// finish refreshes every lane, a conflict stop refreshes into the
// conflict banner, and other failures stay in the error banner.
func (t *workspaceTab) startOperation(op, rev string) {
	b := t.remoteBackend()
	if b == nil {
		return
	}
	kind := mergeKindLabel(op)
	ctx, cancel := t.writeCtx()
	go func() {
		var err error
		switch op {
		case "merge":
			err = b.Merge(ctx, rev)
		case "rebase":
			err = b.Rebase(ctx, rev)
		case "cherry-pick":
			err = b.CherryPick(ctx, rev)
		case "revert":
			err = b.Revert(ctx, rev)
		}
		cancel()
		if t.closed.Load() {
			return
		}
		switch {
		case err == nil:
			t.refreshAll()
			t.refreshBranch()
			t.loadBranches()
			t.loadRefs()
			t.app.toast("success", i18n.Sprintf("%s completed", kind))
		case errors.Is(err, git.ErrOperationConflicts):
			t.refreshAll()
			t.app.toast("info", i18n.Sprintf("%s stopped with conflicts", kind))
		case errors.Is(err, git.ErrOperationActive):
			t.app.toast("error", i18n.T("Another operation is already in progress"))
		default:
			t.repoErr(op, err)
			t.loadStatus()
			t.loadMergeState()
		}
		t.app.invalidate()
	}()
}
