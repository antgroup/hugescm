package settings

// keyeditor.go renders the one-line chord dialog. Validation and the
// keymap install stay in the app; the dialog edits the bound text.

import (
	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// keyEditor is the one-line chord dialog.
func keyEditor(ch Chrome, h *Host) {
	ke := h.Key
	if ke.Open == nil {
		return
	}
	tk, sz := ch.Theme, ch.Metrics
	ui.DialogBase(ke.Open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(ch.Scrim))
		_ = panel
		chrome.FloatShell(tk, sz, i18n.T("Edit shortcut")).Style(s.Width(460), s.Gap(sz.Gap)).Children(func() {
			i18n.Text(ke.Label).Style(s.FontSize(sz.TitleSize),
				s.FontWeight(600), s.TextColor(tk.Ink))
			i18n.Text("Type the key combination, for example Cmd+Shift+P. Leave it empty to disable the action.").
				Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.MaxLines(3))
			var in ui.Element
			field(ch, func() bool { return in.Focused() }, func() {
				in = ui.TextInput(ke.Text).
					Placeholder("Cmd+Shift+P").
					OnSubmit(func() { ke.Save(false) }).Style(s.Width(s.Fill), s.Height(FieldH), s.BorderWidth(0), s.Background(s.Transparent)).
					Label(i18n.T("Shortcut chord"))

			})
			if ke.Err != "" {
				i18n.Text(ke.Err).Style(s.FontSize(sz.BodySize),
					s.TextColor(tk.DeleText), s.MaxLines(3))
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(sz.Gap)).Children(func() {
				reset := ui.ButtonBase().Key("keymap-editor-reset").Style(s.Height(FieldH), s.NoShrink(true), s.Radius(sz.ControlRadius), s.Padding(0, 12, 0, 12), chrome.HoverFace(tk)).Role(ui.RoleButton).
					Label("Restore the default shortcut")
				reset.Children(func() {
					i18n.Text("Use default").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
				})
				reset.OnClick(func() {
					ke.Save(true)
				})
				ui.Spacer().Style(s.Grow(1))
				cancel := ui.ButtonBase().Key("keymap-editor-cancel").Style(s.Height(FieldH), s.NoShrink(true), s.Radius(sz.ControlRadius), s.Padding(0, 12, 0, 12), chrome.HoverFace(tk)).Role(ui.RoleButton).
					Label("Cancel shortcut edit")
				cancel.Children(func() {
					i18n.Text("Cancel").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
				})
				cancel.OnClick(func() {
					ke.Cancel()
				})
				save := ui.ButtonBase().Key("keymap-editor-save").Style(s.Height(FieldH), s.NoShrink(true), s.Radius(sz.ControlRadius), s.Padding(0, 12, 0, 12), s.Background(tk.Accent)).Role(ui.RoleButton).
					Label("Save shortcut")
				save.Children(func() {
					i18n.Text("Save").Style(s.FontSize(sz.BodySize), s.TextColor(tk.OnAccent))
				})
				save.OnClick(func() {
					ke.Save(false)
				})
			})
		})
	})
}
