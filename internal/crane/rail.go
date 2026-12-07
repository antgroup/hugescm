package crane

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/files"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/views"
)

// ---- icon rail and list column chrome ----

// railStates paints a rail slot: accent indicator, hover tile and press.
func railStates(btn ui.Element, tk theme, sz metrics, active, off bool) {
	btn.Draw(func(p *ui.Painter, r ui.Rect) {
		if active {
			// The active slot shows a 2px accent bar against the rail's edge.
			p.Fill(ui.Rect{X: r.X, Y: r.Y, W: 2, H: r.H}, tk.Accent, 0)
		}
		if off {
			return
		}
		// The hover tile is half-width; press deepens it one step.
		tile := ui.Rect{X: r.X + (r.W-sz.RailTile)/2, Y: r.Y, W: sz.RailTile, H: r.H}
		if btn.Pressed() {
			p.Fill(tile, tk.HairlineStrong, sz.RadiusS)
		} else {
			p.Fill(tile, chrome.HoverFace(btn, btn.Hovered(), tk), sz.RadiusS)
		}
	})
}

// rail is the 48px icon column: view slots, terminal toggle and settings.
// It rides the window floor with no band face or seam.
func (a *App) rail(c *ui.Context, tk theme, sz metrics) {
	ui.Column(c).Width(sz.Rail).Shrink(0).Label(i18n.T("rail card")).
		Background(tk.Surface).BorderWidth(sz.HairlineW).BorderColor(tk.BlockEdge).
		Radius(sz.CardRadius - 2).
		PaddingY(sz.RailPad).Gap(sz.RailGap).AlignItems(ui.Center).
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
				btn := ui.ButtonBase(c.Key(rv.icon)).
					Size(sz.RailBtn, sz.RailBtn).Shrink(0).
					Role(ui.RoleTab).
					Label(viewNames[rv.kind] + " view").
					AccessSelected(selected).
					Disabled(tab == nil)
				if tab == nil {
					btn.Tooltip(i18n.T("Open a repository first"))
				}
				railStates(btn, tk, sz, selected, tab == nil)
				btn.Children(func() { chrome.IconEl(c, rv.icon, sz.RailIcon, ic) })
				if btn.Clicked() {
					// Any rail press unfolds a collapsed sidebar first.
					a.sidebarCollapsed = false
					tab.viewSel = rv.kind
					a.invalidate()
				}
			}
			// The terminal toggle sits beneath the views and stays checked while
			// the panel is open.
			termInk := tk.Faint
			if a.termOpen && !a.termCollapsed {
				termInk = tk.Ink
			}
			termBtn := ui.ButtonBase(c.Key("terminal-toggle")).
				Size(sz.RailBtn, sz.RailBtn).Shrink(0).
				Role(ui.RoleToggleButton).Label(i18n.T("Terminal panel")).
				Checked(a.termOpen && !a.termCollapsed) // the same face rule as the strip's and the status bar's mirrors
			railStates(termBtn, tk, sz, a.termOpen && !a.termCollapsed, false)
			termBtn.Children(func() { chrome.IconEl(c, "command-line", sz.RailIcon, termInk) })
			if termBtn.Clicked() {
				a.toggleTermPanel()
			}
			ui.Spacer(c).Grow(1)
			// Settings anchors the rail's foot; a press opens or focuses its window.
			setBtn := ui.ButtonBase(c.Key("settings-toggle")).
				Size(sz.RailBtn, sz.RailBtn).Shrink(0).
				Label("Settings")
			railStates(setBtn, tk, sz, false, false)
			setBtn.Children(func() { chrome.IconEl(c, "settings-01", sz.RailIcon, tk.Faint) })
			if setBtn.Clicked() {
				a.settingsWindow()
			}
		})
}

// listTailNote prints the selection and total counts at the list's foot.
func (a *App) listTailNote(c *ui.Context, tk theme, sz metrics) {
	t := a.tab()
	if t == nil {
		return
	}
	var note string
	switch t.viewSel {
	case viewChanges:
		if a.repoRoot() != "" && t.statusLoadedNow() {
			staged := t.stagedSnapshot()
			rows := files.MergeChanges(staged, t.unstagedSnapshot())
			if len(rows) > 0 {
				// The empty list's own "No changes" is the whole story; a
				// "0 of 0 staged" foot would only repeat it.
				note = i18n.Sprintf("%d of %d staged", len(staged), len(rows))
			}
		}
	case viewHistory, viewGraph:
		if strings.TrimSpace(t.historyFilter) != "" {
			break // the History foot carries the match count
		}
		if n := len(t.commitsSnapshot()); n > 0 || loadedHistory() {
			note = i18n.Sprintf("%d commits", n)
		}
	case viewStashes:
		if n := len(t.stashesSnapshot()); n > 0 {
			word := "stashes"
			if n == 1 {
				word = "stash"
			}
			note = i18n.Sprintf("%d %s", n, i18n.T(word))
		}
	}
	if note == "" {
		return
	}
	ui.Row(c).Shrink(0).FillWidth().
		Padding(sz.XS, sz.Pad).Children(func() {
		i18n.Text(c, note).FontSize(sz.CapsSize).TextColor(tk.Muted)
	})
}

