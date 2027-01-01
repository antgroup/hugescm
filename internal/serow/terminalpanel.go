package serow

import (
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/term"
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
func (a *App) diffPlaceholder() {
	a.welcomeMain()
}

// welcomeMain is the zero-tab state: wordmark, open button and recents.
func (a *App) welcomeMain() {
	c := ui.Current()
	tk := tokens(bodyDark(c))
	sz := sizes()
	a.workPane(tk, sz, "welcome pane", func() {
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Justify(s.Center), s.Padding(sz.Gap)).Children(func() {
			// One flowing column; spacers park the cluster in the upper third.
			ui.Column().Style(s.Width(320), s.NoShrink(true), s.MinHeight(0), s.Align(s.Center)).Children(func() {
				ui.Spacer().Style(s.Grow(1))
				i18n.Text("Serow").Style(s.FontSize(sz.WordmarkSize), s.FontWeight(600), s.TextColor(tk.Ink))
				ui.Spacer().Style(s.Height(sz.Mid), s.NoShrink(true))
				open := ui.ButtonBase().Key("welcome-open").
					Style(s.Radius(sz.RadiusS), s.Background(tk.AccentBg), s.BorderWidth(sz.HairlineW), s.BorderColor(tk.AccentBorder), s.Padding(sz.Gap, sz.Pad)).Label(i18n.T("Open repository"))
				open.Children(func() {
					i18n.Text("Open repository…").Style(s.FontSize(sz.BodySize), s.TextColor(tk.OnAccent))
				})
				open.OnClick(func() {
					a.chooseRepoDialog()
				})
				if len(initKindsFn()) > 0 || len(cloneKindsFn()) > 0 {
					ui.Spacer().Style(s.Height(sz.XS), s.NoShrink(true))
					ui.Row().Style(s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
						if len(initKindsFn()) > 0 {
							a.welcomeSecondary("welcome-init", "Initialize repository", "Initialize repository…", tk, sz, a.openInitDialog)
						}
						if len(cloneKindsFn()) > 0 {
							a.welcomeSecondary("welcome-clone", "Clone repository", "Clone repository…", tk, sz, a.openCloneDialog)
						}
					})
				}
				// The recents list opens on a small-caps section head.
				recents := a.recentsSnapshot()
				if shown := min(len(recents), recentsVisible); shown > 0 {
					ui.Spacer().Style(s.Height(sz.Mid), s.NoShrink(true))
					ui.Row().Style(s.Width(s.Fill), s.Padding(0, sz.Gap)).Children(func() {
						i18n.Text("RECENT REPOSITORIES").Style(s.FontSize(sz.CapsSize), s.FontWeight(600), s.LetterSpacing(0.10*sz.CapsSize), s.TextColor(tk.Muted), s.NoShrink(true))
					})
					ui.Spacer().Style(s.Height(sz.XS), s.NoShrink(true))
				}
				for i, root := range recents {
					if i >= recentsVisible {
						break
					}
					rootPath := root
					// The recent row stays flat with only the hover wash.
					row := ui.ButtonBase().Key("welcome-recent-"+rootPath).
						Style(s.Width(s.Fill), s.NoShrink(true), s.Radius(sz.RadiusS), s.Background(s.Transparent))
					row.Style(chrome.RowFace(tk, false))
					row.Children(func() {
						// Name over path in one column, hung off the pane's content line.
						ui.Column().Style(s.Width(s.Fill), s.Align(s.Start), s.Padding(sz.Gap, 0, sz.Gap/2, sz.Gap)).Children(func() {
							ui.Text(filepath.Base(rootPath)).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink))
							ui.Text(rootPath).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Muted), s.NoShrink(true), s.MaxLines(1))
						})
					})
					row.OnClick(func() {
						a.requestOpenTab(rootPath)
					})
				}
				ui.Spacer().Style(s.Grow(2))
			})
		})
	})
}

