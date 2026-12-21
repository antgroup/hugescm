package files

// dialog.go draws the file-op name/path dialog and the Files head's
// create menu.

import (
	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// NewButton is the Files head's ghost create verb with its menu.
func NewButton(ch Chrome, h NewButtonHost) {
	tk, sz := ch.Theme, ch.Metrics
	btn := ui.ButtonBase().Key("files-new").
		Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS), chrome.HoverFace(tk)).
		Label(i18n.T("New file or folder"))
	btn.Children(func() { chrome.IconEl("plus-sign", sz.Icon, tk.Muted) })
	btn.PopoverMenuButton(func(m *ui.Menu) {
		m.Item(i18n.T("New File…")).OnClick(h.NewFile)
		m.Item(i18n.T("New Folder…")).OnClick(h.NewFolder)
	})
}

// FileOpDialog draws the name/path dialog. Enter submits, Esc rides the
// backdrop, and a failure stays inline in the dialog.
func FileOpDialog(ch Chrome, h FileOpHost) {
	if h.Open == nil {
		return
	}
	tk, sz := ch.Theme, ch.Metrics
	ui.DialogBase(h.Open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(ch.Scrim))
		chrome.FloatShell(tk, sz, h.Title).Style(s.Width(chrome.FloatPanelW), s.Gap(sz.Small)).Children(func() {
			chrome.CapsTitle(tk, sz, h.Title)
			i18n.Text(h.Hint).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted),
				s.NoShrink(true), s.MaxLines(2))
			_, in := chrome.FloatSearch(tk, sz, h.Text, h.Placeholder)
			in.OnChange(func() {
				// A typed correction retires the previous refusal.
				if h.Err != "" {
					h.ClearError()
					h.Invalidate()
				}
			})
			in.OnKey(func(ev ui.KeyEvent) bool {
				if ev.Mods != 0 || ev.Key != ui.KeyEnter {
					return false
				}
				h.Submit()
				return true
			})
			if h.Err != "" {
				i18n.Text(h.Err).Style(s.FontSize(sz.BodySize),
					s.TextColor(tk.DeleText), s.MaxLines(3))
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(sz.Gap)).Children(func() {
				ui.Spacer().Style(s.Grow(1))
				cancel := ui.ButtonBase().Key("file-op-cancel").
					Style(s.Height(sz.InputH), s.NoShrink(true), s.Radius(sz.ControlRadius), chrome.HoverFace(tk)).
					Role(ui.RoleButton).Label(i18n.T("Cancel"))
				cancel.Children(func() {
					i18n.Text("Cancel").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
				})
				cancel.OnClick(func() {
					h.Open.Set(false)
				})
				commit := ui.ButtonBase().Key("file-op-commit").
					Style(s.Height(sz.InputH), s.NoShrink(true), s.Radius(sz.ControlRadius), s.Background(tk.Accent)).
					Role(ui.RoleButton).Label(h.Commit)
				commit.Children(func() {
					i18n.Text(h.Commit).Style(s.FontSize(sz.BodySize), s.TextColor(tk.OnAccent))
				})
				commit.OnClick(func() {
					h.Submit()
				})
			})
		})
	})
}
