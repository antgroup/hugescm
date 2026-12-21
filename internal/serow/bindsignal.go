package serow

// bindsignal.go makes the retained UI's signals once per mount: the
// floats, dialogs and scroll states the view reads. Plain app state no
// longer mirrors a widget through a bind; a widget that writes state
// takes the signal itself.

import (
	"github.com/egoist/mygo/ui"
)

// ensureViewSignals makes every view-owned signal once, before a handler
// or the view reads one. Boot opens a repository before the window
// mounts, and the open/close gates read the floats' flags; the mount
// reuses what boot made.
func (a *App) ensureViewSignals() {
	a.ensureCCSignals()
	a.ensureFileOpsSignals()
	a.ensureWorkspaceSignals()
	a.ensurePickerSignals()
	a.ensureRefCreateSignals()
	a.ensureStashPromptSignals()
	a.ensureRemoteSignals()
	a.ensureRepoDialogSignals()
	a.ensureSearchSignals()
	a.ensureSettingsSignals()
	a.ensureDialogSignals()
	a.ensureSymbolSignals()
	a.ensureDiagnosticsSignals()
	a.ensureClipSignals()
	a.ensurePerfSignal()
	if a.termTabEditText == nil {
		a.termTabEditText = ui.NewSignal("")
	}
}

// bumpVersion asks the whole window to rebuild its immediate-mode views.
func (a *App) bumpVersion() {
	// Created here only if the view never made it: replacing a signal the
	// view already reads would orphan that view's binding. bumpVersion
	// runs on the window thread, as the view does.
	if a.ver == nil {
		a.ver = ui.NewSignal(0)
	}
	a.ver.Update(func(v int) int { return v + 1 })
}

// invalidateSettings asks the settings window to remake its page: its
// verbs run on the window thread, as its view does.
func (a *App) invalidateSettings() {
	if a.settingsVer == nil {
		return
	}
	// One bump per frame: the rebuild is parity-keyed, so two bumps between
	// frames would cancel and skip it.
	if a.settingsPending.Swap(true) {
		return
	}
	a.settingsVer.Update(func(v int) int { return v + 1 })
}

// refreshSettingWindows rebuilds both the workbench (live appearance) and
// the settings page (its own version signal) after a setting lands.
func (a *App) refreshSettingWindows() {
	a.invalidateWindows()
	a.invalidateSettings()
}

// ensureCCSignals makes the Command Center's signals once, before any
// view or handler reads them.
func (a *App) ensureCCSignals() {
	if a.commandCenter.open != nil {
		return
	}
	a.commandCenter.open = ui.NewSignal(false)
	a.commandCenter.query = ui.NewSignal("")
	a.commandCenter.sel = ui.NewSignal(0)
	a.commandCenter.revealed = ui.NewSignal(-1)
	a.commandCenter.walkKey = ui.NewSignal(ccWalkKey{})
}

// ensureFileOpsSignals makes the Files dialogs' signals once, before any
// view or handler reads them.
func (a *App) ensureFileOpsSignals() {
	if a.fileOpOpen != nil {
		return
	}
	a.fileOpOpen = ui.NewSignal(false)
	a.fileOpText = ui.NewSignal("")
	a.confirmDelete = ui.NewSignal(false)
}

// ensurePickerSignals makes the branch picker's and the recents menu's
// signals once, before any view or handler reads them.
func (a *App) ensurePickerSignals() {
	if a.branchPicker.open != nil {
		return
	}
	a.branchPicker.open = ui.NewSignal(false)
	a.branchPicker.query = ui.NewSignal("")
	a.branchPicker.sel = ui.NewSignal(0)
	a.branchPicker.revealed = ui.NewSignal(-1)
	a.branchPicker.placeholder = ui.NewSignal("Switch or type to create a branch…")
	a.recents.open = ui.NewSignal(false)
	a.recents.query = ui.NewSignal("")
	a.recents.sel = ui.NewSignal(0)
	a.recents.revealed = ui.NewSignal(-1)
}

// ensureRefCreateSignals makes the commit-ref dialog's signals once.
func (a *App) ensureRefCreateSignals() {
	if a.refCreate.open != nil {
		return
	}
	a.refCreate.open = ui.NewSignal(false)
	a.refCreate.text = ui.NewSignal("")
	a.refCreate.switchNew = ui.NewSignal(false)
	a.refCreate.annotated = ui.NewSignal(false)
	a.refCreate.message = ui.NewSignal("")
}

