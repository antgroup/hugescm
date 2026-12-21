package serow

// rename.go wires textDocument/rename: prompt for the new name, ask the
// server for the workspace edit, then write every target file under the
// repository fence as one confirmed change. Open clean editors follow
// the new text; a dirty target refuses the rename instead of racing.

import (
	"context"
	"errors"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/lsp"
)

// renameState is the symbol rename in flight: the editor and symbol it
// started from, and the answer on its way to the frame.
type renameState struct {
	active  bool
	tab     *workspaceTab
	st      *editor.State
	path    string
	version uint64
	offset  int
	newName string
	busy    bool

	writeGen    uint64
	writeCancel context.CancelFunc
	landing     *renameWrite // guarded by App.mu
}

// renameLanding is the server's answer on its way to the frame.
type renameLanding struct {
	gen     uint64
	tab     *workspaceTab
	newName string
	edits   map[string][]lsp.TextEdit
	err     error
}

// renameWrite is the writer's answer: each target's new text, or why it
// stopped.
type renameWrite struct {
	gen      uint64
	tab      *workspaceTab
	newName  string
	contents map[string]string
	err      error
	failed   string
}

// renameActiveCode prompts for a new name for the symbol at the caret of
// the focused code tab. The dialog is the file-op one, with its own kind.
func (a *App) renameActiveCode() {
	t := a.tab()
	if t == nil {
		return
	}
	ft := t.activeFileTab()
	if ft == nil || ft.kind != fileCode || ft.external || ft.simple || ft.ed == nil ||
		ft.ed.ReadOnly || !ft.ed.Focused() {
		return
	}
	if _, _, ok := a.symbolSource().Ready(ft.path); !ok {
		return
	}
	off := ui.Untrack(ft.ed.Cursor)
	text := ft.ed.Buffer.String()
	start, end := wordRangeAt(text, off)
	if start == end {
		a.toast("info", "Put the caret on a symbol to rename")
		return
	}
	if a.symbolRename.writeCancel != nil {
		a.symbolRename.writeCancel()
	}
	a.symbolRename = renameState{
		active: true, tab: t, st: ft.ed, path: ft.path,
		version: ft.ed.Buffer.Version(), offset: start,
	}
	a.openFileOpDialog(fileOpSymbolRename, ft.path, text[start:end])
}

// submitSymbolRename validates the name and asks the server for the
// workspace edit.
func (a *App) submitSymbolRename() {
	r := a.symbolRename
	if !r.active || r.busy || r.st == nil || r.tab == nil {
		return
	}
	name := strings.TrimSpace(a.fileOpText.Peek())
	switch {
	case name == "":
		a.fileOpErr = "Type a new name."
		return
	case !validSymbolName(name):
		a.fileOpErr = "A symbol name is letters, digits or _, not starting with a digit."
		return
	case r.st.Buffer.Version() != r.version:
		a.fileOpErr = "The file changed; rename again."
		return
	}
	src := a.symbolSource()
	text := r.st.Buffer.String()
	pos := r.st.Buffer.Pos(r.offset)
	if a.lsp.rename.cancel != nil {
		a.lsp.rename.cancel()
		a.lsp.rename.cancel = nil
	}
	a.mu.Lock()
	a.lsp.rename.gen++
	gen := a.lsp.rename.gen
	a.lsp.rename.landing = nil
	a.mu.Unlock()

	base := context.Background()
	if r.tab.ctx != nil {
		base = r.tab.ctx
	}
	ctx, cancel := context.WithCancel(base)
	a.lsp.rename.cancel = cancel
	abs := repoAbsPath(r.tab.root, r.path)
	a.symbolRename.busy = true
	a.fileOpErr = ""
	go func() {
		defer cancel()
		edits, err := src.Rename(ctx, r.tab.root, abs, text, name, pos.Line, pos.Col)
		if ctx.Err() != nil {
			return
		}
		a.mu.Lock()
		if a.lsp.rename.gen == gen {
			a.lsp.rename.landing = &renameLanding{gen: gen, tab: r.tab, newName: name, edits: edits, err: err}
		}
		a.mu.Unlock()
		a.invalidate()
	}()
}

