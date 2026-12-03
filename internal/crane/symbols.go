package crane

// symbols.go implements Go to Symbol: a gopls documentSymbol request for
// the active code tab and a floating picker over the answer. No
// tree-sitter dependency; the server is detected at open time and the
// picker is honest when it is missing.

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/lsp"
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

func (a *App) symbolSource() symbolSource {
	if a.symbols != nil {
		return a.symbols
	}
	return lspSymbolSource{}
}

// symbolLanding is the request goroutine's answer, drained on the frame
// like the repository probe. Guarded by App.mu.
type symbolLanding struct {
	gen  uint64
	mode symbolMode
	path string
	rows []symbolEntry
	err  error
}

func (a *App) symbolTick() {
	a.mu.Lock()
	land := a.symbolLanding
	a.symbolLanding = nil
	gen := a.symbolGen
	a.mu.Unlock()
	if land == nil || !a.symbolOpen || land.gen != gen ||
		land.mode != a.symbolMode || land.path != a.symbolPath {
		return
	}
	a.symbolLoading = false
	if land.err != nil {
		a.symbolRows = nil
		a.symbolNote = symbolErrorNote(land.err)
		return
	}
	a.symbolRows = land.rows
	a.symbolNote, a.symbolHint = "", ""
	a.symbolSel = 0
	a.symbolRevealed = -1
}

// symbolToggle opens the picker for the active code tab or closes it.
func (a *App) symbolToggle() {
	if a.symbolOpen {
		a.symbolReset()
		a.invalidate()
		return
	}
	t := a.tab()
	ft := t.activeFileTab()
	if ft == nil || ft.kind != fileCode || vcsFaceView(t.viewSel) || t.viewSel == viewDoctor {
		a.toast("info", "Go to Symbol needs a visible source file")
		return
	}
	text, ok := t.sourceBufferText(ft.path)
	if !ok {
		a.toast("info", "The file is still loading")
		return
	}
	// A zoomed terminal hides the tool row the picker anchors to.
	if a.termOpen && a.termZoom {
		a.termZoom = false
	}
	// One modal at a time: the picker shares the search field's seat.
	if a.ccOpen {
		a.ccReset()
	}
	if a.searchOpen {
		a.searchReset()
	}
	a.branchPickerOpen, a.recentsOpen = false, false

	a.symbolOpen = true
	a.symbolMode = symbolFileMode
	a.symbolQuery, a.symbolSel = "", 0
	a.symbolRows, a.symbolNote, a.symbolHint = nil, "", ""
	a.symbolLoading = false
	a.symbolPath = ft.path
	a.symbolSc = ui.ScrollState{}
	a.symbolRevealed = -1

	src := a.symbolSource()
	note, hint, ready := src.Ready(ft.path)
	if !ready {
		a.symbolNote, a.symbolHint = note, hint
		a.invalidate()
		return
	}
	if len(text) > lsp.MaxDocumentBytes {
		a.symbolNote = "This file is too large for symbols"
		a.symbolHint = fmt.Sprintf("The limit is %d KiB", lsp.MaxDocumentBytes>>10)
		a.invalidate()
		return
	}

	a.symbolLoading = true
	a.invalidate()
	a.symbolRequest(t, src, ft.path, text)
}

// workspaceSymbolToggle opens the picker for symbols anywhere in the
// repository. The query goes to gopls; an empty field asks for typing
// rather than dumping every symbol.
func (a *App) workspaceSymbolToggle() {
	if a.symbolOpen {
		a.symbolReset()
		a.invalidate()
		return
	}
	t := a.tab()
	if t == nil {
		a.toast("info", "Open a repository to search its symbols")
		return
	}
	if a.termOpen && a.termZoom {
		a.termZoom = false
	}
	if a.ccOpen {
		a.ccReset()
	}
	if a.searchOpen {
		a.searchReset()
	}
	a.branchPickerOpen, a.recentsOpen = false, false

	a.symbolOpen = true
	a.symbolMode = symbolWorkspaceMode
	a.symbolPath = ""
	a.symbolQuery, a.symbolSel = "", 0
	a.symbolRows, a.symbolHint = nil, ""
	a.symbolLoading = false
	a.symbolSc = ui.ScrollState{}
	a.symbolRevealed = -1

	src := a.symbolSource()
	note, hint, ready := src.WorkspaceReady()
	if !ready {
		a.symbolNote, a.symbolHint = note, hint
		a.invalidate()
		return
	}
	a.symbolNote = "Type to search symbols across the workspace"
	a.invalidate()
}

