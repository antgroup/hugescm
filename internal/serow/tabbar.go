package serow

import (
	"fmt"
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/views"
)

// ---- tool row, file tabs and status bar ----

// fileTabBar renders the 40px tool row with the centered search field.
func (a *App) fileTabBar(tk theme, sz metrics) {
	c := ui.Current()
	bar := c.TitleBar()
	t := a.tab()
	// Center on the traffic lights' line; hairlineW pays the plate edge.
	stripRow := chrome.StripRowHeight(sz, bar.Peek().Height)
	ui.Column().Style(s.NoShrink(true), s.Width(s.Fill)).Children(func() {
		ui.Row().Style(
			s.Dynamic(func() s.Attr {
				b := bar.Get()
				left := max(b.Left, sz.Rail)
				if b.Left > sz.Rail {
					left += sz.TitlePad
				}
				return s.Of(s.Height(chrome.StripRowHeight(sz, b.Height)), s.Padding(0, 0, 0, left))
			}),
			s.NoShrink(true), s.Width(s.Fill), s.Align(s.Center),
		).Label(i18n.T("tool strip")).
			DragWindow().
			Children(func() {
				// Back/forward step the visit stack; they stay as a pair so
				// the strip's geometry does not jump when one is disabled.
				back := ui.ButtonBase().Key("nav-back").Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn)).Style(s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS)).Label(i18n.T("Go back")).
					Disabled(t == nil || !t.nav.canMove(-1))
				back.Style(chrome.HoverFace(tk))
				back.Children(func() { chrome.IconEl("arrow-left-01", sz.Icon, tk.Muted) })
				back.OnClick(func() {
					a.navMove(-1)
				})
				forward := ui.ButtonBase().Key("nav-forward").Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn)).Style(s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS)).Label(i18n.T("Go forward")).
					Disabled(t == nil || !t.nav.canMove(1))
				forward.Style(chrome.HoverFace(tk))
				forward.Children(func() { chrome.IconEl("arrow-right-01", sz.Icon, tk.Muted) })
				forward.OnClick(func() {
					a.navMove(1)
				})
				// Search sits at the strip's center; the Command Center covers it.
				ui.Spacer().Style(s.Grow(1)).DragWindow()
				// The search field wears the input face and scales with the band.
				fieldH := max(sz.HeadBtn, stripRow-2*sz.XS)
				search := ui.ButtonBase().Key("tool-search").
					Style(s.Width(420), s.Height(fieldH), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusM),
						s.Background(tk.Sunken), s.BorderWidth(sz.HairlineW), s.BorderColor(tk.Hairline),
						s.Hover(s.Background(tk.Sunken2), s.BorderColor(tk.HairlineStrong)),
						s.When(a.commandCenter.open, s.BorderColor(tk.HairlineStrong))).
					Label(i18n.T("Search files")).DragWindow()
				search.Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Gap(sz.XS), s.Padding(0, sz.Gap)).Children(func() {
						chrome.IconEl("search-01", sz.Icon, tk.Muted)
						i18n.Text("Search…").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
					})
				})
				search.OnClick(func() {
					a.ccToggle()
				})
				// The float's panels place by this box next frame (a remade
				// element has no laid-out box yet as they build).
				search.DrawOver(func(_ *ui.Painter, r ui.Rect) { a.anchor.search = r })
				ui.Spacer().Style(s.Grow(1)).DragWindow()
				// Balance the back/forward pair so the search field keeps
				// the window's centre line.
				ui.Box().Style(s.Width(2*sz.HeadBtn), s.NoShrink(true)).DragWindow()
				ui.Box().Style(s.Dynamic(func() s.Attr {
					b := bar.Get()
					left := max(b.Left, sz.Rail)
					if b.Left > sz.Rail {
						left += sz.TitlePad
					}
					return s.Width(left)
				}), s.NoShrink(true)).DragWindow()
			})
		// No painted bottom hairline; layout budgets keep the reservation.
	})
}