// ensureStashPromptSignals makes the stash message dialog's signals once.
func (a *App) ensureStashPromptSignals() {
	if a.stashPrompt.open != nil {
		return
	}
	a.stashPrompt.open = ui.NewSignal(false)
	a.stashPrompt.text = ui.NewSignal("")
}

// ensureRemoteSignals makes the remotes dialog's signals once.
func (a *App) ensureRemoteSignals() {
	if a.remotes.open != nil {
		return
	}
	a.remotes.open = ui.NewSignal(false)
	a.remotes.name = ui.NewSignal("")
	a.remotes.url = ui.NewSignal("")
	a.remotes.editURL = ui.NewSignal("")
}

// ensureRepoDialogSignals makes the repository lifecycle dialog's
// signals once.
func (a *App) ensureRepoDialogSignals() {
	if a.repoDialog.open != nil {
		return
	}
	a.repoDialog.open = ui.NewSignal(false)
	a.repoDialog.url = ui.NewSignal("")
	a.repoDialog.path = ui.NewSignal("")
	a.repoDialog.kind = ui.NewSignal(0)
}

// ensureSearchSignals makes the workspace search float's signals once,
// before any view or handler reads them.
func (a *App) ensureSearchSignals() {
	if a.search.open != nil {
		return
	}
	a.search.open = ui.NewSignal(false)
	a.search.query = ui.NewSignal("")
	a.search.replaceText = ui.NewSignal("")
	a.search.include = ui.NewSignal("")
	a.search.exclude = ui.NewSignal("")
	a.search.sel = ui.NewSignal(0)
	a.search.revealed = ui.NewSignal(-1)
	a.search.chordText = ui.NewSignal(false)
	a.search.ver = ui.NewSignal[uint64](0)
	a.search.job = ui.NewSignal(searchJob{})
}

// bumpSearch asks the mounted search float to re-read its results and
// option chips.
func (a *App) bumpSearch() {
	a.ensureSearchSignals()
	a.search.ver.Update(func(v uint64) uint64 { return v + 1 })
}

// dropViewSignals forgets every view-owned signal, so the next test's
// mount makes fresh ones: an earlier Tester's engine may still be
// subscribed to the old signals, and a write would run its handlers
// against reset state. Tests only; production mounts once.
func (a *App) dropViewSignals() {
	a.commandCenter.open, a.commandCenter.query, a.commandCenter.sel, a.commandCenter.revealed, a.commandCenter.walkKey = nil, nil, nil, nil, nil
	a.fileOpOpen, a.fileOpText, a.confirmDelete = nil, nil, nil
	a.branchPicker.open, a.branchPicker.query, a.branchPicker.sel, a.branchPicker.revealed, a.branchPicker.placeholder = nil, nil, nil, nil, nil
	a.refCreate.open, a.refCreate.text, a.refCreate.switchNew = nil, nil, nil
	a.refCreate.annotated, a.refCreate.message = nil, nil
	a.stashPrompt.open, a.stashPrompt.text = nil, nil
	a.remotes.open, a.remotes.name, a.remotes.url, a.remotes.editURL = nil, nil, nil, nil
	a.remotes.editing = ""
	a.repoDialog.open, a.repoDialog.url, a.repoDialog.path, a.repoDialog.kind = nil, nil, nil, nil
	a.recents.open, a.recents.query, a.recents.sel, a.recents.revealed = nil, nil, nil, nil
	a.search.open, a.search.query, a.search.replaceText = nil, nil, nil
	a.search.include, a.search.exclude, a.search.sel, a.search.revealed, a.search.ver, a.search.chordText, a.search.job = nil, nil, nil, nil, nil, nil, nil
	a.symbol.open, a.symbol.query, a.symbol.sel, a.symbol.revealed, a.symbol.ver, a.symbol.job = nil, nil, nil, nil, nil, nil
	a.confirm.open, a.confirm.undo, a.confirm.drop, a.branchPicker.switchOpen = nil, nil, nil, nil
	a.confirm.dirty, a.confirm.diagnostics, a.saveConflict.open, a.unsavedConfirm = nil, nil, nil, nil
	a.search.planOpen, a.confirmRestart, a.confirmProfileDel, a.help.open = nil, nil, nil, nil
	a.settingsPane, a.profileEditOpen = nil, nil
	a.profileName, a.profileShell, a.profileCWD = nil, nil, nil
	a.profileArgsText, a.profileEnvText = nil, nil
	a.keyEditOpen, a.keyEditText, a.termBoldColor = nil, nil, nil
	a.diag.count = nil
	a.perfOut = nil
	a.clip.open, a.clip.title, a.clip.msg = nil, nil, nil
	a.clip.owner = nil
	a.signatureOpen, a.signatureHelp = nil, nil
	a.signature = signatureView{}
	a.signaturePending = nil
	a.codeActions.open, a.codeActions.query, a.codeActions.sel, a.codeActions.revealed = nil, nil, nil, nil
	a.codeActions.items, a.codeActions.tab, a.codeActions.st = nil, nil, nil
	a.symbolRename = renameState{}
	a.termTabEdit, a.termTabEditOrig, a.termTabEditFocus = 0, "", false
	a.termTabEditText = nil
}

