package crane

// overlays_wire.go is the floating panels' only wiring point: it turns
// the app's rows into the package's display rows and hands the state
// pointers and verbs through each panel's Host.

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/antgroup/hugescm/internal/crane/ui/overlays"
	"github.com/egoist/mygo/ui"
)

// overlaysChrome builds the injected rendering for one float frame.
func (a *App) overlaysChrome(tk theme, sz metrics) overlays.Chrome {
	return overlays.Chrome{
		Theme:    tk,
		Metrics:  sz,
		MonoFont: diffFont,
		Scrim:    scrimInk,
	}
}

// commandCenterPanel opens the Command Center over the search field.
func (a *App) commandCenterPanel(c *ui.Context, anchor ui.Element) {
	t := a.tab()
	files, done := t.ccSnapshot()
	recents := t.ccRecents()
	rows, nRecents, capped := ccBuildRows(files, recents, a.ccQuery)
	display := make([]overlays.Row, len(rows))
	for i, r := range rows {
		display[i] = overlays.Row{Path: r.path, Name: r.name, Dir: r.dir, Hits: r.hits}
	}
	overlays.CommandCenter(c, a.overlaysChrome(tokens(c.Theme().Dark), sizes()), overlays.CommandCenterHost{
		Open:       &a.ccOpen,
		Query:      &a.ccQuery,
		Sel:        &a.ccSel,
		Rows:       display,
		NRecents:   nRecents,
		Done:       done,
		Capped:     capped,
		Cap:        ccCapQuery,
		WantWalk:   func() { a.wantCCWalk(t) },
		OverlayKey: func(panel ui.Element) bool { return a.overlayKey("command_center", panel) },
		Pick:       func(path string) { a.ccPick(t, path) },
		Invalidate: a.invalidate,
	}, anchor)
}

// branchPicker opens the branch widget's popover.
func (a *App) branchPicker(c *ui.Context, anchor ui.Element) {
	t := a.tab()
	t.mu.Lock()
	branches := append([]string(nil), t.branches...)
	t.mu.Unlock()
	current := t.branchName()
	list := floatFilter(branches, a.branchQuery)
	// A failed walk still answers the current branch; no dead picker.
	// The unborn/detached sentinels are not branches and cannot be
	// switched to, so they never become a row.
	if len(list) == 0 && strings.TrimSpace(a.branchQuery) == "" &&
		current != "" && !placeholderBranch(current) {
		list = []string{current}
	}
	// Create only for a typed name no local branch owns.
	query := strings.TrimSpace(a.branchQuery)
	canCreate := query != ""
	if canCreate && slices.Contains(branches, query) {
		canCreate = false
	}
	sync := overlays.Sync{}
	if upstream, ahead, behind, ok := t.branchSync(); ok {
		sync = overlays.Sync{Upstream: upstream, Ahead: ahead, Behind: behind, OK: true}
	}
	overlays.BranchPicker(c, a.overlaysChrome(tokens(c.Theme().Dark), sizes()), overlays.BranchPickerHost{
		Open:               &a.branchPickerOpen,
		Query:              &a.branchQuery,
		Sel:                &a.bpSel,
		Revealed:           &a.bpRevealed,
		Scroll:             &a.bpListSc,
		Rows:               list,
		Current:            current,
		CurrentPlaceholder: placeholderBranch(current),
		CanCreate:          canCreate,
		Sync:               sync,
		Create:             func(q string) { go t.createBranch(q) },
		Pick:               func(name string) { a.pickBranch(name) },
		Invalidate:         a.invalidate,
	}, anchor)
}

// recentsPopover opens the recent-repositories menu.
func (a *App) recentsPopover(c *ui.Context, anchor ui.Element) {
	roots := filterRecents(a.recentsSnapshot(), strings.TrimSpace(a.recentsQuery))
	recentRows := make([]overlays.Recent, len(roots))
	for i, root := range roots {
		recentRows[i] = overlays.Recent{Root: root, Name: filepath.Base(root), Parent: tildeParent(root)}
	}
	overlays.Recents(c, a.overlaysChrome(tokens(c.Theme().Dark), sizes()), overlays.RecentsHost{
		Open:       &a.recentsOpen,
		Query:      &a.recentsQuery,
		Sel:        &a.recentsSel,
		Revealed:   &a.recentsRevealed,
		Scroll:     &a.recentsSc,
		Roots:      recentRows,
		Current:    a.repoRoot(),
		Visible:    recentsVisible,
		Pick:       func(root string) { a.requestOpenTab(root) },
		Choose:     a.chooseRepoDialog,
		Invalidate: a.invalidate,
	}, anchor)
}

