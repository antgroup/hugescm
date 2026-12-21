package serow

// discardlines.go owns the diff's selected-line discard: the header
// action, its confirm, the backend call and the clean-buffer refresh
// landing.

import (
	"sync/atomic"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/views"
)

// discardTabTarget is one clean code tab whose buffer refreshes after a
// line discard.
type discardTabTarget struct {
	ident string
	ver   uint64
}

// discardReloadLanding is the clean-buffer refresh delivered to the
// frame after a line discard rewrote the worktree.
type discardReloadLanding struct {
	root      string
	path      string
	content   []byte
	code      []discardTabTarget
	readerKey string
	readerVer uint64
}

// discardLinesMessage is the confirm's sentence: line range and the
// irreversibility warning.
func discardLinesMessage(path string, start, end int) string {
	if start == end {
		return i18n.Sprintf("Discard line %d of %s? The edit leaves the worktree for good and cannot be undone.", start+1, path)
	}
	return i18n.Sprintf("Discard lines %d–%d of %s? The edits leave the worktree for good and cannot be undone.", start+1, end+1, path)
}

// noteLineSelection reports a worktree diff's line selection: the
// header action only rebuilds when the selection appears or clears, not
// on every drag advance.
func (a *App) noteLineSelection(t *workspaceTab, key string, seat *views.DiffSeat, _ editor.DiffLineRange) {
	if t == nil || seat == nil || seat.State == nil {
		return
	}
	_, ok := seat.State.SelectedLines()
	if t.diffLineSelKey == key && t.diffLineSelOn == ok {
		return
	}
	t.diffLineSelKey, t.diffLineSelOn = key, ok
	a.invalidate()
}

// discardLinesAction draws the header's selected-line discard verb on
// the single-file worktree diff face; it is disabled until a range is
// selected and follows the narrow window rule the options button uses.
func (a *App) discardLinesAction(t *workspaceTab, ft *fileTab, path string, st *editor.DiffState, reveal bool, tk theme, sz metrics) {
	if t == nil || path == "" {
		return
	}
	key := diffKey(path, false)
	selOK := false
	if st != nil {
		_, selOK = st.SelectedLines()
	}
	t.diffLineSelKey, t.diffLineSelOn = key, selOK
	ui.Show(func() bool { return ui.Current().Size().Get().Width >= 900 }, func() {
		verb := "Discard selected lines…"
		btn := ui.ButtonBase().Key("diff-discard-lines "+path).
			Style(s.Radius(sz.RadiusS), s.Padding(sz.XS, sz.Gap)).
			Label(i18n.T(verb)).
			Disabled(!selOK)
		btn.Style(chrome.HoverFace(tk))
		btn.Children(func() {
			i18n.Text(verb).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
		})
		chrome.IntentReveal(btn, reveal)
		if st != nil && selOK {
			btn.OnClick(func() {
				a.askDiscardLines(t, path, st)
			})
		}
	})
}

// askDiscardLines parks the confirm for the diff state's current range.
func (a *App) askDiscardLines(t *workspaceTab, path string, st *editor.DiffState) {
	if t == nil || st == nil || path == "" {
		return
	}
	r, ok := st.SelectedLines()
	if !ok {
		return
	}
	if r.Start > r.End {
		r.Start, r.End = r.End, r.Start
	}
	a.mu.Lock()
	if a.confirm.lineDiscard.Peek() {
		a.mu.Unlock()
		return
	}
	a.confirm.lineRoot = t.root
	a.confirm.linePath = path
	a.confirm.lineNewSide = r.Side == editor.DiffNew
	a.confirm.lineStart, a.confirm.lineEnd = r.Start, r.End
	a.confirm.lineDiscard.Set(true)
	a.mu.Unlock()
	a.invalidate()
}

// discardLinesConfirmed runs the confirmed discard against the active
// tab after re-verifying the repository root.
func (a *App) discardLinesConfirmed() {
	a.mu.Lock()
	root, path := a.confirm.lineRoot, a.confirm.linePath
	newSide, start, end := a.confirm.lineNewSide, a.confirm.lineStart, a.confirm.lineEnd
	a.confirm.lineRoot, a.confirm.linePath = "", ""
	a.confirm.lineDiscard.Set(false)
	a.mu.Unlock()
	t := a.tab()
	if t == nil || t.closed.Load() || root == "" || t.root != root || path == "" {
		return
	}
	a.discardLines(t, path, newSide, start, end)
}

