package serow

// loaders_commit.go holds the commit detail's changeset and patch
// loaders, the composer's snapshots and their aim helpers.

import (
	"strings"

	"github.com/antgroup/hugescm/internal/diff"
	"github.com/antgroup/hugescm/internal/serow/git"
)

// loadCommitFiles loads the picked commit's changeset for the detail
// card.
func (t *workspaceTab) loadCommitFiles() {
	if t.closed.Load() {
		return
	}
	// The aim and the parent lookup share one critical section.
	t.mu.Lock()
	b := t.backend
	inLane := t.viewSel == viewFiles && t.fileHistPath != "" && t.fileHistSel != ""
	pick := t.selCommit
	if inLane {
		pick = t.fileHistSel
	} else if pick == "" && t.tipOK {
		// The empty pick is the auto-repose: aim at the tip, not at a
		// search's first match.
		pick = t.tip.Hash
	}
	aimed := t.commitFilesFor
	var parent string
	if inLane {
		parent = commitParentFor(pick, t.fileHistRows)
	} else {
		parent = commitParentFor(pick, t.graphData.c)
	}
	t.mu.Unlock()
	if b == nil || pick == "" || pick == aimed {
		return
	}
	t.mu.Lock()
	t.commitFilesFor = pick
	t.mu.Unlock()
	ctx, cancel := t.readCtx()
	files, err := b.CommitFiles(ctx, pick, parent)
	cancel()
	if err != nil {
		t.repoErr("commit files "+pick, err)
	}
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	switch err {
	case nil:
		if pick == t.commitFilesFor {
			t.commitFiles, t.commitFilesLoadedFor = files, pick
		}
	default:
		// A failed pick is served with nothing; the next pick re-aims.
		t.commitFiles, t.commitFilesLoadedFor = nil, ""
	}
	t.mu.Unlock()
	t.publishCommit()
}

// commitParentFor locates one commit's first parent among the loaded rows.
func commitParentFor(hash string, rows []git.CommitRow) string {
	for _, r := range rows {
		if r.Hash == hash || strings.HasPrefix(r.Hash, hash) {
			if len(r.Parents) > 0 {
				return r.Parents[0]
			}
			return ""
		}
	}
	return ""
}

// loadCommitPatch loads the opened file's patch.
func (t *workspaceTab) loadCommitPatch() {
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	b := t.backend
	hash, path := t.selCommit, t.selCommitFile
	key := hash + "\x00" + path
	busy := t.commitPatchBusy
	landed := t.commitPatchKey == key
	t.mu.Unlock()
	if b == nil || path == "" || landed || busy != "" {
		return
	}
	parent := ""
	if p, ok := t.commitByHash(hash); ok && len(p.Parents) > 0 {
		parent = p.Parents[0]
	}
	t.mu.Lock()
	t.commitPatchBusy = key
	t.mu.Unlock()
	defer t.publishCommit()
	ctx, cancel := t.readCtx()
	defer cancel()

	// Two-sided feeding: first parent versus the commit; a root diffs empty.
	var oldBlob git.Blob
	if parent != "" {
		var err error
		if oldBlob, err = b.ReadBlobAt(ctx, parent, path, git.MaxReaderBytes); err != nil {
			t.mu.Lock()
			t.commitPatchBusy = ""
			t.mu.Unlock()
			t.repoErr("commit diff "+path, err)
			return
		}
	} else {
		oldBlob.Missing = true
	}
	newBlob, err := b.ReadBlobAt(ctx, hash, path, git.MaxReaderBytes)
	if err != nil {
		t.mu.Lock()
		t.commitPatchBusy = ""
		t.mu.Unlock()
		t.repoErr("commit diff "+path, err)
		return
	}
	if t.closed.Load() {
		return
	}
	pd := diff.NewPair(diffSide(oldBlob), diffSide(newBlob))
	t.mu.Lock()
	t.commitPatchBusy = ""
	if key == t.selCommit+"\x00"+t.selCommitFile {
		t.commitPatch, t.commitPatchKey = pd, key
	}
	t.mu.Unlock()
}

// wantCommitPatch keeps the landed patch aimed at the opened file.
func (a *App) wantCommitPatch(t *workspaceTab) {
	t.mu.Lock()
	path := t.selCommitFile
	key := t.selCommit + "\x00" + path
	busy := t.commitPatchBusy
	t.mu.Unlock()
	if path == "" || busy != "" || t.commitPatchKey == key {
		return
	}
	go t.loadCommitPatch()
}

// commitPatchSnapshot hands the pane the landed patch for the current
// pick.
func (t *workspaceTab) commitPatchSnapshot() *diff.Pair {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.commitPatchKey == "" || t.commitPatchKey != t.selCommit+"\x00"+t.selCommitFile {
		return nil
	}
	return t.commitPatch
}

// amendingNow is the composer's read of amend mode.
func (t *workspaceTab) amendingNow() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.amending
}

// committingNow is the composer's locked read of the in-flight flag.
func (t *workspaceTab) committingNow() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.committing != ""
}

// commitOptionsHeadNeeded reports the clean-tree case where the composer
// is hidden yet Allow empty should stay reachable: no staged rows, no
// draft, Allow empty off, and the backend can take an empty commit.
func (t *workspaceTab) commitOptionsHeadNeeded() bool {
	if t == nil || !t.statusLoadedNow() {
		return false
	}
	if b := t.remoteBackend(); b == nil || !b.CanEmptyCommit() {
		return false
	}
	if t.commitOptsNow().AllowEmpty || strings.TrimSpace(t.commitMsg.Peek()) != "" {
		return false
	}
	return len(t.stagedSnapshot()) == 0
}

// commitOptsNow snapshots the composer's commit switches.
func (t *workspaceTab) commitOptsNow() git.CommitOptions {
	if t == nil {
		return git.CommitOptions{}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.commitOpts
}

// loadCommitTemplate reads git's commit.template once at open and parks
// it for the frame to seed into an empty draft (commitTemplateTick).
func (t *workspaceTab) loadCommitTemplate() {
	if t == nil || t.closed.Load() {
		return
	}
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := t.readCtx()
	tpl, err := b.CommitTemplate(ctx)
	cancel()
	if err != nil || strings.TrimSpace(tpl) == "" || t.closed.Load() {
		return
	}
	t.mu.Lock()
	t.commitTemplate = tpl
	t.mu.Unlock()
	t.app.wake()
}

// commitTemplateTick seeds a landed commit template into an empty draft
// on the frame, before the page decides whether the composer shows.
func (a *App) commitTemplateTick() {
	t := a.tab()
	if t == nil {
		return
	}
	t.mu.Lock()
	tpl := t.commitTemplate
	t.commitTemplate = ""
	t.mu.Unlock()
	if strings.TrimSpace(tpl) == "" {
		return
	}
	if strings.TrimSpace(t.commitMsg.Peek()) == "" {
		t.commitMsg.Set(tpl)
		a.invalidate()
	}
}

func (t *workspaceTab) commitClears() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	cleared := t.clearCommitMsg
	t.clearCommitMsg = false
	t.mu.Unlock()
	return cleared
}
