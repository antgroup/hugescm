package serow

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/views"
)

// ---- icon rail and list column chrome ----

// railStates paints a rail slot: accent indicator, hover tile and press.
func railStates(btn ui.Element, tk theme, sz metrics, active, off bool) {
	btn.Draw(func(p *ui.Painter, r ui.Rect) {
		if active {
			// The active slot shows a 2px accent bar against the rail's edge.
			p.Fill(ui.Rect{X: r.X, Y: r.Y, W: 2, H: r.H}, tk.Accent, 0)
		}
	})
}

// rail is the 48px icon column: view slots, terminal toggle and settings.
// It rides the window floor with no band face or seam.
func (a *App) rail(tk theme, sz metrics) {
	ui.Column().Style(s.Width(sz.Rail), s.NoShrink(true), s.Background(tk.Surface), s.BorderWidth(sz.HairlineW), s.BorderColor(tk.BlockEdge), s.Radius(sz.CardRadius-2), s.Padding(sz.RailPad, 0, sz.RailPad, 0), s.Gap(sz.RailGap), s.Align(s.Center)).Label(i18n.T("rail card")).
		Role(ui.RoleTabList). // the rail's slots are the window's view tabs
		Children(func() {
			// The welcome state disables the view slots.
			tab := a.tab()
			for _, rv := range railViews {
				selected := tab != nil && tab.viewSel == rv.kind
				ic := tk.Faint
				if selected {
					ic = tk.Ink
				}
				// Every slot names its view and announces whether it is current.
				btn := ui.ButtonBase().Key(rv.icon).Style(s.Width(sz.RailBtn), s.Height(sz.RailBtn)).Style(s.NoShrink(true)).
					Role(ui.RoleTab).
					Label(viewNames[rv.kind] + " view").
					AccessSelected(selected).
					Disabled(tab == nil)
				if tab == nil {
					btn.Tooltip(i18n.T("Open a repository first"))
				}
				railStates(btn, tk, sz, selected, tab == nil)
				btn.Children(func() { chrome.IconEl(rv.icon, sz.RailIcon, ic) })
				btn.OnClick(func() {
					// Any rail press unfolds a collapsed sidebar first.
					a.sidebarCollapsed = false
					tab.viewSel = rv.kind
					a.invalidate()
				})
			}
			// The terminal toggle sits beneath the views and stays checked while
			// the panel is open.
			termInk := tk.Faint
			if a.termOpen && !a.termCollapsed {
				termInk = tk.Ink
			}
			termBtn := ui.ButtonBase().Key("terminal-toggle").Style(s.Width(sz.RailBtn), s.Height(sz.RailBtn)).Style(s.NoShrink(true)).
				Role(ui.RoleToggleButton).Label(i18n.T("Terminal panel")).
				Checked(a.termOpen && !a.termCollapsed) // the same face rule as the strip's and the status bar's mirrors
			railStates(termBtn, tk, sz, a.termOpen && !a.termCollapsed, false)
			termBtn.Children(func() { chrome.IconEl("command-line", sz.RailIcon, termInk) })
			termBtn.OnClick(func() {
				a.toggleTermPanel()
			})
			ui.Spacer().Style(s.Grow(1))
			// Settings anchors the rail's foot; a press opens or focuses its window.
			setBtn := ui.ButtonBase().Key("settings-toggle").Style(s.Width(sz.RailBtn), s.Height(sz.RailBtn)).Style(s.NoShrink(true)).
				Label("Settings")
			railStates(setBtn, tk, sz, false, false)
			setBtn.Children(func() { chrome.IconEl("settings-01", sz.RailIcon, tk.Faint) })
			setBtn.OnClick(func() {
				a.settingsWindow()
			})
		})
}

