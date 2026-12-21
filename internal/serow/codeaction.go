package serow

// codeaction.go wires textDocument/codeAction: the menu at the caret,
// the request for the position, and applying the chosen action's edits
// to the buffer in one undoable edit. The actions stay single-file;
// multi-file workspace edits and server commands are left out by the
// lsp layer.

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/lsp"
	"github.com/antgroup/hugescm/internal/serow/ui/overlays"
)

// codeActionsState is the code-action menu at the caret: its signals,
// the answer it shows, and the request it came from.
type codeActionsState struct {
	open     *ui.Signal[bool]
	query    *ui.Signal[string]
	sel      *ui.Signal[int]
	revealed *ui.Signal[int]
	scroll   ui.ScrollState

	items   []lsp.CodeAction
	anchor  ui.Rect
	tab     *workspaceTab
	st      *editor.State
	path    string
	version uint64
}

// codeActionLanding is one answer on its way to the frame.
type codeActionLanding struct {
	gen     uint64
	tab     *workspaceTab
	st      *editor.State
	path    string
	version uint64
	offset  int
	items   []lsp.CodeAction
	err     error
}

// ensureCodeActionSignals makes the menu's signals once per window.
func (a *App) ensureCodeActionSignals() {
	if a.codeActions.open != nil {
		return
	}
	a.codeActions.open = ui.NewSignal(false)
	a.codeActions.query = ui.NewSignal("")
	a.codeActions.sel = ui.NewSignal(0)
	a.codeActions.revealed = ui.NewSignal(-1)
}

// codeActionsOverlay mounts the menu outside the page's rebuild.
func (a *App) codeActionsOverlay() {
	a.ensureCodeActionSignals()
	ui.Show(a.codeActions.open.Get, func() {
		c := ui.Current()
		tk, sz := tokens(bodyDark(c)), sizes()
		overlays.CodeActions(a.overlaysChrome(tk, sz), overlays.CodeActionsHost{
			Open:       a.codeActions.open,
			Query:      a.codeActions.query,
			Sel:        a.codeActions.sel,
			Revealed:   a.codeActions.revealed,
			Scroll:     &a.codeActions.scroll,
			Rows:       a.codeActionRows,
			Pick:       a.pickCodeAction,
			Invalidate: a.invalidate,
		}, a.codeActions.anchor)
	})
}

// openCodeActions asks the server what it offers at the caret of the
// focused code tab.
func (a *App) openCodeActions() {
	t := a.tab()
	if t == nil {
		return
	}
	ft := t.activeFileTab()
	if ft == nil || ft.kind != fileCode || ft.external || ft.simple || ft.ed == nil ||
		ft.ed.ReadOnly || !ft.ed.Focused() {
		return
	}
	src := a.symbolSource()
	if note, hint, ok := src.Ready(ft.path); !ok {
		a.toastDesc("info", note, hint)
		return
	}
	snap := ft.ed.Buffer.Snapshot()
	text := snap.String()
	if len(text) > lsp.MaxDocumentBytes {
		a.toast("info", "This file is too large for code actions")
		return
	}
	off := ui.Untrack(ft.ed.Cursor)
	pos := ft.ed.Buffer.Pos(off)
	if a.lsp.actions.cancel != nil {
		a.lsp.actions.cancel()
		a.lsp.actions.cancel = nil
	}
	a.mu.Lock()
	a.lsp.actions.gen++
	gen := a.lsp.actions.gen
	a.lsp.actions.landing = nil
	a.mu.Unlock()

	base := context.Background()
	if t.ctx != nil {
		base = t.ctx
	}
	ctx, cancel := context.WithCancel(base)
	a.lsp.actions.cancel = cancel
	abs := repoAbsPath(t.root, ft.path)
	go func() {
		defer cancel()
		items, err := src.CodeActions(ctx, t.root, abs, text, pos.Line, pos.Col)
		if ctx.Err() != nil {
			return
		}
		a.mu.Lock()
		if a.lsp.actions.gen == gen {
			a.lsp.actions.landing = &codeActionLanding{
				gen: gen, tab: t, st: ft.ed, path: ft.path, version: snap.Version(),
				offset: off, items: items, err: err,
			}
		}
		a.mu.Unlock()
		a.wake()
	}()
}

// codeActionTick lands the answer on the frame: it opens the menu at the
// caret, or says why there is nothing to show.
func (a *App) codeActionTick() {
	a.mu.Lock()
	land := a.lsp.actions.landing
	a.lsp.actions.landing = nil
	gen := a.lsp.actions.gen
	a.mu.Unlock()
	if land == nil || land.gen != gen {
		return
	}
	if land.tab == nil || land.tab.closed.Load() || a.tab() != land.tab {
		return
	}
	if land.st == nil || land.st.Buffer.Version() != land.version {
		return // the text moved under the answer
	}
	if land.err != nil {
		a.toast("error", i18n.Sprintf("Code actions: %s", land.err.Error()))
		return
	}
	if len(land.items) == 0 {
		a.toast("info", "No code actions here")
		return
	}
	a.ensureCodeActionSignals()
	a.codeActions.items = land.items
	a.codeActions.tab = land.tab
	a.codeActions.st = land.st
	a.codeActions.path = land.path
	a.codeActions.version = land.version
	a.codeActions.anchor = ui.Rect{}
	if r, ok := land.st.Rect(land.offset); ok {
		box := land.tab.editorBox
		a.codeActions.anchor = ui.Rect{X: box.X + r.X, Y: box.Y + r.Y + r.H}
	}
	a.codeActions.query.Set("")
	a.codeActions.sel.Set(0)
	a.codeActions.revealed.Set(-1)
	a.codeActions.scroll.ScrollTo(0, 0)
	a.codeActions.open.Set(true)
}

// codeActionRows is the titles the menu shows, filtered by its field.
func (a *App) codeActionRows() []string {
	items := a.filteredCodeActions()
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Title
	}
	return out
}

// filteredCodeActions reads the query and keeps the matching actions;
// the menu's rows and its pick share this order.
func (a *App) filteredCodeActions() []lsp.CodeAction {
	q := strings.ToLower(strings.TrimSpace(a.codeActions.query.Get()))
	if q == "" {
		return a.codeActions.items
	}
	out := make([]lsp.CodeAction, 0, len(a.codeActions.items))
	for _, it := range a.codeActions.items {
		if strings.Contains(strings.ToLower(it.Title), q) {
			out = append(out, it)
		}
	}
	return out
}

// pickCodeAction applies the chosen action's edits as one undoable edit,
// carrying the caret when the edits spare it.
func (a *App) pickCodeAction(index int) {
	items := a.filteredCodeActions()
	if index < 0 || index >= len(items) {
		return
	}
	action := items[index]
	st := a.codeActions.st
	if st == nil || st.Buffer.Version() != a.codeActions.version {
		a.toast("error", "The file changed; ask for code actions again")
		return
	}
	text := st.Buffer.String()
	caret := ui.Untrack(st.Cursor)
	out, mapped, caretOK, ok := applyTextEdits(text, action.Edits, caret)
	if !ok {
		a.toast("error", "Code actions: the server's edits overlap")
		return
	}
	if out == text {
		return
	}
	st.Select(0, st.Buffer.Len())
	st.Insert(out)
	if caretOK {
		st.GoTo(st.Buffer.Pos(mapped))
	} else {
		st.GoTo(st.Buffer.Pos(caret))
	}
	a.invalidate()
}
