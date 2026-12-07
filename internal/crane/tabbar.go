package crane

import (
	"fmt"
	"path/filepath"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/files"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/views"
)

// ---- tool row, file tabs and status bar ----

// fileTabBar renders the 40px tool row with the centered search field.
func (a *App) fileTabBar(c *ui.Context, tk theme, sz metrics) {
	bar := c.TitleBar()
	t := a.tab()
	// Start past the traffic lights, breathing titlePad after them.
	left := max(bar.Left, sz.Rail)
	if bar.Left > sz.Rail {
		left += sz.TitlePad
	}
	_ = bar // right padding retired with the right cluster
	// Center on the traffic lights' line; hairlineW pays the plate edge.
	stripRow := stripRowHeight(sz, bar.Height)
	ui.Column(c).Shrink(0).FillWidth().Children(func() {
		ui.Row(c).Height(stripRow).Shrink(0).FillWidth().Label(i18n.T("tool strip")).
			AlignItems(ui.Center). // center the widgets in the band
			// The band rides the window floor; no face or seam of its own.
			Padding(0, 0, 0, left).
			DragWindow().
			Children(func() {
				// Back/forward step the visit stack; they stay as a pair so
				// the strip's geometry does not jump when one is disabled.
				back := ui.ButtonBase(c.Key("nav-back")).
					Size(sz.HeadBtn, sz.HeadBtn).Shrink(0).Center().
					Radius(sz.RadiusS).Label(i18n.T("Go back")).
					Disabled(t == nil || !t.nav.canMove(-1))
				back.Background(chrome.HoverFace(back, back.Hovered(), tk))
				back.Children(func() { chrome.IconEl(c, "arrow-left-01", sz.Icon, tk.Muted) })
				if back.Clicked() {
					a.navMove(-1)
				}
				forward := ui.ButtonBase(c.Key("nav-forward")).
					Size(sz.HeadBtn, sz.HeadBtn).Shrink(0).Center().
					Radius(sz.RadiusS).Label(i18n.T("Go forward")).
					Disabled(t == nil || !t.nav.canMove(1))
				forward.Background(chrome.HoverFace(forward, forward.Hovered(), tk))
				forward.Children(func() { chrome.IconEl(c, "arrow-right-01", sz.Icon, tk.Muted) })
				if forward.Clicked() {
					a.navMove(1)
				}
				// Search sits at the strip's center; the Command Center covers it.
				ui.Spacer(c).Grow(1).DragWindow()
				// The search field wears the input face and scales with the band.
				fieldH := max(sz.HeadBtn, stripRow-2*sz.XS)
				search := ui.ButtonBase(c.Key("tool-search")).
					Width(420).Height(fieldH).Shrink(0).Center().
					Radius(sz.RadiusM).Label(i18n.T("Search files")).DragWindow()
				search.Background(func() ui.Color {
					if search.Hovered() {
						return tk.Sunken2
					}
					return tk.Sunken
				}())
				search.BorderWidth(sz.HairlineW).BorderColor(func() ui.Color {
					if search.Hovered() || a.ccOpen {
						return tk.HairlineStrong
					}
					return tk.Hairline
				}())
				search.Children(func() {
					ui.Row(c).Fill().AlignItems(ui.Center).Gap(sz.XS).
						Padding(0, sz.Gap).Children(func() {
						chrome.IconEl(c, "search-01", sz.Icon, tk.Muted)
						i18n.Text(c, "Search…").FontSize(sz.BodySize).
							TextColor(tk.Muted).Shrink(1).MaxLines(1).MinWidth(0)
					})
				})
				if search.Clicked() {
					a.ccToggle()
				}
				if a.ccOpen {
					a.commandCenterPanel(c, search)
				}
				if a.symbolOpen {
					a.symbolPanel(c, search)
				}
				if a.searchOpen {
					a.searchPanel(c, search)
				}
				ui.Spacer(c).Grow(1).DragWindow()
				// Balance the back/forward pair so the search field keeps
				// the window's centre line.
				ui.Box(c).Width(2 * sz.HeadBtn).Shrink(0).DragWindow()
				ui.Box(c).Width(left).Shrink(0).DragWindow()
			})
		// No painted bottom hairline; layout budgets keep the reservation.
	})
}

