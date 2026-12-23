package serow

// shell.go builds the window skeleton: the pane slots, the top-level
// view and the layout helpers. Sibling files hold the bands and lanes.

import (
	"path/filepath"
	"runtime"
	"strings"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// shellPanes holds the pane slots; a nil slot falls back to a placeholder.
type shellPanes struct {
	list    func(w float32) // w is the column's pane width
	surface func()          // the diff surface, shared by History, Stashes and Graph
}

// shellSlots holds the installed panes.
var shellSlots shellPanes

func init() {
	// Install the surface slot; mainPane owns it after setup.
	shellSlots.surface = func() { app.mainPane() }
}

// railView is one rail slot: the swing view and its icon.
type railView struct {
	kind viewKind
	icon string
}

// railViews lists the rail top to bottom, editor views first and the
// diagnostics last.
var railViews = [...]railView{
	{viewFiles, "folder-01"},
	{viewChanges, "git-compare"},
	{viewHistory, "clock-05"},
	{viewStashes, "archive-02"},
	{viewGraph, "git-branch"},
	{viewDiagnostics, "heart-pulse"},
}

// view rebuilds the whole window whenever the app invalidates: the
// retained engine runs this body once per version bump.
func (a *App) view() {
	c := ui.Current()
	// Register the app's palettes for this window every time this body
	// runs (a mount, or a theme or language change). The page follows a
	// theme change through the Show condition below; the call is cheap and
	// idempotent. Keying it on the Context pointer is not, as a disposed
	// engine's address can come back for the next one.
	a.applyWindowTheme(c)
	if ui.Untrack(c.Zoom) != uiZoom {
		c.SetZoom(uiZoom)
	}
	a.captureServices(c)
	a.ensureViewSignals()
	a.ensureScrollStates()
	// The editor owns its keys: a typed change reaches the app's state
	// and diagnostics only between frames. Watch the active buffer here,
	// once per window, so the frame that shows the dirty dot and the
	// error count follows what was typed; the loop goes with the window.
	var watched *editor.State
	var watchedVer uint64
	var watchedDirty string
	ui.OnFrame(func(fr ui.Frame) bool {
		// The occlusion gate and the float card's frame glide follow every frame.
		a.winHidden = c.WindowHidden().Peek()
		a.tickTermFloat(fr, c)
		// The zoom follows appearance changes too: this loop, not the mount
		// body, is what runs after a settings change.
		if c.Zoom() != uiZoom {
			c.SetZoom(uiZoom)
		}
		// The repository watcher's debounced batch lands here on every
		// frame, not only on a page rebuild: a pure worktree batch reloads
		// status through its published signals without remaking the page,
		// while a metadata or path-set change asks for the rebuild below.
		a.watchTick(a.tab())
		// Every off-frame landing lands here, before the rebuild gate and
		// before layout: the ticks apply state and only ask for a page
		// rebuild when the page's face truly moved.
		a.frameTicks()
		// Coalesced invalidations bump once per frame, before layout: the
		// parity-keyed Show below then remakes the page exactly once. A held
		// pointer defers it: a remount takes the element hearing the release,
		// which leaves a text selection dragging or a menu's click lost.
		if a.rebuildDirty.Swap(false) {
			if a.pointerDown {
				a.rebuildDirty.Store(true)
			} else {
				a.bumpVersion()
			}
		}
		// A preview/diff or diagnostics landing parked for the frame after its
		// arrival lands once a frame saw the pointer up, as the page rebuild
		// above does.
		a.flushHeldRepaints()
		// A shell's clipboard ask lands off the frame; carry it into the
		// dialog's signals, which show it without remaking the page.
		a.clipboardAskTick()
		// A program arming mouse reporting takes the right press; the
		// canvas's menu trigger is a build-time choice, so rebuild on a flip.
		if mr := a.anyTermMouseReporting(); mr != a.termMouseRep {
			a.termMouseRep = mr
			a.bumpVersion()
		}
		// Toasts land here, not inside the view build: a layer made
		// during it would belong to the frame that showed it and go with
		// the next rebuild.
		a.flushToasts()
		// The process sampler's figure rides a signal: a new reading
		// repaints the status text alone.
		a.publishPerf()
		// The Command Center's walk follows the active tab and its index
		// generation: a cleared index refetches through its async value,
		// never through a page remount.
		a.publishCCWalkKey()
		// A choice drops the rows a status refresh or a tree rebuild took
		// away. Pruned on the frame, not in a view body, so the signals
		// it writes belong to a handler.
		a.pruneSelections()
		// The terminal display saves on its own quiet beat. Its timer wakes
		// a frame, not a rebuild: the flush runs here so output never
		// remakes the page (a remount replays a resting pointer's hover
		// wash, which read as flicker).
		if !a.newWindow {
			a.trackTermHistory()
			a.flushTermHistoryTick()
			// The idle draft write follows the same rule: a save wakes a
			// frame, not a remount.
			a.trackDrafts()
			a.flushDraftTick()
		}
		a.diagnosticsTick()
		// Blame landings and toggle changes apply between page rebuilds.
		a.blameFrameTick()
		st := a.activeEditor()
		var ver uint64
		if st != nil {
			// A per-frame poll, not a binding: reading the editor's version
			// here is a snapshot, so mark it untracked on purpose.
			ver = ui.Untrack(st.Buffer.Version)
		}
		if st != watched || ver != watchedVer {
			switched := st != watched
			watched, watchedVer = st, ver
			// The tally is signal-bound; seed it for the document the
			// page is about to show.
			a.publishDiagCount()
			// The page only paints the dirty mark: a keystroke past the
			// clean edit changes no face, so only a dirty-state transition
			// or a document switch remakes the page.
			if sig := a.editorDirtySig(); switched || sig != watchedDirty {
				watchedDirty = sig
				a.invalidate()
			}
		}
		return true
	})
	// The rebuild signal belongs to this mount: a Tester (or the next
	// window) makes its own, so an earlier window's Show, subscribed to the
	// signal it was built with, never rebuilds against this app's state.
	a.ver = ui.NewSignal(0)
	// The rebuild rides Show, not Dynamic: Show takes the old view apart
	// before it makes the new one, which is the order a widget the app keeps
	// across frames (the editor) needs — Dynamic would mount it anew before
	// the old mount's cleanup ran, leaving its context nil. The parity flips
	// with every bump, so each one rebuilds; both branches paint the frame.
	// The page is baked with the appearance's token colors, so the remount
	// key follows both the version and the window's appearance: the mount
	// body is untracked, and this watch is where the theme is followed.
	build := func() {
		a.applyWindowTheme(c)
		a.viewFrame()
	}
	ui.Show(func() bool { return (a.ver.Get()&1 == 0) != c.Theme().Dark }, build, build)
	// The floats mount here, outside the page's rebuild: their widgets
	// keep the keyboard while signals, not remounts, show what changed.
	a.ccOverlay()
	// Go to Symbol mounts here too: a page rebuild (a landing, a status
	// refresh) must not take the picker's field or its keyboard down.
	a.symbolOverlay()
	// Workspace search likewise keeps its fields mounted through a page
	// rebuild; only its landings repaint.
	a.searchOverlay()
	// The branch picker mounts here too: a page rebuild (a status landing,
	// a listing landing) must not take its filter or its keyboard down.
	a.branchPickerOverlay()
	// Signature help is a pointer-through tooltip over the editor; it
	// follows the caret and never takes the keyboard.
	a.signatureOverlay()
	// The code-action menu rides the same layer, at the caret.
	a.codeActionsOverlay()
	// The clipboard ask rides the same layer: a shell's ask opens the
	// dialog through signals, never through a page rebuild.
	a.clipboardAskDialog()
}

// overlayTakesKeyboard reports whether a float or dialog owns the
// keyboard: a remade view must not hand it back to an editor it left.
func (a *App) overlayTakesKeyboard() bool {
	return a.commandCenter.open.Peek() || a.symbol.open.Peek() || a.search.open.Peek() || a.branchPicker.open.Peek() ||
		a.recents.open.Peek() || a.help.open.Peek() || (a.settingsWin != nil && a.settingsOwner == a) || a.confirm.open.Peek() ||
		a.confirm.undo.Peek() || a.confirm.drop.Peek() || a.confirm.dropAll.Peek() || a.branchPicker.switchOpen.Peek() || a.confirm.dirty.Peek() ||
		a.confirm.diagnostics.Peek() || a.saveConflict.open.Peek() || a.unsavedConfirm.Peek() ||
		a.profileEditOpen.Peek() || a.keyEditOpen.Peek() || a.clip.open.Peek() ||
		(a.remotes.open != nil && a.remotes.open.Peek()) ||
		(a.confirm.remote != nil && a.confirm.remote.Peek()) ||
		(a.repoDialog.open != nil && a.repoDialog.open.Peek()) ||
		(a.stashPrompt.open != nil && a.stashPrompt.open.Peek()) ||
		(a.codeActions.open != nil && a.codeActions.open.Peek())
}

// activeEditor is the document the window is editing, nil with none.
func (a *App) activeEditor() *editor.State {
	t := a.tab()
	if t == nil {
		return nil
	}
	if ft := t.activeFileTab(); ft != nil && ft.kind == fileCode && ft.ed != nil {
		return ft.ed
	}
	return t.readerEditor
}

// captureServices binds the app's window services to the window this
// body runs in: every mount (a window, or a test's fresh Tester) takes
// its own, so a loader's invalidate wakes the frame that shows it.
func (a *App) captureServices(c *ui.Context) {
	a.svcMu.Lock()
	a.svc = uiServices{
		invalidate: func() {
			// SEROW_DEBUG's rebuild trace: the caller names what asked
			// for the remount, which is how a self-sustaining loop is
			// found. Caller 2 is the a.invalidate() caller.
			if debugLogWanted() {
				if _, file, line, ok := runtime.Caller(2); ok {
					debugLog("invalidate: %s:%d", filepath.Base(file), line)
				}
			}
			// Coalesce: many writes in one frame ask once, and the frame's
			// OnFrame loop bumps the version a single time so the parity-keyed
			// rebuild flips. The post wakes a window whose frames are idle.
			a.rebuildDirty.Store(true)
			c.Post(func() {})
		},
		post: c.Post,
		clipboard: func() string {
			return c.Clipboard().Text()
		},
		setClipboard: func(t string) { c.Clipboard().SetText(t) },
		openURL:      func(u string) { c.OpenURL(u) },
	}
	a.svcMu.Unlock()
}

// viewFrame is one rebuild of the whole window.
func (a *App) viewFrame() {
	// The persona beat skips a window that shows nothing on screen.
	c := ui.Current()
	dark := bodyDark(c)
	tk := tokens(dark)
	sz := sizes()
	a.recordTermMetrics(c, dark, sz)

	// A single-face window paints its one surface and skips the rail,
	// status bar and session writes.
	if a.surface != surfaceFull {
		a.surfaceView(tk, sz)
		return
	}

	// Clamp the list column width; mygo only enforces its spacing minimum.
	// The tab's split signal is the live width once the divider drags it.
	tab := a.tab()
	sideSig := a.sidebarSignal(tab, sz)
	// midH sizes the terminal split; the band opens at the default height.
	winH := c.Size().Peek().Height
	winW := c.Size().Peek().Width
	a.clampMidHeight(winH, sz)

	list := shellSlots.list
	if list == nil {
		list = a.listColumn
	}
	surface := shellSlots.surface
	if surface == nil {
		surface = a.diffPlaceholder
	}
	listW := &a.listW
	if tab != nil {
		listW = &tab.sidebarW
	}
	// The middle band: list card on the left, working pane and terminal on
	// the right; the diagnostics page mounts no terminal.
	diagnosticsView := tab != nil && tab.viewSel == viewDiagnostics
	middle := func() {
		a.workbenchMiddle(tk, sz, tab, list, surface, sideSig, diagnosticsView, listW, winW)
	}
	// plate is the window's single root surface with a real corner clip;
	// the Draw captures device scale for the terminal's first cell feed.
	a.windowPlate(tk, sz, func() {
		a.workbenchPage(tk, sz, tab, diagnosticsView, middle)
	})
	a.frameKeys()
	a.frameDialogs(tk, sz)
	// Kitty clipboard asks: one dialog per request, deny by default. Any
	// pane may ask, not only the focused one. The dialog mounts once in
	// view(), outside this page: a landing never rebuilds for it.
	// The session rides the last frame's state.
	a.persistTick()
}

// frameTicks lands every off-frame answer before the page reads state.
func (a *App) frameTicks() {
	// A saved or discarded unsaved gate runs its parked action here, before
	// the frame captures the tab set.
	a.unsavedTick()
	// The process sampler starts once and publishes the status readout.
	a.perfStart()
	// A reload chosen in the save-conflict dialog resets the buffer here.
	a.conflictReloadTick()
	// A line discard's clean-buffer refresh lands before the page reads it.
	a.discardReloadTick()
	// A commit.template prefill seeds an empty draft before the composer decides to show.
	a.commitTemplateTick()
	// An off-frame repository probe lands here, before the tab set is read.
	a.openLandingTick()
	// A finished file operation lands here too: its path moves touch the
	// open tabs, which only the frame may rewrite.
	a.fileOpTick()
	// The delete confirm waits on an off-frame trash probe.
	a.deleteProbeTick()
	// The replace plan and its landing stay on the page build: their
	// dialogs mount with the frame.
	a.searchPlanTick()
	a.searchReplaceTick()
	// Definition, hover, completion, signature and code-action answers
	// land on the frame from their workers' wake.
	a.definitionTick()
	a.hoverTick()
	a.completionTick()
	a.signatureTick()
	a.codeActionTick()
	// Rename and format answers land on the frame for the same reason.
	a.renameTick()
	a.formatTick()
	// dependsOn task plans poll running panes and launch what is ready.
	a.taskPlanTick()
}

// frameKeys binds the window-scope chords. Terminal splits act only
// while a pane owns the keyboard; the chords stay out of the shell's way
// otherwise.
func (a *App) frameKeys() {
	// Window-scope toggle so a closed terminal panel can still open.
	a.onKey("toggle_terminal", func() { a.toggleTermPanel() })
	a.onKey("new_window", func() { a.openVCSWindow() })
	// Cmd+P opens the Command Center wherever keyboard focus lives.
	a.onKey("command_center", func() { a.ccToggle() })
	// Cmd+Shift+P opens the same float on its command list.
	a.onKey("command_palette", func() { a.commandPaletteToggle() })
	// Cmd+/ is the keyboard cheat sheet; Cmd+, opens the settings window.
	a.onKey("shortcuts", func() { a.shortcutsToggle() })
	a.onKey("settings", func() { a.settingsWindow() })
	// Cmd+Shift+O is Go to Symbol for the active code tab, through gopls.
	a.onKey("go_to_symbol", func() { a.symbolToggle() })
	// Cmd+T searches every symbol in the repository.
	a.onKey("workspace_symbols", func() { a.workspaceSymbolToggle() })
	// Cmd+Shift+F searches the worktree's text, or the focused shell's
	// scrollback while a terminal pane owns the keyboard. Terminals have
	// long used this chord for find (GNOME Terminal), and scope keeps the
	// worktree search one focus click away.
	a.onKey("search", func() {
		if a.termSearchOwnsKeys() {
			a.toggleTermSearch()
			return
		}
		a.searchToggle()
	})
	// Cmd+W closes a code tab but defers to a focused terminal on the PC,
	// where the chord is the shell's word-erase; Ctrl+Tab cycles the ring
	// everywhere.
	a.onKey("close_tab", func() {
		if tv := a.termView; tv != nil && ui.Cmd == ui.Ctrl && tv.Self.Focused() {
			return // the shell's word-erase
		}
		a.closeActiveFileTab()
	})
	// Terminal splits act only while a pane owns the keyboard; the chords
	// stay out of the shell's way otherwise.
	a.onKey("split_right", func() {
		if a.termPaneHasKeys() {
			a.splitFocusedPane(termAxisCols)
		}
	})
	a.onKey("split_down", func() {
		if a.termPaneHasKeys() {
			a.splitFocusedPane(termAxisRows)
		}
	})
	a.onKey("close_pane", func() {
		if a.termPaneHasKeys() {
			a.closeFocusedPane()
		}
	})
	a.onKey("zoom_pane", func() {
		if a.termPaneHasKeys() {
			a.zoomFocusedPane()
		}
	})
	a.onKey("float_pane", a.floatPaneKey)
	// Command navigation walks the prompt-start rows in the focused shell.
	a.onKey("term_prev_command", func() {
		if a.termPaneHasKeys() {
			a.scrollTermCommand(-1)
		}
	})
	a.onKey("term_next_command", func() {
		if a.termPaneHasKeys() {
			a.scrollTermCommand(1)
		}
	})
	// Shift+Alt+F formats the active Go code tab through gopls, as VS Code's
	// Format Document; the editor must hold the keyboard.
	a.onKey("format_document", func() { a.formatActiveCode() })
	// Cmd+. offers the server's quick fixes and refactors at the caret.
	a.onKey("code_actions", func() { a.openCodeActions() })
	// F2 renames the symbol at the caret when a code editor holds the
	// keyboard; the Files list keeps its own F2 row rename.
	a.onKey("rename_symbol", func() { a.renameActiveCode() })
	// Cmd+Shift+V toggles a markdown file's rendered face; on the PC the
	// same chord is the terminal's paste, so a focused shell keeps it.
	a.onKey("toggle_preview", func() {
		if tv := a.termView; tv != nil && ui.Cmd == ui.Ctrl && tv.Self.Focused() {
			return
		}
		a.togglePreviewFace()
	})
	for _, nav := range []struct {
		id string
		dx int
		dy int
	}{
		{"focus_left", -1, 0}, {"focus_right", 1, 0},
		{"focus_up", 0, -1}, {"focus_down", 0, 1},
	} {
		a.onKey(nav.id, func() {
			if a.termPaneHasKeys() {
				a.moveTermFocus(nav.dx, nav.dy)
			}
		})
	}
	a.onKey("next_tab", func() { a.cycleFileTab(1) })
	a.onKey("prev_tab", func() { a.cycleFileTab(-1) })
	// Ctrl+- / Ctrl+Shift+- walk the editor's visit stack, as VS Code's
	// Go Back/Forward do; the terminal never claims the chord.
	a.onKey("nav_back", func() { a.navMove(-1) })
	a.onKey("nav_forward", func() { a.navMove(1) })
	// Cmd+S saves the visible face; on the PC the same chord is the
	// terminal's XOFF, so a focused shell keeps it.
	a.onKey("save", func() {
		if tv := a.termView; tv != nil && ui.Cmd == ui.Ctrl && tv.Self.Focused() {
			return
		}
		a.saveFace()
	})
}

// frameDialogs mounts the frame's confirm dialogs.
func (a *App) frameDialogs(tk theme, sz metrics) {
	c := ui.Current()
	// The editor owns goto through its keymap while it holds the keyboard.
	// The discard confirm reports the clicked button as the alert closes.
	// Its set may hold one row or a whole folder; the wording follows the
	// tracked/staged/untracked mix.
	if a.confirm.open.Peek() && len(a.confirm.discardTargets) > 0 {
		msg, verb := discardConfirmText(a.confirm.discardTargets, a.confirm.discardTrash)
		ui.AlertDialog(a.confirm.open, i18n.T("Discard changes"), msg,
			ui.AlertButton{Label: i18n.T("Cancel")},
			ui.AlertButton{Label: i18n.T(verb), Destructive: true, OnClick: a.discardConfirmed})
	}
	// The diff's selected-line discard: destructive and not undoable.
	if a.confirm.lineDiscard.Peek() {
		msg := discardLinesMessage(a.confirm.linePath, a.confirm.lineStart, a.confirm.lineEnd)
		ui.AlertDialog(a.confirm.lineDiscard, i18n.T("Discard selected lines"), msg,
			ui.AlertButton{Label: i18n.T("Cancel")},
			ui.AlertButton{Label: i18n.T("Discard lines"), Destructive: true, OnClick: a.discardLinesConfirmed})
	}
	// The Files delete confirm: the trash verb when this platform has a
	// trash for the whole set, the permanent verb (with its warning)
	// otherwise.
	a.deleteConfirmDialog()
	a.fileOpDialog(tk, sz)
	a.refCreateDialog(tk, sz)
	a.stashPromptDialog(tk, sz)
	a.remotesDialog(tk, sz)
	a.repoLifecycleDialog(tk, sz)
	// The undo confirm is semi-destructive: changes return to the list.
	if a.confirm.undo.Peek() {
		subject := a.confirm.undoSubject
		hash := a.confirm.undoHash
		msg := i18n.Sprintf("Undo the last commit (%v)? Its changes return to the working set, still staged.", subject)
		// "Undo it" avoids colliding with the strip's own ghost "Undo".
		ui.AlertDialog(a.confirm.undo, i18n.T("Undo last commit"), msg,
			ui.AlertButton{Label: i18n.T("Cancel")},
			ui.AlertButton{Label: i18n.T("Undo it"), OnClick: func() {
				if t := a.tab(); t != nil {
					go t.undoLast(hash, func(msg string) {
						c.Post(func() { t.commitMsg.Set(msg) })
					})
				}
			}})
	}
	// The stash drop's confirm; a drop cannot be undone.
	if a.confirm.drop.Peek() {
		name, idx := a.confirm.dropName, a.confirm.dropIdx
		msg := i18n.Sprintf("Drop stash %v? This cannot be undone.", name)
		ui.AlertDialog(a.confirm.drop, i18n.T("Drop stash"), msg,
			ui.AlertButton{Label: i18n.T("Cancel")},
			ui.AlertButton{Label: i18n.T("Drop"), Destructive: true, OnClick: func() {
				if t := a.tab(); t != nil && idx >= 0 {
					go t.stashDropApply(idx)
				}
			}})
	}
	// Dropping every stash leaves no recovery; ask first.
	if a.confirm.dropAll.Peek() {
		ui.AlertDialog(a.confirm.dropAll, i18n.T("Drop all stashes"), i18n.T("Drop all stashes? This cannot be undone."),
			ui.AlertButton{Label: i18n.T("Cancel")},
			ui.AlertButton{Label: i18n.T("Drop all"), Destructive: true, OnClick: func() {
				if t := a.tab(); t != nil {
					go t.stashDropAllApply()
				}
			}})
	}
	// The diagnostics action confirm; a new ask replaces the open dialog.
	a.diagnosticsConfirmDialog()
	// Dirty-tab close offers Cancel, Discard or Save & close.
	a.dirtyCloseDialog()
	// A save refused because the disk copy moved asks here.
	a.saveConflictDialog()
	// A counted replace asks before rewriting the worktree.
	a.searchReplaceDialog()
	// Save-and-close waits for the frame that sees the tab clean.
	if a.confirm.closeIdx >= 0 {
		a.pendingCloseRun()
	}
	// The app-level unsaved gate: window close or a repository switch
	// with dirty editor buffers still in the window.
	a.unsavedDialog()
	// The keyboard cheat sheet rides the same overlay layer.
	a.shortcutsDialog()
	// A dirty branch switch stashes first; Enter lands on Cancel.
	if a.branchPicker.switchOpen.Peek() {
		branch, count, remote := a.branchPicker.switchBranch, a.branchPicker.switchCount, a.branchPicker.switchRemote
		detached, createRev := a.branchPicker.switchDetached, a.branchPicker.switchCreateRev
		target := branch
		if remote != "" {
			target = remote + "/" + branch
		}
		title := i18n.T("Switch branch")
		switch {
		case createRev != "":
			title = i18n.T("Create branch")
		case detached != "":
			title = i18n.T("Checkout commit")
		}
		msg := i18n.Sprintf("Your working set has %d changed file%s. Stash them and switch to %s?",
			count, pluralSuffix(count), target)
		ui.AlertDialog(a.branchPicker.switchOpen, title, msg,
			ui.AlertButton{Label: i18n.T("Stash and switch"), OnClick: func() {
				if t := a.tab(); t != nil {
					switch {
					case createRev != "":
						go t.stashAndCreateBranchAt(branch, createRev)
					case detached != "":
						go t.stashAndCheckoutRef(detached)
					case remote != "":
						go t.stashAndCheckoutRemote(remote, branch)
					default:
						go t.stashAndSwitch(branch)
					}
				}
			}},
			ui.AlertButton{Label: i18n.T("Cancel")})
	}
	// A dirty set starts a history operation through a stash.
	a.mergeStartDialog()
	// Deleting a branch or a tag cannot be undone.
	a.refsConfirmDialog()
	// Removing a remote drops its tracking refs and branch config.
	if a.confirm.remote.Peek() {
		name := a.confirm.remoteName
		msg := i18n.Sprintf("Remove remote %s? Its remote-tracking branches and tracking configuration will be removed.", name)
		ui.AlertDialog(a.confirm.remote, i18n.T("Remove remote"), msg,
			ui.AlertButton{Label: i18n.T("Cancel")},
			ui.AlertButton{Label: i18n.T("Remove"), Destructive: true, OnClick: func() {
				t := a.tab()
				if t == nil || (a.remotes.root != "" && t.root != a.remotes.root) {
					return
				}
				go t.removeRemote(a.remotes.root, name)
			}})
	}
	// A dirty set pulls through a stash; the stash stays for the user.
	a.pullConfirmDialog()
	// Continuing commits; aborting discards the resolution.
	a.mergeOpDialog()
}

// windowPlate paints the window's single root surface: the floor, the
// hairline rim and the real corner clip. The Draw captures the device
// scale for the terminal's first cell feed.
func (a *App) windowPlate(tk theme, sz metrics, body func()) {
	radiusL := sz.RadiusL
	if runtime.GOOS == "linux" {
		// The window cuts its content at windowCornerDIP() in window
		// DIPs. A view zoomed below 1 paints the plate smaller than that
		// cut, which would let the desktop through the corners.
		radiusL = max(radiusL, float32(windowCornerDIP())/uiZoom)
	}
	floor := tk.Floor
	if a.glassEnabled() {
		floor = tk.Floor.Alpha(0.62)
	}
	plate := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(floor), s.BorderWidth(sz.HairlineW), s.BorderColor(tk.BlockEdge), s.Radius(radiusL), s.Overflow(s.Clip)).
		Draw(func(p *ui.Painter, _ ui.Rect) {
			a.mu.Lock()
			a.lastWinScale = p.Scale()
			a.mu.Unlock()
			// A page rebuild waits for the press, as the frame after sees it.
			a.pointerDown = p.Pressed()
		})
	plate.OnKey(a.formatShortcutKey).Children(body)
}

