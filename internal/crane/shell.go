package crane

// shell.go builds the window skeleton: the pane slots, the top-level
// view and the layout helpers. Sibling files hold the bands and lanes.

import (
	"runtime"
	"strings"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/egoist/mygo/ui"
)

// shellPanes holds the pane slots; a nil slot falls back to a placeholder.
type shellPanes struct {
	list    func(c *ui.Context, w float32) // w is the column's pane width
	surface func(c *ui.Context)            // the diff surface, shared by History, Stashes and Graph
}

// shellSlots holds the installed panes.
var shellSlots shellPanes

func init() {
	// Install the surface slot; mainPane owns it after setup.
	shellSlots.surface = func(c *ui.Context) { app.mainPane(c) }
}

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
	// The persona beat skips a window that shows nothing on screen.
	a.winHidden = c.WindowHidden()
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
	// The delete confirm waits on an off-frame trash probe.
	a.deleteProbeTick()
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
	a.completionTick()
	a.formatTick()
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

	// A single-face window paints its one surface and skips the rail,
	// status bar and session writes.
	if a.surface != surfaceFull {
		a.surfaceView(c, tk, sz)
		return
	}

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
				a.doctorStagePane(c, tk, sz)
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
					a.doctorStagePane(c, tk, sz)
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
	a.windowPlate(c, tk, sz, func() {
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
	a.onKey(c, "toggle_terminal", func() { a.toggleTermPanel() })
	// Cmd+P opens the Command Center wherever keyboard focus lives.
	a.onKey(c, "command_center", func() { a.ccToggle() })
	// Cmd+/ is the keyboard cheat sheet; Cmd+, opens the settings window.
	a.onKey(c, "shortcuts", func() { a.shortcutsToggle() })
	a.onKey(c, "settings", func() { a.settingsWindow() })
	// Cmd+Shift+O is Go to Symbol for the active code tab, through gopls.
	a.onKey(c, "go_to_symbol", func() { a.symbolToggle() })
	// Cmd+T searches every symbol in the repository.
	a.onKey(c, "workspace_symbols", func() { a.workspaceSymbolToggle() })
	// Cmd+Shift+F searches the worktree's text, or the focused shell's
	// scrollback while a terminal pane owns the keyboard. Terminals have
	// long used this chord for find (GNOME Terminal), and scope keeps the
	// worktree search one focus click away.
	a.onKey(c, "search", func() {
		if a.termSearchOwnsKeys(c) {
			a.toggleTermSearch()
			return
		}
		a.searchToggle()
	})
	// Cmd+W closes a code tab but defers to a focused terminal on the PC,
	// where the chord is the shell's word-erase; Ctrl+Tab cycles the ring
	// everywhere.
	a.onKey(c, "close_tab", func() {
		if tv := a.termView; tv != nil && ui.Cmd == ui.Ctrl && c.Focused(tv.Self) {
			return // the shell's word-erase
		}
		a.closeActiveFileTab()
	})
	// Terminal splits act only while a pane owns the keyboard; the chords
	// stay out of the shell's way otherwise.
	a.onKey(c, "split_right", func() {
		if a.termPaneHasKeys(c) {
			a.splitFocusedPane(termAxisCols)
		}
	})
	a.onKey(c, "split_down", func() {
		if a.termPaneHasKeys(c) {
			a.splitFocusedPane(termAxisRows)
		}
	})
	a.onKey(c, "close_pane", func() {
		if a.termPaneHasKeys(c) {
			a.closeFocusedPane()
		}
	})
	// Shift+Alt+F formats the active Go code tab through gopls, as VS Code's
	// Format Document; the editor must hold the keyboard.
	a.onKey(c, "format_document", func() { a.formatActiveCode() })
	// Cmd+Shift+V toggles a markdown file's rendered face; on the PC the
	// same chord is the terminal's paste, so a focused shell keeps it.
	a.onKey(c, "toggle_preview", func() {
		if tv := a.termView; tv != nil && ui.Cmd == ui.Ctrl && c.Focused(tv.Self) {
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
		a.onKey(c, nav.id, func() {
			if a.termPaneHasKeys(c) {
				a.moveTermFocus(nav.dx, nav.dy)
			}
		})
	}
	a.onKey(c, "next_tab", func() { a.cycleFileTab(1) })
	a.onKey(c, "prev_tab", func() { a.cycleFileTab(-1) })
	// Ctrl+- / Ctrl+Shift+- walk the editor's visit stack, as VS Code's
	// Go Back/Forward do; the terminal never claims the chord.
	a.onKey(c, "nav_back", func() { a.navMove(-1) })
	a.onKey(c, "nav_forward", func() { a.navMove(1) })
	// Cmd+S saves the visible face; on the PC the same chord is the
	// terminal's XOFF, so a focused shell keeps it.
	a.onKey(c, "save", func() {
		if tv := a.termView; tv != nil && ui.Cmd == ui.Ctrl && c.Focused(tv.Self) {
			return
		}
		a.saveFace()
	})
	// The editor owns goto through its keymap while it holds the keyboard.
	// The discard confirm reports the clicked button as the alert closes.
	// Its set may hold one row or a whole folder; the wording follows the
	// tracked/staged/untracked mix.
	if a.confirmOpen && len(a.discardTargets) > 0 {
		msg, verb := discardConfirmText(a.discardTargets, a.discardTrash)
		if ui.AlertDialogWith(c, &a.confirmOpen, i18n.T("Discard changes"), msg,
			ui.AlertButton{Label: i18n.T("Cancel")},
			ui.AlertButton{Label: i18n.T(verb), Destructive: true}) == 1 {
			a.discardConfirmed()
		}
	}
	// The Files delete confirm: the trash verb when this platform has a
	// trash for the whole set, the permanent verb (with its warning)
	// otherwise.
	a.deleteConfirmDialog(c)
	a.fileOpDialog(c, tk, sz)
	// The undo confirm is semi-destructive: changes return to the list.
	if a.confirmUndo {
		subject := a.confirmUndoSubject
		hash := a.confirmUndoHash
		msg := i18n.Sprintf("Undo the last commit (%v)? Its changes return to the working set, still staged.", subject)
		// "Undo it" avoids colliding with the strip's own ghost "Undo".
		if ui.AlertDialog(c, &a.confirmUndo, i18n.T("Undo last commit"), msg, i18n.T("Cancel"), i18n.T("Undo it")) == 1 {
			if t := a.tab(); t != nil {
				go t.undoLast(hash)
			}
		}
	}
	// The stash drop's confirm; a drop cannot be undone.
	if a.confirmDrop {
		name, idx := a.confirmDropName, a.confirmDropIdx
		msg := i18n.Sprintf("Drop stash %v? This cannot be undone.", name)
		if ui.AlertDialogWith(c, &a.confirmDrop, i18n.T("Drop stash"), msg,
			ui.AlertButton{Label: i18n.T("Cancel")},
			ui.AlertButton{Label: i18n.T("Drop"), Destructive: true}) == 1 {
			if t := a.tab(); t != nil && idx >= 0 {
				go t.stashDropApply(idx)
			}
		}
	}
	// The doctor action confirm; a new ask replaces the open dialog.
	a.doctorConfirmDialog(c)
	// Dirty-tab close offers Cancel, Discard or Save & close.
	a.dirtyCloseDialog(c)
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
	a.unsavedDialog(c)
	// The keyboard cheat sheet rides the same overlay layer.
	a.shortcutsDialog(c)
	// A dirty branch switch stashes first; Enter lands on Cancel.
	if a.confirmSwitch {
		branch, count := a.confirmSwitchBranch, a.confirmSwitchCount
		msg := i18n.Sprintf("Your working set has %d changed file%s. Stash them and switch to %s?",
			count, plural(count), branch)
		if ui.AlertDialog(c, &a.confirmSwitch, i18n.T("Switch branch"), msg, i18n.T("Stash and switch"), i18n.T("Cancel")) == 0 {
			if t := a.tab(); t != nil {
				go t.stashAndSwitch(branch)
			}
		}
	}
	// Kitty clipboard asks: one dialog per request, deny by default. Any
	// pane may ask, not only the focused one.
	a.terminalClipboardDialogs(c)
	// The session rides the last frame's state.
	a.persistTick()
}

// windowPlate paints the window's single root surface: the floor, the
// hairline rim and the real corner clip. The Draw captures the device
// scale for the terminal's first cell feed.
func (a *App) windowPlate(c *ui.Context, tk theme, sz metrics, body func()) {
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
	plate.Children(body)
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
	return el.Margin(m[0], m[1], m[2], m[3])
}

// workPane shells the working area as one card with the pane rims.
func (a *App) workPane(c *ui.Context, tk theme, sz metrics, name string, body func()) {
	a.faceMargin(ui.Column(c).Grow(1).MinWidth(0).MinHeight(0), sz).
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
				ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).Label(i18n.T("content sheet")).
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
