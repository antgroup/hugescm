package serow

// overlays_wire.go is the floating panels' only wiring point: it turns
// the app's rows into the package's display rows and hands the state
// pointers and verbs through each panel's Host.

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/ui/overlays"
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

// symbolOverlay mounts the Go to Symbol float outside the page's
// rebuild: its search field keeps the keyboard while the page and the
// rows move underneath.
func (a *App) symbolOverlay() {
	a.ensureSymbolSignals()
	ui.Show(a.symbol.open.Get, func() {
		// The value lives with the mounted float: a key change cancels
		// the request in flight and drops an older answer.
		a.symbol.async = nil
		if a.symbol.fetchOn {
			src := a.symbolSource()
			a.symbol.async = ui.NewAsync(a.symbol.job.Get, func(ctx context.Context, job symbolJob) ([]symbolEntry, error) {
				return fetchSymbols(ctx, src, job)
			})
		}
		a.symbolPanel(a.anchor.search)
	})
}

// searchOverlay mounts the workspace search float outside the page's
// rebuild: its fields keep the keyboard while results move underneath.
func (a *App) searchOverlay() {
	a.ensureSearchSignals()
	ui.Show(a.search.open.Get, func() {
		a.search.async = nil
		if a.search.fetchOn {
			src := a.searchSourceFor()
			a.search.async = ui.NewAsync(a.search.job.Get, func(ctx context.Context, job searchJob) (searchResult, error) {
				return fetchSearch(ctx, src, job)
			})
		}
		a.searchPanel(a.anchor.search)
	})
}

// ccOverlay mounts the Command Center outside the page's rebuild: the
// float keeps its field mounted while signals move the list.
func (a *App) ccOverlay() {
	a.ensureCCSignals()
	ui.Show(a.commandCenter.open.Get, func() { a.mountCommandCenter() })
}

// mountCommandCenter builds the float once per open, with a memo that
// rebuilds the rows as the query, the pick or the walk changes.
func (a *App) mountCommandCenter() {
	c := ui.Current()
	tk, sz := tokens(bodyDark(c)), sizes()
	// Capture the fetch on the UI thread: the goroutine reads this copy,
	// so a test replacing the seam never races it.
	fetch := ccWalkFetch
	walk := ui.NewAsync(a.commandCenter.walkKey.Get, func(ctx context.Context, k ccWalkKey) ([]string, error) {
		if k.tab == nil {
			return nil, nil
		}
		return fetch(ctx, k.tab)
	})
	cmds := a.paletteCommands()
	data := ui.NewMemoFunc(func() overlays.CommandCenterData {
		query := a.commandCenter.query.Get()
		if ccIsCommandQuery(query) {
			rows := ccBuildCommandRows(cmds, query[1:], a.commandCenter.recent)
			display := make([]overlays.Row, len(rows))
			for i, r := range rows {
				display[i] = overlays.Row{
					ID: r.cmdID, Name: r.name, Group: r.group, Key: r.key, Hits: r.hits,
				}
			}
			return overlays.CommandCenterData{Rows: display, CommandMode: true}
		}
		files := walk.Get()
		var recents []string
		if t := a.tab(); t != nil {
			recents = t.ccRecents()
		}
		rows, nRecents, capped := ccBuildRows(files, recents, query)
		display := make([]overlays.Row, len(rows))
		for i, r := range rows {
			display[i] = overlays.Row{Path: r.path, Name: r.name, Dir: r.dir, Hits: r.hits}
		}
		return overlays.CommandCenterData{Rows: display, NRecents: nRecents, Capped: capped}
	}, nil)
	overlays.CommandCenter(a.overlaysChrome(tk, sz), overlays.CommandCenterHost{
		Open:     a.commandCenter.open,
		Query:    a.commandCenter.query,
		Sel:      a.commandCenter.sel,
		Revealed: a.commandCenter.revealed,
		Scroll:   &a.commandCenter.scroll,
		Data:     data,
		Cap:      ccCapQuery,
		OverlayKey: func(panel ui.Element) bool {
			a.overlayKey("command_center", panel, a.ccReset)
			return a.overlayKey("command_palette", panel, a.ccReset)
		},
		Pick: func(key string) {
			if ccIsCommandQuery(a.commandCenter.query.Peek()) {
				a.ccPickCommand(cmds, key)
				return
			}
			a.ccPick(a.tab(), key)
		},
	}, a.anchor.search)
}

