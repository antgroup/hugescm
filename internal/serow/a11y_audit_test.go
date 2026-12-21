package serow

// a11y_audit_test.go is the accessible-name gate: every interactive
// control the main faces paint must tell a screen reader what it is.

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// auditNames fails on an unnamed interactive node.
func auditNames(t *testing.T, tr *ui.Tester, face string) {
	t.Helper()
	bad := 0
	for _, a := range tr.AccessAll() {
		switch a.Role {
		case ui.RoleButton, ui.RoleToggleButton, ui.RoleCheckBox, ui.RoleTextField, ui.RoleComboBox:
			if a.Name == "" {
				bad++
				t.Errorf("%s: %v at %v has no accessible name", face, a.Role, a.Bounds)
			}
		}
	}
	if bad > 0 {
		t.Logf("%s: %d unnamed controls", face, bad)
	}
}

func TestAccessibleNames(t *testing.T) {
	dir := dumpGitRepo(t)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 8)
	auditNames(t, tr, "workbench")

	// The editor form over the same file.
	app.openCodeTab(app.tab(), "code.go")
	pump(tr, 4)
	auditNames(t, tr, "workbench editor")

	// A diff tab's header and side chips.
	app.openDiffTab(app.tab(), "code.go", false)
	pump(tr, 4)
	auditNames(t, tr, "diff tab")

	// The settings window's own view.
	settings := ui.NewTester(app.settingsWindowView, float32(560), float32(620))
	pump(settings, 6)
	auditNames(t, settings, "settings")

	// The Command Center float.
	app.ccToggle()
	pump(tr, 4)
	auditNames(t, tr, "command center")
	app.ccReset()

	// The terminal form.
	resetAppState()
	if err := app.boot(bootPlan{form: surfaceTerminal, path: dir}); err != nil {
		t.Fatalf("terminal boot: %v", err)
	}
	tr2 := ui.NewTester(app.view, float32(900), float32(600))
	pump(tr2, 6)
	auditNames(t, tr2, "terminal form")
}
