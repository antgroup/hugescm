package overlays

// refdialog.go renders the create-branch / create-tag dialog at a
// commit: a name field, the branch switch or the tag's annotated option
// with its message field, an inline validation error and the Cancel /
// Create buttons.

import (
	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/tokens"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// RefDialogHost is one ref-create dialog's data and verbs.
type RefDialogHost struct {
	Open          *ui.Signal[bool]
	Text          *ui.Signal[string]
	SwitchNew     *ui.Signal[bool] // branch only: switch to the new branch
	Annotated     *ui.Signal[bool] // tag only: annotated rather than lightweight
	Message       *ui.Signal[string]
	Title         string
	Hint          string
	Placeholder   string
	Commit        string
	ShowSwitch    bool
	ShowAnnotated bool
	Err           string
	Submit        func()
	ClearError    func()
	Invalidate    func()
}

// RefDialog draws the name dialog. Enter submits; a failure stays inline
// once the app sets Err and rebuilds.
func RefDialog(ch Chrome, h RefDialogHost) {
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
			clearErr := func() {
				if h.Err != "" {
					h.ClearError()
					h.Invalidate()
				}
			}
			onEnter := func(ev ui.KeyEvent) bool {
				if ev.Mods != 0 || ev.Key != ui.KeyEnter {
					return false
				}
				h.Submit()
				return true
			}
			_, in := chrome.FloatSearch(tk, sz, h.Text, h.Placeholder)
			in.OnChange(clearErr)
			in.OnKey(onEnter)
			if h.ShowSwitch && h.SwitchNew != nil {
				refDialogCheckbox(tk, sz, "ref-dialog-switch", h.SwitchNew, "Switch to the new branch")
			}
			if h.ShowAnnotated && h.Annotated != nil && h.Message != nil {
				refDialogCheckbox(tk, sz, "ref-dialog-annotated", h.Annotated, "Annotated tag")
				ui.Show(h.Annotated.Get, func() {
					_, msg := chrome.FloatField(tk, sz, h.Message, "Tag message…", false)
					msg.OnChange(clearErr)
					msg.OnKey(onEnter)
				})
			}
			if h.Err != "" {
				i18n.Text(h.Err).Style(s.FontSize(sz.BodySize), s.TextColor(tk.DeleText), s.MaxLines(3))
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(sz.Gap)).Children(func() {
				ui.Spacer().Style(s.Grow(1))
				cancel := ui.ButtonBase().Key("ref-dialog-cancel").
					Style(s.Height(sz.InputH), s.NoShrink(true), s.Radius(sz.ControlRadius), chrome.HoverFace(tk)).
					Role(ui.RoleButton).Label(i18n.T("Cancel"))
				cancel.Children(func() {
					i18n.Text("Cancel").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
				})
				cancel.OnClick(func() { h.Open.Set(false) })
				commit := ui.ButtonBase().Key("ref-dialog-commit").
					Style(s.Height(sz.InputH), s.NoShrink(true), s.Radius(sz.ControlRadius), s.Background(tk.Accent)).
					Role(ui.RoleButton).Label(i18n.T(h.Commit))
				commit.Children(func() {
					i18n.Text(h.Commit).Style(s.FontSize(sz.BodySize), s.TextColor(tk.OnAccent))
				})
				commit.OnClick(func() { h.Submit() })
			})
		})
	})
}

// refDialogCheckbox renders one signal-bound check row with the filled
// face the dialog uses.
func refDialogCheckbox(tk tokens.Theme, sz tokens.Metrics, key string, sig *ui.Signal[bool], label string) ui.Element {
	tr := i18n.T(label)
	cb := ui.CheckboxBase(sig).Key(key).
		Style(s.Height(sz.InputH), s.NoShrink(true), s.Align(s.Center), s.Gap(sz.XS)).
		Label(tr)
	cb.Children(func() {
		ui.Dynamic(func() {
			on := sig.Get()
			face := ui.Row().Style(s.Width(sz.Check), s.Height(sz.Check), s.NoShrink(true),
				s.Radius(sz.RadiusS), s.Align(s.Center), s.Justify(s.Center))
			if on {
				face.Style(s.Background(tk.Ink))
				face.Children(func() {
					ui.Text("✓").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Surface))
				})
			} else {
				face.Style(s.BorderWidth(sz.HairlineW), s.BorderColor(tk.HairlineStrong))
			}
		})
		i18n.Text(tr).Style(s.FontSize(sz.BodySize),
			s.TextColor(tk.Ink), s.Shrink(1), s.MaxLines(1))
	})
	return cb
}