// branchPickerOverlay mounts the branch picker outside the page's
// rebuild: its filter keeps the keyboard and its rows and upstream line
// follow their signals while the page moves underneath.
func (a *App) branchPickerOverlay() {
	ui.Show(a.branchPicker.open.Get, func() { a.openBranchPicker(a.anchor.branch) })
}

// openBranchPicker mounts the branch widget's popover.
func (a *App) openBranchPicker(anchor ui.Rect) {
	c := ui.Current()
	t := a.tab()
	t.ensureHistorySignals()
	q := a.branchPicker.query
	// The rows and HEAD are getters over the tab's published signals: an
	// open picker follows a listing landing in place, without a rebuild.
	rows := func() []string {
		branches := t.branchesNow()
		query := strings.TrimSpace(q.Get())
		list := floatFilter(branches, query)
		// A failed walk still answers the current branch; no dead picker.
		// The unborn/detached sentinels are not branches and cannot be
		// switched to, so they never become a row.
		if cur := t.currentBranchName(); len(list) == 0 && query == "" &&
			cur != "" && !placeholderBranch(cur) {
			list = []string{cur}
		}
		return list
	}
	// Create only for a typed name no local branch owns.
	canCreate := func() bool {
		if a.branchPicker.compareFor != "" {
			return false
		}
		query := strings.TrimSpace(q.Get())
		return query != "" && !slices.Contains(t.branchesNow(), query)
	}
	compareMode := func() bool { return a.branchPicker.compareFor != "" }
	compareCommits := func() []overlays.RefChoice {
		if !compareMode() {
			return nil
		}
		query := strings.TrimSpace(q.Get())
		rows := t.commitsSnapshot()
		out := make([]overlays.RefChoice, 0, 12)
		for _, cm := range rows {
			if len(out) >= 12 {
				break
			}
			label := shortRev(cm.Hash) + " " + cm.Message
			if query != "" && fuzzyMatch(label, query) == nil && fuzzyMatch(cm.Hash, query) == nil {
				continue
			}
			out = append(out, overlays.RefChoice{Rev: cm.Hash, Label: label})
		}
		return out
	}
	sync := func() overlays.Sync {
		if t.syncOut == nil {
			return overlays.Sync{}
		}
		st := t.syncOut.Get()
		return overlays.Sync{Upstream: st.Name, Ahead: st.Ahead, Behind: st.Behind, OK: st.Configured()}
	}
	remotes := func() []overlays.RemoteRef {
		if t.remotesOut == nil {
			return nil
		}
		rows := t.remotesOut.Get()
		out := make([]overlays.RemoteRef, 0, len(rows))
		for _, row := range rows {
			out = append(out, overlays.RemoteRef{Remote: row.Remote, Name: row.Name})
		}
		return out
	}
	tags := func() []string {
		if t.tagsOut == nil {
			return nil
		}
		rows := t.tagsOut.Get()
		out := make([]string, 0, len(rows))
		for _, tag := range rows {
			out = append(out, tag.Name)
		}
		return out
	}
	var setupUpstream func(branch, remote, remoteBranch string)
	if b := t.remoteBackend(); b != nil && b.CanSetUpstream() {
		setupUpstream = func(branch, remote, remoteBranch string) {
			go t.setUpstream(branch, remote, remoteBranch)
		}
	}
	overlays.BranchPicker(a.overlaysChrome(tokens(bodyDark(c)), sizes()), overlays.BranchPickerHost{
		Open:     a.branchPicker.open,
		Query:    q,
		Sel:      a.branchPicker.sel,
		Revealed: a.branchPicker.revealed,
		Scroll:   &a.branchPicker.listScroll,
		Rows:     rows,
		Current:  t.currentBranchName,
		CurrentPlaceholder: func() bool {
			return placeholderBranch(t.currentBranchName())
		},
		CanCreate: canCreate,
		Sync:      sync,
		Mode:      func() string { return a.branchPicker.mode },
		PromptLabel: func() string {
			if a.branchPicker.mode == "rename" {
				return i18n.T("Rename branch to")
			}
			return i18n.T("Create tag")
		},
		Placeholder:    func() string { return a.branchPicker.placeholder.Peek() },
		PlaceholderSig: a.branchPicker.placeholder,
		Remotes:        remotes,
		Tags:           tags,
		CompareMode:    compareMode,
		Compare: func(name, how string) {
			switch how {
			case "ref":
				a.promptComparePicker(t, name, name)
			case "worktree":
				a.openCompare(t, name, "", name, i18n.T("Working Tree"))
			case "mergebase":
				a.compareWithMergeBase(t, name, name)
			}
		},
		PickCompare: func(rev, label string) { a.comparePick(t, rev, label) },
		Commits:     compareCommits,
		Create:      func(q string) { go t.createBranch(q) },
		Pick: func(name string) {
			if a.branchPicker.compareFor != "" {
				a.comparePick(t, name, name)
				return
			}
			a.pickBranch(name)
		},
		SubmitPrompt: a.submitBranchPrompt,
		PickRemote: func(remote, name string) {
			if a.branchPicker.compareFor != "" {
				short := remote + "/" + name
				a.comparePick(t, short, short)
				return
			}
			a.pickRemoteBranch(remote, name)
		},
		RenameBranch: a.promptRenameBranch,
		DeleteBranch: func(name string) { a.confirmRefDelete("branch", name) },
		SetUpstream:  setupUpstream,
		MergeBranch: func(name string) {
			a.startMergeOp(t, "merge", name, name)
		},
		RebaseBranch: func(name string) {
			a.startMergeOp(t, "rebase", name, name)
		},
		NewTag:     a.promptNewTag,
		DeleteTag:  func(name string) { a.confirmRefDelete("tag", name) },
		Copy:       a.setClipboardFn,
		Invalidate: a.invalidate,
	}, anchor)
}

