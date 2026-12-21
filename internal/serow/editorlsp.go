package serow

// editorlsp.go wires the editor's definition (F12 / Cmd+click) and
// hover (pointer rest / Cmd+K Cmd+I) hooks to gopls. The answers land on
// the frame, never on the worker: editor state stays UI-thread only.

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/lsp"
)

// lspRequest is one language-server request's generation, landing slot
// and cancellation, drained on the frame like the symbol answer.
type lspRequest[T any] struct {
	gen     uint64
	landing *T
	cancel  context.CancelFunc
}

// lspState groups the definition, hover, completion and format requests.
type lspState struct {
	def        lspRequest[definitionLanding]
	hover      lspRequest[hoverLanding]
	completion lspRequest[completionLanding]
	format     lspRequest[formatLanding]
	signature  lspRequest[signatureLanding]
	actions    lspRequest[codeActionLanding]
	rename     lspRequest[renameLanding]
}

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
	pos, pointerPos, pointerOK := locationTarget(t, st, offset)
	debugLog("definition %s %d:%d refs=%v", path, pos.Line, pos.Col, refs)
	a.startLocationRequest(t, path, st, src, text, pos, pointerPos, pointerOK, snap.Version(), refs)
}

// locationTarget picks the position a definition/references request asks
// about. A secondary press opened the context menu over the pointer while
// the caret stayed where it was, so that request asks about the pointer
// directly rather than jumping to the old caret's symbol. Keyboard and
// primary-button requests use the caret, keeping the pointer only as a
// fallback when the exact position finds nothing.
func locationTarget(t *workspaceTab, st *editor.State, offset int) (editor.Pos, editor.Pos, bool) {
	pos := st.Buffer.Pos(offset)
	pointerPos, pointerOK := requestPointerPos(t, st, offset)
	if t != nil && t.ptrRight {
		t.ptrRight = false
		if pointerOK {
			return pointerPos, editor.Pos{}, false
		}
	}
	return pos, pointerPos, pointerOK
}

// requestPointerPos keeps the pointer's position as the retry target when
// a secondary press opened the menu without moving the caret.
func requestPointerPos(t *workspaceTab, st *editor.State, offset int) (editor.Pos, bool) {
	// A secondary press opens the context menu without moving the caret
	// (mygo routes the press to the menu first), so a definition requested
	// from that menu carries a stale caret. Keep the pointer's position as
	// the retry target when the exact position finds nothing.
	if t.ptrState == st && !t.ptrAt.IsZero() && time.Since(t.ptrAt) < 10*time.Second {
		if off, ok := st.OffsetAt(ui.Point{X: t.ptrX, Y: t.ptrY}); ok && off != offset {
			return st.Buffer.Pos(off), true
		}
	}
	return editor.Pos{}, false
}

// startLocationRequest launches the definition or references request and
// lands its answer on the frame with the retry-at-pointer fallback.
func (a *App) startLocationRequest(t *workspaceTab, path string, st *editor.State, src symbolSource, text string, pos, pointerPos editor.Pos, pointerOK bool, version uint64, refs bool) {
	if a.lsp.def.cancel != nil {
		a.lsp.def.cancel()
		a.lsp.def.cancel = nil
	}
	a.mu.Lock()
	a.lsp.def.gen++
	gen := a.lsp.def.gen
	a.lsp.def.landing = nil
	a.mu.Unlock()

	base := context.Background()
	if t.ctx != nil {
		base = t.ctx
	}
	ctx, cancel := context.WithCancel(base)
	a.lsp.def.cancel = cancel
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
		if len(locs) == 0 && err == nil && pointerOK {
			debugLog("definition pointer retry %s %d:%d", path, pointerPos.Line, pointerPos.Col)
			if refs {
				locs, err = src.References(ctx, t.root, abs, text, pointerPos.Line, pointerPos.Col)
			} else {
				locs, err = src.Definition(ctx, t.root, abs, text, pointerPos.Line, pointerPos.Col)
			}
		}
		if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
			return
		}
		a.mu.Lock()
		if a.lsp.def.gen == gen {
			a.lsp.def.landing = &definitionLanding{
				gen: gen, tab: t, st: st, version: version, locs: locs, refs: refs, err: err,
			}
		}
		a.mu.Unlock()
		a.wake()
	}()
}

