package crane

import (
	"path/filepath"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/term"
)

// ---- terminal panel and welcome surface ----

// toggleTermPanel cycles closed, open, zoomed and collapsed.
func (a *App) toggleTermPanel() {
	switch {
	case !a.termOpen:
		// closed to open; midH restores itself.
		a.termOpen, a.termCollapsed, a.termZoom = true, false, false
	case a.termCollapsed:
		// collapsed to open: unfold into the split.
		a.termCollapsed = false
	case !a.termZoom:
		// open → zoomed.
		a.termZoom = true
	default:
		// zoomed to collapsed: the cycle's last rung; focus returns to the
		// composer.
		a.termZoom = false
		a.termCollapsed = true
		a.focusComposer = true
	}
	if a.termZoom {
		// Zoom hides the tool row the Command Center anchors to.
		a.ccReset()
	}
	a.invalidate()
}

// collapseTermPanel folds the drawn panel into its thin bar.
func (a *App) collapseTermPanel() {
	if !a.termOpen {
		return
	}
	a.termCollapsed, a.termZoom = true, false
	a.focusComposer = true
	if tv := a.termView; tv != nil {
		tv.CloseSearch()
	}
	a.invalidate()
}

// expandTermPanel unfolds the thin bar back into the open split.
func (a *App) expandTermPanel() {
	a.termCollapsed = false
	a.invalidate()
}

// toggleTermZoom flips the zoom; a collapsed bar opens straight into it.
func (a *App) toggleTermZoom() {
	if !a.termOpen {
		return
	}
	if a.termCollapsed {
		a.termCollapsed = false
	}
	a.termZoom = !a.termZoom
	if a.termZoom {
		// Zoom hides the tool row the Command Center anchors to; dropping
		// the overlay keeps it from surfacing on the way back.
		a.ccReset()
	}
	a.invalidate()
}

// diffPlaceholder is the welcome surface; views ride their own panes.
func (a *App) diffPlaceholder(c *ui.Context) {
	a.welcomeMain(c)
}

// welcomeMain is the zero-tab state: wordmark, open button and recents.
func (a *App) welcomeMain(c *ui.Context) {
	tk := tokens(c.Theme().Dark)
	sz := sizes()
	a.workPane(c, tk, sz, "welcome pane", func() {
		ui.Row(c).Grow(1).MinWidth(0).MinHeight(0).Justify(ui.Center).
			Padding(sz.Gap).Children(func() {
			// One flowing column; spacers park the cluster in the upper third.
			ui.Column(c).Width(320).Shrink(0).MinHeight(0).
				AlignItems(ui.Center).Children(func() {
				ui.Spacer(c).Grow(1)
				i18n.Text(c, "Crane").FontSize(sz.WordmarkSize).FontWeight(600).TextColor(tk.Ink)
				ui.Spacer(c).Height(sz.Mid).Shrink(0)
				open := ui.ButtonBase(c.Key("welcome-open")).
					Radius(sz.RadiusS).Background(tk.AccentBg).
					BorderWidth(sz.HairlineW).BorderColor(tk.AccentBorder).
					Padding(sz.Gap, sz.Pad).Label(i18n.T("Open repository"))
				open.Children(func() {
					i18n.Text(c, "Open repository…").FontSize(sz.BodySize).
						TextColor(tk.OnAccent)
				})
				if open.Clicked() {
					a.chooseRepoDialog()
				}
				// The recents list opens on a small-caps section head.
				recents := a.recentsSnapshot()
				if shown := min(len(recents), recentsVisible); shown > 0 {
					ui.Spacer(c).Height(sz.Mid).Shrink(0)
					ui.Row(c).FillWidth().Padding(0, sz.Gap).Children(func() {
						i18n.Text(c, "RECENT REPOSITORIES").FontSize(sz.CapsSize).
							FontWeight(600).LetterSpacing(0.10 * sz.CapsSize).
							TextColor(tk.Muted).Shrink(0)
					})
					ui.Spacer(c).Height(sz.XS).Shrink(0)
				}
				for i, root := range recents {
					if i >= recentsVisible {
						break
					}
					rootPath := root
					// The recent row stays flat with only the hover wash.
					row := ui.ButtonBase(c.Key("welcome-recent-" + rootPath)).
						FillWidth().Shrink(0).Radius(sz.RadiusS).
						Background(ui.Transparent)
					row.Background(chrome.RowFace(row, false, tk))
					row.Children(func() {
						// Name over path in one column, hung off the pane's content line.
						ui.Column(c).FillWidth().AlignItems(ui.Start).
							Padding(sz.Gap, 0, sz.Gap/2, sz.Gap).Children(func() {
							ui.Text(c, filepath.Base(rootPath)).FontSize(sz.BodySize).
								TextColor(tk.Ink)
							ui.Text(c, rootPath).Font(diffFont).FontSize(sz.MonoSize).
								TextColor(tk.Muted).Shrink(0).MaxLines(1)
						})
					})
					if row.Clicked() {
						a.requestOpenTab(rootPath)
					}
				}
				ui.Spacer(c).Grow(2)
			})
		})
	})
}