// workspaceQuery sends a non-empty query to the server. A newer query
// cancels the older request; its landing is dropped by its generation.
func (a *App) workspaceQuery(t *workspaceTab, src symbolSource, query string) {
	if a.symbolCancel != nil {
		a.symbolCancel()
		a.symbolCancel = nil
	}
	query = strings.TrimSpace(query)
	a.mu.Lock()
	a.symbolGen++
	gen := a.symbolGen
	a.symbolLanding = nil
	a.mu.Unlock()
	if query == "" {
		a.symbolRows = nil
		a.symbolLoading = false
		a.symbolNote = "Type to search symbols across the workspace"
		a.symbolHint = ""
		return
	}
	base := context.Background()
	root := ""
	if t != nil {
		root = t.root
		if t.ctx != nil {
			base = t.ctx
		}
	}
	ctx, cancel := context.WithCancel(base)
	a.symbolCancel = cancel
	a.symbolRows = nil
	a.symbolLoading = true
	a.symbolNote, a.symbolHint = "", ""
	a.invalidate()
	go func() {
		defer cancel()
		syms, err := src.WorkspaceSymbols(ctx, root, query)
		if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
			return
		}
		rows := make([]symbolEntry, len(syms))
		for i, s := range syms {
			rows[i] = symbolEntryOf(s, root)
		}
		a.mu.Lock()
		if a.symbolGen == gen {
			a.symbolLanding = &symbolLanding{
				gen: gen, mode: symbolWorkspaceMode, rows: rows, err: err,
			}
		}
		a.mu.Unlock()
		a.invalidate()
	}()
}

func (a *App) symbolRequest(t *workspaceTab, src symbolSource, path, text string) {
	a.mu.Lock()
	a.symbolGen++
	gen := a.symbolGen
	a.symbolLanding = nil
	a.mu.Unlock()

	base := context.Background()
	if t != nil && t.ctx != nil {
		base = t.ctx
	}
	ctx, cancel := context.WithCancel(base)
	a.symbolCancel = cancel
	root := ""
	if t != nil {
		root = t.root
	}
	abs := repoAbsPath(root, path)

	go func() {
		defer cancel()
		rows, err := src.Symbols(ctx, root, abs, text)
		if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
			return // a closed picker owns no landing
		}
		a.mu.Lock()
		if a.symbolGen == gen {
			a.symbolLanding = &symbolLanding{
				gen: gen, mode: symbolFileMode, path: path, rows: rows, err: err,
			}
		}
		a.mu.Unlock()
		a.invalidate()
	}()
}

// symbolReset closes the picker and invalidates any in-flight answer.
func (a *App) symbolReset() {
	if a.symbolCancel != nil {
		a.symbolCancel()
		a.symbolCancel = nil
	}
	a.symbolOpen = false
	a.symbolMode = symbolFileMode
	a.symbolQuery, a.symbolSel = "", 0
	a.symbolLoading = false
	a.symbolNote, a.symbolHint = "", ""
	a.symbolRows = nil
	a.symbolPath = ""
	a.symbolSc = ui.ScrollState{}
	a.symbolRevealed = -1
	a.mu.Lock()
	a.symbolGen++
	a.symbolLanding = nil
	a.mu.Unlock()
}