// listHeader renders the 40px panel head: title and ghost action buttons.
func (a *App) listHeader(c *ui.Context, tk theme, sz metrics) {
	t := a.tab()
	title := viewNames[viewChanges] // the welcome state's placeholder
	if t != nil {
		title = viewNames[t.viewSel]
	}
	head := ui.Row(c).Height(sz.HeaderH).Shrink(0).FillWidth().AlignItems(ui.Center).
		Padding(0, sz.Pad).Gap(sz.XS)
	// The head's verbs stay on the face: their seats must never read as
	// dead space, and hover only adds the wash.
	head.Children(func() {
		// The title uses the small-caps family and the column's one left inset.
		i18n.Text(c, strings.ToUpper(i18n.T(title))).FontSize(sz.CapsSize).
			FontWeight(600).LetterSpacing(0.10 * sz.CapsSize).
			TextColor(tk.Ink).Shrink(0)
		ui.Spacer(c).Grow(1)
		if t == nil {
			// No repository: the welcome state's honest note in sentence voice.
			i18n.Text(c, "no repository").FontSize(sz.BodySize).
				TextColor(tk.Muted).Shrink(0)
		} else if t.viewSel == viewChanges && a.repoRoot() != "" && t.statusLoadedNow() {
			staged := t.stagedSnapshot()
			rows := files.MergeChanges(staged, t.unstagedSnapshot())
			if len(rows) > 0 {
				a.reviewChangesButton(c, t, tk, sz)
				a.masterCheck(c, len(staged), rows, tk, sz)
				a.changesViewButton(c, t, tk, sz)
				// Stash-all rides the head and hides when the backend lacks the verb.
				if b := t.backend; b != nil && b.CanStashCreate() {
					btn := ui.ButtonBase(c.Key("stash-all")).
						Size(sz.HeadBtn, sz.HeadBtn).Shrink(0).Center().
						Radius(sz.RadiusS).Label(i18n.T("Stash all changes"))
					btn.Background(chrome.HoverFace(btn, btn.Hovered(), tk))
					btn.Children(func() { chrome.IconEl(c, "archive-02", sz.Icon, tk.Muted) })
					if btn.Clicked() {
						go t.stashAll()
					}
				}
			}
		}
		if t != nil && t.viewSel == viewFiles && a.repoRoot() != "" {
			// The Files head's create verb: New File/New Folder.
			a.filesNewButton(c, tk, sz)
		}
		a.refreshButton(c, tk, sz)
		// The collapse chevron points left; rail and status bar restore it.
		col := ui.ButtonBase(c.Key("sidebar-collapse")).
			Size(sz.HeadBtn, sz.HeadBtn).Shrink(0).Center().
			Radius(sz.RadiusS).Label(i18n.T("Collapse sidebar"))
		col.Background(chrome.HoverFace(col, col.Hovered(), tk))
		col.Children(func() { chrome.IconEl(c, "chevron-left", sz.Icon, tk.Muted) })
		if col.Clicked() {
			a.sidebarCollapsed = true
			a.invalidate()
		}
	})
}

// loadedHistory reports whether the history walk already answered.
func loadedHistory() bool {
	loaded, _ := app.tab().historyStates()
	return loaded
}

// refreshButton is the head's ghost refresh action.
func (a *App) refreshButton(c *ui.Context, tk theme, sz metrics) {
	if a.tab() == nil {
		return
	}
	btn := ui.ButtonBase(c.Key("refresh")).
		Size(sz.HeadBtn, sz.HeadBtn).Shrink(0).Center().
		Radius(sz.RadiusS).Label(i18n.T("Refresh"))
	btn.Background(chrome.HoverFace(btn, btn.Hovered(), tk))
	btn.Children(func() { chrome.IconEl(c, "arrow-reload-horizontal", sz.Icon, tk.Muted) })
	if btn.Clicked() {
		// Refresh every tab's loaders; each tab also loads when it opens.
		for _, wt := range a.tabsSnapshot() {
			go func(wt *workspaceTab) {
				wt.clearTreeCaches()
				wt.loadStatus()
				wt.loadHistory()
				wt.loadStashes() // user-driven: keeps its banner
			}(wt)
		}
	}
}

// masterCheck shows all-in, all-out or mixed across the rows.
func (a *App) masterCheck(c *ui.Context, selected int, rows []git.FileEntry, tk theme, sz metrics) {
	t := a.tab()
	// Bind a stable field: a stack value would alias across rebuilds.
	state := ui.CheckOff
	switch {
	case selected == len(rows):
		state = ui.CheckOn
	case selected > 0:
		state = ui.CheckMixed
	}
	a.masterState = state
	// A real checkbox element provides the accessible role and state.
	cb := ui.CheckboxStateBase(c.Key("select-all"), &a.masterState).Label(i18n.T("Select all"))
	cb.Children(func() { views.CheckFace(c, state, tk, sz) })
	if cb.Changed() {
		// The row entries ride along: a rename's Orig must unstage with it.
		go t.setIncluded(rows, a.masterState == ui.CheckOn)
	}
}

// errorBanner is the one home for loader errors, dismissable per version.
func (a *App) errorBanner(c *ui.Context, tk theme, sz metrics) {
	ui.Row(c).Shrink(0).FillWidth().AlignItems(ui.Center).
		Padding(sz.XS, sz.Pad).Gap(sz.Gap).
		Background(tk.DelRowBg).Children(func() {
		// Use the icon family's warning glyph.
		chrome.IconEl(c, "alert-02", sz.Icon, tk.DeleText)
		i18n.Text(c, a.errMsg()).FontSize(sz.BodySize).
			TextColor(tk.DeleText).Grow(1).MinWidth(0).MaxLines(2)
		x := ui.ButtonBase(c.Key("dismiss-error")).
			Size(sz.Check, sz.Check).Shrink(0).Radius(sz.RadiusS).Center()
		x.Children(func() {
			// Use the icon family's X for dismiss.
			chrome.IconEl(c, "cancel-01", sz.Icon, tk.Muted)
		})
		if x.Clicked() {
			a.dismissErr()
		}
	})
}