// terminalPanel is the bottom panel: a head over the live canvas.
// inBand seats it in the middle band's right column.
func (a *App) terminalPanel(c *ui.Context, tk theme, sz metrics, inBand bool) {
	// Pin the theme bit; an explicit theme still wins.
	a.mu.Lock()
	a.dark = c.Theme().Dark
	a.mu.Unlock()
	// The collapsed face is the thin bar: head, exit note and expand chevron.
	if a.termCollapsed && !a.termZoom {
		// The thin bar is the same block card with its body folded away; its rims
		// mirror the card seat's.
		barMargins := [4]float32{sz.ChromeEdge, 0, 0, 0}
		if inBand {
			barMargins = [4]float32{sz.ChromeEdge, sz.WindowRim, sz.WindowRim, a.paneLeftRim(sz)}
		}
		// No FillWidth: a percent child would lay past its end margin.
		chrome.BlockShell(c, tk, sz, "Terminal bar").Shrink(0).MinHeight(0).
			Margin(barMargins[0], barMargins[1], barMargins[2], barMargins[3]).Children(func() {
			// The head's gap matches the drawn head's own seat.
			ui.Row(c).Shrink(0).FillWidth().AlignItems(ui.Center).
				Height(sz.TermHeadH).
				Padding(0, sz.SectionPad).Gap(sz.XS).Children(func() {
				// The head leads with the terminal icon and the foreground
				// persona, the same identity the merged head carries.
				if tv := a.termView; tv != nil {
					a.termIdentityRow(c, tk, sz, tv, tk.Muted)
					if tv.Exited.Load() {
						i18n.Text(c, "EXITED").FontSize(sz.CapsSize).
							LetterSpacing(sz.LetterSpace).TextColor(tk.Deletion).Shrink(0)
					} else if exit := tv.ExitMark(); exit > 0 {
						i18n.Textf(c, "exit %d", exit).FontSize(sz.CapsSize).
							TextColor(tk.Deletion).Shrink(0)
					}
				} else {
					per := a.panePersona(nil)
					chrome.PersonaEl(c, per.icon, sz.Icon, personaInk(per, tk.Muted))
					if root := a.repoRoot(); root != "" {
						ui.Text(c, filepath.Base(root)).Label(i18n.T("Terminal dir")).FontSize(sz.BodySize).
							TextColor(tk.Muted).Shrink(0)
					}
				}
				// The collapsed bar carries only the label and its expand chevron.
				ui.Spacer(c).Grow(1)
				ex := ui.ButtonBase(c.Key("term-expand")).
					Size(sz.HeadBtn, sz.HeadBtn).Shrink(0).Center().
					Radius(sz.RadiusS).Label(i18n.T("Expand panel"))
				ex.Background(chrome.HoverFace(ex, ex.Hovered(), tk))
				ex.Children(func() { chrome.IconEl(c, "chevron-up", sz.Icon, tk.Muted) })
				if ex.Clicked() {
					a.expandTermPanel()
				}
			})
			ui.Box(c).Height(sz.HairlineW).Shrink(0).FillWidth().Background(tk.Hairline)
		})
		return
	}
	a.ensureTermTree()
	// A click last frame may have moved the keyboard to another pane; the
	// head names the pane the user is in now.
	a.syncTermFocus(c)
	tv := a.termView
	if tv == nil {
		return
	}
	exited := tv.Exited.Load()
	exit := tv.ExitMark()
	// The open panel is a block card; the split gap owns its top seam.
	if a.termZoom {
		// The zoomed panel is full-bleed, not a card; the panes paint their
		// own paper to every edge. The gutter between papers is chrome — the
		// same floor the title band breathes on — never the code paper.
		col := ui.Column(c).Fill().MinHeight(0).Background(tk.Floor)
		// The terminal-only window's lone shell is one paper under the session
		// strip, not a full-bleed sheet: it keeps the window's breathing pad
		// and the split's rounded paper. The workbench's zoom stays flush in
		// its band.
		formLone := a.surface == surfaceTerminal && len(termLeaves(a.termRoot)) <= 1
		if formLone {
			// The session strip's band already leaves TabBandSlack of air
			// between the tab track and its lower edge. The paper borrows
			// that air and pays only the remainder, so its top breathing
			// equals the bottom pad instead of doubling it.
			topPad := max(0, sz.Pad-chrome.TabBandSlack(sz, c.TitleBar().Height))
			col.Padding(topPad, sz.Pad, sz.Pad, sz.Pad)
		}
		col.Children(func() {
			if formLone {
				ui.Column(c).Fill().MinWidth(0).MinHeight(0).
					Background(tv.Theme.BG).Radius(sz.SheetRadius).Clip().
					Children(func() { a.terminalBody(c, tk, sz, tv, exited, exit) })
				return
			}
			a.terminalBody(c, tk, sz, tv, exited, exit)
		})
		return
	}
	cardMargins := [4]float32{sz.ChromeEdge, 0, 0, 0}
	if inBand {
		// In the band the card lays window rims and paneLeftRim's ledger.
		cardMargins = [4]float32{0, sz.WindowRim, sz.WindowRim, a.paneLeftRim(sz)}
	}
	// Grow, not Fill: a percent child would lay past its end margin.
	card := chrome.BlockShell(c, tk, sz, "Terminal card").Grow(1).MinWidth(0).MinHeight(0).
		Margin(cardMargins[0], cardMargins[1], cardMargins[2], cardMargins[3])
	// A 22x2 grip at the card's top center hints where to drag. It paints
	// over the children: the live head's paper would cover a plain Draw.
	card.DrawOver(func(p *ui.Painter, r ui.Rect) {
		p.Fill(ui.Rect{
			X: r.X + (r.W-sz.TermGripW)/2,
			Y: r.Y + sz.TermGripY,
			W: sz.TermGripW, H: sz.TermGripH,
		}, tk.HairlineStrong, sz.HairlineW)
	})
	card.Children(func() {
		a.terminalBody(c, tk, sz, tv, exited, exit)
	})
}