// welcomeSecondary draws one secondary welcome action: a ghost button
// under the primary Open repository CTA.
func (a *App) welcomeSecondary(key, label, text string, tk theme, sz metrics, onClick func()) {
	btn := ui.ButtonBase().Key(key).
		Style(s.Height(sz.InputH), s.NoShrink(true), s.Padding(0, sz.Gap), s.Radius(sz.RadiusS), chrome.HoverFace(tk)).
		Role(ui.RoleButton).Label(i18n.T(label))
	btn.Children(func() {
		i18n.Text(text).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
	})
	btn.OnClick(onClick)
}

// terminalPanel is the bottom panel: a head over the live canvas.
// inBand seats it in the middle band's right column.
func (a *App) terminalPanel(tk theme, sz metrics, inBand bool) {
	// Pin the theme bit; an explicit theme still wins.
	c := ui.Current()
	a.mu.Lock()
	a.dark = bodyDark(c)
	a.mu.Unlock()
	// The collapsed face is the thin bar: head, exit note and expand chevron.
	if a.termCollapsed && !a.termZoom {
		a.terminalCollapsedBar(tk, sz, inBand)
		return
	}
	a.ensureTermTree()
	// A click last frame may have moved the keyboard to another pane; the
	// head names the pane the user is in now.
	a.syncTermFocus()
	if a.surface == surfaceTerminal && len(termLeaves(a.termRoot)) == 0 {
		// Every pane lives in the float group: the tiled surface is floor.
		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Background(tk.Floor)).Children(func() {})
		return
	}
	tv := a.terminalPanelView()
	if tv == nil {
		return
	}
	exited := tv.Exited.Load()
	exit := tv.ExitMark()
	// The open panel is a block card; the split gap owns its top seam.
	if a.termZoom {
		a.terminalZoomFace(tk, sz, tv, exited, exit)
		return
	}
	a.terminalCardFace(tk, sz, inBand, tv, exited, exit)
}

// terminalCollapsedBar paints the folded panel bar: head, exit note and
// expand chevron.
func (a *App) terminalCollapsedBar(tk theme, sz metrics, inBand bool) {
	// The thin bar is the same block card with its body folded away; its rims
	// mirror the card seat's.
	barMargins := [4]float32{sz.ChromeEdge, 0, 0, 0}
	if inBand {
		barMargins = [4]float32{sz.ChromeEdge, sz.WindowRim, sz.WindowRim, a.paneLeftRim(sz)}
	}
	// No FillWidth: a percent child would lay past its end margin.
	chrome.BlockShell(tk, sz, "Terminal bar").Style(s.NoShrink(true), s.MinHeight(0), s.Margin(barMargins[0], barMargins[1], barMargins[2], barMargins[3])).Children(func() {
		// The head's gap matches the drawn head's own seat.
		ui.Row().Style(s.NoShrink(true), s.Width(s.Fill), s.Align(s.Center), s.Height(sz.TermHeadH), s.Padding(0, sz.SectionPad), s.Gap(sz.XS)).Children(func() {
			// The head leads with the terminal icon and the foreground
			// persona, the same identity the merged head carries.
			if tv := a.termView; tv != nil {
				a.termIdentityRow(tk, sz, tv, tk.Muted)
				if tv.Exited.Load() {
					i18n.Text("EXITED").Style(s.FontSize(sz.CapsSize), s.LetterSpacing(sz.LetterSpace), s.TextColor(tk.Deletion), s.NoShrink(true))
				} else if exit := tv.ExitMark(); exit > 0 {
					i18n.Textf("exit %d", exit).Style(s.FontSize(sz.CapsSize), s.TextColor(tk.Deletion), s.NoShrink(true))
				}
			} else {
				per := a.panePersona(nil)
				chrome.PersonaEl(per.icon, sz.Icon, personaInk(per, tk.Muted))
				if root := a.repoRoot(); root != "" {
					ui.Text(filepath.Base(root)).Label(i18n.T("Terminal dir")).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.NoShrink(true))
				}
			}
			// The collapsed bar carries only the label and its expand chevron.
			ui.Spacer().Style(s.Grow(1))
			ex := ui.ButtonBase().Key("term-expand").Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn)).Style(s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS)).Label(i18n.T("Expand panel"))
			ex.Style(chrome.HoverFace(tk))
			ex.Children(func() { chrome.IconEl("chevron-up", sz.Icon, tk.Muted) })
			ex.OnClick(func() {
				a.expandTermPanel()
			})
		})
		ui.Box().Style(s.Height(sz.HairlineW), s.NoShrink(true), s.Width(s.Fill), s.Background(tk.Hairline))
	})
}

