package serow

// symbols.go owns Go to Symbol's data: the gopls documentSymbol and
// workspace queries, the row filtering and the jump. The picker float
// renders in internal/serow/ui/overlays. No tree-sitter dependency; the
// server is detected at open time and the picker is honest when it is
// missing.

import (
	"context"
	"path/filepath"
	"sort"
	"strings"

	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/lsp"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

const (
	symbolRowsVisible = ccRowsVisible
	symbolCap         = 200
)

// symbolMode is what the shared symbol float is showing.
type symbolMode uint8

const (
	symbolFileMode symbolMode = iota
	symbolWorkspaceMode
	symbolLocationsMode
	symbolReferencesMode
)

// symbolEntry is the picker's row: a display name with optional owner,
// the server's signature/detail, and the editor position to jump to.
type symbolEntry struct {
	Name   string
	Detail string
	Kind   string
	Line   int
	Col    int
	Depth  int
	// Path is the target file, relative to the repository. External
	// targets (the standard library, module cache) keep an absolute path
	// and cannot be opened as repository tabs yet.
	Path     string
	UTF16    bool
	External bool
	// Meta is the right-hand location hint (workspace rows name their
	// file); the file-scope picker leaves it undrawn.
	Meta string
}

// symbolSource is the picker's server seam. Tests replace it; production
// uses gopls through the lsp package.
type symbolSource interface {
	Ready(path string) (note, hint string, ok bool)
	WorkspaceReady() (note, hint string, ok bool)
	Symbols(ctx context.Context, root, path, text string) ([]symbolEntry, error)
	WorkspaceSymbols(ctx context.Context, root, query string) ([]lsp.Symbol, error)
	Definition(ctx context.Context, root, path, text string, line, byteCol int) ([]lsp.Location, error)
	References(ctx context.Context, root, path, text string, line, byteCol int) ([]lsp.Location, error)
	Hover(ctx context.Context, root, path, text string, line, byteCol int) (lsp.HoverResult, error)
	Completion(ctx context.Context, root, path, text string, line, byteCol int) ([]lsp.CompletionItem, error)
	Format(ctx context.Context, root, path, text string) ([]lsp.TextEdit, error)
	SignatureHelp(ctx context.Context, root, path, text string, line, byteCol int) (lsp.SignatureHelp, error)
	CodeActions(ctx context.Context, root, path, text string, line, byteCol int) ([]lsp.CodeAction, error)
	Rename(ctx context.Context, root, path, text, newName string, line, byteCol int) (map[string][]lsp.TextEdit, error)
}

type lspSymbolSource struct{}

func (lspSymbolSource) Ready(path string) (string, string, bool) { return lsp.Ready(path) }

func (lspSymbolSource) WorkspaceReady() (string, string, bool) {
	return lsp.Ready("workspace.go")
}

func (lspSymbolSource) Symbols(ctx context.Context, root, path, text string) ([]symbolEntry, error) {
	syms, err := lsp.Symbols(ctx, root, path, text)
	if err != nil {
		return nil, err
	}
	out := make([]symbolEntry, len(syms))
	for i, s := range syms {
		out[i] = symbolEntryOf(s, root)
	}
	return out, nil
}

func (lspSymbolSource) WorkspaceSymbols(ctx context.Context, root, query string) ([]lsp.Symbol, error) {
	return lsp.WorkspaceSymbols(ctx, root, query)
}

func (lspSymbolSource) Definition(ctx context.Context, root, path, text string, line, byteCol int) ([]lsp.Location, error) {
	return lsp.Definition(ctx, root, path, text, line, byteCol)
}

func (lspSymbolSource) References(ctx context.Context, root, path, text string, line, byteCol int) ([]lsp.Location, error) {
	return lsp.References(ctx, root, path, text, line, byteCol)
}

func (lspSymbolSource) Hover(ctx context.Context, root, path, text string, line, byteCol int) (lsp.HoverResult, error) {
	return lsp.Hover(ctx, root, path, text, line, byteCol)
}

func (lspSymbolSource) Completion(ctx context.Context, root, path, text string, line, byteCol int) ([]lsp.CompletionItem, error) {
	return lsp.Completion(ctx, root, path, text, line, byteCol)
}

func (lspSymbolSource) Format(ctx context.Context, root, path, text string) ([]lsp.TextEdit, error) {
	return lsp.Format(ctx, root, path, text)
}

func (lspSymbolSource) SignatureHelp(ctx context.Context, root, path, text string, line, byteCol int) (lsp.SignatureHelp, error) {
	return lsp.SignatureHelpAt(ctx, root, path, text, line, byteCol)
}

func (lspSymbolSource) CodeActions(ctx context.Context, root, path, text string, line, byteCol int) ([]lsp.CodeAction, error) {
	return lsp.CodeActionsAt(ctx, root, path, text, line, byteCol)
}

func (lspSymbolSource) Rename(ctx context.Context, root, path, text, newName string, line, byteCol int) (map[string][]lsp.TextEdit, error) {
	return lsp.Rename(ctx, root, path, text, newName, line, byteCol)
}

func (a *App) symbolSource() symbolSource {
	if a.symbol.src != nil {
		return a.symbol.src
	}
	return lspSymbolSource{}
}

// symbolJob is one symbol fetch's inputs. The async value keys on it: a
// new key cancels the old request and drops its answer.
type symbolJob struct {
	mode  symbolMode
	root  string
	path  string
	text  string
	query string
}

// fetchSymbols runs one job off the UI thread. Definition and reference
// picks are not fetched; their rows are placed straight into the view.
func fetchSymbols(ctx context.Context, src symbolSource, job symbolJob) ([]symbolEntry, error) {
	switch job.mode {
	case symbolWorkspaceMode:
		query := strings.TrimSpace(job.query)
		if query == "" {
			return nil, nil
		}
		syms, err := src.WorkspaceSymbols(ctx, job.root, query)
		if err != nil {
			return nil, err
		}
		rows := make([]symbolEntry, len(syms))
		for i, sym := range syms {
			rows[i] = symbolEntryOf(sym, job.root)
		}
		return rows, nil
	case symbolFileMode:
		return src.Symbols(ctx, job.root, repoAbsPath(job.root, job.path), job.text)
	}
	return nil, nil
}

// symbolToggle opens the picker for the active code tab or closes it.
func (a *App) symbolToggle() {
	a.ensureSymbolSignals()
	if a.symbol.open.Peek() {
		a.symbolReset()
		a.wake()
		return
	}
	t := a.tab()
	ft := t.activeFileTab()
	if ft == nil || ft.kind != fileCode || vcsFaceView(t.viewSel) || t.viewSel == viewDiagnostics {
		a.toast("info", "Go to Symbol needs a visible source file")
		return
	}
	text, ok := t.sourceBufferText(ft.path)
	if !ok {
		a.toast("info", "The file is still loading")
		return
	}
	// A zoomed terminal hides the tool row the picker anchors to.
	zoomChanged := a.termOpen && a.termZoom
	if zoomChanged {
		a.termZoom = false
	}
	// One modal at a time: the picker shares the search field's seat.
	if a.commandCenter.open.Peek() {
		a.ccReset()
	}
	if a.search.open.Peek() {
		a.searchReset()
	}
	a.closePickers()

	a.symbol.mode = symbolFileMode
	a.symbol.path = ft.path
	a.symbol.query.Set("")
	a.symbol.sel.Set(0)
	a.symbol.revealed.Set(-1)
	a.symbol.scroll = *ui.NewScrollState()
	a.symbol.static = nil
	a.symbol.fetchOn = false
	a.symbol.note, a.symbol.hint = "", ""

	src := a.symbolSource()
	note, hint, ready := src.Ready(ft.path)
	switch {
	case !ready:
		a.symbol.note, a.symbol.hint = note, hint
	case len(text) > lsp.MaxDocumentBytes:
		a.symbol.note = "This file is too large for symbols"
		a.symbol.hint = i18n.Sprintf("The limit is %d KiB", lsp.MaxDocumentBytes>>10)
	default:
		a.symbol.fetchOn = true
		a.symbol.job.Set(symbolJob{mode: symbolFileMode, root: t.root, path: ft.path, text: text})
	}
	a.symbol.open.Set(true)
	a.bumpSymbol()
	if zoomChanged {
		a.invalidate()
	} else {
		a.wake()
	}
}

// workspaceSymbolToggle opens the picker for symbols anywhere in the
// repository. The query goes to gopls; an empty field asks for typing
// rather than dumping every symbol.
func (a *App) workspaceSymbolToggle() {
	a.ensureSymbolSignals()
	if a.symbol.open.Peek() {
		a.symbolReset()
		a.wake()
		return
	}
	t := a.tab()
	if t == nil {
		a.toast("info", "Open a repository to search its symbols")
		return
	}
	zoomChanged := a.termOpen && a.termZoom
	if zoomChanged {
		a.termZoom = false
	}
	if a.commandCenter.open.Peek() {
		a.ccReset()
	}
	if a.search.open.Peek() {
		a.searchReset()
	}
	a.closePickers()

	a.symbol.mode = symbolWorkspaceMode
	a.symbol.path = ""
	a.symbol.query.Set("")
	a.symbol.sel.Set(0)
	a.symbol.revealed.Set(-1)
	a.symbol.scroll = *ui.NewScrollState()
	a.symbol.static = nil
	a.symbol.fetchOn = false
	a.symbol.note, a.symbol.hint = "", ""

	src := a.symbolSource()
	note, hint, ready := src.WorkspaceReady()
	if !ready {
		a.symbol.note, a.symbol.hint = note, hint
	} else {
		a.symbol.fetchOn = true
		a.symbol.job.Set(symbolJob{mode: symbolWorkspaceMode, root: t.root})
		a.symbol.note = "Type to search symbols across the workspace"
	}
	a.symbol.open.Set(true)
	a.bumpSymbol()
	if zoomChanged {
		a.invalidate()
	} else {
		a.wake()
	}
}

// workspaceQuery aims the async fetch at a new query. The value cancels
// the request in flight and drops an answer for an older query.
func (a *App) workspaceQuery(t *workspaceTab, query string) {
	query = strings.TrimSpace(query)
	root := ""
	if t != nil {
		root = t.root
	}
	if query == "" {
		a.symbol.note = "Type to search symbols across the workspace"
		a.symbol.hint = ""
	} else {
		a.symbol.note, a.symbol.hint = "", ""
	}
	a.symbol.fetchOn = true
	a.symbol.job.Set(symbolJob{mode: symbolWorkspaceMode, root: root, query: query})
	a.symbol.sel.Set(0)
	a.symbol.revealed.Set(-1)
	a.bumpSymbol()
	a.wake()
}

// symbolReset closes the picker; the async value goes with its mount.
func (a *App) symbolReset() {
	a.ensureSymbolSignals()
	a.symbol.open.Set(false)
	a.symbol.mode = symbolFileMode
	a.symbol.query.Set("")
	a.symbol.sel.Set(0)
	a.symbol.note, a.symbol.hint = "", ""
	a.symbol.static = nil
	a.symbol.fetchOn = false
	a.symbol.async = nil
	a.symbol.path = ""
	a.symbol.scroll = *ui.NewScrollState()
	a.symbol.revealed.Set(-1)
	a.bumpSymbol()
}

// symbolPick closes the picker and parks the jump for the frame that
// rebuilds the editor. The caret move lands after the editor, so a doc
// reset cannot swallow it.
func (a *App) symbolPick(t *workspaceTab, e symbolEntry) {
	if e.Path == "" {
		e.Path = a.symbol.path
	}
	a.symbolReset()
	a.jumpToEntry(t, e)
}

// applyPendingGoto resolves a Go to Symbol target once the frame's
// editor exists. Called after DocView builds or reuses the editor.
func (t *workspaceTab) applyPendingGoto(ft *fileTab) {
	if t == nil || ft == nil || ft.pendingGoto == nil || ft.ed == nil {
		return
	}
	g := ft.pendingGoto
	ft.pendingGoto = nil
	col := g.col
	if g.utf16 {
		col = lsp.UTF16ColumnToByte(ft.ed.Buffer.Line(g.line), g.col)
	}
	ft.ed.GoTo(editor.Pos{Line: g.line, Col: col})
}

// symbolRowsNow reads the rows the panel draws: the static definition or
// reference picks, or the async value's rows. Reading the async value in
// a binding subscribes it; before the first answer the binding holds and
// the Loading boundary shows its fallback.
func (a *App) symbolRowsNow() []symbolEntry {
	switch a.symbol.mode {
	case symbolLocationsMode, symbolReferencesMode:
		return a.symbol.static
	}
	if a.symbol.async == nil {
		return nil
	}
	return a.symbol.async.Get()
}

// symbolVisibleRows returns the rows the panel draws. Workspace results
// are already server-filtered, so only the row cap applies; file and
// definition rows filter locally.
func (a *App) symbolVisibleRows() ([]symbolEntry, bool) {
	rows := a.symbolRowsNow()
	if a.symbol.mode == symbolWorkspaceMode {
		if len(rows) > symbolCap {
			return rows[:symbolCap], true
		}
		return rows, false
	}
	return symbolRowsFor(rows, a.symbol.query.Peek())
}

// symbolRowsFor filters and ranks the landed rows. An empty query keeps
// the server's document order; a query is a case-folded subsequence on
// the display name, with the signature as a fallback.
func symbolRowsFor(rows []symbolEntry, query string) ([]symbolEntry, bool) {
	query = strings.TrimSpace(query)
	if query == "" {
		if len(rows) > symbolCap {
			return rows[:symbolCap], true
		}
		return rows, false
	}
	type hit struct {
		e     symbolEntry
		score int
		idx   int
	}
	var hits []hit
	for i, e := range rows {
		score := -1
		if m := fuzzyMatch(e.Name, query); m != nil {
			score = fuzzyScore(e.Name, m)
		} else if e.Detail != "" {
			if m := fuzzyMatch(e.Detail, query); m != nil {
				score = 1000 + fuzzyScore(e.Detail, m)
			}
		}
		if score < 0 {
			continue
		}
		hits = append(hits, hit{e: e, score: score, idx: i})
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score < hits[j].score
		}
		return hits[i].idx < hits[j].idx
	})
	out := make([]symbolEntry, 0, min(len(hits), symbolCap))
	for i, h := range hits {
		if i >= symbolCap {
			break
		}
		out = append(out, h.e)
	}
	return out, len(hits) > symbolCap
}

