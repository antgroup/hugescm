package crane

import (
	"fmt"
	"path/filepath"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/chrome"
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
				ui.Text(c, "zeta").FontSize(sz.WordmarkSize).FontWeight(600).TextColor(tk.Ink)
				ui.Spacer(c).Height(sz.Mid).Shrink(0)
				open := ui.ButtonBase(c.Key("welcome-open")).
					Radius(sz.RadiusS).Background(tk.AccentBg).
					BorderWidth(sz.HairlineW).BorderColor(tk.AccentBorder).
					Padding(sz.Gap, sz.Pad).Label("Open repository")
				open.Children(func() {
					ui.Text(c, "Open repository…").FontSize(sz.BodySize).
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
						ui.Text(c, "RECENT REPOSITORIES").FontSize(sz.CapsSize).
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
				// The head leads with the terminal icon and the working dir's name.
				chrome.IconEl(c, "command-line", sz.Icon, tk.Muted)
				if root := a.repoRoot(); root != "" {
					ui.Text(c, filepath.Base(root)).Label("Terminal dir").FontSize(sz.BodySize).
						TextColor(tk.Muted).Shrink(0)
				}
				if tv := a.termView; tv != nil {
					if tv.Exited.Load() {
						ui.Text(c, "EXITED").FontSize(sz.CapsSize).
							LetterSpacing(sz.LetterSpace).TextColor(tk.Deletion).Shrink(0)
					} else if exit := tv.ExitMark(); exit > 0 {
						ui.Textf(c, "exit %d", exit).FontSize(sz.CapsSize).
							TextColor(tk.Deletion).Shrink(0)
					}
				}
				// The collapsed bar carries only the label and its expand chevron.
				ui.Spacer(c).Grow(1)
				ex := ui.ButtonBase(c.Key("term-expand")).
					Size(sz.HeadBtn, sz.HeadBtn).Shrink(0).Center().
					Radius(sz.RadiusS).Label("Expand panel")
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
	tv := a.ensureTermView()
	exited := tv.Exited.Load()
	exit := tv.ExitMark()
	// The open panel is a block card; the split gap owns its top seam.
	if a.termZoom {
		// The zoomed panel is full-bleed, not a card; an alive shell's
		// paper reaches every edge.
		bg := tk.Sunken
		if !exited {
			bg = tv.Theme.BG
		}
		ui.Column(c).Fill().MinHeight(0).Background(bg).Children(func() {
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

// terminalBody is the panel's shared content: head, hairline, search and
// vt face.
func (a *App) terminalBody(c *ui.Context, tk theme, sz metrics, tv *TermView, exited bool, exit int) {
	// The canvas borrows the app's accent edges and card corner.
	tv.SetChrome(term.Chrome{
		Accent: tk.Accent, AccentBorder: tk.AccentBorder, HairlineStrong: tk.HairlineStrong,
		BlockRadius: sz.BlockRadius, HairlineW: sz.HairlineW,
	})
	// The body scope keeps its own indent.
	{
		bar := c.TitleBar()
		padL, padR, headH := sz.SectionPad, sz.SectionPad, sz.TermHeadH
		if a.termZoom {
			// In zoom the head is the top bar; clear the traffic lights.
			padL = tabContentX(bar.Left, sz.Rail) + sz.Pad
			padR = max(sz.Pad, bar.Right)
			// Share the window controls' band when the host reports one.
			headH = sz.TabBlock + 2*sz.Small
			if bar.Height > 0 {
				headH = bar.Height
			}
		}
		head := ui.Row(c).Shrink(0).FillWidth().AlignItems(ui.Center).
			Height(headH).
			Padding(0, padR, 0, padL).Gap(sz.XS)
		if a.termZoom {
			head.DragWindow()
		}
		if !exited {
			// The head rides the terminal's own paper: one surface from the
			// title row down to the last cell, no band between them.
			head.Background(tv.Theme.BG)
		}
		// The label leads and the ghost actions close the row.
		head.Children(func() {
			// The head leads with the icon and the working dir's name.
			chrome.IconEl(c, "command-line", sz.Icon, tk.Muted)
			if root := a.repoRoot(); root != "" {
				ui.Text(c, filepath.Base(root)).Label("Terminal dir").FontSize(sz.BodySize).
					TextColor(tk.Muted).Shrink(0)
			}
			// The dead shell's voice rides the label in the deletion voice.
			if exited {
				ui.Text(c, "EXITED").FontSize(sz.CapsSize).
					LetterSpacing(sz.LetterSpace).TextColor(tk.Deletion).Shrink(0)
			} else if exit > 0 {
				// The latest nonzero command exit, in the deletion voice.
				ui.Text(c, fmt.Sprintf("exit %d", exit)).FontSize(sz.CapsSize).
					TextColor(tk.Deletion).Shrink(0)
			}
			ui.Spacer(c).Grow(1)
			// The actions are ghost glyphs; the head carries no settings gear.
			if !exited {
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
			} else {
				// The dead shell offers one action: restart.
				again := ui.ButtonBase(c.Key("term-restart")).
					Size(sz.HeadBtn, sz.HeadBtn).Shrink(0).Center().
					Radius(sz.RadiusS).Label("Restart shell")
				again.Background(chrome.HoverFace(again, again.Hovered(), tk))
				again.Children(func() { chrome.IconEl(c, "arrow-reload-horizontal", sz.Icon, tk.Muted) })
				if again.Clicked() {
					a.restartTermView()
				}
			}
			// The zoom label names its result; the rail owns the fold cycle.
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
		})
		// The alive head and the canvas are one paper; the dead shell keeps
		// the structural line above its note.
		if exited {
			ui.Box(c).Height(sz.HairlineW).Shrink(0).FillWidth().Background(tk.Hairline)
		}
		// The search bar never touches the scrollback.
		if tv.SearchOpenNow() {
			bar := ui.Row(c).Shrink(0).FillWidth().AlignItems(ui.Center).
				// The bar aligns with the head's label content line and padR.
				Padding(sz.XS, padR, sz.XS, padL+sz.Icon+sz.XS).Gap(sz.Gap)
			bar.Children(func() {
				// The bar's field uses the shared input face.
				var in ui.Element
				chrome.InputFace(c, func() bool { return in.Focused() }, tk, sz).
					Height(sz.InputH).
					Children(func() {
						in = ui.TextInput(c, tv.SearchEditPointer()).
							Label("Terminal search text").Placeholder("Search").Fill().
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
					case ui.KeyEnter:
						tv.SearchNavigate(1)
						return true
					case ui.KeyUp:
						tv.SearchNavigate(-1)
						return true
					case ui.KeyDown:
						tv.SearchNavigate(1)
						return true
					}
					return false
				})
				if tv.SearchFocusPending() {
					in.Focus()
				}
				count := ui.Text(c, tv.SearchCountText()).FontSize(sz.BodySize).
					TextColor(tk.Muted).Shrink(0)
				_ = count
				// The bar's ghosts use the panel ghost slot like every ghost here.
				up := ui.ButtonBase(c.Key("search-prev")).Size(sz.HeadBtn, sz.HeadBtn).
					Radius(sz.RadiusS).Center().Label("Search previous match")
				up.Children(func() { chrome.IconEl(c, "chevron-up", sz.Icon, tk.Muted) })
				if up.Clicked() {
					tv.SearchNavigate(-1)
				}
				dn := ui.ButtonBase(c.Key("search-next")).Size(sz.HeadBtn, sz.HeadBtn).
					Radius(sz.RadiusS).Center().Label("Search next match")
				dn.Children(func() { chrome.IconEl(c, "chevron-down", sz.Icon, tk.Muted) })
				if dn.Clicked() {
					tv.SearchNavigate(1)
				}
				xx := ui.ButtonBase(c.Key("search-close")).Size(sz.HeadBtn, sz.HeadBtn).
					Radius(sz.RadiusS).Center().Label("Close search bar")
				xx.Children(func() { chrome.IconEl(c, "cancel-01", sz.Icon, tk.Muted) })
				if xx.Clicked() {
					tv.CloseSearch()
				}
			})
		}
		if exited {
			// The dead-shell note points at the head's restart verb; the
			// panel shortcut only folds the panel and never respawns.
			chrome.ListNote(c, "No shell — restart from the head", tk, sz)
		} else {
			ui.Row(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
				tv.View(c).Fill()
			})
		}
	}
}
