package serow

// term_wire.go is the terminal view's wiring point: it turns the app's
// sessions into the package's tab rows and hands the strip its state and
// verbs, and it builds the pane face's display facts and callbacks. The
// pane tree, the pty lifecycle and the keyboard routing stay in the app.

import (
	"github.com/antgroup/hugescm/internal/serow/term"
	"github.com/antgroup/hugescm/internal/serow/ui/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// terminalTabBar paints the terminal form's session strip in the title
// band.
func (a *App) terminalTabBar(tk theme, sz metrics) {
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
	if a.termTabSc == nil {
		// A partial view (a test harness) may build the strip before the
		// window's scroll states are made.
		a.termTabSc = ui.NewScrollState()
	}
	if a.termTabEditText == nil {
		a.termTabEditText = ui.NewSignal("")
	}
	editFocus := a.termTabEditFocus
	a.termTabEditFocus = false
	editing := -1
	if a.termTabEdit > 0 && a.termTabEdit <= len(a.termTabSet) {
		editing = a.termTabEdit - 1
	}
	terminal.TabStrip(terminal.Chrome{Theme: tk, Metrics: sz}, terminal.Host{
		Tabs:         tabs,
		Active:       &a.termTabActive,
		Scroll:       a.termTabSc,
		Reveal:       &a.termTabReveal,
		Editing:      editing,
		EditText:     a.termTabEditText,
		EditFocus:    editFocus,
		NewTab:       a.newTermTab,
		Menu:         a.termMenu,
		Activate:     a.activateTermTab,
		Close:        a.closeTermTab,
		MoveTab:      a.moveTermTab,
		StartRename:  a.startTermTabRename,
		CommitRename: a.commitTermTabRename,
		CancelRename: a.cancelTermTabRename,
	})
}

// termIdentityRow paints a panel head's persona line from the pane's
// display identity. The merged and folded heads share it.
func (a *App) termIdentityRow(tk theme, sz metrics, tv *term.View, ink s.Color) {
	per := a.panePersona(tv)
	terminal.IdentityRow(terminal.Chrome{Theme: tk, Metrics: sz}, terminal.Identity{
		Icon: per.icon, IconInk: personaInk(per, ink),
		Name: a.paneName(tv), NameInk: ink,
		Dir: a.paneDir(tv), DirInk: ink, DirLabel: true,
	})
}

// termPaneFace paints one shell's face. A lone shell is one paper with no
// pane head (the panel head above is its header); a split leaf is a paper
// with its identity head and verbs. The pty canvas and the find bar are
// render callbacks, so the view package never sees a term.View.
func (a *App) termPaneFace(p *termPane, tk theme, sz metrics) {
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
	body := func() { tv.View().Style(s.Width(s.Fill), s.Height(s.Fill)) }
	leaves := termLeaves(a.termRoot)
	if len(leaves) <= 1 {
		// One shell: the canvas rounds at the card clip and takes the body.
		tv.SetCanvasRadius(sz.BlockRadius - sz.HairlineW)
		terminal.SoloPane(ch, terminal.PaneHost{
			ID: p.id, Paper: tv.Theme.BG,
			Exited: tv.Exited.Load(), KeepOutput: p.task != nil,
			Body:    body,
			Restart: func() { a.restartTermPane(p) },
		})
		return
	}
	// A split: the paper's own clip rounds the canvas; no second arc in it.
	tv.SetCanvasRadius(0)
	per := a.panePersona(tv)
	focused := a.termFocus == p || (a.termFocus == nil && firstTermLeaf(a.termRoot) == p)
	var toggleFloat func()
	if a.surface == surfaceTerminal || a.surface == surfaceFull {
		toggleFloat = func() { a.togglePaneFloat(p) }
	}
	restartLabel := "Restart shell"
	if p.task != nil {
		restartLabel = "Restart Task"
	}
	terminal.SplitPane(ch, terminal.PaneHost{
		ID: p.id, Icon: per.icon, IconInk: per.ink,
		Name: a.paneName(tv), Dir: a.paneDir(tv),
		Paper: tv.Theme.BG, Ink: tv.Theme.FG,
		Focused: focused, Exited: tv.Exited.Load(), Exit: tv.ExitMark(),
		KeepOutput: p.task != nil,
		CanSplit:   len(a.tabTermLeaves()) < termMaxPanes && a.zoomedTermPane() == nil,
		Maximized:  a.zoomedTermPane() == p,
		SearchOpen: tv.SearchOpenNow,
		Keys: terminal.PaneKeys{
			SplitRight: a.keyHint("split_right"),
			SplitDown:  a.keyHint("split_down"),
			Float:      a.keyHint("float_pane"),
			Zoom:       a.keyHint("zoom_pane"),
			Search:     a.keyHint("terminal_search"),
			Close:      a.keyHint("close_pane"),
		},
		Body: body,
		Find: func(anchor ui.Element) {
			a.termSearchFloat(tk, sz, tv, anchor, sz.HeadBtn)
		},
		SplitRight:     func() { a.splitTermPane(p, termAxisCols) },
		SplitDown:      func() { a.splitTermPane(p, termAxisRows) },
		ToggleFloat:    toggleFloat,
		ToggleMaximize: func() { a.toggleTermPaneZoom(p) },
		ToggleSearch: func() {
			a.setTermFocus(p)
			if tv.SearchOpenNow() {
				tv.CloseSearch()
			} else {
				tv.OpenSearch()
			}
		},
		Close:        func() { a.closeTermPane(p) },
		Restart:      func() { a.restartTermPane(p) },
		RestartLabel: restartLabel,
	})
}
