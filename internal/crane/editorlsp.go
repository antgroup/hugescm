package crane

// editorlsp.go wires the editor's definition (F12 / Cmd+click) and
// hover (pointer rest / Cmd+K Cmd+I) hooks to gopls. The answers land on
// the frame, never on the worker: editor state stays UI-thread only.

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/lsp"
)

type definitionLanding struct {
	gen     uint64
	tab     *workspaceTab
	st      *editor.State
	version uint64
	locs    []lsp.Location
	refs    bool // the locations are references, not definitions
	err     error
}

type hoverLanding struct {
	gen      uint64
	tab      *workspaceTab
	st       *editor.State
	version  uint64
	start    int
	end      int
	text     string
	markdown bool
}

type completionLanding struct {
	gen      uint64
	tab      *workspaceTab
	st       *editor.State
	version  uint64
	offset   int
	start    int
	items    []editor.Completion
	err      error
	explicit bool
}

// codeHooks builds the editor hooks for a code tab by path, so a frame
// that rebuilds the tab never carries a stale editor pointer.
func (a *App) codeHover(t *workspaceTab, path string, r editor.HoverRequest) {
	if st := t.codeEditor(path); st != nil {
		a.requestHover(t, path, st, r)
	}
}

// codeCompletion answers the editor's completion hook for a code tab by
// path, so the request never carries a stale editor pointer.
func (a *App) codeCompletion(t *workspaceTab, path string, r editor.CompletionRequest) {
	if st := t.codeEditor(path); st != nil {
		a.requestCompletion(t, path, st, r)
	}
}

func (a *App) codeDefinition(t *workspaceTab, path string, offset int) {
	if st := t.codeEditor(path); st != nil {
		a.requestDefinition(t, path, st, offset)
	}
}

// codeReferences asks where the symbol at offset is used (Shift+F12).
func (a *App) codeReferences(t *workspaceTab, path string, offset int) {
	if st := t.codeEditor(path); st != nil {
		a.requestReferences(t, path, st, offset)
	}
}

// codeEditor finds the code tab's live editor for path.
func (t *workspaceTab) codeEditor(path string) *editor.State {
	if t == nil {
		return nil
	}
	for i := range t.openFiles {
		if t.openFiles[i].kind == fileCode && t.openFiles[i].path == path {
			return t.openFiles[i].ed
		}
	}
	return nil
}

// requestDefinition asks where the symbol at offset is defined.
func (a *App) requestDefinition(t *workspaceTab, path string, st *editor.State, offset int) {
	a.requestLocations(t, path, st, offset, false)
}

// requestReferences asks where the symbol at offset is used.
func (a *App) requestReferences(t *workspaceTab, path string, st *editor.State, offset int) {
	a.requestLocations(t, path, st, offset, true)
}

// requestLocations runs the definition or references request at offset.
func (a *App) requestLocations(t *workspaceTab, path string, st *editor.State, offset int, refs bool) {
	if t == nil || st == nil {
		return
	}
	src := a.symbolSource()
	if note, hint, ok := src.Ready(path); !ok {
		a.toastDesc("info", note, hint)
		return
	}
	snap := st.Buffer.Snapshot()
	text := snap.String()
	verb := "go to definition"
	if refs {
		verb = "find references"
	}
	if len(text) > lsp.MaxDocumentBytes {
		a.toast("info", i18n.Sprintf("This file is too large for %s", verb))
		return
	}
	pos := st.Buffer.Pos(offset)
	if a.defCancel != nil {
		a.defCancel()
		a.defCancel = nil
	}
	a.mu.Lock()
	a.defGen++
	gen := a.defGen
	a.defLanding = nil
	a.mu.Unlock()

	base := context.Background()
	if t.ctx != nil {
		base = t.ctx
	}
	ctx, cancel := context.WithCancel(base)
	a.defCancel = cancel
	abs := repoAbsPath(t.root, path)
	go func() {
		defer cancel()
		var locs []lsp.Location
		var err error
		if refs {
			locs, err = src.References(ctx, t.root, abs, text, pos.Line, pos.Col)
		} else {
			locs, err = src.Definition(ctx, t.root, abs, text, pos.Line, pos.Col)
		}
		if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
			return
		}
		a.mu.Lock()
		if a.defGen == gen {
			a.defLanding = &definitionLanding{
				gen: gen, tab: t, st: st, version: snap.Version(), locs: locs, refs: refs, err: err,
			}
		}
		a.mu.Unlock()
		a.invalidate()
	}()
}

