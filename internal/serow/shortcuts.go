package serow

// shortcuts.go is the keyboard cheat sheet: one dialog listing the actions
// the shell registers, grouped by the face they act on. It is a reading
// surface, not a dispatcher — every row's chord comes from the same
// resolved keymap the window registers, so a rebind shows up here.

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/keymap"
)

// shortcutRow is one cheat-sheet line.
type shortcutRow struct {
	Action string
	Keys   string
}

// shortcutGroup is one titled block of rows.
type shortcutGroup struct {
	Title string
	Rows  []shortcutRow
}

// shortcutGroups is the cheat sheet's content, in reading order.
func (a *App) shortcutGroups() []shortcutGroup {
	var groups []shortcutGroup
	byGroup := map[string]int{}
	for _, act := range keymap.Catalog {
		gi, ok := byGroup[act.Group]
		if !ok {
			gi = len(groups)
			byGroup[act.Group] = gi
			groups = append(groups, shortcutGroup{Title: i18n.T(act.Group)})
		}
		groups[gi].Rows = append(groups[gi].Rows, shortcutRow{
			Action: i18n.T(act.Label),
			Keys:   a.keyLabel(act.ID),
		})
	}
	return groups
}

// shortcutsToggle opens or closes the cheat sheet, closing other floats.
func (a *App) shortcutsToggle() {
	if a.help.open.Peek() {
		a.help.open.Set(false)
	} else {
		if a.commandCenter.open.Peek() {
			a.ccReset()
		}
		if a.symbol.open.Peek() {
			a.symbolReset()
		}
		if a.search.open.Peek() {
			a.searchReset()
		}
		a.help.open.Set(true)
	}
	a.invalidate()
}

// shortcutsDialog renders the centered cheat sheet.
func (a *App) shortcutsDialog() {
	c := ui.Current()
	tk := tokens(bodyDark(c))
	sz := sizes()
	ui.DialogBase(a.help.open, func(backdrop, _ ui.Element) {
		backdrop.Style(s.Background(scrimInk))
		chrome.FloatShell(tk, sz, i18n.T("Keyboard shortcuts")).
			Style(s.Width(620), s.MaxHeight(560), s.Gap(sz.Small)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center)).Children(func() {
				chrome.CapsTitle(tk, sz, "Keyboard shortcuts")
				ui.Spacer().Style(s.Grow(1))
				i18n.Text("Esc to close").Style(s.FontSize(sz.CapsSize), s.TextColor(tk.Ink), s.NoShrink(true))
			})
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).TrackScroll(&a.help.scroll).Scrollbars(true).Children(func() {
				ui.Column().Style(s.Width(s.Fill)).Children(func() {
					for gi, g := range a.shortcutGroups() {
						if gi > 0 {
							ui.Box().Style(s.Height(sz.XS), s.NoShrink(true))
						}
						chrome.CapsTitle(tk, sz, g.Title)
						for _, r := range g.Rows {
							ui.Row().Style(s.Width(s.Fill), s.Height(sz.RowH), s.NoShrink(true), s.Align(s.Center), s.Padding(0, sz.XS, 0, sz.XS)).Children(func() {
								ui.Text(r.Action).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.Shrink(1), s.MinWidth(0))
								ui.Spacer().Style(s.Grow(1))
								ui.Text(r.Keys).Style(s.FontSize(sz.BodySize), s.FontWeight(500), s.TextColor(tk.Ink), s.NoShrink(true))
							})
						}
					}
					// Close the group list with a little air below the last row.
					ui.Box().Style(s.Height(sz.Small), s.NoShrink(true))
				})
			})
		})
	})
}
