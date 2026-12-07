package crane

// surface.go renders the single-form windows. A form owns the whole
// plate: no rail, no file tab bar and no status bar. Doctor and editor
// are the first forms; terminal joins them in a later batch.

import (
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/i18n"
)

// surfaceView paints one non-full form and the overlays it owns.
func (a *App) surfaceView(c *ui.Context, tk theme, sz metrics) {
	switch a.surface {
	case surfaceDoctor:
		a.doctorSurface(c, tk, sz)
	case surfaceEditor:
		a.editorSurface(c, tk, sz)
	case surfaceTerminal:
		a.terminalSurface(c, tk, sz)
	}
	// The cheat sheet is available in every single-face window too.
	a.onKey(c, "shortcuts", func() { a.shortcutsToggle() })
	a.shortcutsDialog(c)
	// The overlays a single-face window still needs: change/dirty
	// confirms, the save conflict and the app-level unsaved gate.
	a.doctorConfirmDialog(c)
	a.saveConflictDialog(c)
	a.dirtyCloseDialog(c)
	if a.pendingCloseIdx >= 0 {
		a.pendingCloseRun()
	}
	a.unsavedDialog(c)
	a.terminalClipboardDialogs(c)
}

// terminalClipboardDialogs answers kitty clipboard requests; one dialog
// per frame, deny by default. Any pane may ask, not only the focused one.
func (a *App) terminalClipboardDialogs(c *ui.Context) {
	for _, tv := range a.termTabs {
		if tv == nil || !tv.ClipAskOpen {
			continue
		}
		tv.RunsMu.Lock()
		write, name, decide := tv.ClipAskWrite, tv.ClipAskName, tv.ClipAskDecide
		tv.RunsMu.Unlock()
		var title, msg string
		if write {
			title = "Clipboard write request"
			msg = i18n.Sprintf("The program %v wants to put its text on the clipboard. Allow?", name)
		} else {
			title = "Clipboard read request"
			msg = i18n.Sprintf("The program %v wants to read the clipboard contents. Allow?", name)
		}
		ret := ui.AlertDialog(c, &tv.ClipAskOpen, i18n.T(title), msg, i18n.T("Allow"), i18n.T("Deny"))
		switch ret {
		case 0:
			decide(true)
		case 1, ui.AlertDismissed:
			decide(false)
		}
		debugLog("clip ask ret=%v open=%v", ret, tv.ClipAskOpen)
		break // one dialog per frame; the next ask waits its turn
	}
}

// doctorSurface is the repository doctor alone: a top identity band over
// the bubble map and the findings/checks panel. The form always keeps the
// map layout; before a map lands the stage stands with a placeholder.
func (a *App) doctorSurface(c *ui.Context, tk theme, sz metrics) {
	winW, _ := c.Size()
	t := a.tab()
	// The doctor-only form has no list column to run doctorBody's lazy
	// start, so the sweep begins here; doctorStart is the once-guard and
	// leaves doctorRun false until the backend exists.
	if t != nil && t.doctorStart() {
		go t.loadDoctor()
	}
	a.windowPlate(c, tk, sz, func() {
		if t == nil {
			a.surfaceEmpty(c, tk, sz, "No repository to inspect")
			return
		}
		ui.Column(c).Fill().MinWidth(0).MinHeight(0).Children(func() {
			a.doctorHeader(c, tk, sz)
			ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).
				Padding(sz.Pad, sz.Pad, sz.Pad, sz.Pad).Children(func() {
				// doctorMiddle budgets for the rail in the full workbench;
				// this window has none, so hand it the width the split may use.
				a.doctorMiddleSurface(c, tk, sz, t, winW+sz.Rail)
			})
		})
	})
}

// doctorHeader is the form's top band: the view's name, cleared past the
// window controls so the map never paints under the traffic lights.
func (a *App) doctorHeader(c *ui.Context, tk theme, sz metrics) {
	bar := c.TitleBar()
	left := bar.Left
	if left > 0 {
		left += sz.TitlePad
	} else {
		left = sz.Pad
	}
	ui.Row(c).Height(stripRowHeight(sz, bar.Height)).Shrink(0).FillWidth().
		AlignItems(ui.Center).Padding(0, sz.Pad, 0, left).DragWindow().
		Children(func() {
			// The window title style: the hidden title bar has no native
			// text, so the form names itself the way the settings window
			// does rather than as a small-caps section head.
			i18n.Text(c, "DOCTOR").FontSize(sz.TitleSize).FontWeight(600).
				TextColor(tk.Ink).Shrink(0)
			ui.Spacer(c).Grow(1)
		})
}

// editorTabBar puts the file tab strip in the editor form's top band:
// the workbench's file chips, past the traffic lights, with the active
// file lifted on the window plane above the editor.
func (a *App) editorTabBar(c *ui.Context, t *workspaceTab, tk theme, sz metrics) {
	a.editorTabBand(c, t, tk, sz)
}