// tabContentX returns the strip content origin: past the system controls
// or the rail.
func tabContentX(barLeft, rail float32) float32 {
	return max(barLeft, rail)
}

// listColumn renders the sidebar's view body inside one card; w is the
// pane width and w <= 0 stretches to the room left.
func (a *App) listColumn(w float32) {
	c := ui.Current()
	t := a.tab()
	welcome := t == nil
	tk := tokens(bodyDark(c))
	sz := sizes()
	col := ui.Column().Style(s.NoShrink(true), s.MinWidth(0))
	if w > 0 {
		col.Style(s.Width(w))
	} else {
		// Grow, never FillWidth: a percent child would lay past the right padding.
		col.Style(s.Grow(1))
	}
	col.Style(s.Height(s.Fill)).Children(func() {
		// Grow, not Fill: a percent child would cover the seam's margin.
		chrome.BlockShell(tk, sz, "list column card").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Margin(sz.SeamTop, 0, sz.WindowRim, sz.ChromeEdge)).
			Children(func() {
				a.listHeader(tk, sz)
				if a.errMsg() != "" {
					a.errorBanner(tk, sz)
				}
				// The zero-tab state stays silent; the main pane carries the empty state.
				if welcome {
					return
				}
				// A merge/rebase/replay left in progress owns this card's
				// first row, above whichever view is showing.
				a.mergeBanner(t, tk, sz)
				switch t.viewSel {
				case viewChanges:
					a.changesBody(tk, sz)
				case viewHistory:
					a.historyBody(tk, sz)
				case viewStashes:
					a.stashesBody(tk, sz)
				case viewGraph:
					a.graphBody(tk, sz)
				case viewFiles:
					a.filesBody(tk, sz)
				case viewDiagnostics:
					a.diagnosticsBody(tk, sz)
				}
				a.listTailNote(tk, sz)
				if t.viewSel == viewChanges {
					// The composer appears for staged changes, a pending draft
					// or an armed Allow-empty commit.
					stagedN := len(t.stagedSnapshot())
					if stagedN > 0 || strings.TrimSpace(t.commitMsg.Peek()) != "" || t.commitOptsNow().AllowEmpty {
						a.composer(tk, sz)
					}
					a.lastCommitStrip(tk, sz)
				}
			})
	})
}

