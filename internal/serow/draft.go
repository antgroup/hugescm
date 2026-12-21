package serow

// draft.go owns hot exit: unsaved buffers ride the session file as
// drafts, so a crash restores them as dirty tabs. Drafts are cheap to
// fingerprint per frame and copied only on the write that follows an
// edit boundary.

import (
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/session"
)

// draftOf returns a code tab's unsaved text for the session, or nil.
// The caller holds t.mu; budget tracks the tab's total draft bytes.
func (t *workspaceTab) draftOf(ft *fileTab, budget *int) (*string, string) {
	if ft.pendingDraft != nil {
		if !draftFits(*ft.pendingDraft, budget) {
			return nil, ""
		}
		return ft.pendingDraft, ft.pendingBase
	}
	if ft.ed == nil || !ft.dirty() {
		return nil, ""
	}
	text := bufferString(ft.ed.Buffer)
	if !draftFits(text, budget) {
		return nil, ""
	}
	return &text, ft.base
}

// readerDraft returns the Files reader's unsaved text, or nil.
func (t *workspaceTab) readerDraft(budget *int) (*string, string) {
	if t.pendingReaderDraft != nil {
		if !draftFits(*t.pendingReaderDraft, budget) {
			return nil, ""
		}
		return t.pendingReaderDraft, t.pendingReaderBase
	}
	if t.readerEditor == nil || t.readerEditor.ReadOnly || t.readerListKey == "" ||
		t.selPath == "" || t.readerEditor.Buffer.Version() == t.readerSavedAt() {
		return nil, ""
	}
	text := bufferString(t.readerEditor.Buffer)
	if !draftFits(text, budget) {
		return nil, ""
	}
	return &text, t.readerBase
}

// draftFits spends budget for text; false leaves the draft out of the
// session (the disk copy is still there).
func draftFits(text string, budget *int) bool {
	if len(text) > session.MaxDraftBytes || *budget+len(text) > session.MaxDraftTotal {
		return false
	}
	*budget += len(text)
	return true
}

// applyFileDraft overlays a recovered code-tab draft once its editor
// lands. The stored baseline wins over the freshly read disk stamp, so
// a save after the restore still notices an external change.
func (t *workspaceTab) applyFileDraft(ft *fileTab) {
	if t == nil || ft == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if ft.pendingDraft == nil || ft.ed == nil {
		return
	}
	text := *ft.pendingDraft
	base := ft.pendingBase
	caret := ft.draftCaret
	ft.pendingDraft, ft.pendingBase, ft.draftCaret = nil, "", nil
	if text == bufferString(ft.ed.Buffer) {
		return // the disk already holds it; nothing to recover
	}
	ft.ed.Buffer.Set(text)
	if base != "" {
		ft.base = base
	}
	// Set replaces the whole text and moves the caret to its end; put the
	// session's caret back over the recovered buffer.
	if caret != nil {
		ft.ed.GoTo(editor.Pos{Line: caret.line, Col: caret.col})
		ft.ed.SetScrollY(float64(caret.scrollY))
	}
}

// applyReaderDraftTo overlays the Files reader's recovered draft when
// the target file's editor lands. path is the doc the reader shows.
func (t *workspaceTab) applyReaderDraftTo(path, key string) {
	if t == nil || t.pendingReaderDraft == nil || t.readerEditor == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pendingReaderDraft == nil || t.readerEditor == nil {
		return
	}
	if path != t.pendingReaderPath || key != t.readerListKey {
		return
	}
	text := *t.pendingReaderDraft
	base := t.pendingReaderBase
	t.pendingReaderDraft, t.pendingReaderBase = nil, ""
	if text != bufferString(t.readerEditor.Buffer) {
		t.readerEditor.Buffer.Set(text)
		if base != "" {
			t.readerBase = base
		}
	}
	t.readerBaseKey = key
}