// terminalHeadDir names the head's directory: the repository, else the
// terminal form's launch directory.
func (a *App) terminalHeadDir() string {
	if root := a.repoRoot(); root != "" {
		return filepath.Base(root)
	}
	if a.surface == surfaceTerminal {
		return surfaceBase(a.surfaceDir)
	}
	return ""
}

// terminalBody is the panel's shared content: head, hairline, search and
// vt face.
func (a *App) terminalBody(c *ui.Context, tk theme, sz metrics, tv *term.View, exited bool, exit int) {
	// The body scope keeps its own indent.
	{
		bar := c.TitleBar()
		leaves := termLeaves(a.termRoot)
		// The terminal form's split is the whole surface: the session strip
		// above names the tab, and every pane head carries its own verbs. A
		// full-width panel head here would only duplicate the tab and strand
		// the search button at the window edge.
		formSplit := a.surface == surfaceTerminal && len(leaves) > 1
		// Every default-panel head is 22px: the lone shell's merged head
		// and the split's slim panel toolbar. A split adds its pane papers
		// (and their own 22px heads) below; only the zoom takes the
		// title-bar band.
		mergedHead := len(leaves) == 1 && (!a.termZoom || a.surface == surfaceTerminal)
		padL, padR, headH := sz.SectionPad, sz.SectionPad, sz.HeadBtn
		if a.termZoom {
			// The terminal form's session strip owns the title band, so its
			// shell head is an ordinary panel head below it.
			if a.surface == surfaceTerminal {
				padL, padR, headH = sz.SectionPad, sz.SectionPad, sz.HeadBtn
			} else {
				// In zoom the head is the top bar; clear the traffic lights.
				padL = tabContentX(bar.Left, sz.Rail) + sz.Pad
				padR = max(sz.Pad, bar.Right)
				// Share the window controls' band when the host reports one.
				headH = sz.TabBlock + 2*sz.Small
				if bar.Height > 0 {
					headH = bar.Height
				}
			}
		}
		var head ui.Element
		if !formSplit {
			head = ui.Row(c).Shrink(0).FillWidth().AlignItems(ui.Center).
				Height(headH).
				Padding(0, padR, 0, padL).Gap(sz.XS)
			if a.termZoom {
				head.DragWindow()
			}
			// The head is the panel's chrome. The lone shell — the merged
			// small head or the zoomed Rex header — merges with the canvas
			// into one paper; a split's papers sit below on the card face.
			if !exited && len(leaves) == 1 {
				head.Background(tv.Theme.BG)
			}
			// The label leads and the ghost actions close the row.
			head.Children(func() {
				// The head leads with the icon and its identity: the merged lone
				// head names its foreground persona and cwd; a split or the zoom
				// names the repository (their pane heads carry the shell).
				if mergedHead {
					a.termIdentityRow(c, tk, sz, tv, tk.Muted)
				} else {
					per := a.panePersona(tv)
					chrome.PersonaEl(c, per.icon, sz.Icon, personaInk(per, tk.Muted))
					if dir := a.terminalHeadDir(); dir != "" {
						ui.Text(c, dir).Label(i18n.T("Terminal dir")).FontSize(sz.BodySize).
							FontWeight(500).TextColor(tk.Muted).Shrink(0)
					}
				}
				// The lone shell's state rides the label in the deletion voice; a
				// split's pane heads each carry their own.
				if len(leaves) == 1 {
					if exited {
						i18n.Text(c, "EXITED").FontSize(sz.CapsSize).
							LetterSpacing(sz.LetterSpace).TextColor(tk.Deletion).Shrink(0)
					} else if exit > 0 {
						// The latest nonzero command exit, in the deletion voice.
						i18n.Text(c, i18n.Sprintf("exit %d", exit)).FontSize(sz.CapsSize).
							TextColor(tk.Deletion).Shrink(0)
					}
				}
				ui.Spacer(c).Grow(1)
				// The split verbs ride each pane's own head; the lone shell
				// has no pane head, so they sit here in either mode.
				if len(leaves) == 1 {
					a.termHeadSplitButtons(c, tk, sz, exited)
				}
				// The actions are ghost glyphs; the head carries no settings gear.
				// A split's search lives in each pane head beside its split verbs.
				if !exited && len(leaves) == 1 {
					sb := ui.ButtonBase(c.Key("term-search")).
						Size(sz.HeadBtn, sz.HeadBtn).Shrink(0).Center().
						Radius(sz.RadiusS).Role(ui.RoleToggleButton).
						Label("Search terminal bar") // scoped: the panel's own bar, not the list column's
					sb.Background(chrome.HoverFace(sb, sb.Hovered(), tk))
					sb.Children(func() { chrome.IconEl(c, "search-01", sz.Icon, tk.Muted) })
					if sb.Clicked() {
						if tv.SearchOpenNow() {
							tv.CloseSearch()
						} else {
							tv.OpenSearch()
						}
					}
				}
				// A dead shell's one restart lives in its body note; the head
				// keeps only the panel verbs (zoom, close).
				// The zoom label names its result; the rail owns the fold cycle.
				// The terminal form has nowhere to zoom to, so it hides the verb.
				if a.surface != surfaceTerminal {
					name := "Maximize panel"
					if a.termZoom {
						name = "Restore panel"
					}
					zoom := ui.ButtonBase(c.Key("term-zoom")).
						Size(sz.HeadBtn, sz.HeadBtn).Shrink(0).Center().
						Radius(sz.RadiusS).Role(ui.RoleToggleButton).
						Label(name).Checked(a.termZoom)
					zoom.Background(chrome.HoverFace(zoom, zoom.Hovered(), tk))
					zoom.Children(func() { chrome.IconEl(c, "arrow-expand-diagonal-01", sz.Icon, tk.Muted) })
					if zoom.Clicked() {
						a.toggleTermZoom()
					}
				}
				// The terminal form has no tabs, so it carries no close control; the
				// window chrome owns closing it.
				if a.surface != surfaceTerminal {
					close_ := ui.ButtonBase(c.Key("panel-close")).
						Size(sz.HeadBtn, sz.HeadBtn).Shrink(0).Radius(sz.RadiusS).Center().
						Label("Close terminal panel")
					close_.Background(chrome.HoverFace(close_, close_.Hovered(), tk))
					close_.Children(func() {
						chrome.IconEl(c, "cancel-01", sz.Icon, tk.Muted)
					})
					if close_.Clicked() {
						// Closing also resets zoom and fold; reopen returns as the split.
						a.termOpen = false
						a.termZoom = false
						a.termCollapsed = false
						a.focusComposer = true
						a.invalidate()
					}
				}
			})
			// The alive head and the canvas are one paper; the dead shell keeps
			// the structural line above its note.
			if exited {
				ui.Box(c).Height(sz.HairlineW).Shrink(0).FillWidth().Background(tk.Hairline)
			}
		}
		// The pane tree owns the paper and the dead-shell notes; the frame
		// notices which canvas took the keyboard after building it. A split
		// floats its papers on the card face with one gap all around; the
		// lone shell's canvas runs flush under the merged head.
		pad := float32(0)
		if len(termLeaves(a.termRoot)) > 1 {
			pad = sz.Gap
		}
		ui.Row(c).Grow(1).MinHeight(0).FillWidth().Padding(pad).Children(func() {
			a.termPaneFaces(c, a.termRoot, tk, sz)
		})
		// The find bar floats over the lone shell's canvas corner; a split
		// renders each pane's bar inside its own paper. It takes no layout
		// row, so opening or closing it leaves the pty grid alone.
		if len(leaves) == 1 && tv.SearchOpenNow() {
			a.termSearchFloat(c, tk, sz, tv, head, headH)
		}
		a.syncTermFocus(c)
	}
}

