package chrome

// notes.go — the shared empty states, notes and prompts.

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/tokens"
)

// FlatNote is the empty voice: one centered muted line over a flat base.
func FlatNote(tk tokens.Theme, sz tokens.Metrics, text string, bg s.Color) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0), s.Align(s.Center), s.Justify(s.Center), s.Background(bg)).Children(func() {
		i18n.Text(text).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
	})
}

// EmptyPrompt is the unified empty state with an optional action.
func EmptyPrompt(tk tokens.Theme, sz tokens.Metrics, text string, action func()) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0), s.Align(s.Center), s.Justify(s.Center), s.Padding(sz.Mid, sz.Pad), s.Gap(sz.Gap)).Children(func() {
		i18n.Text(text).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.TextAlign(s.Center))
		if action != nil {
			action()
		}
	})
}

// RetryPrompt is the failure face: one line and its in-place retry verb.
func RetryPrompt(tk tokens.Theme, sz tokens.Metrics, text, key string, retry func()) {
	EmptyPrompt(tk, sz, text, func() {
		btn := ui.ButtonBase().Key(key).Style(s.Radius(sz.RadiusS), s.Padding(sz.XS, sz.Gap), HoverFace(tk)).Label(i18n.T("Retry"))
		btn.Children(func() {
			i18n.Text("Retry").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
		})
		btn.OnClick(func() {
			retry()
		})
	})
}

// ListNote is a body's quiet note when there is nothing to list.
func ListNote(tk tokens.Theme, sz tokens.Metrics, text string) {
	i18n.Text(text).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.Padding(sz.Mid, sz.Pad))
}