// discardLines reverts the selected lines off the frame, refreshes open
// clean buffers through discardReloadTick, and reloads the status/diff.
func (a *App) discardLines(t *workspaceTab, path string, newSide bool, start, end int) {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	if p, dirty := t.dirtyUnder(path); dirty {
		t.setErr("discard lines: save or close %s first", p)
		return
	}
	// Capture the clean buffer versions the reload will match.
	var code []discardTabTarget
	var readerKey string
	var readerVer uint64
	t.mu.Lock()
	for i := range t.openFiles {
		ft := &t.openFiles[i]
		if ft.kind != fileCode || ft.path != path || ft.ed == nil || ft.dirty() || ft.saving {
			continue
		}
		code = append(code, discardTabTarget{ident: fileTabIdent(ft), ver: ui.Untrack(ft.ed.Buffer.Version)})
	}
	if t.readerEditor != nil && !t.readerEditor.ReadOnly && files.KeyPath(t.readerListKey) == path &&
		t.readerEditor.Buffer.Version() == t.readerSavedAt() && t.readerFlushKey == "" {
		readerKey, readerVer = t.readerListKey, t.readerSavedAt()
	}
	t.mu.Unlock()

	go func() {
		ctx, cancel := t.writeCtx()
		err := b.RevertLines(ctx, path, newSide, start, end)
		var content []byte
		if err == nil && (len(code) > 0 || readerKey != "") {
			if blob, rerr := b.ReadBlobAt(ctx, "", path, git.MaxReaderBytes); rerr == nil &&
				!blob.Missing && !blob.Binary && !blob.Truncated {
				content = blob.Content
			}
		}
		cancel()
		if t.closed.Load() {
			return
		}
		if err != nil {
			t.repoErr("discard lines "+path, err)
			return
		}
		if content != nil {
			a.mu.Lock()
			a.discardReload = &discardReloadLanding{
				root: t.root, path: path, content: content,
				code: code, readerKey: readerKey, readerVer: readerVer,
			}
			a.mu.Unlock()
		}
		// Both diff keys' texts changed; drop the landed pair outright.
		t.mu.Lock()
		t.diff, t.diffFile = nil, ""
		t.mu.Unlock()
		t.loadStatus()
		if start == end {
			a.toast("success", i18n.Sprintf("Discarded line %d of %s", start+1, path))
		} else {
			a.toast("success", i18n.Sprintf("Discarded lines %d–%d of %s", start+1, end+1, path))
		}
	}()
}

// discardReloadTick hands clean buffers the rewritten file before the
// page builds. A buffer whose version moved (the user kept typing) is
// left alone rather than clobbered.
func (a *App) discardReloadTick() {
	a.mu.Lock()
	l := a.discardReload
	a.discardReload = nil
	a.mu.Unlock()
	if l == nil {
		return
	}
	t := a.tab()
	if t == nil || t.closed.Load() || t.root != l.root {
		return
	}
	text := string(l.content)
	stamp := git.Stamp(l.content)
	t.mu.Lock()
	for _, target := range l.code {
		ft := t.fileTabByIdent(target.ident)
		if ft == nil || ft.ed == nil || ft.dirty() || ft.saving ||
			ui.Untrack(ft.ed.Buffer.Version) != target.ver {
			continue
		}
		ft.ed.Buffer.Reset(text)
		ft.stampSaved(ft.ed.Buffer.Version())
		ft.base = stamp
	}
	if l.readerKey != "" && t.readerEditor != nil && t.readerListKey == l.readerKey &&
		!t.readerEditor.ReadOnly && t.readerFlushKey == "" &&
		ui.Untrack(t.readerEditor.Buffer.Version) == l.readerVer {
		t.readerEditor.Buffer.Reset(text)
		atomic.StoreUint64(&t.readerSavedVer, ui.Untrack(t.readerEditor.Buffer.Version))
		t.readerBase, t.readerBaseKey = stamp, l.readerKey
	}
	// The cached doc still holds the pre-discard text; the face rebuilds
	// from the buffer and a later reader read takes the disk copy.
	t.forgetDoc(files.Key(t.treeHead, l.path))
	t.mu.Unlock()
	a.invalidate()
}
