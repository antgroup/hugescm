package serow

// mergeconflict.go owns the tab's merge-state readout and the verbs a
// conflict resolution runs: marking a file resolved, keeping one whole
// side, and continuing or aborting the operation. The editor's inline
// block actions live in conflictface.go.

import (
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
)

// loadMergeState reads the in-progress operation and its conflicts.
func (t *workspaceTab) loadMergeState() {
	t.mu.Lock()
	if t.mergeBusy {
		t.mu.Unlock()
		return
	}
	b := t.backend
	if b == nil {
		t.mu.Unlock()
		return
	}
	t.mergeBusy = true
	t.mu.Unlock()
	ctx, cancel := t.readCtx()
	go func() {
		defer cancel()
		st, err := b.MergeState(ctx)
		t.mu.Lock()
		t.mergeBusy = false
		t.mu.Unlock()
		if err != nil {
			t.repoErr("merge state", err)
			t.app.wake()
			return
		}
		t.app.postUI(func() {
			t.mu.Lock()
			changed := !mergeStateEqual(t.merge, st)
			if changed {
				t.merge = st
				t.mergeGen++
			}
			if !st.Active() {
				t.mergeTouched = nil
			}
			t.mu.Unlock()
			// A landing that moved the banner, the conflict rows or the
			// open editor's blocks remakes the page; an unchanged read
			// (the common idle landing after a status refresh) leaves
			// the page and any menu in flight standing.
			if changed {
				t.app.invalidate()
			}
		})
		t.app.wake()
	}()
}

// mergeStateEqual reports whether two readings paint the same merge
// state: the kind, the three revision expressions and the conflict rows.
func mergeStateEqual(a, b git.MergeState) bool {
	if a.Kind != b.Kind || a.Ours != b.Ours || a.Theirs != b.Theirs || a.Base != b.Base ||
		len(a.Files) != len(b.Files) {
		return false
	}
	for i := range a.Files {
		if a.Files[i] != b.Files[i] {
			return false
		}
	}
	return true
}

