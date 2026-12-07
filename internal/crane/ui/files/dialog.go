package files

// dialog.go draws the file-op name/path dialog and the Files head's
// create menu.

import (
	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/egoist/mygo/ui"
)

// NewButton is the Files head's ghost create verb with its menu.
func NewButton(c *ui.Context, ch Chrome, h NewButtonHost) {
	tk, sz := ch.Theme, ch.Metrics
	btn := ui.ButtonBase(c.Key("files-new")).
		Size(sz.HeadBtn, sz.HeadBtn).Shrink(0).Center().
		Radius(sz.RadiusS).Label(i18n.T("New file or folder"))
	btn.Background(chrome.HoverFace(btn, btn.Hovered(), tk))
	btn.Children(func() { chrome.IconEl(c, "plus-sign", sz.Icon, tk.Muted) })
	btn.PopoverMenuButton(func(m *ui.Menu) {
		if m.Item(i18n.T("New File…")).Chosen() {
			h.NewFile()
		}
		if m.Item(i18n.T("New Folder…")).Chosen() {
			h.NewFolder()
		}
	})
}

// FileOpDialog draws the name/path dialog. Enter submits, Esc rides the
// backdrop, and a failure stays inline in the dialog.
func FileOpDialog(c *ui.Context, ch Chrome, h FileOpHost) {
	if h.Open == nil || !*h.Open {
		return
	}
	tk, sz := ch.Theme, ch.Metrics
	ui.DialogBase(c, h.Open, func(backdrop, panel ui.Element) {
		backdrop.Background(ch.Scrim)
		chrome.FloatShell(c, tk, sz, h.Title).Width(chrome.FloatPanelW).Gap(sz.Small).Children(func() {
			chrome.CapsTitle(c, tk, sz, h.Title)
			i18n.Text(c, h.Hint).FontSize(sz.BodySize).TextColor(tk.Muted).
				Shrink(0).MaxLines(2)
			_, in := chrome.FloatSearch(c, tk, sz, h.Text, h.Placeholder)
			in.OnChange(func() {
				// A typed correction retires the previous refusal.
				if h.Err != "" {
					h.ClearError()
					h.Invalidate()
				}
			})
			in.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind != ui.InputKeyDown || ev.Mods != 0 {
					return false
				}
				if ev.Key == ui.KeyEnter {
					h.Submit()
					return true
				}
				return false
			})
			if h.Err != "" {
				i18n.Text(c, h.Err).FontSize(sz.BodySize).
					TextColor(tk.DeleText).MaxLines(3)
			}
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(sz.Gap).Children(func() {
				ui.Spacer(c).Grow(1)
				cancel := ui.ButtonBase(c.Key("file-op-cancel")).Height(sz.InputH).
					Shrink(0).Radius(sz.ControlRadius).Role(ui.RoleButton).Label(i18n.T("Cancel"))
				cancel.Background(chrome.HoverFace(cancel, cancel.Hovered(), tk))
				cancel.Children(func() {
					i18n.Text(c, "Cancel").FontSize(sz.BodySize).TextColor(tk.Muted)
				})
				if cancel.Clicked() {
					*h.Open = false
				}
				commit := ui.ButtonBase(c.Key("file-op-commit")).Height(sz.InputH).
					Shrink(0).Radius(sz.ControlRadius).Role(ui.RoleButton).
					Label(h.Commit)
				commit.Background(tk.Accent)
				commit.Children(func() {
					i18n.Text(c, h.Commit).FontSize(sz.BodySize).
						TextColor(tk.OnAccent)
				})
				if commit.Clicked() {
					h.Submit()
				}
			})
		})
	})
}
