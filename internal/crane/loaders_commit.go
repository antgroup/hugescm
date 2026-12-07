package crane

// loaders_commit.go holds the commit detail's changeset and patch
// loaders, the composer's snapshots and their aim helpers.

import (
	"strings"

	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/diff"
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
		for _, r := range t.fileHistRows {
			if r.Hash == pick || strings.HasPrefix(r.Hash, pick) {
				if len(r.Parents) > 0 {
					parent = r.Parents[0]
				}
				break
			}
		}
	} else {
		for _, cm := range t.graphData.c {
			if cm.Hash == pick || strings.HasPrefix(cm.Hash, pick) {
				if len(cm.Parents) > 0 {
					parent = cm.Parents[0]
				}
				break
			}
		}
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
	t.invalidate()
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
	defer t.invalidate()
	ctx, cancel := t.readCtx()
	defer cancel()

	// Two-sided feeding: first parent versus the commit; a root diffs empty.
	var oldC []byte
	var oldMiss, oldBin, oldTr bool
	var oldSize int64
	if parent != "" {
		var err error
		if oldC, oldMiss, oldBin, oldTr, oldSize, err = b.ReadBlobAt(ctx, parent, path, git.MaxReaderBytes); err != nil {
			t.mu.Lock()
			t.commitPatchBusy = ""
			t.mu.Unlock()
			t.repoErr("commit diff "+path, err)
			return
		}
	} else {
		oldMiss = true
	}
	newC, newMiss, newBin, newTr, newSize, err := b.ReadBlobAt(ctx, hash, path, git.MaxReaderBytes)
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
	pd := diff.NewPair(oldC, newC, oldMiss, oldBin, oldTr, newMiss, newBin, newTr, oldSize, newSize)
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