// terminalPanelView picks the shell the panel's own head and lone-shell
// search name: the focused pane, else the zoomed or first tiled leaf.
func (a *App) terminalPanelView() *term.View {
	tv := a.termView
	if a.termFocus == nil || a.termFloatOf(a.termFocus) != nil {
		// The keyboard may sit in a float card while the tiled tree
		// still paints behind it; the panel's own head and lone-shell
		// search belong to the tiled pane, not the float leaf.
		if z := a.zoomedTermPane(); z != nil && z.tv != nil {
			return z.tv
		}
		if p := firstTermLeaf(a.termRoot); p != nil && p.tv != nil {
			return p.tv
		}
	}
	return tv
}

// terminalZoomFace paints the zoomed panel full-bleed, with the form's
// lone shell as one paper under the session strip.
func (a *App) terminalZoomFace(tk theme, sz metrics, tv *term.View, exited bool, exit int) {
	c := ui.Current()
	// The zoomed panel is full-bleed, not a card; the panes paint their
	// own paper to every edge. The gutter between papers is chrome — the
	// same floor the title band breathes on — never the code paper.
	col := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Background(tk.Floor))
	// The terminal-only window's lone shell is one paper under the session
	// strip, not a full-bleed sheet: it keeps the window's breathing pad
	// and the split's rounded paper. The workbench's zoom stays flush in
	// its band.
	formLone := a.surface == surfaceTerminal && len(termLeaves(a.termRoot)) <= 1
	if formLone {
		// The session strip's band already leaves TabBandSlack of air
		// between the tab track and its lower edge. The paper borrows
		// that air and pays only the remainder, so its top breathing
		// equals the bottom pad instead of doubling it. The band's
		// height can land after the build, so the padding follows it.
		col.Style(s.Padding(func() s.Edges {
			topPad := max(0, sz.Pad-chrome.TabBandSlack(sz, c.TitleBar().Get().Height))
			return s.Pad(topPad, sz.Pad, sz.Pad, sz.Pad)
		}))
	}
	col.Children(func() {
		if formLone {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Background(tv.Theme.BG), s.Radius(sz.SheetRadius), s.Overflow(s.Clip)).
				Children(func() { a.terminalBody(tk, sz, tv, exited, exit) })
			return
		}
		a.terminalBody(tk, sz, tv, exited, exit)
	})
}