// mainFileTabRow renders the open-file set as full-height, shrink-to-fit
// tab faces that scroll once they outgrow the row. The seat anatomy lives
// in internal/crane/views; the app measures each chip's label. A markdown
// source (or its preview) keeps a trailing Preview toggle on the row.
func (a *App) mainFileTabRow(c *ui.Context, t *workspaceTab, tk theme, sz metrics) {
	tabs := make([]views.Tab, 0, len(t.openFiles))
	for i := range t.openFiles {
		ft := &t.openFiles[i]
		label := t.fileTabLabel(ft)
		chipW, fitted := fileTabChip(c, label, sz)
		tabs = append(tabs, views.Tab{
			Ident: fileTabIdent(ft), Label: label, Fitted: fitted,
			W: chipW, Dirty: ft.dirty(),
		})
	}
	var trailing func()
	if ft := t.activeFileTab(); ft != nil &&
		(ft.kind == fileCode || ft.kind == filePreview) && files.MarkdownQualifier(ft.path) {
		trailing = func() { a.markdownPreviewToggle(c, t, tk, sz) }
	}
	views.TabStrip(c, views.TabStripParams{
		Tabs: tabs, Active: t.activeFile,
		Revealed: &t.stripRevealed, Scroll: &t.stripSc,
		Trailing: trailing,
	}, views.TabStripHost{
		Activate: func(i int) { a.activateFileTab(t, i) },
		Close:    func(i int) { a.requestCloseFileTab(t, i) },
	}, tk, sz)
}

// markdownPreviewToggle is the tab row's trailing verb for a markdown
// file: the rendered preview is the user's choice, never opened with the
// source. Checked means the sibling tab stands.
func (a *App) markdownPreviewToggle(c *ui.Context, t *workspaceTab, tk theme, sz metrics) {
	ft := t.activeFileTab()
	if ft == nil || !files.MarkdownQualifier(ft.path) {
		return
	}
	path := ft.path
	open := t.markdownPreviewOpen(path)
	tip := markdownPreviewVerb(open)
	b := ui.ButtonBase(c.Key("md-preview")).
		Height(sz.TabChipH).Shrink(0).Radius(sz.RadiusS).PaddingX(sz.Gap).
		Role(ui.RoleToggleButton).Checked(open).Label(tip)
	b.Background(chrome.RowFace(b, open, tk))
	b.Tooltip(tip)
	b.Children(func() {
		ink, weight := tk.Muted, 400
		if open {
			ink, weight = tk.AccentText, 600
		}
		ui.Row(c).AlignItems(ui.Center).Gap(sz.XS).Children(func() {
			chrome.IconEl(c, "book-02", sz.Icon, ink)
			i18n.Text(c, "Preview").FontSize(sz.BodySize).FontWeight(weight).
				TextColor(ink).Shrink(0).MaxLines(1)
		})
	})
	if b.Clicked() {
		a.toggleMarkdownPreview(t, path)
	}
}