// draftSignature is the per-frame fingerprint: buffer versions and
// baselines only, never the text.
func (a *App) draftSignature() string {
	var b strings.Builder
	for _, t := range a.tabsSnapshot() {
		if t == nil || t.closed.Load() {
			continue
		}
		t.mu.Lock()
		for i := range t.openFiles {
			ft := &t.openFiles[i]
			if ft.kind != fileCode {
				continue
			}
			if ft.pendingDraft != nil {
				b.WriteString(ft.path)
				b.WriteByte(0)
				b.WriteString("pending")
				b.WriteByte('\n')
				continue
			}
			if ft.ed != nil && ft.dirty() {
				b.WriteString(ft.path)
				b.WriteByte(0)
				b.WriteString(strconv.FormatUint(ft.ed.Buffer.Version(), 10))
				b.WriteByte(0)
				b.WriteString(ft.base)
				b.WriteByte('\n')
			}
		}
		if t.pendingReaderDraft != nil {
			b.WriteString("reader\x00")
			b.WriteString(t.pendingReaderPath)
			b.WriteString("\x00pending\n")
		} else if t.readerEditor != nil && !t.readerEditor.ReadOnly && t.readerListKey != "" &&
			t.selPath != "" && t.readerEditor.Buffer.Version() != t.readerSavedAt() {
			b.WriteString("reader\x00")
			b.WriteString(t.selPath)
			b.WriteByte(0)
			b.WriteString(strconv.FormatUint(t.readerEditor.Buffer.Version(), 10))
			b.WriteString("\x00")
			b.WriteString(t.readerBase)
			b.WriteByte('\n')
		}
		t.mu.Unlock()
	}
	return b.String()
}

// trackDrafts compares the fingerprint and schedules an idle write.
func (a *App) trackDrafts() {
	sig := a.draftSignature()
	a.mu.Lock()
	if sig == a.draftSig {
		a.mu.Unlock()
		return
	}
	a.draftSig = sig
	if a.draftTimer != nil {
		a.draftTimer.Stop()
	}
	a.draftGen++
	gen := a.draftGen
	a.draftTimer = time.AfterFunc(sessDelay, func() {
		a.mu.Lock()
		if a.draftGen == gen {
			a.draftDue = true
		}
		a.mu.Unlock()
		// Wake a frame for the flush; a save must not remake the page.
		a.wake()
	})
	a.mu.Unlock()
}

// flushDraftTick hands a due draft snapshot to the writer. The snapshot
// itself is taken here, on the UI thread; the write runs off-frame.
func (a *App) flushDraftTick() {
	a.mu.Lock()
	due, writing := a.draftDue, a.draftWriting
	if due && !writing {
		a.draftDue, a.draftWriting = false, true
	}
	a.mu.Unlock()
	if !due || writing {
		return
	}
	// The snapshot copies buffer text on the UI thread; the JSON encode
	// and the write stay off-frame.
	d := a.sessionSnapshotDrafts()
	go func() {
		a.writeSessionIfOpen(d)
		a.mu.Lock()
		a.draftWriting = false
		a.mu.Unlock()
		// The save changes nothing on screen; wake only so a draft that
		// went due during the write flushes on the next frame.
		a.wake()
	}()
}

// discardDrafts marks every dirty buffer saved without writing it: the
// user chose Discard, so the next session write must not resurrect it.
func (a *App) discardDrafts() {
	for _, t := range a.tabsSnapshot() {
		if t == nil {
			continue
		}
		t.mu.Lock()
		for i := range t.openFiles {
			ft := &t.openFiles[i]
			if ft.kind == fileCode && ft.ed != nil && ft.dirty() {
				ft.stampSaved(ft.ed.Buffer.Version())
			}
			ft.pendingDraft = nil
			ft.pendingBase = ""
			ft.draftCaret = nil
		}
		if t.readerEditor != nil && !t.readerEditor.ReadOnly &&
			t.readerEditor.Buffer.Version() != t.readerSavedAt() {
			atomic.StoreUint64(&t.readerSavedVer, t.readerEditor.Buffer.Version())
		}
		t.pendingReaderDraft = nil
		t.pendingReaderBase = ""
		t.mu.Unlock()
	}
}