// terminalCardFace paints the docked panel card around its body.
func (a *App) terminalCardFace(tk theme, sz metrics, inBand bool, tv *term.View, exited bool, exit int) {
	cardMargins := [4]float32{sz.ChromeEdge, 0, 0, 0}
	if inBand {
		// In the band the card lays window rims and paneLeftRim's ledger.
		cardMargins = [4]float32{0, sz.WindowRim, sz.WindowRim, a.paneLeftRim(sz)}
	}
	// Grow, not Fill: a percent child would lay past its end margin.
	card := chrome.BlockShell(tk, sz, "Terminal card").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Margin(cardMargins[0], cardMargins[1], cardMargins[2], cardMargins[3]))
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
		a.terminalBody(tk, sz, tv, exited, exit)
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
func (a *App) terminalBody(tk theme, sz metrics, tv *term.View, exited bool, exit int) {
	// The body scope keeps its own indent.
	c := ui.Current()
	{
		// The title bar is read in the head's binding below: reading it
		// here would land once, as the body is made.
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
		var head ui.Element
		var headH float32
		if !formSplit {
			head, headH = a.terminalHead(tk, sz, tv, bar, exited, exit, mergedHead, leaves)
			// The alive head and the canvas are one paper; the dead shell keeps
			// the structural line above its note.
			if exited {
				ui.Box().Style(s.Height(sz.HairlineW), s.NoShrink(true), s.Width(s.Fill), s.Background(tk.Hairline))
			}
		}
		// The pane tree owns the paper and the dead-shell notes; the frame
		// notices which canvas took the keyboard after building it. A split
		// floats its papers on the card face with one gap all around; the
		// lone shell's canvas runs flush under the merged head.
		rowAttrs := []s.Attr{s.Grow(1), s.MinHeight(0), s.Width(s.Fill)}
		switch {
		case formSplit:
			// The form's split borrows the strip band's slack as top
			// breathing, so the air under the track equals the sides and
			// bottom instead of adding the slack twice.
			rowAttrs = append(rowAttrs, s.Padding(func() s.Edges {
				top := max(0, sz.Pad-chrome.TabBandSlack(sz, bar.Get().Height))
				return s.Pad(top, sz.Pad, sz.Pad, sz.Pad)
			}))
		case len(leaves) > 1:
			rowAttrs = append(rowAttrs, s.Padding(sz.Gap))
		}
		ui.Row().Style(rowAttrs...).Children(func() {
			if z := a.zoomedTermPane(); z != nil {
				// A zoomed pane fills the tiled area; its siblings wait
				// hidden in the tree until the restore.
				a.termPaneFace(z, tk, sz)
				return
			}
			a.termPaneFaces(a.termRoot, tk, sz)
		})
		// The find bar floats over the lone shell's canvas corner; a split
		// renders each pane's bar inside its own paper. It takes no layout
		// row, so opening or closing it leaves the pty grid alone.
		if len(leaves) == 1 && tv.SearchOpenNow() {
			a.termSearchFloat(tk, sz, tv, head, headH)
		}
		a.syncTermFocus()
	}
}

// terminalHeadPad resolves the head's horizontal padding and height.
func (a *App) terminalHeadPad(sz metrics) (padL, padR, headH float32) {
	padL, padR, headH = sz.SectionPad, sz.SectionPad, sz.HeadBtn
	if !a.termZoom {
		return padL, padR, headH
	}
	// The terminal form's session strip owns the title band, so its
	// shell head is an ordinary panel head below it.
	if a.surface == surfaceTerminal {
		return sz.SectionPad, sz.SectionPad, sz.HeadBtn
	}
	// In zoom the head is the top bar; clear the traffic lights.
	// Its exact seat follows the title bar in the head's own
	// binding below, so the base values only need to be sane.
	return sz.Pad, sz.Pad, sz.TabBlock + 2*sz.Small
}