// statusBar renders the 30px bottom card: repository and branch
// switchers, upstream drift, change badge and terminal toggle.
func (a *App) statusBar(c *ui.Context, tk theme, sz metrics) {
	t := a.tab()
	// The status bar is a card with breathing off the window rims.
	ui.Column(c).Shrink(0).FillWidth().Padding(0, sz.Pad, sz.Pad, sz.Pad).Children(func() {
		ui.Row(c).Height(sz.StatusH).Shrink(0).FillWidth().AlignItems(ui.Center).
			Label("status card").
			Background(tk.Surface).BorderWidth(sz.HairlineW).BorderColor(tk.BlockEdge).
			Radius(sz.StatusRadius).
			Padding(0, sz.SectionPad).Gap(sz.Gap).Children(func() {
			// The collapsed sidebar can be expanded from the status bar.
			if a.sidebarCollapsed {
				ex := ui.ButtonBase(c.Key("sidebar-expand")).
					Size(sz.StatusH, sz.StatusH).Shrink(0).Center().Radius(sz.RadiusS).
					Label("Expand sidebar")
				ex.Background(chrome.HoverFace(ex, ex.Hovered(), tk))
				ex.Children(func() { chrome.IconEl(c, "chevron-right", sz.Icon, tk.Muted) })
				if ex.Clicked() {
					a.sidebarCollapsed = false
					a.invalidate()
				}
				// A collapsed sidebar hides the list card's error banner;
				// the status bar carries the message instead.
				if msg := a.errMsg(); msg != "" {
					ui.Row(c).Grow(1).MinWidth(0).Height(sz.Check+2*sz.XS).
						AlignItems(ui.Center).Gap(sz.XS).
						Padding(0, sz.Gap).Radius(sz.RadiusS).Background(tk.DelRowBg).
						Label("status error").Children(func() {
						chrome.IconEl(c, "alert-02", sz.Icon, tk.DeleText)
						ui.Text(c, msg).FontSize(sz.BodySize).TextColor(tk.DeleText).
							Grow(1).MinWidth(0).MaxLines(1)
						x := ui.ButtonBase(c.Key("status-dismiss-error")).
							Size(sz.Check, sz.Check).Shrink(0).Radius(sz.RadiusS).Center()
						x.Children(func() { chrome.IconEl(c, "cancel-01", sz.Icon, tk.Muted) })
						if x.Clicked() {
							a.dismissErr()
						}
					})
				}
			}
			// Repository and branch switchers; their popovers grow upward.
			var repoName string
			if root := a.repoRoot(); root != "" {
				repoName = filepath.Base(root)
			}
			repoItem := a.statusBarItem(c, tk, sz, "repo-item", "Switch repository",
				"folder-01", repoName, a.recentsOpen)
			if repoItem.Clicked() {
				a.recentsOpen = !a.recentsOpen
				a.recentsQuery = "" // the menu opens with an empty search
			}
			if a.recentsOpen {
				a.recentsPopover(c, repoItem)
			}
			if t != nil {
				if name := t.branchName(); name != "" {
					branchItem := a.statusBarItem(c, tk, sz, "branch-item",
						"Current branch "+name+"; switch branch", "git-branch", name, a.branchPickerOpen)
					if branchItem.Clicked() {
						a.branchPickerOpen = !a.branchPickerOpen
						a.branchQuery = ""
						a.bpSel = 0
						// A reopen resets the picker's scroll and reveal ledger.
						a.bpListSc = ui.ScrollState{}
						a.bpRevealed = -1
						if a.branchPickerOpen {
							go t.loadBranches()
							// Load branches and sync state fresh on every open.
							go t.loadSync()
						}
					}
					if a.branchPickerOpen {
						a.branchPicker(c, branchItem)
					}
				}
				// Upstream drift: only nonzero sides speak.
				if upstream, ahead, behind, ok := t.branchSync(); ok && (ahead > 0 || behind > 0) {
					ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(sz.XS).
						Label(fmt.Sprintf("%d ahead, %d behind %s", ahead, behind, upstream)).
						Children(func() {
							if ahead > 0 {
								i18n.Text(c, fmt.Sprintf("↑%d", ahead)).Font(diffFont).
									FontSize(sz.MonoSize).TextColor(tk.Muted).Shrink(0)
							}
							if behind > 0 {
								i18n.Text(c, fmt.Sprintf("↓%d", behind)).Font(diffFont).
									FontSize(sz.MonoSize).TextColor(tk.Muted).Shrink(0)
							}
						})
				}
			}
			// The active document's directory trail, in the status card's
			// own small voice. It yields before the right-hand facts do.
			if t != nil {
				a.statusCrumbs(c, t, t.activeDocPath(), tk, sz)
			}
			ui.Spacer(c).Grow(1)
			// Change badge, capped at 99+, with an honest plural.
			if t != nil {
				if count := len(files.MergeChanges(t.stagedSnapshot(), t.unstagedSnapshot())); count > 0 {
					countText := fmt.Sprintf("%d", count)
					if count > 99 {
						countText = "99+"
					}
					word := "changes"
					if count == 1 {
						word = "change"
					}
					word = i18n.T(word)
					badge := ui.Row(c).Height(sz.TabBadge).Shrink(0).Center().
						Background(tk.BadgeBg).Radius(sz.RadiusS).
						Padding(0, sz.Gap/2).Gap(sz.XS).MinWidth(sz.TabBadge)
					badge.Children(func() {
						ui.Text(c, countText).FontSize(sz.TabBadgeText).
							TextColor(tk.BadgeInk).FontWeight(600)
						ui.Text(c, word).FontSize(sz.CapsSize).
							TextColor(tk.BadgeInk).FontWeight(400)
					})
				}
			}
			// The file-history entrance and the document's size fact.
			if t != nil {
				if ft := t.activeFileTab(); ft != nil && ft.kind == fileCode && !ft.external {
					head, _, _ := t.treeHeadState()
					hist := ui.ButtonBase(c.Key("status-history")).
						// The ghost slot carries the glyph with breath and rides the band.
						Size(sz.HeadBtn, sz.StatusH).Shrink(0).Center().
						Radius(sz.RadiusM).Label(i18n.T("File history")).Disabled(head == "")
					if head == "" {
						hist.Tooltip(i18n.T("No commits yet"))
					}
					histInk := tk.Faint
					if head != "" {
						histInk = tk.Muted
						hist.Background(chrome.HoverFace(hist, hist.Hovered(), tk))
					}
					hist.Children(func() { chrome.IconEl(c, "clock-05", sz.Icon, histInk) })
					if hist.Clicked() {
						t.bindFileHistory()
						a.invalidate()
					}
					a.diagnosticsFact(c, ft.ed, tk, sz)
					a.blameToggle(c, t, tk, sz, codeBlameCan(t.readerSnapshot(head, ft.path), ft, head, ft.path))
					if doc := t.readerSnapshot(head, ft.path); doc != nil &&
						doc.Size >= 0 {
						// Media faces keep their size fact; the hex face names itself.
						views.StatusDocFact(c, doc, diffFont, tk, sz)
					}
				} else if t.viewSel == viewFiles && t.selPath != "" && t.activeFileTab() == nil {
					// The Files fallback keeps the same document-fact lane.
					head, _, _ := t.treeHeadState()
					a.blameToggle(c, t, tk, sz, readerBlameCan(t, t.readerSnapshot(head, t.selPath), head, t.selPath))
					if doc := t.readerSnapshot(head, t.selPath); doc != nil && doc.Size >= 0 {
						views.StatusDocFact(c, doc, diffFont, tk, sz)
					}
				}
			}
			// The process readout rides the far edge in the faint mono voice.
			if a.processReadoutOn() {
				if text := a.perfTextNow(); text != "" {
					ui.Text(c, text).Font(diffFont).FontSize(sz.MonoSize).
						TextColor(tk.Faint).Shrink(0).Margin(0, 0, 0, sz.XS)
				}
			}
			// The terminal toggle retired; the rail and shortcut speak the verb.
		})
	})
}