// termSearchOwnsKeys reports whether Cmd+Shift+F belongs to a terminal:
// either a pane holds the keyboard, or its find bar is up (the bar's
// input holds the keyboard then, but the context is still the terminal).
func (a *App) termSearchOwnsKeys(c *ui.Context) bool {
	if !a.termOpen || a.termCollapsed || a.termView == nil {
		return false
	}
	return a.termPaneHasKeys(c) || a.termView.SearchOpenNow()
}

// toggleTermSearch raises or lowers the focused pane's find bar.
func (a *App) toggleTermSearch() {
	tv := a.termView
	if tv == nil {
		return
	}
	if tv.SearchOpenNow() {
		tv.CloseSearch()
	} else {
		tv.OpenSearch()
	}
}

// termSearchFloat is the terminal's find bar: a non-modal float in the
// card's top-right corner, under the head's actions. It takes no layout
// room, so the terminal grid keeps its rows while the bar is up.
func (a *App) termSearchFloat(c *ui.Context, tk theme, sz metrics, tv *term.View, head ui.Element, headH float32) {
	w := float32(360)
	if hw := head.Bounds().W; hw > 0 {
		w = min(w, hw-2*sz.Mid)
	}
	if w < 240 {
		w = 240
	}
	chrome.FloatShell(c, tk, sz, "Terminal search").Width(w).Padding(sz.Small).
		Attach(ui.AnchorTopRight, ui.AnchorTopRight).
		Right(2 * sz.Mid).Top(headH + sz.XS).
		Children(func() {
			ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(sz.XS).Children(func() {
				// The field uses the shared input face.
				var in ui.Element
				chrome.InputFace(c, func() bool { return in.Focused() }, tk, sz).
					Height(sz.InputH).Grow(1).MinWidth(0).
					Children(func() {
						in = ui.TextInput(c, tv.SearchEditPointer()).
							Label("Terminal search text").Placeholder(i18n.T("Search")).Fill().
							Radius(sz.RadiusS).Background(tk.Sunken).BorderWidth(0)
					})
				// Keys arrive through the focused input, so the bar's verbs live here.
				in.HandleInput(func(ev ui.InputEvent) bool {
					if ev.Kind != ui.InputKeyDown {
						return false
					}
					switch ev.Key {
					case ui.KeyEscape:
						tv.CloseSearch()
						return true
					case ui.KeyEnter, ui.KeyDown:
						tv.SearchNavigate(1)
						return true
					case ui.KeyUp:
						tv.SearchNavigate(-1)
						return true
					}
					return false
				})
				if tv.SearchFocusPending() {
					in.Focus()
				}
				ui.Text(c, tv.SearchCountText()).FontSize(sz.CapsSize).
					TextColor(tk.Muted).Shrink(0).SingleLine()
				// The bar's ghosts use the panel ghost slot like every ghost here.
				up := ui.ButtonBase(c.Key("search-prev")).Size(sz.HeadBtn, sz.HeadBtn).
					Radius(sz.RadiusS).Center().Label(i18n.T("Search previous match"))
				up.Background(chrome.HoverFace(up, up.Hovered(), tk))
				up.Children(func() { chrome.IconEl(c, "chevron-up", sz.Icon, tk.Muted) })
				if up.Clicked() {
					tv.SearchNavigate(-1)
				}
				dn := ui.ButtonBase(c.Key("search-next")).Size(sz.HeadBtn, sz.HeadBtn).
					Radius(sz.RadiusS).Center().Label(i18n.T("Search next match"))
				dn.Background(chrome.HoverFace(dn, dn.Hovered(), tk))
				dn.Children(func() { chrome.IconEl(c, "chevron-down", sz.Icon, tk.Muted) })
				if dn.Clicked() {
					tv.SearchNavigate(1)
				}
				xx := ui.ButtonBase(c.Key("search-close")).Size(sz.HeadBtn, sz.HeadBtn).
					Radius(sz.RadiusS).Center().Label(i18n.T("Close search bar"))
				xx.Background(chrome.HoverFace(xx, xx.Hovered(), tk))
				xx.Children(func() { chrome.IconEl(c, "cancel-01", sz.Icon, tk.Muted) })
				if xx.Clicked() {
					tv.CloseSearch()
				}
			})
		})
}

// termHeadSplitButtons seats the split verbs in the panel head for a
// lone shell: only a split's panes mount pane heads to carry them.
// A dead shell has none.
func (a *App) termHeadSplitButtons(c *ui.Context, tk theme, sz metrics, exited bool) {
	if exited || len(termLeaves(a.termRoot)) >= termMaxPanes {
		return
	}
	verbs := []struct {
		icon  string
		axis  termAxis
		label string
	}{
		{"layout-2-column", termAxisCols, "Split pane right"},
		{"layout-2-row", termAxisRows, "Split pane down"},
	}
	for _, v := range verbs {
		b := ui.ButtonBase(c.Key("term-head-split-"+v.icon)).
			Size(sz.HeadBtn, sz.HeadBtn).Shrink(0).Center().
			Radius(sz.RadiusS).Label(v.label)
		b.Background(chrome.HoverFace(b, b.Hovered(), tk))
		b.Children(func() { chrome.IconEl(c, v.icon, sz.Icon, tk.Muted) })
		if b.Clicked() {
			a.splitFocusedPane(v.axis)
		}
	}
}