// terminalHead builds the panel head row and returns it with its height.
func (a *App) terminalHead(tk theme, sz metrics, tv *term.View, bar ui.Reader[ui.TitleBar], exited bool, exit int, mergedHead bool, leaves []*termPane) (ui.Element, float32) {
	padL, padR, headH := a.terminalHeadPad(sz)
	head := ui.Row().Style(s.NoShrink(true), s.Width(s.Fill), s.Align(s.Center), s.Gap(sz.XS))
	if a.termZoom && a.surface != surfaceTerminal {
		// The zoom's head shares the window controls' band, which can
		// land after the build: follow it live.
		head.Style(s.Dynamic(func() s.Attr {
			b := bar.Get()
			l := tabContentX(b.Left, sz.Rail) + sz.Pad
			r := max(sz.Pad, b.Right)
			h := sz.TabBlock + 2*sz.Small
			if b.Height > 0 {
				h = b.Height
			}
			return s.Of(s.Height(h), s.Padding(0, r, 0, l))
		}))
	} else {
		head.Style(s.Height(headH), s.Padding(0, padR, 0, padL))
	}
	if a.termZoom {
		head.DragWindow()
	}
	// The head is the panel's chrome. The lone shell — the merged
	// small head or the zoomed Rex header — merges with the canvas
	// into one paper; a split's papers sit below on the card face.
	if len(leaves) == 1 {
		head.Style(s.Background(tv.Theme.BG))
	}
	// The label leads and the ghost actions close the row.
	head.Children(func() {
		a.terminalHeadIdentity(tk, sz, tv, mergedHead)
		// The lone shell's state rides the label in the deletion voice; a
		// split's pane heads each carry their own.
		if len(leaves) == 1 {
			terminalHeadExitMark(tk, sz, exited, exit)
		}
		ui.Spacer().Style(s.Grow(1))
		// A task pane carries an explicit restart verb in its head; the
		// dropdown repeats it and adds terminate.
		if a.headTaskPane() != nil {
			a.taskRestartButton(tk, sz)
		}
		// The workbench panel carries the terminal menu; the terminal form
		// has its own menu chevron on the session strip.
		if a.surface != surfaceTerminal {
			a.termHeadMenuButton(tk, sz)
		}
		// The split verbs ride each pane's own head; the lone shell
		// has no pane head, so they sit here in either mode.
		if len(leaves) == 1 {
			a.termHeadSplitButtons(tk, sz, exited)
		}
		// The actions are ghost glyphs; the head carries no settings gear.
		// A split's search lives in each pane head beside its split verbs.
		if !exited && len(leaves) == 1 {
			a.termHeadSearchButton(tk, sz, tv)
		}
		// A dead shell's one restart lives in its body note; the head
		// keeps only the panel verbs (zoom, close).
		// The zoom label names its result; the rail owns the fold cycle.
		// The terminal form has nowhere to zoom to, so it hides the verb.
		if a.surface != surfaceTerminal {
			a.termHeadPanelButtons(tk, sz)
		}
	})
	return head, headH
}

// terminalHeadIdentity leads the head with the engine persona and cwd.
func (a *App) terminalHeadIdentity(tk theme, sz metrics, tv *term.View, mergedHead bool) {
	// The head leads with the icon and its identity: the merged lone
	// head names its foreground persona and cwd; a split or the zoom
	// names the repository (their pane heads carry the shell).
	if mergedHead {
		a.termIdentityRow(tk, sz, tv, tk.Muted)
		return
	}
	per := a.panePersona(tv)
	chrome.PersonaEl(per.icon, sz.Icon, personaInk(per, tk.Muted))
	if dir := a.terminalHeadDir(); dir != "" {
		ui.Text(dir).Label(i18n.T("Terminal dir")).Style(s.FontSize(sz.BodySize), s.FontWeight(500), s.TextColor(tk.Muted), s.NoShrink(true))
	}
}

// terminalHeadExitMark paints the lone shell's exit voice.
func terminalHeadExitMark(tk theme, sz metrics, exited bool, exit int) {
	if exited {
		i18n.Text("EXITED").Style(s.FontSize(sz.CapsSize), s.LetterSpacing(sz.LetterSpace), s.TextColor(tk.Deletion), s.NoShrink(true))
		return
	}
	if exit > 0 {
		// The latest nonzero command exit, in the deletion voice.
		i18n.Text(i18n.Sprintf("exit %d", exit)).Style(s.FontSize(sz.CapsSize), s.TextColor(tk.Deletion), s.NoShrink(true))
	}
}

// taskRestartButton paints the task window's restart verb.
func (a *App) taskRestartButton(tk theme, sz metrics) ui.Element {
	label := i18n.T("Restart Task")
	b := ui.ButtonBase().Key("task-restart").
		Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS)).
		Label(label)
	b.Tooltip(label)
	b.Style(chrome.HoverFace(tk))
	b.Children(func() { chrome.IconEl("arrow-reload-horizontal", sz.Icon, tk.Muted) })
	b.OnClick(func() { a.taskRestart() })
	return b
}