// statusBarItem is the bottom bar's item: icon, name and a chevron.
func (a *App) statusBarItem(c *ui.Context, tk theme, sz metrics, key, label, icon, name string, open bool) ui.Element {
	// The item is a full-height chip with 8px horizontal breathing.
	w := ui.ButtonBase(c.Key(key)).
		Height(sz.StatusH).Shrink(0).Center().Radius(sz.RadiusM).
		Label(label).Shrink(0)
	w.Background(chrome.HoverFace(w, w.Hovered() || open, tk))
	w.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(sz.XS).
			Padding(0, sz.Gap).Children(func() {
			chrome.IconEl(c, icon, sz.Icon, tk.Muted)
			if name != "" {
				// The name uses the chrome-label voice beside the icons;
				// regular weight — the strip is chrome, not a heading.
				ui.Text(c, name).FontSize(sz.StatusText).
					TextColor(tk.Ink).Shrink(1).MaxLines(1).MinWidth(8)
			}
			chrome.IconEl(c, "chevron-down", sz.Icon, tk.Muted)
		})
	})
	return w
}

// uniCorners returns the same radius for all four corners.
func uniCorners(r float32) [4]float32 { return [4]float32{r, r, r, r} }

// fileTabChipRect returns one file tab seat's rect inside the plate.
func fileTabChipRect(plate ui.Rect, x, w float32, sz metrics) ui.Rect {
	// The seat keeps the full band height; the face derives below it.
	return ui.Rect{
		X: x,
		Y: plate.Y + sz.HairlineW,
		W: w,
		H: sz.TabRowH,
	}
}
