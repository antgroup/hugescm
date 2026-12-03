package crane

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui/editor"
)

// ---- actions (workspaceTab receivers) ----

// amendLast rewords the tip with the composer's draft. The tip amend
// mode was entered on is checked first: a HEAD move under the dialog
// refuses rather than rewording the wrong commit.
func (t *workspaceTab) amendLast(msg string) {
	t.mu.Lock()
	b := t.backend
	if b == nil || t.committing != "" {
		t.mu.Unlock()
		return
	}
	base := t.amendBase
	t.committing = "…"
	t.mu.Unlock()
	t.invalidate()
	if base != "" {
		rctx, rcancel := t.readCtx()
		rows, herr := b.Commits(rctx, commitQuery{Limit: 1})
		rcancel()
		if herr != nil || len(rows) == 0 || rows[0].Hash != base {
			t.setErr("amend: the tip moved — re-enter Amend")
			t.mu.Lock()
			t.committing = ""
			t.amending, t.draftBackup, t.amendBase = false, "", ""
			t.mu.Unlock()
			t.invalidate()
			return
		}
	}
	wctx, wcancel := t.writeCtx()
	err := b.AmendLast(wctx, strings.TrimSpace(msg))
	wcancel()
	if err != nil {
		t.repoErr("amend", err)
		t.mu.Lock()
		t.committing = ""
		t.mu.Unlock()
		t.invalidate()
		return
	}
	t.mu.Lock()
	t.committing = ""
	t.clearCommitMsg = true
	t.amending, t.draftBackup, t.amendBase = false, "", ""
	t.mu.Unlock()
	t.app.toast("success", "Amended")
	t.refreshAll() // HEAD moved: the Files caches for the old one are history
}

// beginAmend pre-fills the draft with the tip's full message.
func (t *workspaceTab) beginAmend() {
	t.mu.Lock()
	b := t.backend
	tip, tipOK := t.tip, t.tipOK
	keep := t.commitMsg
	t.mu.Unlock()
	if b == nil || !tipOK {
		return
	}
	t.mu.Lock()
	t.amending = true
	t.draftBackup = keep
	t.amendBase = tip.Hash
	t.mu.Unlock()
	last := tip
	msg := last.Message
	if last.Body != "" {
		msg += "\n\n" + last.Body
	}
	t.mu.Lock()
	t.commitMsg = msg
	t.mu.Unlock()
	t.invalidate()
}

// cancelAmend restores the draft from before amend mode.
func (t *workspaceTab) cancelAmend() {
	t.mu.Lock()
	t.amending = false
	t.commitMsg = t.draftBackup
	t.draftBackup, t.amendBase = "", ""
	t.mu.Unlock()
	t.invalidate()
}

// undoLast soft-resets the tip back into the working set. expected is
// the hash the confirm named; a moved tip refuses rather than undoing
// the wrong commit. An empty draft takes the undone commit's message.
func (t *workspaceTab) undoLast(expected string) {
	t.mu.Lock()
	b := t.backend
	draft := t.commitMsg
	refill := ""
	if expected != "" {
		// The tip is the undo target; a History filter may have hidden it
		// from graphData, so read the unfiltered tip first.
		if tip, ok := t.tip, t.tipOK; ok && tip.Hash == expected {
			refill = tip.Message
			if tip.Body != "" {
				refill += "\n\n" + tip.Body
			}
		}
	}
	for _, c := range t.graphData.c {
		if refill != "" {
			break
		}
		if expected != "" && c.Hash == expected {
			refill = c.Message
			if c.Body != "" {
				refill += "\n\n" + c.Body
			}
			break
		}
	}
	t.mu.Unlock()
	if b == nil {
		return
	}
	if expected != "" {
		rctx, rcancel := t.readCtx()
		rows, err := b.Commits(rctx, commitQuery{Limit: 1})
		rcancel()
		if err != nil || len(rows) == 0 || rows[0].Hash != expected {
			t.setErr("undo: the tip moved — re-open the confirm")
			return
		}
	}
	wctx, wcancel := t.writeCtx()
	err := b.UndoLast(wctx)
	wcancel()
	if err != nil {
		t.repoErr("undo", err)
		return
	}
	t.app.toast("success", "Commit undone — the changes are back in the list")
	t.mu.Lock()
	// Closing amend mode keeps "Amend commit" off the parent.
	t.amending, t.draftBackup, t.amendBase = false, "", ""
	if draft == "" && refill != "" {
		t.commitMsg = refill
	}
	t.mu.Unlock()
	// Use one refresh tail that also clears the tree caches.
	t.refreshAll()
}

