package settings

// profiles.go renders the startup pane's profile card and the profile
// editor. The draft, validation and persistence stay in the app; the
// modal edits the app's bound fields in place.

import (
	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/egoist/mygo/ui"
)

// profilesCard lists the named profiles; the row body pins the default,
// Edit opens the modal, Delete asks once. The element comes back for the
// Startup pane's anchor-card stretch.
func profilesCard(c *ui.Context, ch Chrome, h *Host) ui.Element {
	tk, sz := ch.Theme, ch.Metrics
	profiles := h.Profiles
	defIdx := 0
	for i := range profiles {
		if profiles[i].Name == h.DefaultProfile {
			defIdx = i
		}
	}
	el := card(c, ch, "Profiles", func() {
		if len(profiles) == 0 {
			i18n.Text(c, "No profiles").
				FontSize(sz.BodySize).TextColor(tk.Faint).MaxLines(2)
		} else {
			visible := min(len(profiles), 5)
			height := float32(visible)*sz.InputH + float32(max(visible-1, 0))*sz.XS
			ui.Scroll(c).Height(height).FillWidth().Children(func() {
				ui.Column(c).FillWidth().Gap(sz.XS).Children(func() {
					for i, p := range profiles {
						isDefault := i == defIdx
						profRow := ui.Row(c).FillWidth().Height(sz.InputH).AlignItems(ui.Center).
							Gap(sz.XS).Label(i18n.T("Profile ") + p.Name)
						// secondary row verbs wait for hover or focus
						rowReveal := profRow.Hovered() || profRow.FocusWithin()
						profRow.Children(func() {
							body := ui.ButtonBase(c.Key("profile-" + p.Name)).
								Height(sz.InputH).Grow(1).Shrink(1).Radius(sz.ControlRadius).
								Role(ui.RoleToggleButton).Checked(isDefault).Label(i18n.T("Use profile ") + p.Name)
							body.Background(chrome.RowFace(body, isDefault, tk))
							chrome.RowMark(body, isDefault, tk, sz)
							body.Children(func() {
								ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(sz.Gap).
									Padding(0, sz.Gap, 0, sz.Gap).Children(func() {
									i18n.Text(c, p.Name).FontSize(sz.BodySize).TextColor(tk.Ink).
										Shrink(1).MaxLines(1)
									hint := p.Shell
									if hint == "" {
										hint = "default shell"
									}
									i18n.Text(c, hint).FontSize(sz.CardMeta).Font(ch.MonoFont).
										TextColor(tk.Faint).Grow(1).Shrink(1).MaxLines(1)
									if isDefault {
										i18n.Text(c, "default").FontSize(sz.CardMeta).Font(ch.MonoFont).
											TextColor(tk.Muted).Shrink(0)
									}
								})
							})
							if body.Clicked() {
								h.SetDefaultProfile(p.Name)
							}
							chip(c, ch, "profile-edit-"+p.Name, "Edit", false, rowReveal, func() {
								h.Profile.OpenAt(i)
							})
							chip(c, ch, "profile-del-"+p.Name, "Delete", true, rowReveal, func() {
								h.Profile.AskDel(i)
							})
						})
					}
				})
			})
		}
		add := ui.ButtonBase(c.Key("profile-add")).FillWidth().Height(sz.InputH).
			Shrink(0).Radius(sz.ControlRadius).Role(ui.RoleButton).Label(i18n.T("New profile")).
			Justify(ui.Start).Padding(0, sz.Gap, 0, sz.Gap)
		add.Background(chrome.HoverFace(add, add.Hovered(), tk))
		add.Children(func() {
			i18n.Text(c, "+ New Profile").FontSize(sz.BodySize).TextColor(tk.Muted)
		})
		if add.Clicked() {
			h.Profile.OpenAt(-1)
		}
	})
	return el
}