func symbolEntryOf(s lsp.Symbol, root string) symbolEntry {
	name := s.Name
	// gopls names methods without their receiver; the signature carries
	// it, and (*Server).Serve reads better than a bare Serve.
	if s.Kind == 6 {
		if owner := receiverOwner(s.Detail); owner != "" && !strings.Contains(name, ".") {
			name = "(" + owner + ")." + name
		}
	}
	path, external := relToRoot(root, s.Path)
	meta := ""
	if path != "" {
		meta = filepath.Base(path)
	}
	return symbolEntry{
		Name:     name,
		Detail:   s.Detail,
		Kind:     symbolKindLabel(s.Kind),
		Line:     s.Line,
		Col:      s.Col,
		Depth:    s.Depth,
		Path:     path,
		UTF16:    s.UTF16,
		External: external,
		Meta:     meta,
	}
}

// relToRoot turns a server's absolute path into a repository-relative
// one. A path outside the repository (standard library, module cache)
// keeps its absolute form and is flagged external.
func relToRoot(root, abs string) (string, bool) {
	if abs == "" {
		return "", false
	}
	if root == "" {
		return abs, true
	}
	// The window opens a repository through its real path while a test,
	// a server or a symlinked checkout may name the same tree another way.
	// Compare canonical paths so a target inside the repository is not
	// mistaken for a standard-library one.
	r, a := canonicalDiskPath(root), canonicalDiskPath(abs)
	rel, err := filepath.Rel(r, a)
	if err != nil || filepath.IsAbs(rel) || rel == ".." ||
		strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return abs, true
	}
	return filepath.ToSlash(rel), false
}