// definitionTick drains the definition answer before the frame builds.
func (a *App) definitionTick() {
	a.mu.Lock()
	land := a.defLanding
	a.defLanding = nil
	gen := a.defGen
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
		if land.refs {
			a.toast("error", i18n.Sprintf("Find references: %s", land.err.Error()))
		} else {
			a.toast("error", i18n.Sprintf("Go to definition: %s", land.err.Error()))
		}
		return
	}
	locs := dedupeLocations(land.locs)
	switch len(locs) {
	case 0:
		if land.refs {
			a.toast("info", "No references found")
		} else {
			a.toast("info", "No definition found")
		}
	case 1:
		a.jumpToEntry(land.tab, locationEntry(land.tab.root, locs[0], land.refs))
	default:
		a.showDefinitionPicker(land.tab, locs, land.refs)
	}
}

// showDefinitionPicker lists multiple targets in the shared float.
func (a *App) showDefinitionPicker(t *workspaceTab, locs []lsp.Location, refs bool) {
	if a.symbolCancel != nil {
		a.symbolCancel()
		a.symbolCancel = nil
	}
	a.mu.Lock()
	a.symbolGen++
	a.symbolLanding = nil
	a.mu.Unlock()
	if a.termOpen && a.termZoom {
		a.termZoom = false
	}
	if a.ccOpen {
		a.ccReset()
	}
	a.branchPickerOpen, a.recentsOpen = false, false
	rows := make([]symbolEntry, len(locs))
	for i, loc := range locs {
		rows[i] = locationEntry(t.root, loc, refs)
	}
	a.symbolOpen = true
	mode := symbolLocationsMode
	if refs {
		mode = symbolReferencesMode
	}
	a.symbolMode = mode
	a.symbolPath = ""
	a.symbolQuery, a.symbolSel = "", 0
	a.symbolRows, a.symbolNote, a.symbolHint = rows, "", ""
	a.symbolLoading = false
	a.symbolSc = ui.ScrollState{}
	a.symbolRevealed = -1
	a.invalidate()
}

// locationEntry is one definition or reference target's picker row.
func locationEntry(root string, loc lsp.Location, refs bool) symbolEntry {
	path, external := relToRoot(root, loc.Path)
	if path == "" {
		path = loc.Path
	}
	name := filepath.Base(loc.Path)
	if loc.Line >= 0 {
		name = fmt.Sprintf("%s:%d", name, loc.Line+1)
	}
	kind := "definition"
	if refs {
		kind = "reference"
	}
	return symbolEntry{
		Name:     name,
		Detail:   path,
		Kind:     kind,
		Line:     loc.Line,
		Col:      loc.Character,
		Path:     path,
		UTF16:    true,
		External: external,
	}
}

func dedupeLocations(locs []lsp.Location) []lsp.Location {
	seen := map[string]bool{}
	out := locs[:0]
	for _, loc := range locs {
		key := fmt.Sprintf("%s:%d:%d", loc.Path, loc.Line, loc.Character)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, loc)
	}
	return out
}

// jumpToEntry opens the target tab (or reuses it) and parks the caret.
func (a *App) jumpToEntry(t *workspaceTab, e symbolEntry) {
	if e.External {
		if e.Path == "" {
			return
		}
		a.rememberNavCursor(t)
		ft := a.openExternalTab(t, e.Path)
		if ft == nil {
			return
		}
		ft.pendingGoto = &editorRestore{line: e.Line, col: e.Col, utf16: e.UTF16}
		ft.focusEd = true
		if t != nil {
			t.nav.open(navVisit{path: e.Path, external: true, line: e.Line, col: e.Col})
		}
		a.invalidate()
		return
	}
	if t == nil || e.Path == "" {
		return
	}
	var ft *fileTab
	at := -1
	for i := range t.openFiles {
		if t.openFiles[i].kind == fileCode && t.openFiles[i].path == e.Path {
			ft = &t.openFiles[i]
			at = i
			break
		}
	}
	if ft == nil {
		a.openCodeTab(t, e.Path)
		ft = t.activeFileTab()
	} else {
		// The target already has a seat: bring it to the front, or the
		// parked caret jumps only when the user later clicks that tab.
		a.activateFileTab(t, at)
	}
	if ft == nil {
		return
	}
	ft.pendingGoto = &editorRestore{line: e.Line, col: e.Col, utf16: e.UTF16}
	ft.focusEd = true
	// The stop carries the target, not the tab's stale caret.
	t.nav.cursor(navVisit{path: e.Path, line: e.Line, col: e.Col})
	a.invalidate()
}