// renameTick drains the server's answer and the writer's, and drops the
// rename when its dialog closes.
func (a *App) renameTick() {
	if a.symbolRename.active && !a.fileOpOpen.Peek() {
		// The dialog went (Cancel, Escape, a backdrop press): abandon
		// the request and its answer.
		if a.lsp.rename.cancel != nil {
			a.lsp.rename.cancel()
			a.lsp.rename.cancel = nil
		}
		if a.symbolRename.writeCancel != nil {
			a.symbolRename.writeCancel()
		}
		a.mu.Lock()
		a.lsp.rename.gen++
		a.lsp.rename.landing = nil
		a.mu.Unlock()
		a.symbolRename = renameState{}
	}
	a.renameLandingTick()
	a.renameWriteTick()
}

// renameLandingTick reads the server's edit, gates it (fence and dirty
// targets), and starts the writer.
func (a *App) renameLandingTick() {
	a.mu.Lock()
	land := a.lsp.rename.landing
	a.lsp.rename.landing = nil
	gen := a.lsp.rename.gen
	a.mu.Unlock()
	if land == nil || land.gen != gen {
		return
	}
	if !a.renameLandingValid(land) {
		return
	}
	relEdits, paths, ok := a.renameMapEdits(land)
	if !ok {
		return
	}
	r := &a.symbolRename
	r.busy = true
	r.newName = land.newName
	a.fileOpErr = ""
	a.mu.Lock()
	r.writeGen++
	writeGen := r.writeGen
	a.mu.Unlock()
	tab := land.tab
	base := context.Background()
	if tab.ctx != nil {
		base = tab.ctx
	}
	ctx, cancel := context.WithCancel(base)
	r.writeCancel = cancel
	go a.renameWriteLand(tab, ctx, paths, relEdits, writeGen, land.newName)
}

// renameFail clears the busy flag and shows msg in the dialog.
func (a *App) renameFail(msg string) {
	a.symbolRename.busy = false
	a.fileOpErr = msg
	a.invalidate()
}

// renameLandingValid checks the answer still targets the live dialog and
// reports its own errors; false stops the tick.
func (a *App) renameLandingValid(land *renameLanding) bool {
	r := &a.symbolRename
	if !r.active || r.tab != land.tab || land.tab == nil || land.tab.closed.Load() {
		return false
	}
	if land.err != nil {
		if errors.Is(land.err, lsp.ErrUnsupportedEdit) {
			a.renameFail("The server's rename needs file operations serow does not apply here.")
		} else {
			a.renameFail(i18n.Sprintf("Rename: %s", land.err.Error()))
		}
		return false
	}
	if len(land.edits) == 0 {
		a.renameFail("Nothing to rename at the caret.")
		return false
	}
	return true
}

// renameMapEdits maps every target under the root in a stable order and
// refuses a rename that would write outside it or over a dirty file.
func (a *App) renameMapEdits(land *renameLanding) (map[string][]lsp.TextEdit, []string, bool) {
	root := land.tab.root
	relEdits := make(map[string][]lsp.TextEdit, len(land.edits))
	var paths []string
	for abs, edits := range land.edits {
		rel, ok := renameRel(root, abs)
		if !ok {
			a.renameFail("The server's rename reaches outside the repository.")
			return nil, nil, false
		}
		relEdits[rel] = edits
		paths = append(paths, rel)
	}
	sort.Strings(paths)
	for _, rel := range paths {
		if hit, dirty := land.tab.dirtyUnder(rel); dirty {
			a.renameFail(i18n.Sprintf("Save or discard %s before renaming.", hit))
			return nil, nil, false
		}
	}
	return relEdits, paths, true
}

