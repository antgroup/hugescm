package editor

// facts.go holds the editor's status-bar facts. The app counts the
// diagnostics and picks their severity color; this file paints the chip.

import (
	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/egoist/mygo/ui"
)

// DiagnosticsFact paints the status bar's error/warning count: one alert
// glyph and the small-caps label in the severity color.
func DiagnosticsFact(c *ui.Context, ch Chrome, label string, color ui.Color) {
	sz := ch.Metrics
	ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(sz.XS).
		Label(i18n.T("Diagnostics: ") + label).Children(func() {
		chrome.IconEl(c, "alert-02", sz.Icon, color)
		i18n.Text(c, label).FontSize(sz.CapsSize).TextColor(color).
			Shrink(0).MaxLines(1)
	})
}