// termHeadSearchButton paints the lone shell's search verb.
func (a *App) termHeadSearchButton(tk theme, sz metrics, tv *term.View) {
	sb := ui.ButtonBase().Key("term-search").Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn)).Style(s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS)).Role(ui.RoleToggleButton).
		Label("Search terminal bar") // scoped: the panel's own bar, not the list column's
	sbTip := "Search terminal bar"
	if chord := a.keyHint("terminal_search"); chord != "" {
		sbTip += " " + chord
	}
	sb.Tooltip(sbTip)
	sb.Style(chrome.HoverFace(tk))
	sb.Children(func() { chrome.IconEl("search-01", sz.Icon, tk.Muted) })
	sb.OnClick(func() {
		if tv.SearchOpenNow() {
			tv.CloseSearch()
		} else {
			tv.OpenSearch()
		}
		// The bar floats from the panel build; wake it.
		a.invalidate()
	})
}

// termHeadPanelButtons draws the workbench panel's zoom and close verbs.
func (a *App) termHeadPanelButtons(tk theme, sz metrics) {
	name := "Maximize panel"
	if a.termZoom {
		name = "Restore panel"
	}
	zoom := ui.ButtonBase().Key("term-zoom").Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn)).Style(s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS)).Role(ui.RoleToggleButton).
		Label(name).Checked(a.termZoom)
	zoom.Style(chrome.HoverFace(tk))
	zoomIcon := "arrow-expand-02"
	if a.termZoom {
		zoomIcon = "arrow-shrink-01"
	}
	zoom.Children(func() { chrome.IconEl(zoomIcon, sz.Icon, tk.Muted) })
	zoom.OnClick(func() {
		a.toggleTermZoom()
	})
	// The terminal form has no tabs, so it carries no close control; the
	// window chrome owns closing it.
	close_ := ui.ButtonBase().Key("panel-close").Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn)).Style(s.NoShrink(true), s.Radius(sz.RadiusS), s.Align(s.Center), s.Justify(s.Center)).
		Label("Close terminal panel")
	close_.Style(chrome.HoverFace(tk))
	close_.Children(func() {
		chrome.IconEl("cancel-01", sz.Icon, tk.Muted)
	})
	close_.OnClick(func() {
		// Closing also resets zoom and fold; reopen returns as the split.
		a.termOpen = false
		a.termZoom = false
		a.termCollapsed = false
		a.focusComposer = true
		a.invalidate()
	})
}

// termSearchFindW is the terminal find bar's preferred width.
const termSearchFindW float32 = 320

// termSearchFloatWidth fits the terminal find bar inside the pane, keeping
// it off the paper's edges; a narrow pane shrinks the bar rather than
// letting it hang off the left side.
func termSearchFloatWidth(headW float32, sz metrics) float32 {
	if headW <= 0 {
		return termSearchFindW
	}
	return max(0, min(termSearchFindW, headW-2*sz.Mid))
}

// termSearchOwnsKeys reports whether Cmd+Shift+F belongs to a terminal:
// either a pane holds the keyboard, or its find bar is up (the bar's
// input holds the keyboard then, but the context is still the terminal).
func (a *App) termSearchOwnsKeys() bool {
	if !a.termOpen || a.termCollapsed || a.termView == nil {
		return false
	}
	return a.termPaneHasKeys() || a.termView.SearchOpenNow()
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
	a.invalidate()
}