// faceBottomRim books the working cards' bottom rim; zero while the
// terminal panel sits below them.
func (a *App) faceBottomRim(sz metrics) float32 {
	if a.termOpen && !a.termZoom {
		return 0
	}
	return sz.WindowRim
}

// paneLeftRim returns the middle band's left rim: the shared card seam.
func (a *App) paneLeftRim(sz metrics) float32 {
	// The rail is a card, so its right neighbor keeps the gutter.
	return sz.ChromeEdge
}

// faceMargins returns the working card's outer rims. Inside the
// workbench the cards share seams and run flush to the window rim; a
// single-face window has no rail or list card to share with, so its one
// card keeps the window's breathing pad. The editor form's tab band is
// the window title bar itself, so its card starts flush under it rather
// than repeating the pad on top.
func (a *App) faceMargins(sz metrics) [4]float32 {
	switch a.surface {
	case surfaceFull:
		return [4]float32{sz.SeamTop, sz.WindowRim, a.faceBottomRim(sz), a.paneLeftRim(sz)}
	case surfaceEditor:
		return [4]float32{0, sz.Pad, sz.Pad, sz.Pad}
	}
	return [4]float32{sz.Pad, sz.Pad, sz.Pad, sz.Pad}
}

// faceMargin applies the working card's outer rims to el.
func (a *App) faceMargin(el ui.Element, sz metrics) ui.Element {
	m := a.faceMargins(sz)
	return el.Style(s.Margin(m[0], m[1], m[2], m[3]))
}