// listTailNote prints the selection and total counts at the list's foot.
func (a *App) listTailNote(tk theme, sz metrics) {
	t := a.tab()
	if t == nil {
		return
	}
	note := func(note string) {
		if note == "" {
			return
		}
		ui.Row().Style(s.NoShrink(true), s.Width(s.Fill), s.Padding(sz.XS, sz.Pad)).Children(func() {
			i18n.Text(note).Style(s.FontSize(sz.CapsSize), s.TextColor(tk.Muted))
		})
	}
	switch t.viewSel {
	case viewChanges:
		ui.Dynamic(func() {
			if a.repoRoot() == "" || !t.statusLoadedNow() {
				return
			}
			counts := t.statusCountsOut.Get()
			rows := t.statusRowsOut.Get()
			if len(rows) == 0 {
				rows = files.MergeChanges(t.stagedSnapshot(), t.unstagedSnapshot())
			}
			if len(rows) > 0 {
				// The empty list's own "No changes" is the whole story; a
				// "0 of 0 staged" foot would only repeat it.
				note(i18n.Sprintf("%d of %d staged", counts[0], len(rows)))
			}
		})
	case viewHistory, viewGraph:
		// The count follows the published landing: a refreshed walk moves
		// the foot without a page rebuild.
		ui.Dynamic(func() {
			if strings.TrimSpace(t.historyFilter.Get()) != "" {
				return // the History foot carries the match count
			}
			n := t.historyCountOut.Get()
			if n == 0 {
				n = len(t.commitsSnapshot())
			}
			if n > 0 || loadedHistory(t) {
				note(i18n.Sprintf("%d commits", n))
			}
		})
	case viewStashes:
		ui.Dynamic(func() {
			n := t.stashCountOut.Get()
			if n == 0 {
				n = len(t.stashesSnapshot())
			}
			if n > 0 {
				word := "stashes"
				if n == 1 {
					word = "stash"
				}
				note(i18n.Sprintf("%d %s", n, i18n.T(word)))
			}
		})
	}
}

// listHeader renders the 40px panel head: title and ghost action buttons.
func (a *App) listHeader(tk theme, sz metrics) {
	t := a.tab()
	title := viewNames[viewChanges] // the welcome state's placeholder
	if t != nil {
		title = viewNames[t.viewSel]
	}
	head := ui.Row().Style(s.Height(sz.HeaderH), s.NoShrink(true), s.Width(s.Fill), s.Align(s.Center), s.Padding(0, sz.Pad), s.Gap(sz.XS))
	// The head's verbs stay on the face: their seats must never read as
	// dead space, and hover only adds the wash.
	head.Children(func() {
		// The title uses the small-caps family and the column's one left inset.
		i18n.Text(strings.ToUpper(i18n.T(title))).Style(s.FontSize(sz.CapsSize), s.FontWeight(600), s.LetterSpacing(0.10*sz.CapsSize), s.TextColor(tk.Ink), s.NoShrink(true))
		ui.Spacer().Style(s.Grow(1))
		if t == nil {
			// No repository: the welcome state's honest note in sentence voice.
			i18n.Text("no repository").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.NoShrink(true))
		}
		if t != nil && t.viewSel == viewChanges && a.repoRoot() != "" {
			// The verbs and the master check follow the published counts:
			// a status refresh updates them without remaking the page.
			ui.Dynamic(func() {
				if !t.statusLoadedNow() {
					return
				}
				counts := t.statusCountsOut.Get()
				rows := t.statusRowsOut.Get()
				if len(rows) == 0 {
					rows = files.MergeChanges(t.stagedSnapshot(), t.unstagedSnapshot())
				}
				if len(rows) == 0 {
					return
				}
				a.reviewChangesButton(t, tk, sz)
				a.masterCheck(counts[0], rows, tk, sz)
				a.changesViewButton(t, tk, sz)
				// Stash rides the head and hides when the backend lacks the verb.
				if b := t.backend; b != nil && b.CanStashCreate() {
					a.stashMenuButton(t, tk, sz)
				}
			})
			// On a clean tree the composer is hidden; the commit options
			// menu keeps Allow empty reachable from the head.
			if t.commitOptionsHeadNeeded() {
				a.commitOptionsHeaderButton(t, tk, sz)
			}
		}
		if t != nil && t.viewSel == viewFiles && a.repoRoot() != "" {
			// The Files head's create verb: New File/New Folder.
			a.filesNewButton(tk, sz)
		}
		if t != nil && t.viewSel == viewStashes && a.repoRoot() != "" && t.stashCountOut != nil {
			ui.Dynamic(func() {
				if t.stashCountOut.Get() == 0 {
					return
				}
				a.stashesDropAllButton(t, tk, sz)
			})
		}
		if t != nil && t.viewSel == viewDiagnostics && a.repoRoot() != "" {
			a.diagnosticsNewWindowButton(tk, sz)
		}
		a.refreshButton(tk, sz)
		// The collapse chevron points left; rail and status bar restore it.
		col := ui.ButtonBase().Key("sidebar-collapse").Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn)).Style(s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS)).Label(i18n.T("Collapse sidebar"))
		col.Style(chrome.HoverFace(tk))
		col.Children(func() { chrome.IconEl("chevron-left", sz.Icon, tk.Muted) })
		col.OnClick(func() {
			a.sidebarCollapsed = true
			a.invalidate()
		})
	})
}

