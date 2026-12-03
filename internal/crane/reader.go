package crane

import (
	"fmt"
	"sync"
	"sync/atomic"
)

// ---- Files view: the reader ----
// parkReaderEdits flushes the fallback reader's dirty buffer before
// selPath moves away from it: navigating to another file must not drop
// text typed into the reader face.
func (a *App) parkReaderEdits(t *workspaceTab, next string) {
	a.writeReaderBuffer(t, next, true)
}

// flushReaderEdits writes the reader's own buffer (same path) before a
// code tab supersedes the face, so opening the tab never abandons the
// typed text.
func (a *App) flushReaderEdits(t *workspaceTab, path string) {
	a.writeReaderBuffer(t, path, false)
}

// writeReaderBuffer writes the reader's dirty buffer for one path. A
// moving flush requires the buffer's path to differ from next (the aim
// is leaving it); a same-path flush requires it to match. The write runs
// off the frame; a failure lands on the error banner like every backend
// error, and the cached doc plus any clean code tab on that path re-read
// so the saved text is what the window shows.
func (a *App) writeReaderBuffer(t *workspaceTab, next string, moving bool) {
	if t == nil {
		return
	}
	t.mu.Lock()
	st := t.readerEditor
	key := t.readerListKey
	old := readerKeyPath(key)
	if key == "" || old == "" || st == nil || st.ReadOnly ||
		st.Buffer.Version() == t.readerSavedAt() || key == t.readerFlushKey ||
		(moving && old == next) || (!moving && old != next) {
		t.mu.Unlock()
		return
	}
	snap := st.Buffer.Snapshot()
	b := t.backend
	base := t.readerBase
	t.readerFlushKey = key // one write per buffer at a time
	t.mu.Unlock()
	if b == nil {
		t.mu.Lock()
		if t.readerFlushKey == key {
			t.readerFlushKey = ""
		}
		t.mu.Unlock()
		return
	}
	content, ver := bufferBytes(snap), snap.Version()
	go func() {
		ctx, cancel := t.writeCtx()
		err := b.WriteFileChecked(ctx, old, content, base)
		cancel()
		if err != nil {
			t.mu.Lock()
			if t.readerFlushKey == key {
				t.readerFlushKey = ""
			}
			t.mu.Unlock()
			if !t.closed.Load() {
				if a.raiseSaveConflict(b, "", true, key, old, content, ver, err) {
					return
				}
				t.repoErr("save "+old, err)
			}
			return
		}
		t.mu.Lock()
		if t.readerFlushKey == key {
			t.readerFlushKey = ""
		}
		if t.readerEditor == st && t.readerListKey == key {
			atomic.StoreUint64(&t.readerSavedVer, ver)
			t.readerBase = fileStamp(content)
			// The cached doc still holds the pre-save text; drop it and
			// let the frame rebuild a clean code tab on the same path (the
			// face mutates its editor on the UI thread, so only a path
			// marker moves here).
			t.forgetDoc(key)
			t.readerFlushedPath = old
		}
		t.mu.Unlock()
		t.loadStatus()
		a.invalidate()
	}()
}

// reloadFlushedTab rebuilds a clean code tab whose file the reader's
// flush rewrote, so the face re-reads the saved text instead of keeping
// the pre-save buffer. Runs on the frame; the flush only moves a marker.
func (t *workspaceTab) reloadFlushedTab(ft *fileTab) {
	if t == nil || ft == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.readerFlushedPath == "" || t.readerFlushedPath != ft.path {
		return
	}
	t.readerFlushedPath = ""
	// A tab with edits of its own keeps them: the flushed text is already
	// on disk beside them.
	if ft.ed != nil && !ft.dirty() {
		ft.ed, ft.edKey = nil, ""
	}
}

// wantReader keeps the landed doc aimed at the picked file. The read
// itself is worktree-first, so an unborn HEAD (or a probe still in
// flight) does not hold it back: the HEAD text only feeds the change
// bar, and wantTreeHead keeps asking for it separately.
func (a *App) wantReader(t *workspaceTab, path string) {
	if t == nil || path == "" {
		return
	}
	// The aim-and-occupy read is one locked look.
	t.mu.Lock()
	head := t.treeHead
	key := readerKey(head, path)
	occupied := t.readerKey == key || t.readerBusy != ""
	failed := t.readerFailed == key
	t.mu.Unlock()
	if head == "" {
		a.wantTreeHead(t)
	}
	if occupied || (failed && a.errMsg() != "") {
		return
	}
	go t.loadReaderDoc(head)
}

