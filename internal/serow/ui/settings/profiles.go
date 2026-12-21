package settings

// profiles.go renders the startup pane's profile card and the profile
// editor. The draft, validation and persistence stay in the app; the
// modal edits the app's bound fields in place.

import (
	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// profilesCard lists the named profiles; the row body pins the default,
// Edit opens the modal, Delete asks once. The element comes back for the
// Startup pane's anchor-card stretch.
func profilesCard(ch Chrome, h *Host) ui.Element {
	tk, sz := ch.Theme, ch.Metrics
	profiles := h.Profiles
	defIdx := 0
	for i := range profiles {
		if profiles[i].Name == h.DefaultProfile {
			defIdx = i
		}
	}
	el := card(ch, "Profiles", func() {
		if len(profiles) == 0 {
			i18n.Text("No profiles").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Faint), s.MaxLines(2))
		} else {
			visible := min(len(profiles), 5)
			height := float32(visible)*FieldH + float32(max(visible-1, 0))*sz.XS
			ui.ScrollView().Style(s.Height(height), s.Width(s.Fill)).TrackScroll(h.ProfilesScroll).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(sz.XS)).Children(func() {
					for i, p := range profiles {
						isDefault := i == defIdx
						profRow := ui.Row().Style(s.Width(s.Fill), s.Height(FieldH), s.Align(s.Center), s.Gap(sz.XS)).Label(i18n.T("Profile ") + p.Name)
						// secondary row verbs wait for hover or focus
						hover := ui.NewSignal(false)
						focus := ui.NewSignal(false)
						profRow.OnHover(hover.Set)
						profRow.OnFocus(focus.Set)
						profRow.Children(func() {
							body := ui.ButtonBase().Key("profile-"+p.Name).
								Style(s.Height(FieldH), s.Grow(1), s.Shrink(1), s.Radius(sz.ControlRadius)).
								Role(ui.RoleToggleButton).Checked(isDefault).Label(i18n.T("Use profile ") + p.Name)
							body.Style(chrome.RowFace(tk, isDefault))
							chrome.RowMark(body, isDefault, tk, sz)
							body.Children(func() {
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(sz.Gap), s.Padding(0, sz.Gap, 0, sz.Gap)).Children(func() {
									if p.Icon != "" {
										ink := tk.Muted
										if c, err := s.ParseHex(p.Color); err == nil {
											ink = c
										}
										chrome.PersonaEl(p.Icon, sz.Icon, ink)
									} else if c, err := s.ParseHex(p.Color); err == nil {
										ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(c), s.NoShrink(true))
									}
									ui.Text(p.Name).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.Shrink(1), s.MaxLines(1))
									hint := p.Shell
									if hint == "" {
										hint = "default shell"
									}
									i18n.Text(hint).Style(s.FontSize(sz.CardMeta), s.Font(ch.MonoFont), s.TextColor(tk.Faint), s.Grow(1), s.Shrink(1), s.MaxLines(1))
									if isDefault {
										i18n.Text("default").Style(s.FontSize(sz.CardMeta), s.Font(ch.MonoFont), s.TextColor(tk.Muted), s.NoShrink(true))
									}
								})
							})
							body.OnClick(func() {
								h.SetDefaultProfile(p.Name)
							})
							ui.Dynamic(func() {
								rowReveal := hover.Get() || focus.Get()
								chip(ch, "profile-edit-"+p.Name, "Edit", false, rowReveal, func() {
									h.Profile.OpenAt(i)
								})
								chip(ch, "profile-del-"+p.Name, "Delete", true, rowReveal, func() {
									h.Profile.AskDel(i)
								})
							})
						})
					}
				})
			})
		}
		add := ui.ButtonBase().Key("profile-add").Style(s.Width(s.Fill), s.Height(FieldH), s.NoShrink(true), s.Radius(sz.ControlRadius), s.Justify(s.Start), s.Padding(0, sz.Gap, 0, sz.Gap)).Role(ui.RoleButton).Label(i18n.T("New profile"))

		add.Style(chrome.HoverFace(tk))
		add.Children(func() {
			i18n.Text("+ New Profile").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
		})
		add.OnClick(func() {
			h.Profile.OpenAt(-1)
		})
	})
	return el
}