// renameWriteLand preflights every target, then writes each stamp-checked;
// a file changed since the read stops the rest rather than overwriting
// another writer.
func (a *App) renameWriteLand(tab *workspaceTab, ctx context.Context, paths []string, relEdits map[string][]lsp.TextEdit, writeGen uint64, newName string) {
	contents := make(map[string]string, len(relEdits))
	var werr error
	var failed string
	// Preflight every target first: a missing or binary file, or
	// overlapping edits, must leave the worktree untouched.
	originals := make(map[string][]byte, len(paths))
	for _, rel := range paths {
		if ctx.Err() != nil {
			werr, failed = ctx.Err(), rel
			break
		}
		blob, err := tab.backend.ReadBlob(ctx, rel, int64(lsp.MaxDocumentBytes))
		if err == nil && blob.Missing {
			err = errors.New("missing")
		}
		if err == nil && (blob.Binary || blob.Truncated) {
			err = errors.New("not a text file")
		}
		if err != nil {
			werr, failed = err, rel
			break
		}
		orig := string(blob.Content)
		out, _, _, ok := applyTextEdits(orig, relEdits[rel], 0)
		if !ok {
			werr, failed = errors.New("overlapping edits"), rel
			break
		}
		originals[rel] = blob.Content
		contents[rel] = out
	}
	// Then write, stamp-checked: a file changed since the read stops
	// the rest rather than overwriting another writer.
	if werr == nil {
		for _, rel := range paths {
			if ctx.Err() != nil {
				werr, failed = ctx.Err(), rel
				break
			}
			if err := tab.backend.WriteFileChecked(ctx, rel, []byte(contents[rel]), git.Stamp(originals[rel])); err != nil {
				werr, failed = err, rel
				break
			}
		}
	}
	a.mu.Lock()
	if a.symbolRename.writeGen == writeGen {
		a.symbolRename.landing = &renameWrite{
			gen: writeGen, tab: tab, newName: newName,
			contents: contents, err: werr, failed: failed,
		}
	}
	a.mu.Unlock()
	a.invalidate()
}

// renameWriteTick lands the writer's answer: open clean editors take the
// new text, the repository refreshes, and the dialog closes.
func (a *App) renameWriteTick() {
	a.mu.Lock()
	res := a.symbolRename.landing
	a.symbolRename.landing = nil
	a.mu.Unlock()
	if res == nil || !a.symbolRename.active || res.tab != a.symbolRename.tab {
		return
	}
	r := &a.symbolRename
	r.busy = false
	r.writeCancel = nil
	if res.err != nil {
		if errors.Is(res.err, context.Canceled) && !a.fileOpOpen.Peek() {
			a.symbolRename = renameState{}
			return
		}
		if res.failed != "" {
			a.fileOpErr = i18n.Sprintf("Rename stopped at %s: %s", res.failed, res.err.Error())
		} else {
			a.fileOpErr = i18n.Sprintf("Rename: %s", res.err.Error())
		}
		a.invalidate()
		return
	}
	renameTexts(res.tab, res.contents)
	a.fileOpOpen.Set(false)
	a.symbolRename = renameState{}
	a.toast("info", i18n.Sprintf("Renamed to %s", res.newName))
	go res.tab.refreshAll()
	a.invalidate()
}

// renameTexts feeds the written text to the open clean editors, as the
// search replace's own write does.
func renameTexts(t *workspaceTab, contents map[string]string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if k := t.readerListKey; k != "" {
		ap := files.KeyPath(k)
		if text, ok := contents[ap]; ok && t.readerEditor != nil && !t.readerEditor.ReadOnly &&
			t.readerEditor.Buffer.Version() == t.readerSavedAt() {
			t.readerEditor.Buffer.Reset(text)
			atomic.StoreUint64(&t.readerSavedVer, t.readerEditor.Buffer.Version())
		}
	}
	for path, text := range contents {
		for i := range t.openFiles {
			ft := &t.openFiles[i]
			if ft.path != path || ft.ed == nil || ft.ed.ReadOnly || ft.dirty() {
				continue
			}
			ft.ed.Buffer.Reset(text)
			ft.stampSaved(ft.ed.Buffer.Version())
			ft.base = git.Stamp([]byte(text))
			break
		}
	}
}

// renameRel maps an absolute target under root to the repository's slash
// path; false for a path outside the worktree.
func renameRel(root, abs string) (string, bool) {
	rel, err := filepath.Rel(root, abs)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// validSymbolName keeps the prompt to identifier-shaped names: letters,
// digits and underscores, not starting with a digit.
func validSymbolName(s string) bool {
	for i, r := range s {
		if !(r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return false
		}
		if i == 0 && !(r == '_' || unicode.IsLetter(r)) {
			return false
		}
	}
	return s != ""
}
