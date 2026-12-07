package crane

// term_wire.go is the terminal view's wiring point: it turns the app's
// sessions into the package's tab rows and hands the strip its state and
// verbs, and it builds the pane face's display facts and callbacks. The
// pane tree, the pty lifecycle and the keyboard routing stay in the app.

import (
	"github.com/antgroup/hugescm/internal/crane/term"
	"github.com/antgroup/hugescm/internal/crane/ui/terminal"
	"github.com/egoist/mygo/ui"
)

// terminalTabBar paints the terminal form's session strip in the title
// band.
func (a *App) terminalTabBar(c *ui.Context, tk theme, sz metrics) {
	if len(a.termTabSet) == 0 {
		return
	}
	tabs := make([]terminal.Tab, len(a.termTabSet))
	for i := range a.termTabSet {
		pers := a.termTabPersonas(i)
		display := make([]terminal.Persona, len(pers))
		for j, p := range pers {
			display[j] = terminal.Persona{Icon: p.icon, BG: p.bg, FG: p.fg}
		}
		tabs[i] = terminal.Tab{Label: a.termTabLabel(i), Personas: display}
	}
	terminal.TabStrip(c, terminal.Chrome{Theme: tk, Metrics: sz}, terminal.Host{
		Tabs:     tabs,
		Active:   &a.termTabActive,
		Scroll:   &a.termTabSc,
		Reveal:   &a.termTabReveal,
		NewTab:   a.newTermTab,
		Activate: a.activateTermTab,
		Close:    a.closeTermTab,
	})
}

// termIdentityRow paints a panel head's persona line from the pane's
// display identity. The merged and folded heads share it.
func (a *App) termIdentityRow(c *ui.Context, tk theme, sz metrics, tv *term.View, ink ui.Color) {
	per := a.panePersona(tv)
	terminal.IdentityRow(c, terminal.Chrome{Theme: tk, Metrics: sz}, terminal.Identity{
		Icon: per.icon, IconInk: personaInk(per, ink),
		Name: a.paneName(tv), NameInk: ink,
		Dir: a.paneDir(tv), DirInk: ink, DirLabel: true,
	})
}

// termPaneFace paints one shell's face. A lone shell is one paper with no
// pane head (the panel head above is its header); a split leaf is a paper
// with its identity head and verbs. The pty canvas and the find bar are
// render callbacks, so the view package never sees a TermView.
func (a *App) termPaneFace(c *ui.Context, p *termPane, tk theme, sz metrics) {
	tv := p.tv
	if tv == nil {
		return
	}
	tv.SetChrome(term.Chrome{
		Accent: tk.Accent, AccentBorder: tk.AccentBorder, HairlineStrong: tk.HairlineStrong,
		BlockRadius: sz.BlockRadius, HairlineW: sz.HairlineW,
		OpenURL: a.openExternalURL,
	})
	ch := terminal.Chrome{Theme: tk, Metrics: sz}
	body := func(cc *ui.Context) { tv.View(cc).Fill() }
	leaves := termLeaves(a.termRoot)
	if len(leaves) <= 1 {
		// One shell: the canvas rounds at the card clip and takes the body.
		tv.SetCanvasRadius(sz.BlockRadius - sz.HairlineW)
		terminal.SoloPane(c, ch, terminal.PaneHost{
			ID: p.id, Paper: tv.Theme.BG,
			Exited:  tv.Exited.Load(),
			Body:    body,
			Restart: func() { a.restartTermPane(p) },
		})
		return
	}
	// A split: the paper's own clip rounds the canvas; no second arc in it.
	tv.SetCanvasRadius(0)
	per := a.panePersona(tv)
	focused := a.termFocus == p || (a.termFocus == nil && firstTermLeaf(a.termRoot) == p)
	terminal.SplitPane(c, ch, terminal.PaneHost{
		ID: p.id, Icon: per.icon, IconInk: per.ink,
		Name: a.paneName(tv), Dir: a.paneDir(tv),
		Paper: tv.Theme.BG, Ink: tv.Theme.FG,
		Focused: focused, Exited: tv.Exited.Load(), Exit: tv.ExitMark(),
		CanSplit:   len(leaves) < termMaxPanes,
		SearchOpen: tv.SearchOpenNow,
		Body:       body,
		Find: func(cc *ui.Context, anchor ui.Element) {
			a.termSearchFloat(cc, tk, sz, tv, anchor, sz.HeadBtn)
		},
		SplitRight: func() { a.splitTermPane(p, termAxisCols) },
		SplitDown:  func() { a.splitTermPane(p, termAxisRows) },
		ToggleSearch: func() {
			a.setTermFocus(p)
			if tv.SearchOpenNow() {
				tv.CloseSearch()
			} else {
				tv.OpenSearch()
			}
		},
		Close:   func() { a.closeTermPane(p) },
		Restart: func() { a.restartTermPane(p) },
	})
}