// workPane shells the working area as one card with the pane rims.
func (a *App) workPane(tk theme, sz metrics, name string, body func()) {
	a.faceMargin(ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)), sz).
		Children(func() {
			// The face rides the card's plane; the margin only clears the corner
			// arcs.
			sheetTop := float32(4)
			if a.tabRowSlot == nil {
				sheetTop = sz.ReadingInset
			}
			// Reading faces are geometry only; other faces use the card directly.
			readingFace := name == "reader pane" || strings.Contains(name, "diff")
			content := func() {
				if !readingFace {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(body)
					return
				}
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Margin(sheetTop, sz.ReadingInset, sz.ReadingInset, sz.ReadingInset), s.Radius(sz.SheetRadius), s.Overflow(s.Clip)).Label(i18n.T("content sheet")).
					Children(body)
			}
			top := func() {
				chrome.BlockShell(tk, sz, name).Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(content)
			}
			if a.tabRowSlot == nil {
				top()
				return
			}
			// The tab row hands the band over; the face body rides below the chips.
			f := a.tabRowSlot
			a.tabRowSlot = nil
			chrome.BlockShell(tk, sz, name).Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0)).
				Children(func() {
					f(tk, sz)
					content()
				})
		})
}

// mainTabStrip consumes the tab-row handoff for lanes that keep the code
// tab visible while their face changes.
func (a *App) mainTabStrip(tk theme, sz metrics) {
	if a.tabRowSlot == nil {
		return
	}
	f := a.tabRowSlot
	a.tabRowSlot = nil
	f(tk, sz)
}

// ---- the Files view's tree column ----
