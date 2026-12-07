package crane

import (
	"strings"

	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/diff"
)

// ---- the file-history lane ----

// fileHistState hands the UI thread the lane's scalars in one lock.
func (t *workspaceTab) fileHistState() (path, sel string, patchOpen bool) {
	if t == nil {
		return "", "", false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.fileHistPath, t.fileHistSel, t.fileHistPatchOpen
}

// fileHistRowByHash reads the walk's rows for one hash.
func (t *workspaceTab) fileHistRowByHash(hash string) (git.CommitRow, bool) {
	if t == nil || hash == "" {
		return git.CommitRow{}, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, r := range t.fileHistRows {
		if r.Hash == hash || strings.HasPrefix(r.Hash, hash) {
			return r, true
		}
	}
	return git.CommitRow{}, false
}

// bindFileHistory plants the lane for the reader's current pick.
func (t *workspaceTab) bindFileHistory() {
	t.mu.Lock()
	if t.selPath != "" {
		t.fileHistPath = t.selPath
		t.fileHistSel, t.fileHistPatchOpen, t.fileHistFailed = "", false, false
	}
	t.mu.Unlock()
}

// wantFileHistory keeps the walk aimed at the binding's key.
func (a *App) wantFileHistory(t *workspaceTab) {
	if t == nil {
		return
	}
	// The aim-and-occupy read is one critical section.
	t.mu.Lock()
	head, path := t.treeHead, t.fileHistPath
	key := head + "\x00" + path
	occupied := path == "" || head == "" || t.fileHistBusyKey == key || t.fileHistKey == key
	failed := t.fileHistFailed
	if !occupied && !failed {
		t.fileHistBusyKey = key
	}
	t.mu.Unlock()
	if occupied || failed {
		return
	}
	go t.loadFileHistory(head, path)
}

// loadFileHistory runs one FileCommits walk and lands the rows.
func (t *workspaceTab) loadFileHistory(head, path string) {
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil || head == "" || path == "" {
		t.mu.Lock()
		t.fileHistBusyKey = ""
		t.mu.Unlock()
		return
	}
	defer t.invalidate()

	ctx, cancel := t.readCtx()
	rows, err := b.FileCommits(ctx, path, 200)
	if err != nil {
		cancel()
		t.mu.Lock()
		t.fileHistBusyKey = ""
		t.fileHistFailed = true
		t.mu.Unlock()
		t.repoErr("file history "+path, err)
		return
	}
	// Ref chips join before the walk publishes.
	refs, refErr := b.RefDecorations(ctx)
	cancel()
	if refErr == nil {
		for i := range rows {
			rows[i].Refs = refs[rows[i].Hash]
		}
	}
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	t.fileHistBusyKey = ""
	if t.fileHistPath == path && t.treeHead == head {
		t.fileHistRows, t.fileHistKey = rows, head+"\x00"+path
	}
	t.mu.Unlock()
}

// The narrow diff lane keeps its own key fields, separate from the
// changeset cache.

// fileHistPatchSnapshot hands the pane the landed patch for the pick.
func (t *workspaceTab) fileHistPatchSnapshot() *diff.Pair {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.fileHistPatchKey == "" || t.fileHistPatchKey != t.fileHistSel+"\x00"+t.selPath {
		return nil
	}
	return t.fileHistPatch
}

// loadFileHistPatch loads the lane's narrowed patch.
func (t *workspaceTab) loadFileHistPatch(hash, path string) {
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	b := t.backend
	key := hash + "\x00" + path
	t.mu.Unlock()
	if b == nil || hash == "" || path == "" {
		return
	}
	parent := ""
	if p, ok := t.fileHistRowByHash(hash); ok && len(p.Parents) > 0 {
		parent = p.Parents[0]
	}
	t.mu.Lock()
	t.fileHistPatchBusy = key
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		t.fileHistPatchBusy = ""
		t.mu.Unlock()
		t.invalidate()
	}()
	ctx, cancel := t.readCtx()
	defer cancel()

	// Two-sided feeding: first parent versus the commit.
	var oldC []byte
	var oldMiss, oldBin, oldTr bool
	var oldSize int64
	if parent != "" {
		var oerr error
		if oldC, oldMiss, oldBin, oldTr, oldSize, oerr = b.ReadBlobAt(ctx, parent, path, git.MaxReaderBytes); oerr != nil {
			// One banner; the pane's body keeps its skeleton.
			t.repoErr("file history diff "+path, oerr)
			return
		}
	} else {
		oldMiss = true
	}
	newC, newMiss, newBin, newTr, newSize, nerr := b.ReadBlobAt(ctx, hash, path, git.MaxReaderBytes)
	if nerr != nil {
		t.repoErr("file history diff "+path, nerr)
		return
	}
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	if t.fileHistSel == hash && t.selPath == path {
		t.fileHistPatch = diff.NewPair(oldC, newC, oldMiss, oldBin, oldTr, newMiss, newBin, newTr, oldSize, newSize)
		t.fileHistPatchKey = key
	}
	t.mu.Unlock()
}

// wantFileHistPatch triggers the patch loader on a moved pick.
func (a *App) wantFileHistPatch(t *workspaceTab) {
	if t == nil {
		return
	}
	t.mu.Lock()
	path, hash, landed := t.selPath, t.fileHistSel, t.fileHistPatchKey
	occupied := hash == "" || path == "" || t.fileHistPatchBusy != ""
	if !occupied && landed != hash+"\x00"+path {
		t.fileHistPatchBusy = hash + "\x00" + path
	} else {
		occupied = true
	}
	t.mu.Unlock()
	if occupied {
		return
	}
	go t.loadFileHistPatch(hash, path)
}
