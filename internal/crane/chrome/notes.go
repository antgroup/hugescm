package chrome

// notes.go — the shared empty states, notes and prompts.

import (
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/tokens"
)

// FlatNote is the empty voice: one centered muted line over a flat base.
func FlatNote(c *ui.Context, text string, bg ui.Color, tk tokens.Theme, sz tokens.Metrics) {
	ui.Column(c).Fill().Grow(1).MinHeight(0).Center().
		Background(bg).Children(func() {
		i18n.Text(c, text).FontSize(sz.BodySize).TextColor(tk.Muted)
	})
}

// EmptyPrompt is the unified empty state with an optional action.
func EmptyPrompt(c *ui.Context, tk tokens.Theme, sz tokens.Metrics, text string, action func()) {
	ui.Column(c).Fill().Grow(1).MinHeight(0).Center().
		Padding(sz.Mid, sz.Pad).Gap(sz.Gap).Children(func() {
		i18n.Text(c, text).FontSize(sz.BodySize).TextColor(tk.Muted).
			TextAlign(ui.Center)
		if action != nil {
			action()
		}
	})
}

// RetryPrompt is the failure face: one line and its in-place retry verb.
func RetryPrompt(c *ui.Context, tk tokens.Theme, sz tokens.Metrics, text, key string, retry func()) {
	EmptyPrompt(c, tk, sz, text, func() {
		btn := ui.ButtonBase(c.Key(key)).Radius(sz.RadiusS).
			Padding(sz.XS, sz.Gap).Label(i18n.T("Retry"))
		btn.Background(HoverFace(btn, btn.Hovered(), tk))
		btn.Children(func() {
			i18n.Text(c, "Retry").FontSize(sz.BodySize).TextColor(tk.Muted)
		})
		if btn.Clicked() {
			retry()
		}
	})
}

// ListNote is a body's quiet note when there is nothing to list.
func ListNote(c *ui.Context, text string, tk tokens.Theme, sz tokens.Metrics) {
	i18n.Text(c, text).FontSize(sz.BodySize).TextColor(tk.Muted).
		Padding(sz.Mid, sz.Pad)
}
