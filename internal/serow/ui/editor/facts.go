package editor

// facts.go holds the editor's status-bar facts. The app counts the
// diagnostics and picks their severity color; this file paints the chip.

import (
	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// DiagnosticsFact paints the status bar's error/warning count: one alert
// glyph and the small-caps label in the severity color. label and color
// are bindings, so a landing repaints the chip alone.
func DiagnosticsFact(ch Chrome, label func() string, color func() s.Color) {
	sz := ch.Metrics
	ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(sz.XS)).
		Label(func() string { return i18n.T("Diagnostics: ") + label() }).Children(func() {
		chrome.IconElBound("alert-02", sz.Icon, color)
		ui.Text(label).Style(s.FontSize(sz.CapsSize), s.TextColor(color),
			s.NoShrink(true), s.MaxLines(1))
	})
}
