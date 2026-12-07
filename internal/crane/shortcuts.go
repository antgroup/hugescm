package crane

// shortcuts.go is the keyboard cheat sheet: one dialog listing the actions
// the shell registers, grouped by the face they act on. It is a reading
// surface, not a dispatcher — every row's chord comes from the same
// resolved keymap the window registers, so a rebind shows up here.

import (
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/keymap"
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
	if a.helpOpen {
		a.helpOpen = false
	} else {
		if a.ccOpen {
			a.ccReset()
		}
		if a.symbolOpen {
			a.symbolReset()
		}
		if a.searchOpen {
			a.searchReset()
		}
		a.helpOpen = true
	}
	a.invalidate()
}

// shortcutsDialog renders the centered cheat sheet.
func (a *App) shortcutsDialog(c *ui.Context) {
	if !a.helpOpen {
		return
	}
	tk := tokens(c.Theme().Dark)
	sz := sizes()
	ui.DialogBase(c, &a.helpOpen, func(backdrop, _ ui.Element) {
		backdrop.Background(scrimInk)
		chrome.FloatShell(c, tk, sz, i18n.T("Keyboard shortcuts")).Width(620).
			MaxHeight(560).Gap(sz.Small).Children(func() {
			ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Children(func() {
				chrome.CapsTitle(c, tk, sz, "Keyboard shortcuts")
				ui.Spacer(c).Grow(1)
				i18n.Text(c, "Esc to close").FontSize(sz.CapsSize).
					TextColor(tk.Ink).Shrink(0)
			})
			ui.Scroll(c).Grow(1).MinHeight(0).TrackScroll(&a.helpSc).Scrollbars(true).Children(func() {
				ui.Column(c).FillWidth().Children(func() {
					for gi, g := range a.shortcutGroups() {
						if gi > 0 {
							ui.Box(c).Height(sz.XS).Shrink(0)
						}
						chrome.CapsTitle(c, tk, sz, g.Title)
						for _, r := range g.Rows {
							ui.Row(c).FillWidth().Height(sz.RowH).Shrink(0).
								AlignItems(ui.Center).PaddingX(sz.XS).Children(func() {
								ui.Text(c, r.Action).FontSize(sz.BodySize).
									TextColor(tk.Muted).Shrink(1).MinWidth(0)
								ui.Spacer(c).Grow(1)
								ui.Text(c, r.Keys).FontSize(sz.BodySize).
									FontWeight(500).TextColor(tk.Ink).Shrink(0)
							})
						}
					}
					// Close the group list with a little air below the last row.
					ui.Box(c).Height(sz.Small).Shrink(0)
				})
			})
		})
	})
}