// symbolPick closes the picker and parks the jump for the frame that
// rebuilds the editor. The caret move lands after the editor, so a doc
// reset cannot swallow it.
func (a *App) symbolPick(t *workspaceTab, e symbolEntry) {
	if e.Path == "" {
		e.Path = a.symbolPath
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

// symbolPanel renders the Go to Symbol float over the tool row's search
// field.
func (a *App) symbolPanel(c *ui.Context, anchor ui.Element) {
	tk := tokens(c.Theme().Dark)
	sz := sizes()
	rows, capped := a.symbolVisibleRows()
	sel := a.symbolSel
	if sel >= len(rows) {
		sel = len(rows) - 1
	}
	if sel < 0 {
		sel = 0
	}
	placeholder, title := "Filter symbols", "Symbols"
	switch a.symbolMode {
	case symbolWorkspaceMode:
		placeholder, title = "Search workspace symbols…", "Workspace Symbols"
	case symbolLocationsMode:
		placeholder, title = "Filter definitions", "Definitions"
	case symbolReferencesMode:
		placeholder, title = "Filter references", "References"
	}

	ui.DialogBase(c, &a.symbolOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(scrimInk)
		// The panel covers the anchor: one search box on screen.
		floatPlace(c, panel, anchor, false, 0)
		if panel.OverlayShortcut(ui.Cmd|ui.Shift, ui.KeyO) || panel.OverlayShortcut(ui.Cmd, ui.KeyT) {
			a.symbolReset()
			a.invalidate()
		}
		floatShell(c, tk, sz, "Go to symbols").Width(floatPanelW).
			Margin(0, 0, 0, 0).Gap(sz.Small).Children(func() {
			_, in := floatSearch(c, tk, sz, &a.symbolQuery, placeholder)
			in.OnChange(func() {
				a.symbolSel = 0
				a.symbolRevealed = -1
				if a.symbolMode == symbolWorkspaceMode {
					a.workspaceQuery(a.tab(), a.symbolSource(), a.symbolQuery)
				}
				a.invalidate()
			})
			// Arrows and Enter arrive through the filter input, the
			// shared float contract.
			n := len(rows)
			in.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind != ui.InputKeyDown || ev.Mods != 0 {
					return false
				}
				switch ev.Key {
				case ui.KeyDown:
					if sel < n-1 {
						a.symbolSel = sel + 1
					}
					a.invalidate()
					return true
				case ui.KeyUp:
					if sel > 0 {
						a.symbolSel = sel - 1
					}
					a.invalidate()
					return true
				case ui.KeyEnter:
					if sel >= 0 && sel < n {
						a.symbolPick(a.tab(), rows[sel])
					}
					return true
				}
				return false
			})

			if len(rows) > 0 {
				capsTitle(c, tk, sz, title)
				ui.Scroll(c).Grow(1).
					MaxHeight(float32(symbolRowsVisible) * sz.FloatRowH).
					MinHeight(0).TrackScroll(&a.symbolSc).
					Label("Symbol list").Children(func() {
					ui.Column(c).FillWidth().Children(func() {
						for i, e := range rows {
							picked := i == sel
							row := ui.ButtonBase(c.Key(fmt.Sprintf("symbol %d %s %d", i, e.Name, e.Line))).
								FillWidth().Shrink(0).Height(sz.FloatRowH).
								Radius(sz.SheetRadius).Label("Symbol " + e.Name)
							row.Background(chrome.RowFace(row, picked, tk))
							chrome.RowMark(row, picked, tk, sz)
							if picked && a.symbolRevealed != i {
								row.ScrollIntoView()
								a.symbolRevealed = i
							}
							if e.Detail != "" {
								row.Tooltip(e.Detail)
							}
							row.Children(func() {
								ui.Row(c).FillWidth().PaddingX(sz.Gap).
									AlignItems(ui.Center).Gap(sz.XS).Children(func() {
									chrome.IconEl(c, "document-code", sz.Icon, tk.Muted)
									// The tree's nesting reads as an indent
									// slot; the name keeps ink, the kind is
									// faint meta.
									if e.Depth > 0 {
										ui.Box(c).Width(float32(min(e.Depth, 4)) * sz.Gap).
											Shrink(0)
									}
									ui.Text(c, e.Name).FontSize(sz.BodySize).
										TextColor(tk.Ink).Shrink(1).MaxLines(1).MinWidth(0)
									ui.Spacer(c).Grow(1)
									if a.symbolMode != symbolFileMode && e.Meta != "" {
										ui.Text(c, e.Meta).FontSize(sz.CapsSize).
											TextColor(tk.Muted).Shrink(1).MaxLines(1).
											MinWidth(0)
									}
									if e.Kind != "" {
										ui.Text(c, e.Kind).FontSize(sz.CapsSize).
											TextColor(tk.Faint).Shrink(0).MaxLines(1)
									}
								})
							})
							if row.Clicked() {
								a.symbolPick(a.tab(), e)
							}
						}
					})
				})
			}

			// The honesty lines: a live request, a missing server, an
			// empty file, an empty filter, and the row cap.
			if a.symbolLoading {
				ui.Text(c, "Loading symbols…").FontSize(sz.BodySize).
					TextColor(tk.Faint).Shrink(0).MaxLines(1)
			}
			if a.symbolNote != "" {
				ui.Text(c, a.symbolNote).FontSize(sz.BodySize).
					TextColor(tk.Muted).Shrink(0).MaxLines(2)
				if a.symbolHint != "" {
					ui.Text(c, a.symbolHint).FontSize(sz.CapsSize).
						TextColor(tk.Faint).Shrink(0).MaxLines(2)
				}
			}
			if capped {
				note := fmt.Sprintf("Only the first %d symbols are shown", symbolCap)
				if strings.TrimSpace(a.symbolQuery) != "" {
					note = fmt.Sprintf("Only the first %d matches are shown", symbolCap)
				}
				ui.Text(c, note).FontSize(sz.CapsSize).TextColor(tk.Faint).
					Shrink(0).MaxLines(1)
			}
			if !a.symbolLoading && a.symbolNote == "" && len(rows) == 0 {
				note := "No symbols in this file"
				switch a.symbolMode {
				case symbolWorkspaceMode:
					note = "No symbols match"
				case symbolLocationsMode:
					note = "No definitions"
				case symbolReferencesMode:
					note = "No references"
				default:
					if strings.TrimSpace(a.symbolQuery) != "" {
						note = "No symbols match"
					}
				}
				ui.Text(c, note).FontSize(sz.BodySize).TextColor(tk.Muted).
					Shrink(0).MaxLines(1)
			}
		})
	})
	// Esc/backdrop close the dialog without running a verb: cancel any
	// request and clear the rows so the next open starts clean.
	if !a.symbolOpen && (a.symbolCancel != nil || a.symbolRows != nil || a.symbolNote != "") {
		a.symbolReset()
	}
}

// symbolVisibleRows returns the rows the panel draws. Workspace results
// are already server-filtered, so only the row cap applies; file and
// definition rows filter locally.
func (a *App) symbolVisibleRows() ([]symbolEntry, bool) {
	if a.symbolMode == symbolWorkspaceMode {
		if len(a.symbolRows) > symbolCap {
			return a.symbolRows[:symbolCap], true
		}
		return a.symbolRows, false
	}
	return symbolRowsFor(a.symbolRows, a.symbolQuery)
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

// canonicalDiskPath resolves symlinks where the path exists; a missing
// path keeps its literal form so a deleted target still maps by name.
func canonicalDiskPath(p string) string {
	if p == "" {
		return ""
	}
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	return p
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

func symbolErrorNote(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "The language server did not answer in time"
	case errors.Is(err, context.Canceled):
		return "Symbol lookup was cancelled"
	}
	return "Symbol lookup failed: " + err.Error()
}