// termSearchFloat is the terminal's find bar: a non-modal float in the
// card's top-right corner, under the head's actions. It takes no layout
// room, so the terminal grid keeps its rows while the bar is up.
func (a *App) termSearchFloat(tk theme, sz metrics, tv *term.View, head ui.Element, headH float32) {
	// The head's width is only real after layout: follow it through
	// AfterFrame so a resize never leaves the bar wider than its paper.
	headW := ui.NewSignal(float32(0))
	ui.AfterFrame(func() {
		if w := head.Bounds().W; w > 0 && w != headW.Peek() {
			headW.Set(w)
		}
	})
	chrome.FloatShell(tk, sz, "Terminal search").
		Style(s.Width(func() float32 { return termSearchFloatWidth(headW.Get(), sz) }), s.Padding(sz.XS, sz.Small), s.Attach(s.AnchorTopRight, s.AnchorTopRight), s.Right(sz.Mid), s.Top(headH+sz.XS)).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
				// The field uses the shared input face.
				var in ui.Element
				chrome.InputFace(tk, sz, func() bool { return in.Focused() }).
					Style(s.Height(sz.InputH), s.Grow(1), s.MinWidth(0)).
					Children(func() {
						in = ui.TextInput(tv.SearchEditSignal()).
							Placeholder(i18n.T("Search")).Label("Terminal search text").Style(s.Width(s.Fill), s.MinWidth(0), s.Height(sz.InputH), s.MinHeight(sz.InputH), s.MaxHeight(sz.InputH), s.Radius(sz.RadiusS), s.Background(tk.Sunken), s.BorderWidth(0))
					})
				// Keys arrive through the focused input, so the bar's verbs live here.
				in.OnKey(func(ev ui.KeyEvent) bool {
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
				ui.Text(tv.SearchCountText()).Style(s.FontSize(sz.CapsSize), s.TextColor(tk.Muted), s.NoShrink(true), s.SingleLine(true))
				// The bar's ghosts use the panel ghost slot like every ghost here.
				up := ui.ButtonBase().Key("search-prev").Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn)).
					Style(s.Radius(sz.RadiusS), s.Align(s.Center), s.Justify(s.Center)).Label(i18n.T("Search previous match"))
				up.Style(chrome.HoverFace(tk))
				up.Children(func() { chrome.IconEl("chevron-up", sz.Icon, tk.Muted) })
				up.OnClick(func() {
					tv.SearchNavigate(-1)
				})
				dn := ui.ButtonBase().Key("search-next").Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn)).
					Style(s.Radius(sz.RadiusS), s.Align(s.Center), s.Justify(s.Center)).Label(i18n.T("Search next match"))
				dn.Style(chrome.HoverFace(tk))
				dn.Children(func() { chrome.IconEl("chevron-down", sz.Icon, tk.Muted) })
				dn.OnClick(func() {
					tv.SearchNavigate(1)
				})
				xx := ui.ButtonBase().Key("search-close").Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn)).
					Style(s.Radius(sz.RadiusS), s.Align(s.Center), s.Justify(s.Center)).Label(i18n.T("Close search bar"))
				xx.Style(chrome.HoverFace(tk))
				xx.Children(func() { chrome.IconEl("cancel-01", sz.Icon, tk.Muted) })
				xx.OnClick(func() {
					tv.CloseSearch()
				})
			})
		})
}

// termHeadMenuButton opens the terminal dropdown from the panel head.
func (a *App) termHeadMenuButton(tk theme, sz metrics) {
	label := i18n.T("Terminal menu")
	btn := ui.ButtonBase().Key("term-head-menu").Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn)).
		Style(s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS)).Label(label)
	btn.Tooltip(i18n.T("New terminal"))
	btn.Style(chrome.HoverFace(tk))
	btn.Children(func() { chrome.IconEl("plus-sign", sz.Icon, tk.Muted) })
	btn.PopoverMenuButton(func(m *ui.Menu) { a.termMenu(m) })
}

// termHeadSplitButtons seats the split verbs in the panel head for a
// lone shell: only a split's panes mount pane heads to carry them.
// A dead shell has none.
func (a *App) termHeadSplitButtons(tk theme, sz metrics, exited bool) {
	if exited || len(a.tabTermLeaves()) >= termMaxPanes {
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
		label := i18n.T(v.label)
		action := "split_right"
		if v.axis == termAxisRows {
			action = "split_down"
		}
		tip := label
		if chord := a.keyHint(action); chord != "" {
			tip += " " + chord
		}
		b := ui.ButtonBase().Key("term-head-split-"+v.icon).Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn)).Style(s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS)).Label(label)
		b.Tooltip(tip)
		b.Style(chrome.HoverFace(tk))
		b.Children(func() { chrome.IconEl(v.icon, sz.Icon, tk.Muted) })
		b.OnClick(func() {
			a.splitFocusedPane(v.axis)
		})
	}
}