// askUndo parks the window-level confirm's target: a sentence and the
// hash it names.
func (a *App) askUndo(subject, hash string) {
	a.mu.Lock()
	if a.confirmUndo {
		a.mu.Unlock()
		return
	}
	a.confirmUndo = true
	a.confirmUndoSubject = subject
	a.confirmUndoHash = hash
	a.mu.Unlock()
	a.invalidate()
}

// stashAll tucks the whole working set away.
func (t *workspaceTab) stashAll() {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.StashCreate(ctx, "")
	cancel()
	if err != nil {
		t.repoErr("stash", err)
	} else {
		t.app.toast("success", "Stashed all changes")
	}
	t.loadStatus()
	t.loadStashes()
}

// stashApplyApply applies or pops stash@{i} and re-aims the pick by
// content hash.
func (t *workspaceTab) stashApplyApply(i int, pop bool) {
	t.mu.Lock()
	b := t.backend
	kept := ""
	if t.selStash >= 0 && t.selStash < len(t.stashes) {
		kept = t.stashes[t.selStash].HashHex // the pane's stash, by content
	}
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.StashApply(ctx, i, pop)
	cancel()
	if err != nil {
		verb := "stash apply"
		if pop {
			verb = "stash pop"
		}
		t.repoErr(verb, err)
	} else {
		word := "applied"
		if pop {
			word = "popped"
		}
		t.app.toast("success", fmt.Sprintf("Stash %s", word))
		t.loadStatus()
	}
	t.loadStashes()
	t.refocusStash(kept)
}

// stashDropApply deletes stash@{i} and refreshes the list.
func (t *workspaceTab) stashDropApply(i int) {
	t.mu.Lock()
	b := t.backend
	kept := ""
	if t.selStash >= 0 && t.selStash < len(t.stashes) {
		kept = t.stashes[t.selStash].HashHex // the pane's stash, by content
	}
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.StashDrop(ctx, i)
	cancel()
	if err != nil {
		t.repoErr("stash drop", err)
	} else {
		t.app.toast("success", "Stash dropped")
		t.loadStashes()
	}
	t.refocusStash(kept)
}

// refocusStash moves the pick to where the stash with this hash sits.
func (t *workspaceTab) refocusStash(hash string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if hash == "" {
		return
	}
	t.selStash, t.selStashID = -1, ""
	for _, s := range t.stashes {
		if s.HashHex == hash {
			t.selStash, t.selStashID = s.Index, s.HashHex
			// The moved pick fetches its own copy next pass.
			t.stashKey = ""
			break
		}
	}
}

// undoable reports whether the tip has a parent to reset to.
func (t *workspaceTab) undoable() bool {
	tip, ok := t.tipRow()
	return ok && len(tip.Parents) > 0
}

// selCommitShort is the picked commit's 7-character label.
func (t *workspaceTab) selCommitShort() string {
	if len(t.selCommit) > 7 {
		return t.selCommit[:7]
	}
	return t.selCommit
}

func (t *workspaceTab) commitByHash(hash string) (commitRow, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if hash == "" {
		// The empty pick is the auto-repose: HEAD's commit, never the
		// first row a search happens to show.
		return t.tip, t.tipOK
	}
	for _, cm := range t.graphData.c {
		if cm.Hash == hash || strings.HasPrefix(cm.Hash, hash) {
			return cm, true
		}
	}
	return commitRow{}, false
}

