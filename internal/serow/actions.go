package serow

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/worktree"
)

// ---- actions (workspaceTab receivers) ----

// amendLast rewords the tip with the composer's draft. The tip amend
// mode was entered on is checked first: a HEAD move under the dialog
// refuses rather than rewording the wrong commit.
func (t *workspaceTab) amendLast(msg string) {
	if t.mergeSnapshot().Unresolved() > 0 {
		t.repoErr("amend", git.ErrConflictsUnresolved)
		return
	}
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
	wctx, wcancel := t.commitCtx()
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
	keep := t.commitMsg.Peek()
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
	t.commitMsg.Set(msg)
	t.mu.Unlock()
	t.invalidate()
}

// cancelAmend restores the draft from before amend mode.
func (t *workspaceTab) cancelAmend() {
	t.mu.Lock()
	t.amending = false
	t.commitMsg.Set(t.draftBackup)
	t.draftBackup, t.amendBase = "", ""
	t.mu.Unlock()
	t.invalidate()
}

// undoLast soft-resets the tip back into the working set. expected is
// the hash the confirm named; a moved tip refuses rather than undoing
// the wrong commit. An empty draft takes the undone commit's message
// through putDraft, as this runs off the UI thread and the draft signal
// belongs to it.
func (t *workspaceTab) undoLast(expected string, putDraft func(string)) {
	t.mu.Lock()
	b := t.backend
	draft := t.commitMsg.Peek()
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
	t.mu.Unlock()
	if draft == "" && refill != "" {
		putDraft(refill) // the caller posts the draft write to the UI thread
	}
	// Use one refresh tail that also clears the tree caches.
	t.refreshAll()
}

// askUndo parks the window-level confirm's target: a sentence and the
// hash it names.
func (a *App) askUndo(subject, hash string) {
	a.mu.Lock()
	if a.confirm.undo.Peek() {
		a.mu.Unlock()
		return
	}
	a.confirm.undo.Set(true)
	a.confirm.undoSubject = subject
	a.confirm.undoHash = hash
	a.mu.Unlock()
	a.invalidate()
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
	if t.mergeSnapshot().Unresolved() > 0 {
		t.repoErr("commit", git.ErrConflictsUnresolved)
		return
	}
	t.mu.Lock()
	b := t.backend
	n := len(t.staged)
	opts := t.commitOpts
	if b == nil || t.committing != "" {
		t.mu.Unlock()
		return
	}
	t.committing = "…"
	t.mu.Unlock()
	t.invalidate()
	ctx, cancel := t.commitCtx()
	err := b.CommitStagedWith(ctx, strings.TrimSpace(msg), opts)
	cancel()
	if err != nil {
		t.repoErr("commit", err)
	} else {
		t.mu.Lock()
		t.clearCommitMsg = true
		t.commitOpts.AllowEmpty = false // one-shot: the next commit is ordinary
		t.mu.Unlock()
		if n == 0 {
			t.app.toast("success", "Committed an empty commit")
		} else {
			t.app.toast("success", i18n.Sprintf("Committed %d file%s", n, pluralSuffix(n)))
		}
	}
	t.mu.Lock()
	t.committing = ""
	t.mu.Unlock()
	t.refreshAll() // HEAD moved: the Files caches for the old one are history
}

// setCommitOpt flips one composer switch under the tab lock.
func (t *workspaceTab) setCommitOpt(fn func(*git.CommitOptions)) {
	t.mu.Lock()
	fn(&t.commitOpts)
	t.mu.Unlock()
	t.invalidate()
}

func (t *workspaceTab) setCommitAllowEmpty(on bool) {
	t.setCommitOpt(func(o *git.CommitOptions) { o.AllowEmpty = on })
}

func (t *workspaceTab) setCommitSign(on bool) {
	t.setCommitOpt(func(o *git.CommitOptions) { o.Sign = on })
}

func (t *workspaceTab) setCommitNoVerify(on bool) {
	t.setCommitOpt(func(o *git.CommitOptions) { o.NoVerify = on })
}