// mainFileTabRow renders the open-file set as full-height, shrink-to-fit
// tab faces that scroll once they outgrow the row. The seat anatomy lives
// in internal/serow/views; the app measures each chip's label. A markdown
// source (or its preview) keeps a trailing Preview toggle on the row.
func (a *App) mainFileTabRow(t *workspaceTab, tk theme, sz metrics) {
	tabs := make([]views.Tab, 0, len(t.openFiles))
	for i := range t.openFiles {
		ft := &t.openFiles[i]
		label := t.fileTabLabel(ft)
		chipW, fitted := fileTabChip(chrome.TextMeasurer{}, label, sz)
		tabs = append(tabs, views.Tab{
			Ident: fileTabIdent(ft), Label: label, Fitted: fitted,
			W: chipW, Dirty: ft.dirty(),
		})
	}
	var trailing func()
	if ft := t.activeFileTab(); ft != nil &&
		(ft.kind == fileCode || ft.kind == filePreview) && files.MarkdownQualifier(ft.path) {
		trailing = func() { a.markdownPreviewToggle(t, tk, sz) }
	}
	views.TabStrip(views.TabStripParams{
		Tabs: tabs, Active: t.activeFile,
		Revealed: &t.stripRevealed, Scroll: &t.stripSc,
		Trailing: trailing,
	}, views.TabStripHost{
		Activate: func(i int) { a.activateFileTab(t, i) },
		Close:    func(i int) { a.requestCloseFileTab(t, i) },
		Menu: func(i int, m *ui.Menu) {
			if i < 0 || i >= len(t.openFiles) {
				return
			}
			ft := &t.openFiles[i]
			if abs := a.fileTabAbsPath(t, ft); abs != "" {
				m.Item(i18n.T("Open in new window")).OnClick(func() {
					a.openFileInNewWindow(abs)
				})
				m.Separator()
			}
			m.Item(i18n.T("Close tab")).OnClick(func() {
				a.requestCloseFileTab(t, i)
			})
		},
	}, tk, sz)
}

// markdownPreviewToggle is the tab row's trailing verb for a markdown
// file: the rendered preview is the user's choice, never opened with the
// source. Checked means the sibling tab stands.
func (a *App) markdownPreviewToggle(t *workspaceTab, tk theme, sz metrics) {
	ft := t.activeFileTab()
	if ft == nil || !files.MarkdownQualifier(ft.path) {
		return
	}
	path := ft.path
	open := t.markdownPreviewOpen(path)
	tip := markdownPreviewVerb(open)
	b := ui.ButtonBase().Key("md-preview").
		Style(s.Height(sz.TabChipH), s.NoShrink(true), s.Radius(sz.RadiusS), s.Padding(0, sz.Gap, 0, sz.Gap)).
		Role(ui.RoleToggleButton).Checked(open).Label(tip)
	b.Style(chrome.RowFace(tk, open))
	b.Tooltip(tip)
	b.Children(func() {
		ink, weight := tk.Muted, 400
		if open {
			ink, weight = tk.AccentText, 600
		}
		ui.Row().Style(s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
			chrome.IconEl("book-02", sz.Icon, ink)
			i18n.Text("Preview").Style(s.FontSize(sz.BodySize), s.FontWeight(weight), s.TextColor(ink), s.NoShrink(true), s.MaxLines(1))
		})
	})
	b.OnClick(func() {
		a.toggleMarkdownPreview(t, path)
	})
}