// refCreateDialog mounts the create-branch / create-tag name dialog.
func (a *App) refCreateDialog(tk theme, sz metrics) {
	r := &a.refCreate
	if r.open == nil || r.kind == "" {
		return
	}
	title, placeholder, commit := "Create branch", "Branch name…", "Create branch"
	var hint string
	if r.kind == "tag" {
		title, placeholder, commit = "Create tag", "Tag name…", "Create tag"
		hint = i18n.Sprintf("Create a tag at %s.", r.label)
	} else {
		hint = i18n.Sprintf("Create a branch at %s.", r.label)
	}
	overlays.RefDialog(a.overlaysChrome(tk, sz), overlays.RefDialogHost{
		Open: r.open, Text: r.text, SwitchNew: r.switchNew,
		Annotated: r.annotated, Message: r.message,
		Title: title, Hint: hint, Placeholder: placeholder, Commit: commit,
		ShowSwitch: r.kind == "branch", ShowAnnotated: r.kind == "tag", Err: r.err,
		Submit:     a.submitRefCreate,
		ClearError: func() { r.err = "" },
		Invalidate: a.invalidate,
	})
}

// stashPromptDialog mounts the stash-with-message dialog on the shared
// name dialog.
func (a *App) stashPromptDialog(tk theme, sz metrics) {
	r := &a.stashPrompt
	if r.open == nil {
		return
	}
	overlays.RefDialog(a.overlaysChrome(tk, sz), overlays.RefDialogHost{
		Open: r.open, Text: r.text, Title: "Stash changes",
		Hint: i18n.T("Leave a message for this stash."), Placeholder: "Stash message…",
		Commit:     "Stash",
		Err:        r.err,
		Submit:     a.submitStashPrompt,
		ClearError: func() { r.err = "" },
		Invalidate: a.invalidate,
	})
}