// ensureDiagnosticsSignals makes the status bar's tally signal once. The
// frame itself publishes the tally (a landing may land as the page is
// remade), so the write is owned, as the split size's is.
func (a *App) ensureDiagnosticsSignals() {
	if a.diag.count == nil {
		a.diag.count = ui.NewSignal(diagCounts{}).OwnedWrite()
	}
}

// ensurePerfSignal makes the status bar's process readout a signal: the
// sampler publishes into it once a frame, so a new figure repaints the
// text alone instead of remaking the page.
func (a *App) ensurePerfSignal() {
	if a.perfOut == nil {
		a.perfOut = ui.NewSignal("")
	}
}

// ensureClipSignals makes the clipboard ask dialog's signals once. The
// dialog mounts outside the page, so a shell's ask shows without a
// rebuild.
func (a *App) ensureClipSignals() {
	if a.clip.open != nil {
		return
	}
	a.clip.open = ui.NewSignal(false)
	a.clip.title = ui.NewSignal("")
	a.clip.msg = ui.NewSignal("")
}

// bodyTheme reads the window's theme once, in a view's body: mygo
// reports a window value read there, and the page follows a theme change
// through its Show condition, which remakes it anyway.
func bodyTheme(c *ui.Context) *ui.Theme { return ui.Untrack(c.Theme) }

// bodyDark is bodyTheme's dark flag, for the token builders.
func bodyDark(c *ui.Context) bool { return bodyTheme(c).Dark }

// postUI runs fn on the window thread, where signals are written, or
// drops it before a window mounts (the next build reads the snapshots).
func (a *App) postUI(fn func()) {
	a.svcMu.Lock()
	p := a.svc.post
	a.svcMu.Unlock()
	if p != nil {
		p(fn)
	}
}

// wake asks for the next frame without remaking the page: for a landing
// that only signals bound elements (the diagnostics tally, an editor's
// squiggles). The page, and any menu or click in flight, stays standing.
func (a *App) wake() {
	a.svcMu.Lock()
	p := a.svc.post
	a.svcMu.Unlock()
	if p != nil {
		p(func() {})
	}
}

// ensureWorkspaceSignals makes the split size's signal once. Boot and
// tests set it before any window mounts.
func (a *App) ensureWorkspaceSignals() {
	if a.midH == nil {
		// The view clamps it as the window resizes.
		a.midH = ui.NewSignal[float32](0).OwnedWrite()
	}
}

// ensureSettingsSignals makes the settings window's draft signals once,
// before any view or handler reads them.
func (a *App) ensureSettingsSignals() {
	if a.settingsPane != nil {
		return
	}
	a.settingsPane = ui.NewSignal(0)
	a.profileEditOpen = ui.NewSignal(false)
	a.profileName = ui.NewSignal("")
	a.profileShell = ui.NewSignal("")
	a.profileCWD = ui.NewSignal("")
	a.profileArgsText = ui.NewSignal("")
	a.profileEnvText = ui.NewSignal("")
	a.profileIcon = ui.NewSignal("")
	a.profileColor = ui.NewSignal("")
	a.keyEditOpen = ui.NewSignal(false)
	a.keyEditText = ui.NewSignal("")
	a.termBoldColor = ui.NewSignal("")
	a.codeMapOpen = ui.NewSignal(false)
	a.settingsScroll = ui.NewScrollState()
	a.profilesScroll = ui.NewScrollState()
}

// resetSettingsScroll sends the settings page's scroll containers back
// to their heads, as a section change or a fresh window opens.
func (a *App) resetSettingsScroll() {
	if a.settingsScroll != nil {
		a.settingsScroll.ScrollTo(0, 0)
	}
	if a.profilesScroll != nil {
		a.profilesScroll.ScrollTo(0, 0)
	}
}

