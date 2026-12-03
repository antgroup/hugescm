package crane

// shell.go builds the window skeleton: the pane slots, the top-level
// view and the layout helpers. Sibling files hold the bands and lanes.

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/egoist/mygo/ui"
)

// shellPanes holds the pane slots; a nil slot falls back to a placeholder.
type shellPanes struct {
	list    func(c *ui.Context, w float32) // w is the column's pane width
	surface func(c *ui.Context)            // the diff surface, shared by History, Stashes and Graph
}

// shellSlots holds the installed panes.
var shellSlots shellPanes

// railView is one rail slot: the swing view and its icon.
type railView struct {
	kind viewKind
	icon string
}

// railViews lists the rail top to bottom, editor views first and the
// doctor last.
var railViews = [...]railView{
	{viewFiles, "folder-01"},
	{viewChanges, "git-compare"},
	{viewHistory, "clock-05"},
	{viewStashes, "archive-02"},
	{viewGraph, "git-branch"},
	{viewDoctor, "heart-pulse"},
}

// view builds the whole window.
func (a *App) view(c *ui.Context) {
	// A saved or discarded unsaved gate runs its parked action here, before
	// the frame captures the tab set.
	a.unsavedTick()
	// The process sampler starts once and publishes the status readout.
	a.perfStart()
	// A reload chosen in the save-conflict dialog resets the buffer here.
	a.conflictReloadTick()
	// An off-frame repository probe lands here, before the tab set is read.
	a.openLandingTick()
	// A finished file operation lands here too: its path moves touch the
	// open tabs, which only the frame may rewrite.
	a.fileOpTick()
	// The repository watcher's debounced batch lands here: caches rebuild
	// and the status reloads for what another process changed.
	a.watchTick(a.tab())
	// A language-server answer lands here, before the tab row mounts it.
	a.symbolTick()
	// Workspace search and its replace land here too.
	a.searchTick()
	a.searchPlanTick()
	a.searchReplaceTick()
	// Definition and hover answers land on the frame for the same reason.
	a.definitionTick()
	a.hoverTick()
	// The active document's diagnostics stay in sync with gopls.
	a.diagnosticsTick()
	// Capture frame services once; repository data loads in the background.
	a.svcMu.Lock()
	if a.svc.invalidate == nil {
		a.svc = uiServices{
			invalidate:   func() { c.Invalidate() },
			clipboard:    func() string { return c.Services().ReadClipboard() },
			setClipboard: func(t string) { c.Services().WriteClipboard(t) },
			openURL:      func(u string) { c.OpenURL(u) },
		}
	}
	a.svcMu.Unlock()
	// Rebuild the theme per frame so theme changes re-aim every color.
	c.SetTheme(appTheme(c.Theme().Dark))
	// Apply the global UI zoom, setting it only on change to avoid rebuilds.
	if c.Zoom() != uiZoom {
		c.SetZoom(uiZoom)
	}
	a.flushToasts(c) // successes posted from any goroutine
	tk := tokens(c.Theme().Dark)
	sz := sizes()
	a.mu.Lock()
	a.dark = c.Theme().Dark
	a.mu.Unlock()

	// Clamp the list column width; mygo only enforces its spacing minimum.
	tab := a.tab()
	if tab != nil {
		if tab.sidebarW == 0 {
			tab.sidebarW = sz.List
		}
		tab.sidebarW = max(sz.ListMin, min(sz.ListMax, tab.sidebarW))
	} else if a.listW == 0 {
		a.listW = sz.List
	}
	// midH sizes the terminal split; the band opens at the default height.
	_, winH := c.Size()
	winW, _ := c.Size()
	avail := max(0, winH-sz.Strip-sz.StatusH-2*sz.HairlineW)
	if a.midH == 0 {
		a.midH = avail - sz.TermHDefault
	}
	a.midH = max(sz.TermMin, min(avail-sz.ChromeEdge-sz.TermMin, a.midH))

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
	// the right; the doctor page mounts no terminal.
	doctorView := tab != nil && tab.viewSel == viewDoctor
	doctorBand := func() {
		ui.Row(c).Fill().MinHeight(0).AlignItems(ui.Stretch).
			Padding(sz.Pad, sz.Pad, sz.Pad, sz.Pad).Children(func() {
			a.rail(c, tk, sz)
			if a.sidebarCollapsed {
				// The collapsed card shares the padded wrapper for its seams.
				a.doctorPane(c, sz, func() { a.doctorStage(c, tk, sz) }, true)
				return
			}
			a.doctorMiddle(c, tk, sz, tab, winW)
		})
	}
	// rightPane stacks the working surface over the terminal panel.
	rightPane := func() {
		if a.termOpen && a.termCollapsed {
			ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).Children(func() {
					surface(c)
				})
				a.terminalPanel(c, tk, sz, true)
			})
			return
		}
		if a.termOpen {
			// The split gap owns the seam; the terminal card paints no top margin.
			ui.SplitVertical(c, &a.midH,
				func() {
					ui.Column(c).Fill().MinWidth(0).MinHeight(0).Children(func() {
						surface(c)
					})
				},
				func() { a.terminalPanel(c, tk, sz, true) },
			).SplitGap(sz.ChromeEdge).Grow(1).MinHeight(0)
			return
		}
		ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).Children(func() {
			surface(c)
		})
	}
	// The closed-panel band: rail, list card and right pane stack. The list
	// card paints no right rim; the working cards own the shared seam.
	middle := func() {
		ui.Row(c).Fill().MinHeight(0).AlignItems(ui.Stretch).
			Padding(sz.Pad, sz.Pad, sz.Pad, sz.Pad).Children(func() {
			a.rail(c, tk, sz)
			// The doctor view owns the middle band; no file-tab surface mounts here.
			if doctorView {
				if a.sidebarCollapsed {
					a.doctorPane(c, sz, func() { a.doctorStage(c, tk, sz) }, true)
					return
				}
				a.doctorMiddle(c, tk, sz, tab, winW)
				return
			}
			if !a.sidebarCollapsed {
				list(c, *listW)
			}
			rightPane()
		})
	}
	// plate is the window's single root surface with a real corner clip;
	// the Draw captures device scale for the terminal's first cell feed.
	radiusL := sz.RadiusL
	if runtime.GOOS == "linux" {
		// The window cuts its content at windowCornerDIP() in window
		// DIPs. A view zoomed below 1 paints the plate smaller than that
		// cut, which would let the desktop through the corners.
		radiusL = max(radiusL, float32(windowCornerDIP())/uiZoom)
	}
	plate := ui.Column(c).Fill().
		Background(tk.Floor).
		BorderWidth(sz.HairlineW).BorderColor(tk.BlockEdge).
		Radius(radiusL).Clip().
		Draw(func(p *ui.Painter, _ ui.Rect) {
			a.mu.Lock()
			a.lastWinScale = p.Scale()
			a.mu.Unlock()
		})
	plate.Children(func() {
		// A zoomed terminal replaces the tab bar with its own title row. The
		// collapsed panel shrinks to its thin bar without touching midH.
		if !a.termOpen || !a.termZoom {
			a.fileTabBar(c, tk, sz)
		}
		if a.termOpen && a.termZoom {
			// Zoomed terminal fills the window; midH is kept for the unzoom.
			a.terminalPanel(c, tk, sz, true)
		} else if doctorView {
			// The doctor page hides every terminal seat while the pty keeps running.
			doctorBand()
		} else {
			middle()
		}
		// A zoomed terminal also hides the bottom status bar.
		if !a.termOpen || !a.termZoom {
			a.statusBar(c, tk, sz)
		}
	})
	// Window-scope toggle so a closed terminal panel can still open.
	c.OnWindowShortcut(ui.Ctrl, ui.KeyBackquote, func() { a.toggleTermPanel() })
	// Cmd+P opens the Command Center wherever keyboard focus lives.
	c.OnWindowShortcut(ui.Cmd, ui.KeyP, func() { a.ccToggle() })
	// Cmd+Shift+O is Go to Symbol for the active code tab, through gopls.
	c.OnWindowShortcut(ui.Cmd|ui.Shift, ui.KeyO, func() { a.symbolToggle() })
	// Cmd+T searches every symbol in the repository.
	c.OnWindowShortcut(ui.Cmd, ui.KeyT, func() { a.workspaceSymbolToggle() })
	// Cmd+Shift+F searches the worktree's text.
	c.OnWindowShortcut(ui.Cmd|ui.Shift, ui.KeyF, func() { a.searchToggle() })
	// Cmd+W closes a code tab but defers to a focused terminal on the PC,
	// where the chord is the shell's word-erase; Ctrl+Tab cycles the ring
	// everywhere.
	c.OnWindowShortcut(ui.Cmd, ui.KeyW, func() {
		if tv := a.termView; tv != nil && ui.Cmd == ui.Ctrl && c.Focused(tv.Self) {
			return // the shell's word-erase
		}
		a.closeActiveFileTab()
	})
	c.OnWindowShortcut(ui.Ctrl, ui.KeyTab, func() { a.cycleFileTab(1) })
	c.OnWindowShortcut(ui.Ctrl|ui.Shift, ui.KeyTab, func() { a.cycleFileTab(-1) })
	// Cmd+S saves the visible face; on the PC the same chord is the
	// terminal's XOFF, so a focused shell keeps it.
	c.OnWindowShortcut(ui.Cmd, ui.KeyS, func() {
		if tv := a.termView; tv != nil && ui.Cmd == ui.Ctrl && c.Focused(tv.Self) {
			return
		}
		a.saveFace()
	})
	// The editor owns goto through its keymap while it holds the keyboard.
	// The discard confirm reports the clicked button as the alert closes.
	if a.confirmOpen && a.confirmPath != "" {
		msg := fmt.Sprintf("Discard changes to %v? The edits leave the worktree for good.", a.confirmPath)
		if a.discardStaged {
			// A staged row loses both sides; say so rather than promise half.
			msg = fmt.Sprintf("Discard changes to %v? The edits leave the worktree and the index for good.", a.confirmPath)
		}
		if ui.AlertDialogWith(c, &a.confirmOpen, "Discard changes", msg,
			ui.AlertButton{Label: "Cancel"},
			ui.AlertButton{Label: "Discard", Destructive: true}) == 1 {
			a.discardConfirmed()
		}
	}
	// The Files delete confirm: the trash verb when this platform has a
	// trash for this path, the permanent verb (with its warning) otherwise.
	if a.confirmDelete && a.confirmDeletePath != "" {
		msg := fmt.Sprintf("Move %v to the Trash?", a.confirmDeletePath)
		verb := "Move to Trash"
		if !a.deleteToTrash {
			msg = fmt.Sprintf("Delete %v permanently? Untracked content cannot be recovered; tracked files can be restored from git.", a.confirmDeletePath)
			verb = "Delete"
		}
		if ui.AlertDialogWith(c, &a.confirmDelete, "Delete", msg,
			ui.AlertButton{Label: "Cancel"},
			ui.AlertButton{Label: verb, Destructive: true}) == 1 {
			a.deleteConfirmed()
		}
	}
	a.fileOpDialog(c, tk, sz)
	// The undo confirm is semi-destructive: changes return to the list.
	if a.confirmUndo {
		subject := a.confirmUndoSubject
		hash := a.confirmUndoHash
		msg := fmt.Sprintf("Undo the last commit (%v)? Its changes return to the working set, still staged.", subject)
		// "Undo it" avoids colliding with the strip's own ghost "Undo".
		if ui.AlertDialog(c, &a.confirmUndo, "Undo last commit", msg, "Cancel", "Undo it") == 1 {
			if t := a.tab(); t != nil {
				go t.undoLast(hash)
			}
		}
	}
	// The stash drop's confirm; a drop cannot be undone.
	if a.confirmDrop {
		name, idx := a.confirmDropName, a.confirmDropIdx
		msg := fmt.Sprintf("Drop stash %v? This cannot be undone.", name)
		if ui.AlertDialogWith(c, &a.confirmDrop, "Drop stash", msg,
			ui.AlertButton{Label: "Cancel"},
			ui.AlertButton{Label: "Drop", Destructive: true}) == 1 {
			if t := a.tab(); t != nil && idx >= 0 {
				go t.stashDropApply(idx)
			}
		}
	}
	// The doctor action confirm; a new ask replaces the open dialog.
	if a.confirmDoctor {
		kind, target := a.confirmDoctorKind, a.confirmDoctorTgt
		title, msg, verb := doctorConfirmCopy(kind, target)
		if ui.AlertDialog(c, &a.confirmDoctor, title, msg, "Cancel", verb) == 1 {
			if t := a.tab(); t != nil {
				go t.runDoctorAction(kind, target)
			}
		}
	}
	// Dirty-tab close offers Cancel, Discard or Save & close.
	if a.confirmDirty {
		t := a.tab()
		idx, key := a.confirmDirtyIdx, a.confirmDirtyKey
		if t != nil && idx < len(t.openFiles) && fileTabIdent(&t.openFiles[idx]) == key {
			msg := fmt.Sprintf("%v has unsaved edits. Save them to the worktree before the tab closes, or leave them.",
				t.openFiles[idx].path)
			if r := ui.AlertDialogWith(c, &a.confirmDirty, "Unsaved edits", msg,
				ui.AlertButton{Label: "Cancel"},
				ui.AlertButton{Label: "Discard", Destructive: true},
				ui.AlertButton{Label: "Save & close"}); r > 0 {
				a.dirtyCloseConfirmed(r)
			}
		} else {
			a.confirmDirty = false
		}
	}
	// A save refused because the disk copy moved asks here.
	a.saveConflictDialog(c)
	// A counted replace asks before rewriting the worktree.
	a.searchReplaceDialog(c)
	// Save-and-close waits for the frame that sees the tab clean.
	if a.pendingCloseIdx >= 0 {
		a.pendingCloseRun()
	}
	// The app-level unsaved gate: window close or a repository switch
	// with dirty editor buffers still in the window.
	if a.unsavedConfirm {
		verb, place := "Save & quit", "closing"
		if a.unsavedAction == unsavedOpen {
			verb, place = "Save & switch", "switching repositories"
		}
		msg := fmt.Sprintf("%d files have unsaved edits. Save them before %s, or leave them.", a.unsavedN, place)
		if a.unsavedN == 1 {
			msg = fmt.Sprintf("1 file has unsaved edits. Save it before %s, or leave it.", place)
		}
		switch ui.AlertDialogWith(c, &a.unsavedConfirm, "Unsaved edits", msg,
			ui.AlertButton{Label: "Cancel"},
			ui.AlertButton{Label: "Discard", Destructive: true},
			ui.AlertButton{Label: verb}) {
		case 1:
			a.unsavedAnswered(1)
		case 2:
			a.unsavedAnswered(2)
		case 0, ui.AlertDismissed:
			a.unsavedCancel()
		}
	}
	// A dirty branch switch stashes first; Enter lands on Cancel.
	if a.confirmSwitch {
		branch, count := a.confirmSwitchBranch, a.confirmSwitchCount
		msg := fmt.Sprintf("Your working set has %d changed file%s. Stash them and switch to %s?",
			count, plural(count), branch)
		if ui.AlertDialog(c, &a.confirmSwitch, "Switch branch", msg, "Stash and switch", "Cancel") == 0 {
			if t := a.tab(); t != nil {
				go t.stashAndSwitch(branch)
			}
		}
	}
	// Kitty clipboard asks: one dialog per request, deny by default.
	if tv := a.termView; tv != nil && tv.ClipAskOpen {
		tv.RunsMu.Lock()
		write, name, decide := tv.ClipAskWrite, tv.ClipAskName, tv.ClipAskDecide
		tv.RunsMu.Unlock()
		var title, msg string
		if write {
			title = "Clipboard write request"
			msg = fmt.Sprintf("The program %v wants to put its text on the clipboard. Allow?", name)
		} else {
			title = "Clipboard read request"
			msg = fmt.Sprintf("The program %v wants to read the clipboard contents. Allow?", name)
		}
		ret := ui.AlertDialog(c, &tv.ClipAskOpen, title, msg, "Allow", "Deny")
		switch ret {
		case 0:
			decide(true)
		case 1, ui.AlertDismissed:
			decide(false)
		}
		debugLog("clip ask ret=%v open=%v", ret, tv.ClipAskOpen)
	}
	// The session rides the last frame's state.
	a.persistTick()
}

