package crane

// a11y_overlays_test.go extends the accessible-name gate to the panes
// and overlays the first audit did not open: every settings pane, the
// two settings dialogs, search, symbols, the branch picker, the file-op
// dialog and the doctor form.

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestAccessibleNamesOverlays(t *testing.T) {
	dir := dumpGitRepo(t)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}

	// Settings: all five panes, then the profile and shortcut dialogs.
	for pane := 0; pane <= 4; pane++ {
		app.settingsPane = pane
		s := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
		pump(s, 6)
		auditNames(t, s, "settings pane "+settingsNavTitle(pane))
	}
	app.settingsPane = 3
	s := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
	app.openProfileEditor(-1)
	pump(s, 5)
	auditNames(t, s, "profile editor")
	app.profileEditOpen = false
	app.openKeyEditor("command_center")
	pump(s, 5)
	auditNames(t, s, "shortcut editor")
	app.keyEditOpen = false

	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 8)

	// Search and symbol floats.
	app.searchToggle()
	pump(tr, 4)
	auditNames(t, tr, "search float")
	app.searchReset()
	app.symbolToggle()
	pump(tr, 4)
	auditNames(t, tr, "symbols float")
	app.symbolReset()

	// The branch picker and the new-file dialog.
	app.branchPickerOpen = true
	pump(tr, 4)
	auditNames(t, tr, "branch picker")
	app.branchPickerOpen = false
	if tb := app.tab(); tb != nil {
		app.askNewFile(tb, "")
		pump(tr, 4)
		auditNames(t, tr, "file op dialog")
		app.fileOpOpen = false
	}

	// The Files view's row verbs and the doctor-only form.
	if tb := app.tab(); tb != nil {
		tb.mu.Lock()
		tb.viewSel = viewFiles
		tb.mu.Unlock()
	}
	app.invalidate()
	pump(tr, 6)
	auditNames(t, tr, "files view")

	resetAppState()
	if err := app.boot(bootPlan{form: surfaceDoctor, path: dir}); err != nil {
		t.Fatalf("doctor boot: %v", err)
	}
	dt := ui.NewTester(app.view, 1100, 720)
	pump(dt, 8)
	auditNames(t, dt, "doctor form")
}

// settingsNavTitle names a pane for the audit's failure text.
func settingsNavTitle(pane int) string {
	for i, name := range []string{"Appearance", "Terminal", "Keyboard", "Startup", "About"} {
		if i == pane {
			return name
		}
	}
	return "?"
}
