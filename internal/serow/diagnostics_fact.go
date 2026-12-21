package serow

// diagnostics_fact.go paints the status bar's diagnostics tally. The
// count is a signal, so a gopls landing repaints the chip alone.

import (
	"fmt"
	"strings"

	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/ui/editor"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// diagnosticsFact is the status bar's error/warning count for the active
// document.
func (a *App) diagnosticsFact(tk theme, sz metrics) {
	count := a.diag.count
	if count == nil {
		return
	}
	ui.Show(func() bool {
		c := count.Get()
		return c.errs+c.warns > 0
	}, func() {
		color := func() s.Color {
			tally := count.Get()
			return a.severityColor(tk, tally.errs > 0)
		}
		editor.DiagnosticsFact(editor.Chrome{Theme: tk, Metrics: sz},
			func() string { return diagFactLabel(count.Get()) }, color)
	})
}

// diagFactLabel spells the tally, with an honest plural.
func diagFactLabel(c diagCounts) string {
	var parts []string
	if c.errs > 0 {
		parts = append(parts, i18n.Sprintf("%d error%s", c.errs, pluralSuffix(c.errs)))
	}
	if c.warns > 0 {
		parts = append(parts, fmt.Sprintf("%d warning%s", c.warns, pluralSuffix(c.warns)))
	}
	return strings.Join(parts, " · ")
}