// readerFailedKey names the key whose load last errored.
func (t *workspaceTab) readerFailedKey() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.failedReaderKey()
}

// readerSnapshot hands the pane the landed doc for the current pick.
func (t *workspaceTab) readerSnapshot(head, path string) *readerDoc {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.docFor(head, path)
}

// readerBusyNow is the pane's busy read.
func (t *workspaceTab) readerBusyNow() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.busyReading()
}

// loadReaderDoc reads the picked path's blob, consulting the doc cache.
func (t *workspaceTab) loadReaderDoc(head string) {
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	b := t.backend
	path := t.selPath
	key := readerKey(head, path)
	if b == nil || path == "" {
		t.mu.Unlock()
		return
	}
	// Claim the busy slot and read the cache in one critical section.
	if t.readerBusy != "" {
		t.mu.Unlock()
		return
	}
	t.readerBusy = key
	doc, cached := t.treeDocs[key]
	t.mu.Unlock()
	defer t.invalidate()

	if !cached {
		// Worktree-first read with HEAD's text as the change-bar base.
		// The two reads are independent; ask for both at once. On a
		// worktree miss HEAD's blob is also the fallback content.
		ctx, cancel := t.readCtx()
		defer cancel()
		type readSide struct {
			content                []byte
			missing, binary, trunc bool
			size                   int64
			err                    error
		}
		var wt, hd readSide
		var wg sync.WaitGroup
		wg.Go(func() {
			wt.content, wt.missing, wt.binary, wt.trunc, wt.size, wt.err =
				b.ReadBlobAt(ctx, "", path, maxReaderBytes)
		})
		// An unborn HEAD has no committed side to ask for.
		if head != "" {
			wg.Go(func() {
				hd.content, hd.missing, hd.binary, hd.trunc, hd.size, hd.err =
					b.ReadBlobAt(ctx, "HEAD", path, maxReaderBytes)
			})
		}
		wg.Wait()
		if wt.err == nil && wt.missing {
			switch {
			case head == "":
				wt.err = fmt.Errorf("%s: not a file in the worktree", path)
			case hd.err != nil:
				wt.err = hd.err
			case hd.missing:
				wt.err = fmt.Errorf("%s: not a file in the HEAD tree", path)
			}
		}
		if wt.err != nil {
			t.mu.Lock()
			t.readerBusy = ""
			t.readerFailed = key
			t.mu.Unlock()
			t.repoErr("Cannot read "+path, wt.err)
			return
		}
		if wt.missing {
			doc = newReaderDoc(path, head, hd.content, hd.binary, hd.trunc, hd.size)
		} else {
			doc = newReaderDoc(path, head, wt.content, wt.binary, wt.trunc, wt.size)
			doc.FromWorktree = true
			// HEAD's text rides along for the gutter; a failure just skips bars.
			// The raw text (line endings included) matches the buffer's own
			// text, so an unchanged file shows no change bar.
			if hd.err == nil && !hd.missing {
				doc.DiffBase = string(hd.content)
			}
		}
		// A binary gets its hex dump here, on the loader.
		rawRev := ""
		if wt.missing {
			rawRev = "HEAD"
		}
		if merr := attachMediaDoc(ctx, b, doc, rawRev); merr != nil {
			t.mu.Lock()
			t.readerBusy = ""
			t.readerFailed = key
			t.mu.Unlock()
			t.repoErr("Cannot read "+path, merr)
			return
		}
	}
	if t.closed.Load() {
		return // the tab left while the reads ran
	}
	t.mu.Lock()
	if t.treeDocs == nil {
		t.treeDocs = map[string]*readerDoc{}
	}
	t.treeDocs[key] = doc
	// Land only while the aim still holds.
	if t.selPath == path && t.treeHead == head {
		t.readerDoc, t.readerKey, t.readerFailed = doc, key, ""
	}
	t.readerBusy = ""
	t.mu.Unlock()
}