// statusBar renders the 30px bottom card: repository and branch
// switchers, upstream drift, change badge and terminal toggle.
func (a *App) statusBar(tk theme, sz metrics) {
	t := a.tab()
	// The status bar is a card with breathing off the window rims.
	ui.Column().Style(s.NoShrink(true), s.Width(s.Fill), s.Padding(0, sz.Pad, sz.Pad, sz.Pad)).Children(func() {
		ui.Row().Style(s.Height(sz.StatusH), s.NoShrink(true), s.Width(s.Fill), s.Align(s.Center), s.Background(tk.Surface), s.BorderWidth(sz.HairlineW), s.BorderColor(tk.BlockEdge), s.Radius(sz.StatusRadius), s.Padding(0, sz.SectionPad), s.Gap(sz.Gap)).Label("status card").
			Children(func() {
				// The collapsed sidebar can be expanded from the status bar.
				if a.sidebarCollapsed {
					ex := ui.ButtonBase().Key("sidebar-expand").Style(s.Width(sz.StatusH), s.Height(sz.StatusH)).Style(s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS)).
						Label("Expand sidebar")
					ex.Style(chrome.HoverFace(tk))
					ex.Children(func() { chrome.IconEl("chevron-right", sz.Icon, tk.Muted) })
					ex.OnClick(func() {
						a.sidebarCollapsed = false
						a.invalidate()
					})
					// A collapsed sidebar hides the list card's error banner;
					// the status bar carries the message instead.
					if msg := a.errMsg(); msg != "" {
						ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Height(sz.Check+2*sz.XS), s.Align(s.Center), s.Gap(sz.XS), s.Padding(0, sz.Gap), s.Radius(sz.RadiusS), s.Background(tk.DelRowBg)).
							Label("status error").Children(func() {
							chrome.IconEl("alert-02", sz.Icon, tk.DeleText)
							ui.Text(msg).Style(s.FontSize(sz.BodySize), s.TextColor(tk.DeleText), s.Grow(1), s.MinWidth(0), s.MaxLines(1)).Role(ui.RoleAlert)
							x := ui.ButtonBase().Key("status-dismiss-error").Label(i18n.T("Dismiss error")).Style(s.Width(sz.Check), s.Height(sz.Check)).Style(s.NoShrink(true), s.Radius(sz.RadiusS), s.Align(s.Center), s.Justify(s.Center))
							x.Children(func() { chrome.IconEl("cancel-01", sz.Icon, tk.Muted) })
							x.OnClick(func() {
								a.dismissErr()
							})
						})
					}
				}
				// Repository and branch switchers; their popovers grow upward.
				var repoName string
				if root := a.repoRoot(); root != "" {
					repoName = filepath.Base(root)
				}
				repoItem := a.statusBarItem(tk, sz, statusItem{
					key: "repo-item", label: "Switch repository",
					icon: "folder-01", name: repoName, open: a.recents.open.Peek(),
				})
				repoItem.OnClick(func() {
					open := !a.recents.open.Peek()
					a.recents.open.Set(open)
					a.recents.query.Set("") // the menu opens with an empty search
					a.invalidate()
				})
				repoItem.DrawOver(func(_ *ui.Painter, r ui.Rect) { a.anchor.repo = r })
				if a.recents.open.Peek() {
					a.recentsPopover(a.anchor.repo)
				}
				if t != nil {
					if name := t.branchName(); name != "" {
						branchItem := a.statusBarItem(tk, sz, statusItem{
							key: "branch-item", label: "Current branch " + name + "; switch branch",
							icon: "git-branch", name: name, open: a.branchPicker.open.Peek(),
						})
						branchItem.OnClick(func() {
							open := !a.branchPicker.open.Peek()
							a.branchPicker.open.Set(open)
							a.branchPicker.query.Set("")
							a.branchPicker.sel.Set(0)
							a.branchPicker.mode = ""
							a.branchPicker.renameFrom = ""
							a.branchPicker.compareFor, a.branchPicker.compareLabel = "", ""
							a.branchPicker.placeholder.Set("Switch or type to create a branch…")
							// A reopen resets the picker's scroll and reveal ledger.
							a.branchPicker.listScroll = *ui.NewScrollState()
							a.branchPicker.revealed.Set(-1)
							if open {
								go t.loadBranches()
								// Load branches, refs and sync state fresh on every open.
								go t.loadSync()
								go t.loadRefs()
							}
							a.invalidate()
						})
						branchItem.DrawOver(func(_ *ui.Painter, r ui.Rect) { a.anchor.branch = r })
					}
					// The sync chip: upstream drift plus fetch/pull/push,
					// and the busy face while one runs. The signal binding
					// keeps a landing in place.
					a.syncChip(t, tk, sz)
				}
				// The active document's directory trail, in the status card's
				// own small voice. It yields before the right-hand facts do.
				if t != nil {
					a.statusCrumbs(t, t.activeDocPath(), tk, sz)
				}
				ui.Spacer().Style(s.Grow(1))
				// Change badge, capped at 99+, with an honest plural. The
				// count follows the status signal, so a refresh moves it in
				// place.
				if t != nil {
					ui.Dynamic(func() {
						rows := t.statusRowsOut.Get()
						if len(rows) == 0 && t.statusLoadedNow() {
							rows = files.MergeChanges(t.stagedSnapshot(), t.unstagedSnapshot())
						}
						count := len(rows)
						if count == 0 {
							return
						}
						countText := fmt.Sprintf("%d", count)
						if count > 99 {
							countText = "99+"
						}
						word := "changes"
						if count == 1 {
							word = "change"
						}
						word = i18n.T(word)
						badge := ui.Row().Style(s.Height(sz.TabBadge), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Background(tk.BadgeBg), s.Radius(sz.RadiusS), s.Padding(0, sz.Gap/2), s.Gap(sz.XS), s.MinWidth(sz.TabBadge))
						badge.Children(func() {
							ui.Text(countText).Style(s.FontSize(sz.TabBadgeText), s.TextColor(tk.BadgeInk), s.FontWeight(600))
							ui.Text(word).Style(s.FontSize(sz.CapsSize), s.TextColor(tk.BadgeInk), s.FontWeight(400))
						})
					})
				}
				// The file-history entrance and the document's size fact;
				// they follow a doc landing through paneVer.
				if t != nil {
					ui.DynamicOn(t.paneVer.Get, func(int) { a.statusDocFacts(t, tk, sz) })
				}
				// The process readout rides the far edge in the faint mono voice,
				// through its own signal: a new sample repaints the text
				// alone instead of remaking the page.
				if perf := a.perfOut; perf != nil {
					ui.Show(func() bool { return a.processReadoutOn() && perf.Get() != "" }, func() {
						ui.Text(func() string { return perf.Get() }).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Faint), s.NoShrink(true), s.Margin(0, 0, 0, sz.XS))
					})
				}
				// The terminal toggle retired; the rail and shortcut speak the verb.
			})
	})
}