// canonicalDiskPath resolves symlinks where the path exists; for a missing
// path it resolves the longest existing ancestor so a deleted target under
// a symlinked root (for example macOS /var -> /private/var) still maps by
// name into the same tree.
func canonicalDiskPath(p string) string {
	if p == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved
	}
	if !filepath.IsAbs(p) {
		return p
	}
	parent := filepath.Dir(p)
	if parent == p {
		return p
	}
	return filepath.Join(canonicalDiskPath(parent), filepath.Base(p))
}

// receiverOwner reads the receiver type out of a Go method signature,
// e.g. "func (s *Server) Serve() error" -> "*Server".
func receiverOwner(detail string) string {
	s := strings.TrimSpace(detail)
	const prefix = "func ("
	if !strings.HasPrefix(s, prefix) {
		return ""
	}
	s = strings.TrimPrefix(s, prefix)
	end := strings.IndexByte(s, ')')
	if end < 0 {
		return ""
	}
	fields := strings.Fields(s[:end])
	if len(fields) == 0 {
		return ""
	}
	return fields[len(fields)-1]
}

// symbolKindLabel maps LSP SymbolKind to the picker's short voice.
func symbolKindLabel(kind int) string {
	switch kind {
	case 2:
		return "module"
	case 3:
		return "namespace"
	case 4:
		return "package"
	case 5:
		return "class"
	case 6:
		return "method"
	case 7:
		return "property"
	case 8:
		return "field"
	case 9:
		return "constructor"
	case 10:
		return "enum"
	case 11:
		return "iface"
	case 12:
		return "func"
	case 13:
		return "var"
	case 14:
		return "const"
	case 22:
		return "enum member"
	case 23:
		return "struct"
	case 24:
		return "event"
	case 25:
		return "operator"
	case 26:
		return "type param"
	}
	return ""
}