// requestHover asks the server what the word at offset is.
func (a *App) requestHover(t *workspaceTab, path string, st *editor.State, r editor.HoverRequest) {
	if t == nil || st == nil {
		return
	}
	src := a.symbolSource()
	if _, _, ok := src.Ready(path); !ok {
		return // pointer rest must not toast on every rest
	}
	snap := st.Buffer.Snapshot()
	text := snap.String()
	if len(text) > lsp.MaxDocumentBytes {
		return
	}
	start, end := wordRangeAt(text, r.Offset)
	if start == end {
		return
	}
	pos := st.Buffer.Pos(r.Offset)
	if a.hoverCancel != nil {
		a.hoverCancel()
		a.hoverCancel = nil
	}
	a.mu.Lock()
	a.hoverGen++
	gen := a.hoverGen
	a.hoverLanding = nil
	a.mu.Unlock()

	base := context.Background()
	if t.ctx != nil {
		base = t.ctx
	}
	ctx, cancel := context.WithCancel(base)
	a.hoverCancel = cancel
	abs := repoAbsPath(t.root, path)
	go func() {
		defer cancel()
		tip, err := src.Hover(ctx, t.root, abs, text, pos.Line, pos.Col)
		if err != nil || ctx.Err() != nil || tip.Text == "" {
			return
		}
		a.mu.Lock()
		if a.hoverGen == gen {
			a.hoverLanding = &hoverLanding{
				gen: gen, tab: t, st: st, version: snap.Version(),
				start: start, end: end, text: tip.Text, markdown: tip.Markdown,
			}
		}
		a.mu.Unlock()
		a.invalidate()
	}()
}

// hoverTick shows the landed hover on the frame.
func (a *App) hoverTick() {
	a.mu.Lock()
	land := a.hoverLanding
	a.hoverLanding = nil
	gen := a.hoverGen
	a.mu.Unlock()
	if land == nil || land.gen != gen || land.text == "" {
		return
	}
	if land.tab == nil || land.tab.closed.Load() || a.tab() != land.tab {
		return
	}
	if land.st == nil || land.st.Buffer.Version() != land.version {
		return
	}
	if land.markdown {
		land.st.ShowHover(land.start, land.end, "", func(c *ui.Context) {
			a.hoverMarkdown(c, land.text)
		})
		return
	}
	land.st.ShowHover(land.start, land.end, land.text, nil)
}

// requestCompletion asks the server what may complete the word at the
// caret. Typing keeps the menu's existing list filtered locally; a new
// request goes out only when that list runs out or Ctrl+Space asks.
func (a *App) requestCompletion(t *workspaceTab, path string, st *editor.State, r editor.CompletionRequest) {
	if t == nil || st == nil {
		return
	}
	src := a.symbolSource()
	if note, hint, ok := src.Ready(path); !ok {
		if r.Explicit {
			a.toastDesc("info", note, hint)
		}
		return
	}
	snap := st.Buffer.Snapshot()
	text := snap.String()
	if len(text) > lsp.MaxDocumentBytes {
		if r.Explicit {
			a.toast("info", "This file is too large for code completion")
		}
		return
	}
	pos := st.Buffer.Pos(r.Offset)
	if a.completionCancel != nil {
		a.completionCancel()
		a.completionCancel = nil
	}
	a.mu.Lock()
	a.completionGen++
	gen := a.completionGen
	a.completionLanding = nil
	a.mu.Unlock()

	base := context.Background()
	if t.ctx != nil {
		base = t.ctx
	}
	ctx, cancel := context.WithCancel(base)
	a.completionCancel = cancel
	abs := repoAbsPath(t.root, path)
	fallback := max(r.Offset-len(r.Prefix), 0)
	go func() {
		defer cancel()
		items, err := src.Completion(ctx, t.root, abs, text, pos.Line, pos.Col)
		if ctx.Err() != nil {
			return
		}
		conv, start := completionItems(items, fallback, r.Offset)
		a.mu.Lock()
		if a.completionGen == gen {
			a.completionLanding = &completionLanding{
				gen: gen, tab: t, st: st, version: snap.Version(), offset: r.Offset,
				start: start, items: conv, err: err, explicit: r.Explicit,
			}
		}
		a.mu.Unlock()
		a.invalidate()
	}()
}