// commitStaged commits the index and refreshes the lanes.
func (t *workspaceTab) commitStaged(msg string) {
	t.mu.Lock()
	b := t.backend
	n := len(t.staged)
	if b == nil || t.committing != "" {
		t.mu.Unlock()
		return
	}
	t.committing = "…"
	t.mu.Unlock()
	t.invalidate()
	ctx, cancel := t.writeCtx()
	err := b.CommitStaged(ctx, strings.TrimSpace(msg))
	cancel()
	if err != nil {
		t.repoErr("commit", err)
	} else {
		t.mu.Lock()
		t.clearCommitMsg = true
		t.mu.Unlock()
		t.app.toast("success", fmt.Sprintf("Committed %d file%s", n, plural(n)))
	}
	t.mu.Lock()
	t.committing = ""
	t.mu.Unlock()
	t.refreshAll() // HEAD moved: the Files caches for the old one are history
}

// setIncluded stages or unstages the whole working set, then refreshes.
func (t *workspaceTab) setIncluded(rows []fileEntry, included bool) {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	for _, f := range rows {
		var err error
		verb := "unstage"
		ctx, cancel := t.writeCtx()
		if included {
			verb = "stage"
			err = b.Stage(ctx, f.Path)
		} else {
			err = b.Unstage(ctx, f.Path, f.Orig)
		}
		cancel()
		if err != nil {
			t.repoErr(verb+" "+f.Path, err)
			return
		}
	}
	t.loadStatus()
}

// stageFile stages one file's changes, then refreshes the sections.
func (t *workspaceTab) stageFile(path string) {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.Stage(ctx, path)
	cancel()
	if err != nil {
		t.repoErr("stage "+path, err)
		return
	}
	t.loadStatus()
}

// stageLinesPicked stages the pointed lines and force-reaims the diff.
func (a *App) stageLinesPicked(t *workspaceTab, path string, r editor.DiffLineRange) {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	newSide := r.Side == editor.DiffNew
	start := r.Start
	end := r.End
	if start > end {
		start, end = end, start
	}
	ctx, cancel := t.writeCtx()
	err := b.StageLines(ctx, path, newSide, start, end)
	cancel()
	if err != nil {
		t.repoErr("stage lines "+path, err)
		return
	}
	// Both diff keys' texts changed, so drop the landed pair outright.
	t.mu.Lock()
	t.diff, t.diffFile = nil, ""
	t.mu.Unlock()
	t.loadStatus()
	a.toast("success", fmt.Sprintf("Staged lines %d–%d of %s", start+1, end+1, path))
}

// unstageFile drops one file from the index, then refreshes; orig
// carries a rename's source path so both sides leave together.
func (t *workspaceTab) unstageFile(path, orig string) {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.Unstage(ctx, path, orig)
	cancel()
	if err != nil {
		t.repoErr("unstage "+path, err)
		return
	}
	t.loadStatus()
}

// askDiscard opens the window-level discard confirm; orig names a
// rename's source path when the backend paired one.
func (a *App) askDiscard(path, orig string, staged bool) {
	if a.confirmOpen {
		return
	}
	a.mu.Lock()
	a.confirmPath = path
	a.discardOrig = orig
	a.confirmOpen = true
	a.discardStaged = staged
	a.mu.Unlock()
	a.invalidate()
}

// discardConfirmed runs the confirmed discard against the active tab.
func (a *App) discardConfirmed() {
	a.mu.Lock()
	path, orig, staged := a.confirmPath, a.discardOrig, a.discardStaged
	a.confirmPath, a.discardOrig, a.confirmOpen, a.discardStaged = "", "", false, false
	a.mu.Unlock()
	t := a.tab()
	if t == nil || t.closed.Load() || path == "" {
		return
	}
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	go func() {
		ctx, cancel := t.writeCtx()
		err := b.Discard(ctx, path, orig, staged)
		cancel()
		if err != nil {
			t.repoErr("discard "+path, err)
			return
		}
		t.mu.Lock()
		// Drop the file's diff whichever side showed it.
		if t.diffFile == diffKey(path, true) || t.diffFile == diffKey(path, false) ||
			t.diffFile == diffMode(diffAll).key(path) {
			t.diff, t.diffFile, t.diffStaged = nil, "", false
		}
		t.mu.Unlock()
		t.loadStatus()
	}()
}