// ensureDialogSignals makes the confirms' open flags once, before any
// view or handler reads them. A dialog closes by writing its own signal
// (Cancel, Escape or a button), so no field mirror stands behind it.
func (a *App) ensureDialogSignals() {
	if a.confirm.open != nil {
		return
	}
	for _, sig := range []**ui.Signal[bool]{
		&a.confirm.open, &a.confirm.undo, &a.confirm.drop, &a.branchPicker.switchOpen,
		&a.confirm.dirty, &a.confirm.diagnostics, &a.saveConflict.open, &a.unsavedConfirm,
		&a.search.planOpen, &a.confirmRestart, &a.confirmProfileDel, &a.help.open,
		&a.confirm.pull, &a.confirm.refs, &a.confirm.mergeOp, &a.confirm.lineDiscard,
		&a.confirm.mergeStart, &a.confirm.remote, &a.confirm.dropAll,
	} {
		*sig = ui.NewSignal(false)
	}
	// The save conflict's flag is derived from the landed conflict as the
	// page is made, so the frame itself may set it (as the split size).
	a.saveConflict.open = a.saveConflict.open.OwnedWrite()
}

// ensureSymbolSignals makes the Go to Symbol float's signals once, before
// any view or handler reads them.
func (a *App) ensureSymbolSignals() {
	if a.symbol.open != nil {
		return
	}
	a.symbol.open = ui.NewSignal(false)
	a.symbol.query = ui.NewSignal("")
	a.symbol.sel = ui.NewSignal(0)
	a.symbol.revealed = ui.NewSignal(-1)
	a.symbol.ver = ui.NewSignal[uint64](0)
	a.symbol.job = ui.NewSignal(symbolJob{})
}

// bumpSymbol asks the mounted picker to re-read its rows, note and copy.
func (a *App) bumpSymbol() {
	a.ensureSymbolSignals()
	a.symbol.ver.Update(func(v uint64) uint64 { return v + 1 })
}

// closePickers lowers the branch picker and the recents menu; the one
// modal at a time rules call it before opening another float.
func (a *App) closePickers() {
	a.ensurePickerSignals()
	a.branchPicker.open.Set(false)
	a.recents.open.Set(false)
}

// ensureScrollStates gives every kept scroll state its signals once, on
// the window thread, before any view reads it.
func (a *App) ensureScrollStates() {
	// A window mount starts these fresh; Dynamic rebuilds keep them.
	a.termTabSc = ui.NewScrollState()
	a.branchPicker.listScroll = *ui.NewScrollState()
	a.help.scroll = *ui.NewScrollState()
	a.symbol.scroll = *ui.NewScrollState()
	a.search.scroll = *ui.NewScrollState()
	a.recents.scroll = *ui.NewScrollState()
	a.codeActions.scroll = *ui.NewScrollState()
	a.commandCenter.scroll = *ui.NewScrollState()
	a.mu.Lock()
	tabs := append([]*workspaceTab(nil), a.tabs...)
	a.mu.Unlock()
	for _, t := range tabs {
		if t != nil {
			t.initScrolls()
		}
	}
}

// initScrolls gives a tab's kept scroll states their signals. The tab's
// creation calls it, so a tab opened after the window mounted (a Dynamic
// rebuild, not a fresh mount) still binds a live state; ensureScrollStates
// covers the tabs that existed before the first mount.
func (t *workspaceTab) initScrolls() {
	if t.scrollsReady {
		return
	}
	t.scrollsReady = true
	t.changesSc = *ui.NewScrollState()
	t.historySc = *ui.NewScrollState()
	t.graphSc = *ui.NewScrollState()
	t.stashSc = *ui.NewScrollState()
	t.commitCardSc = *ui.NewScrollState()
	t.stashCardSc = *ui.NewScrollState()
	t.fileHistListSc = *ui.NewScrollState()
	t.fileHistCardSc = *ui.NewScrollState()
	t.cmpSc = *ui.NewScrollState()
	t.readerMdSc = *ui.NewScrollState()
	t.stripSc = *ui.NewScrollState()
	t.treeSc = *ui.NewScrollState()
	t.ensureHistorySignals()
	t.filter = ui.NewSignal("")
	t.commitMsg = ui.NewSignal("")
	t.historyFilter = ui.NewSignal("")
	t.changesSel = ui.NewSet[string]()
	t.changesAnchor = ui.NewSignal("")
	t.filesSel = ui.NewSet[string]()
	t.filesAnchor = ui.NewSignal("")
}