// setIncluded stages or unstages the whole working set, then refreshes.
func (t *workspaceTab) setIncluded(rows []git.FileEntry, included bool) {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	merge := t.mergeSnapshot()
	skipped := 0
	for _, f := range rows {
		if included {
			// A conflict row is staged by its own resolver's Mark
			// resolved, never by a bulk checkbox: staging markers here
			// would silently declare them resolved.
			if _, conflict := merge.Find(f.Path); conflict {
				skipped++
				continue
			}
		}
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
	if skipped > 0 {
		t.app.toast("info", "Resolve conflicts in their editor first")
	}
	t.loadStatus()
}

// stageFile stages one file's changes, then refreshes the sections.
func (t *workspaceTab) stageFile(path string) {
	if t.conflictPath(path) {
		t.app.toast("info", "Resolve conflicts in their editor first")
		return
	}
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
	if t.conflictPath(path) {
		// reset HEAD on an unmerged path throws git's stages away.
		t.app.toast("info", "Resolve conflicts in their editor first")
		return
	}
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
	if t == nil || len(targets) == 0 || a.confirm.open.Peek() {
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
	a.confirm.discardTargets = targets
	a.confirm.discardRoot = t.root
	a.confirm.discardTrash = trash
	// The one-file caption keeps the old probe's field truthful.
	a.confirm.path = ""
	if len(targets) == 1 {
		a.confirm.path = targets[0].path
	}
	a.confirm.open.Set(true)
	a.mu.Unlock()
	a.invalidate()
}

// discardConfirmed runs the confirmed discard against the active tab.
// The set is re-verified against a fresh status first: a row that moved
// (staged, unstaged, deleted) after the dialog opened is refused rather
// than discarded from a stale snapshot.
func (a *App) discardConfirmed() {
	a.mu.Lock()
	targets, root, trash := a.confirm.discardTargets, a.confirm.discardRoot, a.confirm.discardTrash
	a.confirm.discardTargets, a.confirm.discardRoot, a.confirm.path = nil, "", ""
	a.confirm.open.Set(false)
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
		// the restore; a row that moved after the dialog opened is refused
		// rather than discarded from a stale snapshot.
		if msg, ok := t.discardVerify(ctx, b, root, targets); !ok {
			return
		} else if msg != "" {
			t.setErr("%s", msg)
			return
		}
		done := 0
		for _, tg := range targets {
			if err := discardOne(ctx, b, root, trash, tg); err != nil {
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
		t.dropDiscardedDiffs(targets)
		a.toast("success", i18n.Sprintf("Discarded %d file%s", done, pluralSuffix(done)))
		t.loadStatus()
	}()
}

// discardVerify refuses the confirm when a target has an unsaved buffer,
// moved since the dialog opened, or sits in a merge conflict. It returns
// the banner sentence to show; ok false means the check itself aborted
// (the error already landed).
func (t *workspaceTab) discardVerify(ctx context.Context, b git.RepoBackend, root string, targets []discardTarget) (string, bool) {
	for _, tg := range targets {
		if p, dirty := t.dirtyUnder(tg.path); dirty {
			return fmt.Sprintf("discard: save or close %s first", p), true
		}
	}
	freshStaged, freshUnstaged, err := b.Status(ctx)
	if err != nil {
		t.repoErr("discard", err)
		return "", false
	}
	// Compare against the same merged shape the rows carried: an
	// untracked file reads " ?" here and in the list, even though the
	// backend's raw row spells "??".
	marks := make(map[string]string, len(freshStaged)+len(freshUnstaged))
	files.WalkChanges(freshStaged, freshUnstaged, func(path string, a, b byte, _ string) {
		ab := [2]byte{a, b}
		marks[strings.TrimSuffix(path, "/")] = string(ab[:])
	})
	for _, tg := range targets {
		now, ok := marks[tg.path]
		if !ok || now != tg.marks {
			return fmt.Sprintf("discard: %s changed in the working set; nothing was discarded", tg.path), true
		}
		if discardConflictMarks(now) {
			return fmt.Sprintf("discard: %s has an unresolved conflict", tg.path), true
		}
		if !tg.untracked {
			// A tracked file replaced by a directory: restoring it would
			// delete children outside the selection.
			if fi, err := os.Lstat(filepath.Join(root, filepath.FromSlash(tg.path))); err == nil && fi.IsDir() {
				return fmt.Sprintf("discard: %s is now a directory", tg.path), true
			}
		}
	}
	return "", true
}

// discardOne reverts one target: an untracked file leaves (to the trash
// when the platform has one), a staged addition leaves both sides, and a
// tracked file restores from HEAD.
func discardOne(ctx context.Context, b git.RepoBackend, root string, trash bool, tg discardTarget) error {
	switch {
	case tg.untracked:
		rel, err := worktree.Rel(tg.path)
		if err != nil {
			return err
		}
		if trash {
			return worktree.Trash(root, rel)
		}
		return os.RemoveAll(filepath.Join(root, filepath.FromSlash(rel)))
	case tg.added && tg.gone:
		// The worktree copy went; only the index entry is left.
		return b.Unstage(ctx, tg.path, tg.orig)
	case tg.added && trash:
		// A staged addition has no HEAD copy: unstage it, then move the
		// worktree file to the trash instead of deleting it.
		if err := b.Unstage(ctx, tg.path, tg.orig); err != nil {
			return err
		}
		rel, err := worktree.Rel(tg.path)
		if err != nil {
			return err
		}
		return worktree.Trash(root, rel)
	default:
		return b.Discard(ctx, tg.path, tg.orig, tg.staged)
	}
}

// dropDiscardedDiffs drops the landed diff when it names a discarded
// pair; the next frame re-aims the face and re-reads it.
func (t *workspaceTab) dropDiscardedDiffs(targets []discardTarget) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, tg := range targets {
		for _, key := range []string{diffKey(tg.path, true), diffKey(tg.path, false), diffAll.key(tg.path)} {
			if t.diffFile == key {
				t.diff, t.diffFile, t.diffStaged = nil, "", false
			}
		}
	}
}

// discardConfirmText words one confirm for the whole target set: what
// leaves the worktree, what leaves the index, and where an untracked
// file goes.
func discardConfirmText(targets []discardTarget, trash bool) (msg, verb string) {
	n := len(targets)
	tracked, staged, untracked, added, gone := discardTally(targets)
	// A new file leaves rather than restores; only a platform without a
	// trash makes that a permanent delete.
	newFiles := untracked + added - gone
	verb = "Discard"
	if tracked == 0 && newFiles > 0 && !trash {
		verb = "Delete permanently"
	}
	if n == 1 {
		return discardOneText(targets[0], trash), verb
	}
	msg = i18n.Sprintf("Discard the changes to %d files? The edits leave the worktree for good.", n)
	if staged > 0 {
		msg += " " + i18n.T("The staged edits leave the index too.")
	}
	switch {
	case newFiles > 0 && trash:
		msg += i18n.Sprintf(" %d new %s %s to the Trash.", newFiles, pluralWord(newFiles, "file", "files"),
			map[bool]string{true: "moves", false: "move"}[newFiles == 1])
	case newFiles > 0:
		msg += i18n.Sprintf(" %d new %s %s deleted permanently and cannot be recovered.", newFiles, pluralWord(newFiles, "file", "files"),
			map[bool]string{true: "is", false: "are"}[newFiles == 1])
	}
	return msg, verb
}

// discardTally counts the target set's shapes, which word the confirm.
func discardTally(targets []discardTarget) (tracked, staged, untracked, added, gone int) {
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
	return
}

// discardOneText words the confirm for one target: a new file leaves
// (the trash keeps it) while a tracked file's edits leave for good.
func discardOneText(tg discardTarget, trash bool) string {
	switch {
	case tg.untracked && trash:
		return i18n.Sprintf("Discard new file %v? It moves to the Trash.", tg.path)
	case tg.untracked:
		return i18n.Sprintf("Delete new file %v permanently? Its content cannot be recovered.", tg.path)
	case tg.added && tg.gone:
		return i18n.Sprintf("Discard new file %v? Only its index entry is left.", tg.path)
	case tg.added && trash:
		return i18n.Sprintf("Discard new file %v? It moves to the Trash.", tg.path)
	case tg.added:
		return i18n.Sprintf("Delete new file %v permanently? Its content cannot be recovered.", tg.path)
	case tg.staged:
		return i18n.Sprintf("Discard changes to %v? The edits leave the worktree and the index for good.", tg.path)
	default:
		return i18n.Sprintf("Discard changes to %v? The edits leave the worktree for good.", tg.path)
	}
}

// pluralWord picks the singular or plural word for n.
func pluralWord(n int, one, many string) string {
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