// statusDocFacts paints the file-history entrance, diagnostics and the
// document's size lane; paneVer reruns it in place on a doc landing.
func (a *App) statusDocFacts(t *workspaceTab, tk theme, sz metrics) {
	if ft := t.activeFileTab(); ft != nil && ft.kind == fileCode && !ft.external {
		head, _, _ := t.treeHeadState()
		// The ghost slot carries the glyph with breath and rides the band.
		hist := ui.ButtonBase().Key("status-history").
			Style(s.Width(sz.HeadBtn), s.Height(sz.StatusH), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusM)).
			Label(i18n.T("File history")).Disabled(head == "")
		if head == "" {
			hist.Tooltip(i18n.T("No commits yet"))
		}
		histInk := tk.Faint
		if head != "" {
			histInk = tk.Muted
			hist.Style(chrome.HoverFace(tk))
		}
		hist.Children(func() { chrome.IconEl("clock-05", sz.Icon, histInk) })
		hist.OnClick(func() {
			t.bindFileHistory()
			a.invalidate()
		})
		a.diagnosticsFact(tk, sz)
		a.blameToggle(t, tk, sz, codeBlameCan(t.readerSnapshot(head, ft.path), ft, head, ft.path))
		if doc := t.readerSnapshot(head, ft.path); doc != nil &&
			doc.Size >= 0 {
			// Media faces keep their size fact; the hex face names itself.
			views.StatusDocFact(doc, diffFont, tk, sz)
		}
		return
	}
	if t.viewSel == viewFiles && t.selPath != "" && t.activeFileTab() == nil {
		// The Files fallback keeps the same document-fact lane.
		head, _, _ := t.treeHeadState()
		a.blameToggle(t, tk, sz, readerBlameCan(t, t.readerSnapshot(head, t.selPath), head, t.selPath))
		if doc := t.readerSnapshot(head, t.selPath); doc != nil && doc.Size >= 0 {
			views.StatusDocFact(doc, diffFont, tk, sz)
		}
		return
	}
	// A face that cannot carry an annotation still offers the way back off
	// when blame is on (preview, diff, external or unopened file).
	if t.blameOnNow() {
		a.blameToggle(t, tk, sz, false)
	}
}

// statusItem is one bottom-bar chip: its key, accessible label, icon,
// name and whether its popover is open.
type statusItem struct {
	key, label, icon, name string
	open                   bool
}