// mergeSnapshot reads the landed merge state.
func (t *workspaceTab) mergeSnapshot() git.MergeState {
	if t == nil {
		return git.MergeState{}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.merge
}

// mergeVersion stamps each merge-state landing.
func (t *workspaceTab) mergeVersion() uint64 {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.mergeGen
}

// mergeKindLabel names one operation for banners and dialogs.
func mergeKindLabel(kind string) string {
	switch kind {
	case "merge":
		return i18n.T("Merge")
	case "rebase":
		return i18n.T("Rebase")
	case "cherry-pick":
		return i18n.T("Cherry-pick")
	case "revert":
		return i18n.T("Revert")
	case "replay":
		return i18n.T("Replay")
	}
	return i18n.T("Operation")
}

// noteMergeTouched records a path this session resolved, for Abort's
// editor reload.
func (t *workspaceTab) noteMergeTouched(path string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.mergeTouched == nil {
		t.mergeTouched = map[string]bool{}
	}
	t.mergeTouched[path] = true
}

// conflictPath reports whether path is one of the open merge state's
// unresolved rows.
func (t *workspaceTab) conflictPath(path string) bool {
	_, ok := t.mergeSnapshot().Find(path)
	return ok
}

// markResolved writes the editor's buffer (when it changed) and stages
// the file, the explicit "this file is done" verb.
func (t *workspaceTab) markResolved(path string, content []byte, dirty bool, ver uint64) {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	go func() {
		ctx, cancel := t.writeCtx()
		defer cancel()
		if dirty {
			if err := b.WriteFile(ctx, path, content); err != nil {
				t.repoErr("save "+path, err)
				return
			}
		}
		if err := b.ResolveConflict(ctx, path, git.ConflictWorktree); err != nil {
			t.repoErr("mark resolved "+path, err)
			return
		}
		t.mu.Lock()
		if ft := t.findCodeTab(path); ft != nil && ft.ed != nil && ft.ed.Buffer.Version() == ver {
			ft.stampSaved(ver)
			ft.base = git.Stamp(content)
		}
		t.mu.Unlock()
		t.noteMergeTouched(path)
		// The status landing reloads the merge state after it, serialized.
		t.loadStatus()
		t.app.toast("success", "Marked resolved")
		t.app.invalidate()
	}()
}

// findCodeTab returns the open code tab for path. The caller holds mu.
func (t *workspaceTab) findCodeTab(path string) *fileTab {
	for i := range t.openFiles {
		ft := &t.openFiles[i]
		if ft.kind == fileCode && ft.path == path {
			return ft
		}
	}
	return nil
}

// resolveConflictFile keeps one whole side of a path, then reloads the
// worktree copies reading it.
func (t *workspaceTab) resolveConflictFile(path string, choice git.ConflictChoice) {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	go func() {
		ctx, cancel := t.writeCtx()
		err := b.ResolveConflict(ctx, path, choice)
		cancel()
		if err != nil {
			t.repoErr("resolve "+path, err)
			return
		}
		t.noteMergeTouched(path)
		t.dropConflictBuffer(path)
		t.loadStatus()
		t.app.toast("success", "Conflict resolved")
		t.app.invalidate()
	}()
}

// dropConflictBuffer forgets an open editor for a path whose worktree
// text a whole-file resolution replaced.
func (t *workspaceTab) dropConflictBuffer(path string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	ft := t.findCodeTab(path)
	if ft == nil {
		return
	}
	ft.ed = nil
	ft.edKey = ""
	ft.stampSaved(0)
	ft.base = ""
	ft.pendingDraft, ft.pendingBase = nil, ""
	ft.conflictBlocks = nil
	if t.selPath == path {
		// The reader's aim is kept; the status landing re-reads the doc.
		t.readerStale = true
	}
}

// continueOperation finishes the operation through its confirm dialog.
func (t *workspaceTab) continueOperation() {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	kind := mergeKindLabel(t.mergeSnapshot().Kind)
	go func() {
		ctx, cancel := t.writeCtx()
		err := b.ContinueOperation(ctx)
		cancel()
		if err != nil {
			t.repoErr("continue "+kind, err)
			return
		}
		// The merge commit moved HEAD: every cache reads the new tip.
		t.refreshAll()
		t.app.toast("success", i18n.Sprintf("%s continued", kind))
		t.app.invalidate()
	}()
}

// abortOperation rolls the operation back and forgets the resolver
// buffers the worktree no longer matches.
func (t *workspaceTab) abortOperation() {
	t.mu.Lock()
	b := t.backend
	merge := t.merge
	touched := make([]string, 0, len(t.mergeTouched)+len(merge.Files))
	for path := range t.mergeTouched {
		touched = append(touched, path)
	}
	touched = append(touched, conflictPaths(merge)...)
	t.mu.Unlock()
	if b == nil {
		return
	}
	kind := mergeKindLabel(merge.Kind)
	go func() {
		ctx, cancel := t.writeCtx()
		err := b.AbortOperation(ctx)
		cancel()
		if err != nil {
			t.repoErr("abort "+kind, err)
			return
		}
		for _, path := range touched {
			t.dropConflictBuffer(path)
		}
		t.refreshAll()
		t.app.toast("success", i18n.Sprintf("%s aborted", kind))
		t.app.invalidate()
	}()
}

// conflictPaths names an operation's unresolved paths.
func conflictPaths(st git.MergeState) []string {
	out := make([]string, 0, len(st.Files))
	for _, f := range st.Files {
		out = append(out, f.Path)
	}
	return out
}

// conflictsDirty reports whether an open code tab holds unsaved text:
// continuing would commit the index without it.
func (t *workspaceTab) conflictsDirty() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := range t.openFiles {
		if ft := &t.openFiles[i]; ft.kind == fileCode && ft.dirty() {
			return true
		}
	}
	return false
}
