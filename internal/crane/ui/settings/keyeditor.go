package settings

// keyeditor.go renders the one-line chord dialog. Validation and the
// keymap install stay in the app; the dialog edits the bound text.

import (
	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/egoist/mygo/ui"
)

// keyEditor is the one-line chord dialog.
func keyEditor(c *ui.Context, ch Chrome, h *Host) {
	ke := h.Key
	if ke.Open == nil || !*ke.Open {
		return
	}
	tk, sz := ch.Theme, ch.Metrics
	ui.DialogBase(c, ke.Open, func(backdrop, panel ui.Element) {
		backdrop.Background(ch.Scrim)
		_ = panel
		chrome.FloatShell(c, tk, sz, i18n.T("Edit shortcut")).Width(460).Gap(sz.Gap).Children(func() {
			i18n.Text(c, ke.Label).FontSize(sz.TitleSize).
				FontWeight(600).TextColor(tk.Ink)
			i18n.Text(c, "Type the key combination, for example Cmd+Shift+P. Leave it empty to disable the action.").
				FontSize(sz.BodySize).TextColor(tk.Muted).MaxLines(3)
			var in ui.Element
			field(c, ch, func() bool { return in.Focused() }, func() {
				in = ui.TextInput(c, ke.Text).Fill().Height(sz.InputH).
					BorderWidth(0).Background(ui.Transparent).
					Placeholder("Cmd+Shift+P").Label(i18n.T("Shortcut chord")).
					OnSubmit(func() { ke.Save(false) })
			})
			if ke.Err != "" {
				i18n.Text(c, ke.Err).FontSize(sz.BodySize).
					TextColor(tk.DeleText).MaxLines(3)
			}
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(sz.Gap).Children(func() {
				reset := ui.ButtonBase(c.Key("keymap-editor-reset")).Height(sz.InputH).
					Shrink(0).Radius(sz.ControlRadius).Role(ui.RoleButton).
					Label("Restore the default shortcut")
				reset.Background(chrome.HoverFace(reset, reset.Hovered(), tk))
				reset.Children(func() {
					i18n.Text(c, "Use default").FontSize(sz.BodySize).TextColor(tk.Muted)
				})
				if reset.Clicked() {
					ke.Save(true)
				}
				ui.Spacer(c).Grow(1)
				cancel := ui.ButtonBase(c.Key("keymap-editor-cancel")).Height(sz.InputH).
					Shrink(0).Radius(sz.ControlRadius).Role(ui.RoleButton).
					Label("Cancel shortcut edit")
				cancel.Background(chrome.HoverFace(cancel, cancel.Hovered(), tk))
				cancel.Children(func() {
					i18n.Text(c, "Cancel").FontSize(sz.BodySize).TextColor(tk.Muted)
				})
				if cancel.Clicked() {
					ke.Cancel()
				}
				save := ui.ButtonBase(c.Key("keymap-editor-save")).Height(sz.InputH).
					Shrink(0).Radius(sz.ControlRadius).Role(ui.RoleButton).
					Label("Save shortcut")
				save.Background(tk.Accent)
				save.Children(func() {
					i18n.Text(c, "Save").FontSize(sz.BodySize).TextColor(tk.OnAccent)
				})
				if save.Clicked() {
					ke.Save(false)
				}
			})
		})
	})
}