// profileEditor paints the edit modal: Name, Shell, Args, Startup dir
// and the Env lines, with Save/Cancel/Delete.
func profileEditor(c *ui.Context, ch Chrome, h *Host) {
	pe := h.Profile
	if pe.Open == nil || !*pe.Open {
		return
	}
	tk, sz := ch.Theme, ch.Metrics
	ui.DialogBase(c, pe.Open, func(backdrop, panel ui.Element) {
		backdrop.Background(ch.Scrim)
		_ = panel
		chrome.FloatShell(c, tk, sz, "Profile editor").Width(500).Gap(sz.Gap).Children(func() {
			i18n.Text(c, "Edit profile").FontSize(sz.TitleSize).FontWeight(600).TextColor(tk.Ink)
			profileDialogRow(c, ch, "Name", func() {
				var in ui.Element
				field(c, ch, func() bool { return in.Focused() }, func() {
					in = ui.TextInput(c, pe.Name).Fill().Height(sz.InputH).
						BorderWidth(0).Background(ui.Transparent).
						Placeholder("Profile name").Label(i18n.T("Profile name"))
				})
			})
			profileDialogRow(c, ch, "Shell", func() {
				var in ui.Element
				field(c, ch, func() bool { return in.Focused() }, func() {
					in = ui.TextInput(c, pe.Shell).Fill().Height(sz.InputH).
						BorderWidth(0).Background(ui.Transparent).
						Placeholder("default shell").Label(i18n.T("Profile shell"))
				})
			})
			profileDialogRow(c, ch, "Args", func() {
				var in ui.Element
				field(c, ch, func() bool { return in.Focused() }, func() {
					in = ui.TextInput(c, pe.ArgsText).Fill().Height(sz.InputH).
						BorderWidth(0).Background(ui.Transparent).
						Placeholder("-l -i").Label(i18n.T("Profile args"))
				})
			})
			profileDialogRow(c, ch, "Startup dir", func() {
				cwd := cwdDisplay(*pe.Cwd)
				selectField(c, ch, "Profile startup dir", cwdOptions(*pe.Cwd), &cwd, func() {
					*pe.Cwd = cwdWord(cwd)
				})
			})
			i18n.Text(c, "Environment (KEY=VALUE, one per line)").FontSize(sz.BodySize).
				TextColor(tk.Muted)
			var env ui.Element
			fieldH(c, ch, 84, func() bool { return env.Focused() }, func() {
				env = ui.TextArea(c, pe.EnvText).Fill().
					BorderWidth(0).Background(ui.Transparent).
					Label("Profile environment")
			})
			if pe.Err != "" {
				i18n.Text(c, pe.Err).FontSize(sz.BodySize).TextColor(tk.DeleText).MaxLines(2)
			}
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(sz.Gap).Children(func() {
				if pe.Idx >= 0 {
					del := ui.ButtonBase(c.Key("profile-editor-delete")).Height(sz.InputH).
						Shrink(0).Radius(sz.ControlRadius).Role(ui.RoleButton).Label(i18n.T("Delete profile"))
					del.Background(chrome.HoverFace(del, del.Hovered(), tk))
					del.Children(func() {
						i18n.Text(c, "Delete").FontSize(sz.BodySize).TextColor(tk.DeleText)
					})
					if del.Clicked() {
						pe.Delete()
					}
				}
				ui.Spacer(c).Grow(1)
				cancel := ui.ButtonBase(c.Key("profile-editor-cancel")).Height(sz.InputH).
					Shrink(0).Radius(sz.ControlRadius).Role(ui.RoleButton).Label(i18n.T("Cancel profile edit"))
				cancel.Background(chrome.HoverFace(cancel, cancel.Hovered(), tk))
				cancel.Children(func() {
					i18n.Text(c, "Cancel").FontSize(sz.BodySize).TextColor(tk.Muted)
				})
				if cancel.Clicked() {
					pe.Cancel()
				}
				save := ui.ButtonBase(c.Key("profile-editor-save")).Height(sz.InputH).
					Shrink(0).Radius(sz.ControlRadius).Role(ui.RoleButton).Label(i18n.T("Save profile"))
				save.Background(tk.Accent)
				save.Children(func() {
					i18n.Text(c, "Save").FontSize(sz.BodySize).TextColor(tk.OnAccent)
				})
				if save.Clicked() {
					pe.Save()
				}
			})
		})
	})
}

// profileDialogRow is one label/control line inside the profile modal.
func profileDialogRow(c *ui.Context, ch Chrome, label string, control func()) {
	tk, sz := ch.Theme, ch.Metrics
	ui.Row(c).FillWidth().Shrink(0).MinHeight(sz.InputH).
		AlignItems(ui.Center).Gap(sz.Gap).Children(func() {
		i18n.Text(c, label).FontSize(sz.BodySize).TextColor(tk.Muted).Width(96)
		ui.Column(c).Grow(1).Shrink(1).Children(control)
	})
}