// tabContentX returns the strip content origin: past the system controls
// or the rail.
func tabContentX(barLeft, rail float32) float32 {
	return max(barLeft, rail)
}

// listColumn renders the sidebar's view body inside one card; w is the
// pane width and w <= 0 stretches to the room left.
func (a *App) listColumn(c *ui.Context, w float32) {
	t := a.tab()
	welcome := t == nil
	tk := tokens(c.Theme().Dark)
	sz := sizes()
	col := ui.Column(c).Shrink(0).MinWidth(0)
	if w > 0 {
		col.Width(w)
	} else {
		// Grow, never FillWidth: a percent child would lay past the right padding.
		col.Grow(1)
	}
	col.FillHeight().Children(func() {
		// Grow, not Fill: a percent child would cover the seam's margin.
		chrome.BlockShell(c, tk, sz, "list column card").Grow(1).MinWidth(0).MinHeight(0).
			// The card lays no right rim; working cards own the shared seam. Top and
			// bottom are window rims, and the left seats flush at the rail.
			Margin(sz.SeamTop, 0, sz.WindowRim, sz.ChromeEdge).
			Children(func() {
				a.listHeader(c, tk, sz)
				if a.errMsg() != "" {
					a.errorBanner(c, tk, sz)
				}
				// The zero-tab state stays silent; the main pane carries the empty state.
				if welcome {
					return
				}
				switch t.viewSel {
				case viewChanges:
					a.changesBody(c, tk, sz)
				case viewHistory:
					a.historyBody(c, tk, sz)
				case viewStashes:
					a.stashesBody(c, tk, sz)
				case viewGraph:
					a.graphBody(c, tk, sz)
				case viewFiles:
					a.filesBody(c, tk, sz)
				case viewDoctor:
					a.doctorBody(c, tk, sz)
				}
				a.listTailNote(c, tk, sz)
				if t.viewSel == viewChanges {
					// The composer appears only for staged changes or a pending draft.
					stagedN := len(t.stagedSnapshot())
					if stagedN > 0 || strings.TrimSpace(t.commitMsg) != "" {
						a.composer(c, tk, sz)
					}
					a.lastCommitStrip(c, tk, sz)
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

// workPane shells the working area as one card with the pane rims.
func (a *App) workPane(c *ui.Context, tk theme, sz metrics, name string, body func()) {
	ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).
		// The top breathes seamTop only when the face has no tab band.
		Margin(sz.SeamTop, sz.WindowRim, a.faceBottomRim(sz), a.paneLeftRim(sz)).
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
					ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).Children(body)
					return
				}
				ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).Label("content sheet").
					Margin(sheetTop, sz.ReadingInset, sz.ReadingInset, sz.ReadingInset).
					Radius(sz.SheetRadius).Clip().Children(body)
			}
			top := func() { chrome.BlockShell(c, tk, sz, name).Fill().Grow(1).MinWidth(0).MinHeight(0).Children(content) }
			if a.tabRowSlot == nil {
				top()
				return
			}
			// The tab row hands the band over; the face body rides below the chips.
			f := a.tabRowSlot
			a.tabRowSlot = nil
			chrome.BlockShell(c, tk, sz, name).Fill().Grow(1).MinWidth(0).MinHeight(0).
				Children(func() {
					f(c, tk, sz)
					content()
				})
		})
}

// mainTabStrip consumes the tab-row handoff for lanes that keep the code
// tab visible while their face changes.
func (a *App) mainTabStrip(c *ui.Context, tk theme, sz metrics) {
	if a.tabRowSlot == nil {
		return
	}
	f := a.tabRowSlot
	a.tabRowSlot = nil
	f(c, tk, sz)
}

// ---- the Files view's tree column ----