// remotesDialog mounts the remotes dialog.
func (a *App) remotesDialog(tk theme, sz metrics) {
	r := &a.remotes
	if r.open == nil {
		return
	}
	rows := make([]overlays.RemoteRow, len(r.rows))
	for i, row := range r.rows {
		rows[i] = overlays.RemoteRow{Name: row.Name, URL: row.URL}
	}
	overlays.RemoteDialog(a.overlaysChrome(tk, sz), overlays.RemoteDialogHost{
		Open: r.open, Name: r.name, URL: r.url, Rows: rows, Err: r.err,
		Editing:    r.editing,
		EditURL:    r.editURL,
		Add:        a.submitAddRemote,
		Remove:     a.confirmRemoveRemote,
		Fetch:      a.fetchRemoteRow,
		Edit:       a.startEditRemote,
		CancelEdit: a.cancelEditRemote,
		SaveEdit:   a.submitEditRemote,
		ClearError: func() { r.err = "" },
		Invalidate: a.invalidate,
	})
}

// recentsPopover opens the recent-repositories menu.
func (a *App) recentsPopover(anchor ui.Rect) {
	c := ui.Current()
	// The field types into the signal directly; this build only reads it.
	q := a.recents.query
	roots := filterRecents(a.recentsSnapshot(), strings.TrimSpace(q.Peek()))
	recentRows := make([]overlays.Recent, len(roots))
	for i, root := range roots {
		recentRows[i] = overlays.Recent{Root: root, Name: filepath.Base(root), Parent: tildeParent(root)}
	}
	var initFn, cloneFn func()
	if len(initKindsFn()) > 0 {
		initFn = a.openInitDialog
	}
	if len(cloneKindsFn()) > 0 {
		cloneFn = a.openCloneDialog
	}
	overlays.Recents(a.overlaysChrome(tokens(bodyDark(c)), sizes()), overlays.RecentsHost{
		Open:       a.recents.open,
		Query:      q,
		Sel:        a.recents.sel,
		Revealed:   a.recents.revealed,
		Scroll:     &a.recents.scroll,
		Roots:      recentRows,
		Current:    a.repoRoot(),
		Visible:    recentsVisible,
		Pick:       func(root string) { a.requestOpenTab(root) },
		Choose:     a.chooseRepoDialog,
		Initialize: initFn,
		Clone:      cloneFn,
		OpenWindow: a.openVCSWindow,
		Invalidate: a.invalidate,
	}, anchor)
}

// repoLifecycleDialog mounts the Initialize / Clone repository dialog.
func (a *App) repoLifecycleDialog(tk theme, sz metrics) {
	r := &a.repoDialog
	if r.open == nil {
		return
	}
	overlays.RepoDialog(a.overlaysChrome(tk, sz), overlays.RepoDialogHost{
		Open: r.open, Mode: r.mode, URL: r.url, Path: r.path,
		Kind: r.kind, Kinds: r.kinds, Err: r.err, Busy: r.busy,
		Submit:     a.submitRepoDialog,
		Browse:     a.browseRepoDialogPath,
		ClearError: func() { r.err = "" },
		Invalidate: a.invalidate,
	})
}

// searchDisplayRows converts the visible hits for the search float. The
// panel re-reads it when a landing bumps its version.
func (a *App) searchDisplayRows() []overlays.SearchRow {
	hits, _ := a.searchVisibleRows()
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
	return display
}

