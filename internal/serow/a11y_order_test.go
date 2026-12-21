package serow

// a11y_order_test.go audits the reading order assistive technology sees:
// among siblings, controls the user meets first visually must come first
// in the tree. List rows and sticky section headers are read by their
// list, not by this rule, so the audit looks at controls.

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// orderViolations reports sibling controls whose tree order disagrees
// with their geometry: a later node drawn strictly above an earlier one,
// or on the same band to its left. Overlapping boxes are layered draws
// (a float over its anchor), not reading flow.
func orderViolations(t *testing.T, tr *ui.Tester, face string) int {
	t.Helper()
	tree := tr.Access()
	interactive := func(r ui.AccessRole) bool {
		switch r {
		case ui.RoleButton, ui.RoleToggleButton, ui.RoleCheckBox, ui.RoleRadio,
			ui.RoleTextField, ui.RoleComboBox, ui.RolePopUpButton, ui.RoleMenuButton,
			ui.RoleSlider, ui.RoleStepper, ui.RoleSwitch:
			return true
		}
		return false
	}
	bad := 0
	for i := 0; i < len(tree.Nodes); i++ {
		for j := i + 1; j < len(tree.Nodes); j++ {
			a, b := tree.Nodes[i], tree.Nodes[j]
			if a.Parent != b.Parent || (!interactive(a.Role) && !interactive(b.Role)) {
				continue
			}
			if a.Bounds.X < b.Bounds.X+b.Bounds.W && b.Bounds.X < a.Bounds.X+a.Bounds.W &&
				a.Bounds.Y < b.Bounds.Y+b.Bounds.H && b.Bounds.Y < a.Bounds.Y+a.Bounds.H {
				continue
			}
			above := b.Bounds.Y+b.Bounds.H <= a.Bounds.Y
			sameBand := b.Bounds.Y < a.Bounds.Y+a.Bounds.H && a.Bounds.Y < b.Bounds.Y+b.Bounds.H
			left := sameBand && b.Bounds.X+b.Bounds.W <= a.Bounds.X
			if above || left {
				bad++
				t.Errorf("%s: %v %q at %v reads after %v %q at %v, but sits before it",
					face, b.Role, b.Label, b.Bounds, a.Role, a.Label, a.Bounds)
			}
		}
	}
	return bad
}

func TestAccessibleReadingOrder(t *testing.T) {
	dir := dumpGitRepo(t)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 8)

	orderViolations(t, tr, "workbench files")

	// Each rail view swaps the list column; the reading order there must
	// follow the new column.
	for _, view := range []struct {
		kind viewKind
		name string
	}{{viewChanges, "changes"}, {viewHistory, "history"}, {viewGraph, "graph"}, {viewStashes, "stashes"}} {
		if tb := app.tab(); tb != nil {
			tb.mu.Lock()
			tb.viewSel = view.kind
			tb.mu.Unlock()
		}
		app.invalidate()
		pump(tr, 6)
		orderViolations(t, tr, "workbench "+view.name)
	}
	if tb := app.tab(); tb != nil {
		tb.mu.Lock()
		tb.viewSel = viewFiles
		tb.mu.Unlock()
	}
	app.invalidate()
	pump(tr, 4)

	// A file tab's header controls, and the settings window.
	app.openCodeTab(app.tab(), "code.go")
	pump(tr, 4)
	orderViolations(t, tr, "editor tab")

	settings := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
	pump(settings, 6)
	orderViolations(t, settings, "settings")

	// The Command Center float over the workbench.
	app.ccToggle()
	pump(tr, 4)
	orderViolations(t, tr, "command center")
	app.ccReset()
}
