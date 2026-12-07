package crane

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/crane/files"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/worktree"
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
		rows, herr := b.Commits(rctx, git.CommitQuery{Limit: 1})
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
		rows, err := b.Commits(rctx, git.CommitQuery{Limit: 1})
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
		t.app.toast("success", i18n.Sprintf("Stash %s", word))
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

func (t *workspaceTab) commitByHash(hash string) (git.CommitRow, bool) {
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
	return git.CommitRow{}, false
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
		t.app.toast("success", i18n.Sprintf("Committed %d file%s", n, plural(n)))
	}
	t.mu.Lock()
	t.committing = ""
	t.mu.Unlock()
	t.refreshAll() // HEAD moved: the Files caches for the old one are history
}

// setIncluded stages or unstages the whole working set, then refreshes.
func (t *workspaceTab) setIncluded(rows []git.FileEntry, included bool) {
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
			// An untracked row has no index side to drop; a bulk unstage
			// must skip it rather than fail the whole set.
			if m := files.RawMark(f, 0); m == ' ' || m == '?' || m == '!' {
				cancel()
				continue
			}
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
	a.toast("success", i18n.Sprintf("Staged lines %d–%d of %s", start+1, end+1, path))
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

// askDiscard opens the window-level discard confirm for one Changes row.
// The row's marks decide the side and whether the file is untracked; orig
// names a rename's source path when the backend paired one.
func (a *App) askDiscard(t *workspaceTab, f git.FileEntry) {
	if t == nil || f.Path == "" {
		return
	}
	a.askDiscardTargets(t, []discardTarget{discardTargetOf(f)})
}

// askDiscardMany opens the confirm for a directory's whole working set.
func (a *App) askDiscardMany(t *workspaceTab, rows []git.FileEntry) {
	if t == nil || len(rows) == 0 {
		return
	}
	targets := make([]discardTarget, 0, len(rows))
	for _, f := range rows {
		if f.Path != "" {
			targets = append(targets, discardTargetOf(f))
		}
	}
	a.askDiscardTargets(t, targets)
}

// discardTargetOf folds one status row into the confirm's target shape.
// A row with an index side loses both sides; an untracked row's file
// leaves instead of restoring. A staged addition has no HEAD copy, so its
// worktree file leaves the same way an untracked one does.
func discardTargetOf(f git.FileEntry) discardTarget {
	m0, m1 := files.RawMark(f, 0), files.RawMark(f, 1)
	return discardTarget{
		path:      strings.TrimSuffix(f.Path, "/"),
		orig:      f.Orig,
		staged:    m0 != ' ' && m0 != '?' && m0 != '!',
		untracked: m0 == '?' || m1 == '?',
		added:     m0 == 'A',
		marks:     f.Marks,
	}
}

// askDiscardTargets parks the confirm's set. Untracked and staged-new
// targets take the trash when the platform has one; the confirm's wording
// follows.
func (a *App) askDiscardTargets(t *workspaceTab, targets []discardTarget) {
	if t == nil || len(targets) == 0 || a.confirmOpen {
		return
	}
	// One same-device probe answers for the whole set; the trash lives on
	// the repository's filesystem. An added file already gone from the
	// worktree has nothing to move, so it never decides the probe.
	trash := false
	for i := range targets {
		tg := &targets[i]
		if !tg.untracked && !tg.added {
			continue
		}
		if _, err := os.Lstat(filepath.Join(t.root, filepath.FromSlash(tg.path))); err != nil {
			if tg.added {
				tg.gone = true
			}
			continue
		}
		trash = worktree.TrashAvailable(t.root, tg.path)
		break
	}
	a.mu.Lock()
	a.discardTargets = targets
	a.discardRoot = t.root
	a.discardTrash = trash
	// The one-file caption keeps the old probe's field truthful.
	a.confirmPath = ""
	if len(targets) == 1 {
		a.confirmPath = targets[0].path
	}
	a.confirmOpen = true
	a.mu.Unlock()
	a.invalidate()
}

// discardConfirmed runs the confirmed discard against the active tab.
// The set is re-verified against a fresh status first: a row that moved
// (staged, unstaged, deleted) after the dialog opened is refused rather
// than discarded from a stale snapshot.
func (a *App) discardConfirmed() {
	a.mu.Lock()
	targets, root, trash := a.discardTargets, a.discardRoot, a.discardTrash
	a.discardTargets, a.discardRoot, a.confirmPath, a.confirmOpen = nil, "", "", false
	a.mu.Unlock()
	t := a.tab()
	if t == nil || t.closed.Load() || len(targets) == 0 || root == "" || t.root != root {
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
		defer cancel()
		// An unsaved buffer on any target would be silently overwritten by
		// the restore; refuse instead.
		for _, tg := range targets {
			if p, dirty := t.dirtyUnder(tg.path); dirty {
				t.setErr("discard: save or close %s first", p)
				return
			}
		}
		freshStaged, freshUnstaged, err := b.Status(ctx)
		if err != nil {
			t.repoErr("discard", err)
			return
		}
		// Compare against the same merged shape the rows carried: an
		// untracked file reads " ?" here and in the list, even though
		// the backend's raw row spells "??".
		marks := make(map[string]string, len(freshStaged)+len(freshUnstaged))
		for _, f := range files.MergeChanges(freshStaged, freshUnstaged) {
			marks[strings.TrimSuffix(f.Path, "/")] = f.Marks
		}
		for _, tg := range targets {
			now, ok := marks[tg.path]
			if !ok || now != tg.marks {
				t.setErr("discard: %s changed in the working set; nothing was discarded", tg.path)
				return
			}
			if discardConflictMarks(now) {
				t.setErr("discard: %s has an unresolved conflict", tg.path)
				return
			}
			if !tg.untracked {
				// A tracked file replaced by a directory: restoring it would
				// delete children outside the selection.
				if fi, err := os.Lstat(filepath.Join(root, filepath.FromSlash(tg.path))); err == nil && fi.IsDir() {
					t.setErr("discard: %s is now a directory", tg.path)
					return
				}
			}
		}
		done := 0
		for _, tg := range targets {
			var err error
			switch {
			case tg.untracked:
				rel, rerr := worktree.Rel(tg.path)
				if rerr != nil {
					err = rerr
				} else if trash {
					err = worktree.Trash(root, rel)
				} else {
					err = os.RemoveAll(filepath.Join(root, filepath.FromSlash(rel)))
				}
			case tg.added && tg.gone:
				// The worktree copy went; only the index entry is left.
				err = b.Unstage(ctx, tg.path, tg.orig)
			case tg.added && trash:
				// A staged addition has no HEAD copy: unstage it, then move
				// the worktree file to the trash instead of deleting it.
				if err = b.Unstage(ctx, tg.path, tg.orig); err == nil {
					rel, rerr := worktree.Rel(tg.path)
					if rerr != nil {
						err = rerr
					} else {
						err = worktree.Trash(root, rel)
					}
				}
			default:
				err = b.Discard(ctx, tg.path, tg.orig, tg.staged)
			}
			if err != nil {
				if done > 0 {
					a.toastDesc("error", i18n.Sprintf("Discarded %d of %d files", done, len(targets)),
						fmt.Sprintf("%s: %v", tg.path, err))
				} else {
					t.repoErr("discard "+tg.path, err)
				}
				t.loadStatus()
				return
			}
			done++
		}
		// Drop the landed diff when it names a discarded pair; the next
		// frame re-aims the face and re-reads it.
		t.mu.Lock()
		for _, tg := range targets {
			for _, key := range []string{diffKey(tg.path, true), diffKey(tg.path, false), diffAll.key(tg.path)} {
				if t.diffFile == key {
					t.diff, t.diffFile, t.diffStaged = nil, "", false
				}
			}
		}
		t.mu.Unlock()
		a.toast("success", i18n.Sprintf("Discarded %d file%s", done, plural(done)))
		t.loadStatus()
	}()
}

// discardConfirmText words one confirm for the whole target set: what
// leaves the worktree, what leaves the index, and where an untracked
// file goes.
func discardConfirmText(targets []discardTarget, trash bool) (msg, verb string) {
	n := len(targets)
	tracked, staged, untracked, added, gone := 0, 0, 0, 0, 0
	for _, tg := range targets {
		switch {
		case tg.untracked:
			untracked++
		case tg.added:
			added++
			if tg.gone {
				gone++
			}
		default:
			tracked++
			if tg.staged {
				staged++
			}
		}
	}
	// A new file leaves rather than restores; only a platform without a
	// trash makes that a permanent delete.
	newFiles := untracked + added - gone
	verb = "Discard"
	if tracked == 0 && newFiles > 0 && !trash {
		verb = "Delete permanently"
	}
	if n == 1 {
		tg := targets[0]
		switch {
		case tg.untracked && trash:
			return i18n.Sprintf("Discard new file %v? It moves to the Trash.", tg.path), verb
		case tg.untracked:
			return i18n.Sprintf("Delete new file %v permanently? Its content cannot be recovered.", tg.path), verb
		case tg.added && tg.gone:
			return i18n.Sprintf("Discard new file %v? Only its index entry is left.", tg.path), verb
		case tg.added && trash:
			return i18n.Sprintf("Discard new file %v? It moves to the Trash.", tg.path), verb
		case tg.added:
			return i18n.Sprintf("Delete new file %v permanently? Its content cannot be recovered.", tg.path), verb
		case tg.staged:
			return i18n.Sprintf("Discard changes to %v? The edits leave the worktree and the index for good.", tg.path), verb
		default:
			return i18n.Sprintf("Discard changes to %v? The edits leave the worktree for good.", tg.path), verb
		}
	}
	msg = i18n.Sprintf("Discard the changes to %d files? The edits leave the worktree for good.", n)
	if staged > 0 {
		msg += " " + i18n.T("The staged edits leave the index too.")
	}
	switch {
	case newFiles > 0 && trash:
		msg += i18n.Sprintf(" %d new %s %s to the Trash.", newFiles, plural2(newFiles, "file", "files"),
			map[bool]string{true: "moves", false: "move"}[newFiles == 1])
	case newFiles > 0:
		msg += i18n.Sprintf(" %d new %s %s deleted permanently and cannot be recovered.", newFiles, plural2(newFiles, "file", "files"),
			map[bool]string{true: "is", false: "are"}[newFiles == 1])
	}
	return msg, verb
}

// plural2 picks the singular word for one.
func plural2(n int, one, many string) string {
	if n == 1 {
		return i18n.T(one)
	}
	return i18n.T(many)
}

// discardConflictMarks reports an unresolved merge state: git and zeta
// both spell it with a U, or with an AA/DD pair.
func discardConflictMarks(marks string) bool {
	return strings.ContainsRune(marks, 'U') || marks == "AA" || marks == "DD"
}