// searchPanel opens the workspace search float.
func (a *App) searchPanel(anchor ui.Rect) {
	c := ui.Current()
	t := a.tab()
	flip := func() {
		a.search.sel.Set(0)
		a.search.revealed.Set(-1)
		a.bumpSearch()
		a.searchRun(t, a.search.query.Peek())
	}
	overlays.Search(a.overlaysChrome(tokens(bodyDark(c)), sizes()), overlays.SearchHost{
		Open:        a.search.open,
		Query:       a.search.query,
		Sel:         a.search.sel,
		Revealed:    a.search.revealed,
		Scroll:      &a.search.scroll,
		ReplaceText: a.search.replaceText,
		Include:     a.search.include,
		Exclude:     a.search.exclude,
		ChordText:   a.search.chordText,
		Ver:         a.search.ver,
		MatchCase:   func() bool { return a.search.matchCase },
		WholeWord:   func() bool { return a.search.wholeWord },
		Regex:       func() bool { return a.search.regex },
		Rows:        a.searchDisplayRows,
		Capped: func() bool {
			_, capped := a.searchVisibleRows()
			return capped
		},
		Overflow: func() bool { return a.searchOverflowNow() },
		Note:     func() string { return a.search.note },
		Hint:     func() string { return a.search.hint },
		Summary:  func() string { return searchSummary(a.searchResultNow().rows) },
		History:  func() []string { return a.search.history },
		Cap:      searchCap,
		Run: func(q string) {
			a.search.sel.Set(0)
			a.search.revealed.Set(-1)
			a.bumpSearch()
			a.searchRun(t, q)
		},
		FlipCase: func() {
			a.search.matchCase = !a.search.matchCase
			flip()
		},
		FlipWord: func() {
			a.search.wholeWord = !a.search.wholeWord
			flip()
		},
		FlipRegex: func() {
			a.search.regex = !a.search.regex
			flip()
		},
		Pick: func(row overlays.SearchRow) {
			a.searchPick(t, searchHit{Path: row.Path, Line: row.Line, Col: row.Col})
		},
		ReplaceOne: func(row overlays.SearchRow) {
			a.searchReplaceOne(t, searchHit{Path: row.Path, Line: row.Line, Col: row.Col})
		},
		PlanStart:  func() { a.searchPlanStart(t) },
		OverlayKey: func(panel ui.Element) bool { return a.overlayKey("search", panel, a.searchReset) },
		Close:      a.searchReset,
		AfterClose: func() {
			// Esc/backdrop close the dialog without a verb: cancel any request.
			if !a.search.open.Peek() && (a.search.fetchOn || a.search.note != "") {
				a.searchReset()
			}
		},
		Invalidate: a.wake,
	}, anchor)
}

// symbolDisplayRows converts the visible entries for the picker. The
// panel re-reads it when a landing bumps its version, so the rows follow
// the request without remounting the float.
func (a *App) symbolDisplayRows() []overlays.SymbolRow {
	rows, _ := a.symbolVisibleRows()
	display := make([]overlays.SymbolRow, len(rows))
	for i, e := range rows {
		display[i] = overlays.SymbolRow{
			Name: e.Name, Detail: e.Detail, Kind: e.Kind,
			Line: e.Line, Col: e.Col, Depth: e.Depth,
			Path: e.Path, UTF16: e.UTF16, External: e.External, Meta: e.Meta,
		}
	}
	return display
}

// symbolPanel opens the Go to Symbol float.
func (a *App) symbolPanel(anchor ui.Rect) {
	c := ui.Current()
	t := a.tab()
	overlays.Symbols(a.overlaysChrome(tokens(bodyDark(c)), sizes()), overlays.SymbolHost{
		Open:     a.symbol.open,
		Query:    a.symbol.query,
		Sel:      a.symbol.sel,
		Revealed: a.symbol.revealed,
		Scroll:   &a.symbol.scroll,
		Ver:      a.symbol.ver,
		Rows:     a.symbolDisplayRows,
		Title: func() string {
			title, _, _ := symbolCopy(a.symbol.mode, a.symbol.query.Peek())
			return title
		},
		Placeholder: func() string {
			_, placeholder, _ := symbolCopy(a.symbol.mode, a.symbol.query.Peek())
			return placeholder
		},
		NoMatch: func() string {
			_, _, noMatch := symbolCopy(a.symbol.mode, a.symbol.query.Peek())
			return noMatch
		},
		ShowMeta: func() bool { return a.symbol.mode != symbolFileMode },
		Note:     func() string { return a.symbol.note },
		Hint:     func() string { return a.symbol.hint },
		Capped: func() bool {
			_, capped := a.symbolVisibleRows()
			return capped
		},
		Cap: symbolCap,
		OverlayKey: func(panel ui.Element) bool {
			a.overlayKey("go_to_symbol", panel, a.symbolReset)
			return a.overlayKey("workspace_symbols", panel, a.symbolReset)
		},
		Close: a.symbolReset,
		RunQuery: func(q string) {
			a.symbol.sel.Set(0)
			a.symbol.revealed.Set(-1)
			if a.symbol.mode == symbolWorkspaceMode {
				a.workspaceQuery(a.tab(), q)
			}
			a.wake()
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
			if !a.symbol.open.Peek() && (a.symbol.static != nil || a.symbol.note != "" || a.symbol.fetchOn) {
				a.symbolReset()
			}
		},
		Invalidate: a.wake,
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