// statusBarItem is the bottom bar's item: icon, name and a chevron.
func (a *App) statusBarItem(tk theme, sz metrics, it statusItem) ui.Element {
	// The item is a full-height chip with 8px horizontal breathing.
	w := ui.ButtonBase().Key(it.key).
		Style(s.Height(sz.StatusH), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusM)).Label(it.label)
	w.Style(chrome.HoverFaceOn(tk, it.open))
	w.Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(sz.XS), s.Padding(0, sz.Gap)).Children(func() {
			chrome.IconEl(it.icon, sz.Icon, tk.Muted)
			if it.name != "" {
				// The name uses the chrome-label voice beside the icons;
				// regular weight — the strip is chrome, not a heading.
				ui.Text(it.name).Style(s.FontSize(sz.StatusText), s.TextColor(tk.Ink), s.Shrink(1), s.MaxLines(1), s.MinWidth(8))
			}
			chrome.IconEl("chevron-down", sz.Icon, tk.Muted)
		})
	})
	return w
}

// syncChip is the status bar's fetch/pull/push entry and its busy face.
// The upstream drift keeps its arrow vocabulary; the menu carries the
// verbs, so the chip exists even when the branch is up to date.
func (a *App) syncChip(t *workspaceTab, tk theme, sz metrics) {
	ui.Dynamic(func() {
		op := ""
		if t.remoteOut != nil {
			op = t.remoteOut.Get()
		}
		if op != "" {
			verb := remoteVerbLabel(op)
			ui.Row().Style(s.Height(sz.StatusH), s.NoShrink(true), s.Align(s.Center), s.Gap(sz.XS), s.Padding(0, sz.Gap)).
				Label(verb + " in progress; cancel").
				Children(func() {
					ui.Spinner().Label(verb)
					i18n.Text(verb+"…").Style(s.FontSize(sz.StatusText), s.TextColor(tk.Muted), s.NoShrink(true))
					cancel := ui.ButtonBase().Key("sync-cancel").
						Style(s.Width(sz.HeadBtn), s.Height(sz.StatusH), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusM)).
						Label(i18n.T("Cancel") + " " + verb)
					cancel.Style(chrome.HoverFace(tk))
					cancel.Children(func() { chrome.IconEl("cancel-01", sz.Icon, tk.Muted) })
					cancel.OnClick(func() { t.cancelRemote() })
				})
			return
		}
		st := t.syncOut.Get()
		name := st.Name
		if name == "" {
			name = i18n.T("Sync")
		}
		label := name + "; fetch, pull or push"
		if st.Configured() {
			label = fmt.Sprintf("%s, %d ahead, %d behind; fetch, pull or push", name, st.Ahead, st.Behind)
		}
		btn := ui.ButtonBase().Key("sync-item").
			Style(s.Height(sz.StatusH), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusM)).
			Label(label)
		btn.Style(chrome.HoverFace(tk))
		btn.Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(sz.XS), s.Padding(0, sz.Gap)).Children(func() {
				chrome.IconEl("arrow-up-down", sz.Icon, tk.Muted)
				ui.Text(name).Style(s.FontSize(sz.StatusText), s.TextColor(tk.Ink), s.Shrink(1), s.MaxLines(1), s.MinWidth(8))
				if st.Ahead > 0 {
					i18n.Text(fmt.Sprintf("↑%d", st.Ahead)).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Muted), s.NoShrink(true))
				}
				if st.Behind > 0 {
					i18n.Text(fmt.Sprintf("↓%d", st.Behind)).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Muted), s.NoShrink(true))
				}
				chrome.IconEl("chevron-down", sz.Icon, tk.Muted)
			})
		})
		btn.PopoverMenuButton(func(m *ui.Menu) {
			m.Item(i18n.T("Fetch")).OnClick(func() { t.fetchRemote() })
			pull := m.Item(i18n.T("Pull")).OnClick(func() { t.pullRemote() })
			sync := m.Item(i18n.T("Sync")).OnClick(func() { t.syncRemote() })
			if !st.Configured() {
				pull.Disabled(true).Subtitle(i18n.T("No upstream branch"))
				sync.Disabled(true).Subtitle(i18n.T("No upstream branch"))
			}
			pushLabel := "Push"
			if !st.Configured() {
				pushLabel = "Publish Branch"
			}
			m.Item(i18n.T(pushLabel)).OnClick(func() { t.pushRemote() })
			if b := t.remoteBackend(); b != nil {
				if b.CanPushTags() {
					m.Item(i18n.T("Push tags")).OnClick(func() { t.pushTagsRemote() })
				}
				if b.CanRemoteManage() {
					m.Separator()
					m.Item(i18n.T("Manage remotes…")).OnClick(func() { a.openRemotes() })
				}
			}
		})
	})
}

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