// completionTick shows the landed list on the frame, dropping it when the
// buffer or the caret moved while the request was out. Failures stay
// silent unless the user asked explicitly: typing must not toast.
func (a *App) completionTick() {
	a.mu.Lock()
	land := a.completionLanding
	a.completionLanding = nil
	gen := a.completionGen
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
	if land.st.Cursor() != land.offset {
		return // the caret left the word being completed
	}
	if land.err != nil {
		if land.explicit {
			a.toast("error", i18n.Sprintf("Code completion: %s", land.err.Error()))
		}
		return
	}
	if len(land.items) == 0 {
		return
	}
	land.st.ShowCompletions(land.start, land.items)
}

// completionItems maps the protocol's items to the editor's list. The
// anchor is the server's edit start when it reaches back from the caret,
// else the typed word's start; snippets the editor cannot parse fall back
// to their plain label.
func completionItems(items []lsp.CompletionItem, fallback, offset int) ([]editor.Completion, int) {
	start := fallback
	for _, it := range items {
		if it.StartOffset >= 0 && it.StartOffset <= offset {
			start = it.StartOffset
			break
		}
	}
	out := make([]editor.Completion, 0, len(items))
	for _, it := range items {
		c := editor.Completion{
			Label:         it.Label,
			Detail:        it.Detail,
			Documentation: it.Documentation,
			Kind:          completionKind(it.Kind),
			FilterText:    it.FilterText,
		}
		if it.InsertTextFormat == 2 {
			if snip, err := editor.ParseSnippet(it.InsertText); err == nil {
				c.Snippet = snip
			} else {
				c.Insert = it.Label
			}
		} else {
			c.Insert = it.InsertText
		}
		if c.Insert == "" && c.Snippet == nil {
			c.Insert = it.Label
		}
		out = append(out, c)
	}
	return out, start
}

// completionKind maps LSP's CompletionItemKind to the editor's icons.
func completionKind(kind int) editor.CompletionKind {
	switch kind {
	case 2, 3, 4: // method, function, constructor
		return editor.CompletionFunction
	case 5, 10: // field, property
		return editor.CompletionField
	case 6: // variable
		return editor.CompletionVariable
	case 7, 8, 22, 25: // class, interface, struct, type parameter
		return editor.CompletionType
	case 9: // module
		return editor.CompletionModule
	case 12, 20, 21: // value, enum member, constant
		return editor.CompletionConstant
	case 14: // keyword
		return editor.CompletionKeyword
	case 15: // snippet
		return editor.CompletionSnippet
	default:
		return editor.CompletionText
	}
}

// resetEditorLSP cancels definition/hover/completion work when the
// window's repository goes away.
func (a *App) resetEditorLSP() {
	if a.defCancel != nil {
		a.defCancel()
		a.defCancel = nil
	}
	if a.hoverCancel != nil {
		a.hoverCancel()
		a.hoverCancel = nil
	}
	if a.completionCancel != nil {
		a.completionCancel()
		a.completionCancel = nil
	}
	if a.formatCancel != nil {
		a.formatCancel()
		a.formatCancel = nil
	}
	a.mu.Lock()
	a.defGen++
	a.defLanding = nil
	a.hoverGen++
	a.hoverLanding = nil
	a.completionGen++
	a.completionLanding = nil
	a.formatGen++
	a.formatLanding = nil
	a.mu.Unlock()
}

// wordRangeAt returns the identifier around off, in byte offsets.
func wordRangeAt(text string, off int) (int, int) {
	if off < 0 {
		off = 0
	}
	if off > len(text) {
		off = len(text)
	}
	start := off
	for start > 0 {
		r, size := utf8.DecodeLastRuneInString(text[:start])
		if !wordRune(r) {
			break
		}
		start -= size
	}
	end := off
	for end < len(text) {
		r, size := utf8.DecodeRuneInString(text[end:])
		if !wordRune(r) {
			break
		}
		end += size
	}
	return start, end
}

func wordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}
