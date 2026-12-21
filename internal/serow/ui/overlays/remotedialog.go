package overlays

// remotedialog.go renders the remotes dialog: the configured remotes
// with their remove verbs, and the two-field form that adds one.

import (
	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// RemoteRow is one configured remote's display line.
type RemoteRow struct {
	Name string
	URL  string
}

// RemoteDialogHost is one frame's remotes dialog data and verbs.
type RemoteDialogHost struct {
	Open       *ui.Signal[bool]
	Name       *ui.Signal[string]
	URL        *ui.Signal[string]
	Rows       []RemoteRow
	Err        string
	Editing    string // remote row showing the inline URL editor
	EditURL    *ui.Signal[string]
	Add        func()
	Remove     func(name string)
	Fetch      func(name string)
	Edit       func(name, url string)
	CancelEdit func()
	SaveEdit   func()
	ClearError func()
	Invalidate func()
}

// RemoteDialog draws the remotes dialog. Enter in the URL field adds;
// a backend refusal stays inline once the app sets Err and rebuilds.
func RemoteDialog(ch Chrome, h RemoteDialogHost) {
	if h.Open == nil {
		return
	}
	tk, sz := ch.Theme, ch.Metrics
	ui.DialogBase(h.Open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(ch.Scrim))
		chrome.FloatShell(tk, sz, "Remotes").Style(s.Width(chrome.FloatPanelW), s.Gap(sz.Small)).Children(func() {
			chrome.CapsTitle(tk, sz, "Remotes")
			i18n.Text("Remotes configured for this repository.").Style(
				s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.NoShrink(true), s.MaxLines(2))
			if len(h.Rows) == 0 {
				i18n.Text("No remotes configured.").Style(
					s.FontSize(sz.BodySize), s.TextColor(tk.Faint), s.NoShrink(true), s.MaxLines(1))
			}
			for _, row := range h.Rows {
				if h.Editing == row.Name && h.EditURL != nil {
					ui.Row().Style(s.Width(s.Fill), s.Height(sz.FloatRowH), s.Align(s.Center),
						s.Gap(sz.XS), s.Padding(0, sz.Gap), s.Radius(sz.SheetRadius), chrome.RowFace(tk, false)).Children(func() {
						chrome.IconEl("git-branch", sz.Icon, tk.Muted)
						ui.Text(row.Name).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink),
							s.NoShrink(true), s.MaxLines(1))
						_, urlIn := chrome.FloatFocusField(tk, sz, h.EditURL, "Remote URL…", true)
						urlIn.OnChange(func() {
							if h.Err != "" {
								h.ClearError()
								h.Invalidate()
							}
						})
						urlIn.OnKey(func(ev ui.KeyEvent) bool {
							if ev.Mods != 0 || ev.Key != ui.KeyEnter {
								return false
							}
							h.SaveEdit()
							return true
						})
						save := ui.ButtonBase().Key("remote-edit-save-"+row.Name).
							Style(s.Height(sz.InputH), s.NoShrink(true), s.Padding(0, sz.Gap), s.Radius(sz.ControlRadius), s.Background(tk.Accent)).
							Role(ui.RoleButton).Label(i18n.T("Save"))
						save.Children(func() {
							i18n.Text("Save").Style(s.FontSize(sz.BodySize), s.TextColor(tk.OnAccent))
						})
						save.OnClick(func() { h.SaveEdit() })
						cancel := ui.ButtonBase().Key("remote-edit-cancel-"+row.Name).
							Style(s.Height(sz.InputH), s.NoShrink(true), s.Padding(0, sz.Gap), s.Radius(sz.ControlRadius), chrome.HoverFace(tk)).
							Role(ui.RoleButton).Label(i18n.T("Cancel"))
						cancel.Children(func() {
							i18n.Text("Cancel").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
						})
						cancel.OnClick(func() { h.CancelEdit() })
					})
					continue
				}
				ui.Row().Style(s.Width(s.Fill), s.Height(sz.FloatRowH), s.Align(s.Center),
					s.Gap(sz.XS), s.Padding(0, sz.Gap), s.Radius(sz.SheetRadius), chrome.RowFace(tk, false)).Children(func() {
					chrome.IconEl("git-branch", sz.Icon, tk.Muted)
					ui.Text(row.Name).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink),
						s.NoShrink(true), s.MaxLines(1))
					ui.Text(row.URL).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted),
						s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
					ui.Spacer().Style(s.Grow(1))
					if h.Fetch != nil {
						btn := ui.ButtonBase().Key("remote-fetch-"+row.Name).
							Style(s.Width(sz.Check), s.Height(sz.Check), s.NoShrink(true), s.Radius(sz.RadiusS),
								s.Align(s.Center), s.Justify(s.Center)).
							Role(ui.RoleButton).Label(i18n.Sprintf("Fetch remote %s", row.Name))
						btn.Style(chrome.HoverFace(tk))
						btn.Children(func() { chrome.IconEl("arrow-reload-horizontal", sz.Icon, tk.Faint) })
						btn.OnClick(func() { h.Fetch(row.Name) })
					}
					if h.Edit != nil {
						btn := ui.ButtonBase().Key("remote-edit-"+row.Name).
							Style(s.Width(sz.Check), s.Height(sz.Check), s.NoShrink(true), s.Radius(sz.RadiusS),
								s.Align(s.Center), s.Justify(s.Center)).
							Role(ui.RoleButton).Label(i18n.Sprintf("Edit remote URL %s", row.Name))
						btn.Style(chrome.HoverFace(tk))
						btn.Children(func() { chrome.IconEl("edit-02", sz.Icon, tk.Faint) })
						btn.OnClick(func() { h.Edit(row.Name, row.URL) })
					}
					btn := ui.ButtonBase().Key("remote-remove-"+row.Name).
						Style(s.Width(sz.Check), s.Height(sz.Check), s.NoShrink(true), s.Radius(sz.RadiusS),
							s.Align(s.Center), s.Justify(s.Center)).
						Role(ui.RoleButton).Label(i18n.Sprintf("Remove remote %s", row.Name))
					btn.Style(chrome.HoverFace(tk))
					btn.Children(func() { chrome.IconEl("delete-put-back", sz.Icon, tk.Faint) })
					btn.OnClick(func() { h.Remove(row.Name) })
				})
			}
			ui.Box().Style(s.Height(sz.XS), s.NoShrink(true))
			chrome.CapsTitle(tk, sz, "Add remote")
			_, nameIn := chrome.FloatSearch(tk, sz, h.Name, "Remote name…")
			nameIn.OnChange(func() {
				if h.Err != "" {
					h.ClearError()
					h.Invalidate()
				}
			})
			_, urlIn := chrome.FloatField(tk, sz, h.URL, "Remote URL…", false)
			urlIn.OnChange(func() {
				if h.Err != "" {
					h.ClearError()
					h.Invalidate()
				}
			})
			urlIn.OnKey(func(ev ui.KeyEvent) bool {
				if ev.Mods != 0 || ev.Key != ui.KeyEnter {
					return false
				}
				h.Add()
				return true
			})
			if h.Err != "" {
				i18n.Text(h.Err).Style(s.FontSize(sz.BodySize), s.TextColor(tk.DeleText), s.MaxLines(3))
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(sz.Gap)).Children(func() {
				ui.Spacer().Style(s.Grow(1))
				closeBtn := ui.ButtonBase().Key("remote-dialog-close").
					Style(s.Height(sz.InputH), s.NoShrink(true), s.Padding(0, sz.Gap), s.Radius(sz.ControlRadius), chrome.HoverFace(tk)).
					Role(ui.RoleButton).Label(i18n.T("Close"))
				closeBtn.Children(func() {
					i18n.Text("Close").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
				})
				closeBtn.OnClick(func() { h.Open.Set(false) })
				addBtn := ui.ButtonBase().Key("remote-dialog-add").
					Style(s.Height(sz.InputH), s.NoShrink(true), s.Padding(0, sz.Gap), s.Radius(sz.ControlRadius), s.Background(tk.Accent)).
					Role(ui.RoleButton).Label(i18n.T("Add remote"))
				addBtn.Children(func() {
					i18n.Text("Add remote").Style(s.FontSize(sz.BodySize), s.TextColor(tk.OnAccent))
				})
				addBtn.OnClick(func() { h.Add() })
			})
		})
	})
}