// definitionTick drains the definition answer before the frame builds.
func (a *App) definitionTick() {
	a.mu.Lock()
	land := a.lsp.def.landing
	a.lsp.def.landing = nil
	gen := a.lsp.def.gen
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
	debugLog("definition answer: %d locations err=%v", len(locs), land.err)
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

// showDefinitionPicker lists multiple targets in the shared float. The
// locations are already fetched; the rows are placed straight into the
// view and no async request runs.
func (a *App) showDefinitionPicker(t *workspaceTab, locs []lsp.Location, refs bool) {
	zoomChanged := a.termOpen && a.termZoom
	if zoomChanged {
		a.termZoom = false
	}
	if a.commandCenter.open.Peek() {
		a.ccReset()
	}
	a.closePickers()
	rows := make([]symbolEntry, len(locs))
	for i, loc := range locs {
		rows[i] = locationEntry(t.root, loc, refs)
	}
	a.ensureSymbolSignals()
	mode := symbolLocationsMode
	if refs {
		mode = symbolReferencesMode
	}
	a.symbol.mode = mode
	a.symbol.path = ""
	a.symbol.query.Set("")
	a.symbol.sel.Set(0)
	a.symbol.static = rows
	a.symbol.fetchOn = false
	a.symbol.note, a.symbol.hint = "", ""
	a.symbol.scroll = *ui.NewScrollState()
	a.symbol.revealed.Set(-1)
	a.symbol.open.Set(true)
	a.bumpSymbol()
	if zoomChanged {
		a.invalidate()
	} else {
		a.wake()
	}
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
			t.nav.open(navVisit{path: e.Path, external: true, line: e.Line, col: e.Col, utf16: e.UTF16})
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
	t.nav.cursor(navVisit{path: e.Path, line: e.Line, col: e.Col, utf16: e.UTF16})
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
	if a.lsp.hover.cancel != nil {
		a.lsp.hover.cancel()
		a.lsp.hover.cancel = nil
	}
	a.mu.Lock()
	a.lsp.hover.gen++
	gen := a.lsp.hover.gen
	a.lsp.hover.landing = nil
	a.mu.Unlock()

	base := context.Background()
	if t.ctx != nil {
		base = t.ctx
	}
	ctx, cancel := context.WithCancel(base)
	a.lsp.hover.cancel = cancel
	abs := repoAbsPath(t.root, path)
	go func() {
		defer cancel()
		tip, err := src.Hover(ctx, t.root, abs, text, pos.Line, pos.Col)
		if err != nil || ctx.Err() != nil || tip.Text == "" {
			return
		}
		a.mu.Lock()
		if a.lsp.hover.gen == gen {
			a.lsp.hover.landing = &hoverLanding{
				gen: gen, tab: t, st: st, version: snap.Version(),
				start: start, end: end, text: tip.Text, markdown: tip.Markdown,
			}
		}
		a.mu.Unlock()
		a.wake()
	}()
}

// hoverTick shows the landed hover on the frame.
func (a *App) hoverTick() {
	a.mu.Lock()
	land := a.lsp.hover.landing
	a.lsp.hover.landing = nil
	gen := a.lsp.hover.gen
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
		land.st.ShowHover(land.start, land.end, "", func() {
			a.hoverMarkdown(land.text)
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
	// An input method composes marked text the buffer does not hold yet;
	// a list filtered by what is typed would answer the composition, not
	// the code. The request resumes once the text is committed.
	if ui.Untrack(st.Composing) {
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
	if a.lsp.completion.cancel != nil {
		a.lsp.completion.cancel()
		a.lsp.completion.cancel = nil
	}
	a.mu.Lock()
	a.lsp.completion.gen++
	gen := a.lsp.completion.gen
	a.lsp.completion.landing = nil
	a.mu.Unlock()

	base := context.Background()
	if t.ctx != nil {
		base = t.ctx
	}
	ctx, cancel := context.WithCancel(base)
	a.lsp.completion.cancel = cancel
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
		if a.lsp.completion.gen == gen {
			a.lsp.completion.landing = &completionLanding{
				gen: gen, tab: t, st: st, version: snap.Version(), offset: r.Offset,
				start: start, items: conv, err: err, explicit: r.Explicit,
			}
		}
		a.mu.Unlock()
		a.wake()
	}()
}

// completionTick shows the landed list on the frame, dropping it when the
// buffer or the caret moved while the request was out. Failures stay
// silent unless the user asked explicitly: typing must not toast.
func (a *App) completionTick() {
	a.mu.Lock()
	land := a.lsp.completion.landing
	a.lsp.completion.landing = nil
	gen := a.lsp.completion.gen
	a.mu.Unlock()
	if land == nil || land.gen != gen {
		return
	}
	if land.tab == nil || land.tab.closed.Load() || a.tab() != land.tab {
		return
	}
	if land.st == nil || ui.Untrack(land.st.Buffer.Version) != land.version {
		return // the text moved under the answer
	}
	if ui.Untrack(land.st.Cursor) != land.offset {
		return // the caret left the word being completed
	}
	if ui.Untrack(land.st.Composing) {
		return // the input method owns the field until it commits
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
	if a.lsp.def.cancel != nil {
		a.lsp.def.cancel()
		a.lsp.def.cancel = nil
	}
	if a.lsp.hover.cancel != nil {
		a.lsp.hover.cancel()
		a.lsp.hover.cancel = nil
	}
	if a.lsp.completion.cancel != nil {
		a.lsp.completion.cancel()
		a.lsp.completion.cancel = nil
	}
	if a.lsp.format.cancel != nil {
		a.lsp.format.cancel()
		a.lsp.format.cancel = nil
	}
	if a.lsp.signature.cancel != nil {
		a.lsp.signature.cancel()
		a.lsp.signature.cancel = nil
	}
	if a.lsp.actions.cancel != nil {
		a.lsp.actions.cancel()
		a.lsp.actions.cancel = nil
	}
	if a.lsp.rename.cancel != nil {
		a.lsp.rename.cancel()
		a.lsp.rename.cancel = nil
	}
	a.mu.Lock()
	a.lsp.def.gen++
	a.lsp.def.landing = nil
	a.lsp.hover.gen++
	a.lsp.hover.landing = nil
	a.lsp.completion.gen++
	a.lsp.completion.landing = nil
	a.lsp.format.gen++
	a.lsp.format.landing = nil
	a.lsp.signature.gen++
	a.lsp.signature.landing = nil
	a.lsp.actions.gen++
	a.lsp.actions.landing = nil
	a.lsp.rename.gen++
	a.lsp.rename.landing = nil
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
		if !editorWordRune(r) {
			break
		}
		start -= size
	}
	end := off
	for end < len(text) {
		r, size := utf8.DecodeRuneInString(text[end:])
		if !editorWordRune(r) {
			break
		}
		end += size
	}
	return start, end
}

func editorWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}