// diagnosticsNewWindowButton opens the repository diagnostics in a
// standalone window, independent of the running workbench.
func (a *App) diagnosticsNewWindowButton(tk theme, sz metrics) {
	label := i18n.T("Open diagnostics in new window")
	btn := ui.ButtonBase().Key("diagnostics-new-window").Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn)).Style(s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS)).Label(label)
	btn.Tooltip(label)
	btn.Style(chrome.HoverFace(tk))
	btn.Children(func() { chrome.IconEl("arrow-expand-02", sz.Icon, tk.Muted) })
	btn.OnClick(func() { a.openDiagnosticsWindow() })
}

// loadedHistory reports whether the tab's history walk already answered.
func loadedHistory(t *workspaceTab) bool {
	loaded, _ := t.historyStates()
	return loaded
}

// refreshButton is the head's ghost refresh action.
func (a *App) refreshButton(tk theme, sz metrics) {
	if a.tab() == nil {
		return
	}
	btn := ui.ButtonBase().Key("refresh").Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn)).Style(s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS)).Label(i18n.T("Refresh"))
	btn.Style(chrome.HoverFace(tk))
	btn.Children(func() { chrome.IconEl("arrow-reload-horizontal", sz.Icon, tk.Muted) })
	btn.OnClick(func() {
		// Refresh every tab's loaders; each tab also loads when it opens.
		for _, wt := range a.tabsSnapshot() {
			go func(wt *workspaceTab) {
				wt.clearTreeCaches()
				wt.loadStatus()
				wt.loadHistory()
				wt.loadStashes() // user-driven: keeps its banner
			}(wt)
		}
	})
}

// masterCheck shows all-in, all-out or mixed across the rows.
func (a *App) masterCheck(selected int, rows []git.FileEntry, tk theme, sz metrics) {
	t := a.tab()
	// The face is derived from the status, never stored: a click stages
	// or unstages the set, and the next landed snapshot shows the result.
	state := ui.CheckOff
	switch {
	case len(rows) > 0 && selected == len(rows):
		state = ui.CheckOn
	case selected > 0:
		state = ui.CheckMixed
	}
	on := state == ui.CheckOn
	// A real check-box role gives assistive technology the state; the
	// click is a handler, so the derived face cannot fight a pending one.
	cb := ui.ButtonBase().Key("select-all").Label(i18n.T("Select all")).
		Role(ui.RoleCheckBox).Checked(func() bool { return on }).
		AccessMixed(func() bool { return state == ui.CheckMixed })
	cb.Children(func() { views.CheckFace(state, tk, sz) })
	cb.OnClick(func() {
		// The row entries ride along: a rename's Orig must unstage with it.
		// Read them at click time so a refresh under the button is never
		// acted on from a stale build.
		now := files.MergeChanges(t.stagedSnapshot(), t.unstagedSnapshot())
		go t.setIncluded(now, !on)
	})
}

// errorBanner is the one home for loader errors, dismissable per version.
func (a *App) errorBanner(tk theme, sz metrics) {
	ui.Row().Style(s.NoShrink(true), s.Width(s.Fill), s.Align(s.Center), s.Padding(sz.XS, sz.Pad), s.Gap(sz.Gap), s.Background(tk.DelRowBg)).Children(func() {
		// Use the icon family's warning glyph.
		chrome.IconEl("alert-02", sz.Icon, tk.DeleText)
		// The message is a live region: a screen reader reads a loader
		// failure as it appears, at once.
		i18n.Text(a.errMsg()).Style(s.FontSize(sz.BodySize), s.TextColor(tk.DeleText), s.Grow(1), s.MinWidth(0), s.MaxLines(2)).Role(ui.RoleAlert)
		x := ui.ButtonBase().Key("dismiss-error").Label(i18n.T("Dismiss error")).Style(s.Width(sz.Check), s.Height(sz.Check)).Style(s.NoShrink(true), s.Radius(sz.RadiusS), s.Align(s.Center), s.Justify(s.Center))
		x.Children(func() {
			// Use the icon family's X for dismiss.
			chrome.IconEl("cancel-01", sz.Icon, tk.Muted)
		})
		x.OnClick(func() {
			a.dismissErr()
		})
	})
}