// searchPanel opens the workspace search float.
func (a *App) searchPanel(c *ui.Context, anchor ui.Element) {
	t := a.tab()
	hits, capped := a.searchVisibleRows()
	display := make([]overlays.SearchRow, len(hits))
	for i, h := range hits {
		text, marks := searchLineView(h.Text, h.Spans, 160)
		display[i] = overlays.SearchRow{
			Path:     h.Path,
			Line:     h.Line,
			Col:      h.Col,
			Text:     text,
			Hits:     marks,
			Location: midPath(h.Path, 36) + ":" + fmt.Sprint(h.Line+1),
		}
	}
	flip := func() {
		a.searchSel, a.searchRevealed = 0, -1
		a.searchRun(t, a.searchQuery)
		a.invalidate()
	}
	overlays.Search(c, a.overlaysChrome(tokens(c.Theme().Dark), sizes()), overlays.SearchHost{
		Open:        &a.searchOpen,
		Query:       &a.searchQuery,
		Sel:         &a.searchSel,
		Revealed:    &a.searchRevealed,
		Scroll:      &a.searchSc,
		ReplaceText: &a.searchReplaceText,
		Include:     &a.searchInclude,
		Exclude:     &a.searchExclude,
		ChordText:   &a.searchChordText,
		MatchCase:   a.searchMatchCase,
		WholeWord:   a.searchWholeWord,
		Regex:       a.searchRegex,
		Rows:        display,
		Capped:      capped,
		Overflow:    a.searchCapped,
		Loading:     a.searchLoading,
		Note:        a.searchNote,
		Hint:        a.searchHint,
		Summary:     searchSummary(a.searchRows),
		History:     a.searchHistory,
		Cap:         searchCap,
		Run: func(q string) {
			a.searchSel, a.searchRevealed = 0, -1
			a.searchRun(t, q)
			a.invalidate()
		},
		FlipCase: func() {
			a.searchMatchCase = !a.searchMatchCase
			flip()
		},
		FlipWord: func() {
			a.searchWholeWord = !a.searchWholeWord
			flip()
		},
		FlipRegex: func() {
			a.searchRegex = !a.searchRegex
			flip()
		},
		Pick: func(row overlays.SearchRow) {
			a.searchPick(t, searchHit{Path: row.Path, Line: row.Line, Col: row.Col})
		},
		ReplaceOne: func(row overlays.SearchRow) {
			a.searchReplaceOne(t, searchHit{Path: row.Path, Line: row.Line, Col: row.Col})
		},
		PlanStart:  func() { a.searchPlanStart(t) },
		OverlayKey: func(panel ui.Element) bool { return a.overlayKey("search", panel) },
		Close:      a.searchReset,
		AfterClose: func() {
			// Esc/backdrop close the dialog without a verb: cancel any request.
			if !a.searchOpen && (a.searchCancel != nil || a.searchRows != nil || a.searchNote != "") {
				a.searchReset()
			}
		},
		Invalidate: a.invalidate,
	}, anchor)
}

// symbolPanel opens the Go to Symbol float.
func (a *App) symbolPanel(c *ui.Context, anchor ui.Element) {
	t := a.tab()
	rows, capped := a.symbolVisibleRows()
	display := make([]overlays.SymbolRow, len(rows))
	for i, e := range rows {
		display[i] = overlays.SymbolRow{
			Name: e.Name, Detail: e.Detail, Kind: e.Kind,
			Line: e.Line, Col: e.Col, Depth: e.Depth,
			Path: e.Path, UTF16: e.UTF16, External: e.External, Meta: e.Meta,
		}
	}
	title, placeholder, noMatch := symbolCopy(a.symbolMode, a.symbolQuery)
	overlays.Symbols(c, a.overlaysChrome(tokens(c.Theme().Dark), sizes()), overlays.SymbolHost{
		Open:        &a.symbolOpen,
		Query:       &a.symbolQuery,
		Sel:         &a.symbolSel,
		Revealed:    &a.symbolRevealed,
		Scroll:      &a.symbolSc,
		Rows:        display,
		Title:       title,
		Placeholder: placeholder,
		NoMatch:     noMatch,
		ShowMeta:    a.symbolMode != symbolFileMode,
		Loading:     a.symbolLoading,
		Note:        a.symbolNote,
		Hint:        a.symbolHint,
		Capped:      capped,
		Cap:         symbolCap,
		OverlayKey: func(panel ui.Element) bool {
			return a.overlayKey("go_to_symbol", panel) || a.overlayKey("workspace_symbols", panel)
		},
		Close: a.symbolReset,
		RunQuery: func(q string) {
			a.symbolSel, a.symbolRevealed = 0, -1
			if a.symbolMode == symbolWorkspaceMode {
				a.workspaceQuery(a.tab(), a.symbolSource(), q)
			}
			a.invalidate()
		},
		Pick: func(row overlays.SymbolRow) {
			a.symbolPick(t, symbolEntry{
				Name: row.Name, Detail: row.Detail, Kind: row.Kind,
				Line: row.Line, Col: row.Col, Depth: row.Depth,
				Path: row.Path, UTF16: row.UTF16, External: row.External, Meta: row.Meta,
			})
		},
		AfterClose: func() {
			// Esc/backdrop close the dialog without running a verb: cancel
			// any request and clear the rows so the next open starts clean.
			if !a.symbolOpen && (a.symbolCancel != nil || a.symbolRows != nil || a.symbolNote != "") {
				a.symbolReset()
			}
		},
		Invalidate: a.invalidate,
	}, anchor)
}

// symbolCopy names the picker's floating copy for one mode.
func symbolCopy(mode symbolMode, query string) (title, placeholder, noMatch string) {
	placeholder, title = "Filter symbols", "Symbols"
	noMatch = "No symbols in this file"
	switch mode {
	case symbolWorkspaceMode:
		placeholder, title = "Search workspace symbols…", "Workspace Symbols"
		noMatch = "No symbols match"
	case symbolLocationsMode:
		placeholder, title = "Filter definitions", "Definitions"
		noMatch = "No definitions"
	case symbolReferencesMode:
		placeholder, title = "Filter references", "References"
		noMatch = "No references"
	default:
		if strings.TrimSpace(query) != "" {
			noMatch = "No symbols match"
		}
	}
	return title, placeholder, noMatch
}
