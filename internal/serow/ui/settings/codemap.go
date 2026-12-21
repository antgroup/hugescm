package settings

// codemap.go renders the Font Fallback Map modal: staged range/family
// rows with add/remove, validation error and Save/Cancel.

import (
	"strconv"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func codeMapEditor(ch Chrome, h *Host) {
	cm := h.CodeMap
	if cm.Open == nil {
		return
	}
	tk, sz := ch.Theme, ch.Metrics
	ui.DialogBase(cm.Open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(ch.Scrim))
		_ = panel
		chrome.FloatShell(tk, sz, "Codepoint Map editor").Style(s.Width(560), s.Gap(sz.Gap)).Children(func() {
			i18n.Text("Font Fallback Map").Style(s.FontSize(sz.TitleSize), s.FontWeight(600), s.TextColor(tk.Ink))
			ui.Row().Style(s.Width(s.Fill), s.Height(24), s.Align(s.Center), s.Gap(sz.Gap)).Children(func() {
				i18n.Text("Range").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.Grow(1))
				i18n.Text("Family").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.Grow(1))
				ui.Box().Style(s.Width(72), s.NoShrink(true))
			})
			for i, r := range cm.Rows {
				row := r
				ui.Row().Style(s.Width(s.Fill), s.Height(FieldH+4), s.NoShrink(true), s.Align(s.Center), s.Gap(sz.Gap)).Children(func() {
					var rngIn, famIn ui.Element
					chrome.InputFace(tk, sz, func() bool { return rngIn.Focused() }).
						Style(s.Height(FieldH), s.NoShrink(true), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
						rngIn = ui.TextInput(row.Range).
							Placeholder("U+XXXX-U+YYYY").Style(s.Width(s.Fill), s.Height(FieldH), s.BorderWidth(0), s.Background(s.Transparent)).
							Label(i18n.Sprintf("Range for mapping %d", i+1))
					})
					chrome.InputFace(tk, sz, func() bool { return famIn.Focused() }).
						Style(s.Height(FieldH), s.NoShrink(true), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
						famIn = ui.TextInput(row.Family).
							Placeholder("Family").Style(s.Width(s.Fill), s.Height(FieldH), s.BorderWidth(0), s.Background(s.Transparent)).
							Label(i18n.Sprintf("Family for mapping %d", i+1))
					})
					del := ui.ButtonBase().Key("codemap-del-"+strconv.Itoa(i)).
						Style(s.Width(72), s.Height(FieldH), s.NoShrink(true), s.Radius(sz.ControlRadius)).
						Role(ui.RoleButton).Label(i18n.Sprintf("Remove mapping %d", i+1))
					del.Style(chrome.HoverFace(tk))
					del.Children(func() {
						i18n.Text("Remove").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
					})
					del.OnClick(func() {
						if cm.Del != nil {
							cm.Del(i)
						}
					})
				})
			}
			add := ui.ButtonBase().Key("codemap-add").
				Style(s.Height(FieldH), s.NoShrink(true), s.Radius(sz.ControlRadius), chrome.HoverFace(tk)).Role(ui.RoleButton).
				Label(i18n.T("Add mapping"))
			add.Children(func() {
				i18n.Text("+ Add mapping").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
			})
			add.OnClick(func() {
				if cm.Add != nil {
					cm.Add()
				}
			})
			if cm.Err != "" {
				i18n.Text(cm.Err).Style(s.FontSize(sz.BodySize), s.TextColor(tk.DeleText), s.MaxLines(3))
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(sz.Gap)).Children(func() {
				ui.Spacer().Style(s.Grow(1))
				cancel := ui.ButtonBase().Key("codemap-cancel").Style(s.Height(FieldH), s.NoShrink(true), s.Radius(sz.ControlRadius), s.Padding(0, 12, 0, 12), chrome.HoverFace(tk)).Role(ui.RoleButton).
					Label(i18n.T("Cancel codepoint map edit"))
				cancel.Children(func() {
					i18n.Text("Cancel").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
				})
				cancel.OnClick(func() {
					if cm.Cancel != nil {
						cm.Cancel()
					}
				})
				save := ui.ButtonBase().Key("codemap-save").Style(s.Height(FieldH), s.NoShrink(true), s.Radius(sz.ControlRadius), s.Padding(0, 12, 0, 12), s.Background(tk.Accent)).Role(ui.RoleButton).
					Label(i18n.T("Save codepoint map"))
				save.Children(func() {
					i18n.Text("Save").Style(s.FontSize(sz.BodySize), s.TextColor(tk.OnAccent))
				})
				save.OnClick(func() {
					if cm.Save != nil {
						cm.Save()
					}
				})
			})
		})
	})
}