// profileEditor paints the edit modal: Name, Shell, Args, Startup dir
// and the Env lines, with Save/Cancel/Delete.
func profileEditor(ch Chrome, h *Host) {
	pe := h.Profile
	if pe.Open == nil {
		return
	}
	tk, sz := ch.Theme, ch.Metrics
	ui.DialogBase(pe.Open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(ch.Scrim))
		_ = panel
		chrome.FloatShell(tk, sz, "Profile editor").Style(s.Width(500), s.Gap(sz.Gap)).Children(func() {
			i18n.Text("Edit profile").Style(s.FontSize(sz.TitleSize), s.FontWeight(600), s.TextColor(tk.Ink))
			profileDialogRow(ch, "Name", func() {
				var in ui.Element
				field(ch, func() bool { return in.Focused() }, func() {
					in = ui.TextInput(pe.Name).
						Placeholder("Profile name").Style(s.Width(s.Fill), s.Height(FieldH), s.BorderWidth(0), s.Background(s.Transparent)).
						Label(i18n.T("Profile name"))
				})
			})
			profileDialogRow(ch, "Shell", func() {
				var in ui.Element
				field(ch, func() bool { return in.Focused() }, func() {
					in = ui.TextInput(pe.Shell).
						Placeholder("default shell").Style(s.Width(s.Fill), s.Height(FieldH), s.BorderWidth(0), s.Background(s.Transparent)).
						Label(i18n.T("Profile shell"))
				})
			})
			profileDialogRow(ch, "Args", func() {
				var in ui.Element
				field(ch, func() bool { return in.Focused() }, func() {
					in = ui.TextInput(pe.ArgsText).
						Placeholder("-l -i").Style(s.Width(s.Fill), s.Height(FieldH), s.BorderWidth(0), s.Background(s.Transparent)).
						Label(i18n.T("Profile args"))
				})
			})
			profileDialogRow(ch, "Icon", func() {
				var in ui.Element
				field(ch, func() bool { return in.Focused() }, func() {
					in = ui.TextInput(pe.Icon).
						Placeholder("terminal").Style(s.Width(s.Fill), s.Height(FieldH), s.BorderWidth(0), s.Background(s.Transparent)).
						Label(i18n.T("Profile icon"))
				})
			})
			profileDialogRow(ch, "Color", func() {
				var in ui.Element
				field(ch, func() bool { return in.Focused() }, func() {
					in = ui.TextInput(pe.Color).
						Placeholder("#5FD38D").Style(s.Width(s.Fill), s.Height(FieldH), s.BorderWidth(0), s.Background(s.Transparent)).
						Label(i18n.T("Profile color"))
				})
			})
			profileDialogRow(ch, "Startup dir", func() {
				cwd := cwdDisplay(pe.CWD.Peek())
				selectField(ch, "Profile startup dir", cwdOptions(pe.CWD.Peek()), ui.NewSignal(cwd), func(v string) {
					pe.CWD.Set(cwdWord(v))
				})
			})
			i18n.Text("Environment (KEY=VALUE, one per line)").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
			var env ui.Element
			fieldH(ch, 84, func() bool { return env.Focused() }, func() {
				env = ui.TextArea(pe.EnvText).Style(s.Width(s.Fill), s.Height(s.Fill), s.BorderWidth(0), s.Background(s.Transparent)).
					Label("Profile environment")
			})
			if pe.Err != "" {
				i18n.Text(pe.Err).Style(s.FontSize(sz.BodySize), s.TextColor(tk.DeleText), s.MaxLines(2))
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(sz.Gap)).Children(func() {
				if pe.Idx >= 0 {
					del := ui.ButtonBase().Key("profile-editor-delete").Style(s.Height(FieldH), s.NoShrink(true), s.Radius(sz.ControlRadius), s.Padding(0, 12, 0, 12)).Role(ui.RoleButton).Label(i18n.T("Delete profile"))
					del.Style(chrome.HoverFace(tk))
					del.Children(func() {
						i18n.Text("Delete").Style(s.FontSize(sz.BodySize), s.TextColor(tk.DeleText))
					})
					del.OnClick(func() {
						pe.Delete()
					})
				}
				ui.Spacer().Style(s.Grow(1))
				cancel := ui.ButtonBase().Key("profile-editor-cancel").Style(s.Height(FieldH), s.NoShrink(true), s.Radius(sz.ControlRadius), s.Padding(0, 12, 0, 12)).Role(ui.RoleButton).Label(i18n.T("Cancel profile edit"))
				cancel.Style(chrome.HoverFace(tk))
				cancel.Children(func() {
					i18n.Text("Cancel").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
				})
				cancel.OnClick(func() {
					pe.Cancel()
				})
				save := ui.ButtonBase().Key("profile-editor-save").Style(s.Height(FieldH), s.NoShrink(true), s.Radius(sz.ControlRadius), s.Padding(0, 12, 0, 12)).Role(ui.RoleButton).Label(i18n.T("Save profile"))
				save.Style(s.Background(tk.Accent))
				save.Children(func() {
					i18n.Text("Save").Style(s.FontSize(sz.BodySize), s.TextColor(tk.OnAccent))
				})
				save.OnClick(func() {
					pe.Save()
				})
			})
		})
	})
}

// profileDialogRow is one label/control line inside the profile modal.
func profileDialogRow(ch Chrome, label string, control func()) {
	tk, sz := ch.Theme, ch.Metrics
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.MinHeight(FieldH), s.Align(s.Center), s.Gap(sz.Gap)).Children(func() {
		i18n.Text(label).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.Width(96))
		ui.Column().Style(s.Grow(1), s.Shrink(1)).Children(control)
	})
}