// editorSurface is one file's editor alone. The file came either from a
// repository (LSP, diff and blame stay) or from outside one (the simple
// face), and the surface renders whichever its tab holds.
func (a *App) editorSurface(c *ui.Context, tk theme, sz metrics) {
	t := a.tab()
	a.windowPlate(c, tk, sz, func() {
		if t == nil || t.activeFileTab() == nil {
			a.surfaceEmpty(c, tk, sz, "No file to edit")
			return
		}
		ui.Column(c).Fill().MinWidth(0).MinHeight(0).Children(func() {
			a.editorTabBar(c, t, tk, sz)
			if a.errMsg() != "" {
				a.errorBanner(c, tk, sz)
			}
			a.mainTabContent(c, t)
		})
	})
	// The editor's own keymap owns find, goto and completion; the window
	// registers only the verbs that belong to the tab as a whole.
	a.onKey(c, "save", func() { a.saveFace() })
	a.onKey(c, "format_document", func() { a.formatActiveCode() })
	a.onKey(c, "toggle_preview", func() { a.togglePreviewFace() })
	a.onKey(c, "close_tab", func() {
		if a.mainWin != nil {
			a.mainWin.Close() // the unsaved gate holds a dirty close
		}
	})
}

// terminalSurface is the terminal alone: a session strip over the zoomed
// panel. The panel's zoom and close controls are hidden; the strip owns
// tabs and the window chrome owns closing.
func (a *App) terminalSurface(c *ui.Context, tk theme, sz metrics) {
	if len(a.termTabSet) == 0 {
		a.windowPlate(c, tk, sz, func() {
			a.surfaceEmpty(c, tk, sz, "No terminal session")
		})
		return
	}
	a.windowPlate(c, tk, sz, func() {
		ui.Column(c).Fill().MinWidth(0).MinHeight(0).Children(func() {
			a.terminalTabBar(c, tk, sz)
			a.terminalPanel(c, tk, sz, true)
		})
	})
	// Only the terminal's own verbs: tabs, splits, pane focus and find.
	// Save, the Command Center and workspace search belong to other forms.
	a.onKey(c, "new_terminal_tab", func() { a.newTermTab() })
	a.onKey(c, "term_next_tab", func() { a.cycleTermTab(1) })
	a.onKey(c, "term_prev_tab", func() { a.cycleTermTab(-1) })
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
	a.onKey(c, "terminal_search", func() {
		if a.termSearchOwnsKeys(c) {
			a.toggleTermSearch()
		}
	})
}

// surfaceEmpty is a single-face window's no-content state.
func (a *App) surfaceEmpty(c *ui.Context, tk theme, sz metrics, note string) {
	ui.Row(c).Fill().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
		i18n.Text(c, note).FontSize(sz.BodySize).TextColor(tk.Muted)
	})
}

// doctorConfirmDialog is the doctor verbs' one confirm; both the full
// workbench and the doctor-only form render it.
func (a *App) doctorConfirmDialog(c *ui.Context) {
	if !a.confirmDoctor {
		return
	}
	kind, target := a.confirmDoctorKind, a.confirmDoctorTgt
	title, msg, verb := doctorConfirmCopy(kind, target)
	if ui.AlertDialog(c, &a.confirmDoctor, i18n.T(title), msg, i18n.T("Cancel"), i18n.T(verb)) == 1 {
		if t := a.tab(); t != nil {
			go t.runDoctorAction(kind, target)
		}
	}
}

// dirtyCloseDialog is the file tab's own three-way close confirm.
func (a *App) dirtyCloseDialog(c *ui.Context) {
	if !a.confirmDirty {
		return
	}
	t := a.tab()
	idx, key := a.confirmDirtyIdx, a.confirmDirtyKey
	if t == nil || idx >= len(t.openFiles) || fileTabIdent(&t.openFiles[idx]) != key {
		a.confirmDirty = false
		return
	}
	msg := i18n.Sprintf("%v has unsaved edits. Save them to the worktree before the tab closes, or leave them.",
		t.openFiles[idx].path)
	if r := ui.AlertDialogWith(c, &a.confirmDirty, i18n.T("Unsaved edits"), msg,
		ui.AlertButton{Label: i18n.T("Cancel")},
		ui.AlertButton{Label: i18n.T("Discard"), Destructive: true},
		ui.AlertButton{Label: i18n.T("Save & close")}); r > 0 {
		a.dirtyCloseConfirmed(r)
	}
}

// unsavedDialog is the app-level gate for a dirty window close or a
// repository switch.
func (a *App) unsavedDialog(c *ui.Context) {
	if !a.unsavedConfirm {
		return
	}
	verb, place := "Save & quit", "closing"
	if a.unsavedAction == unsavedOpen {
		verb, place = "Save & switch", "switching repositories"
	}
	msg := i18n.Sprintf("%d files have unsaved edits. Save them before %s, or leave them.", a.unsavedN, place)
	if a.unsavedN == 1 {
		msg = i18n.Sprintf("1 file has unsaved edits. Save it before %s, or leave it.", place)
	}
	switch ui.AlertDialogWith(c, &a.unsavedConfirm, i18n.T("Unsaved edits"), msg,
		ui.AlertButton{Label: i18n.T("Cancel")},
		ui.AlertButton{Label: i18n.T("Discard"), Destructive: true},
		ui.AlertButton{Label: i18n.T(verb)}) {
	case 1:
		a.unsavedAnswered(1)
	case 2:
		a.unsavedAnswered(2)
	case 0, ui.AlertDismissed:
		a.unsavedCancel()
	}
}
