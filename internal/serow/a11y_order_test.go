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
	nodes := tr.AccessAll()
	// AccessAll reads in tree order (a parent before its children). A
	// child's unclipped box sits in its parent's, so the tree's parents
	// come back from a stack of boxes; the audit only compares siblings.
	parent := make([]int, len(nodes))
	stack := make([]int, 0, 16)
	for i := range nodes {
		b := nodes[i].UnclippedBounds
		for len(stack) > 0 {
			p := nodes[stack[len(stack)-1]].UnclippedBounds
			if b.X >= p.X && b.Y >= p.Y && b.X+b.W <= p.X+p.W && b.Y+b.H <= p.Y+p.H {
				break
			}
			stack = stack[:len(stack)-1]
		}
		if len(stack) == 0 {
			parent[i] = -1
		} else {
			parent[i] = stack[len(stack)-1]
		}
		stack = append(stack, i)
	}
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
	for i := 0; i < len(nodes); i++ {
		for j := i + 1; j < len(nodes); j++ {
			a, b := nodes[i], nodes[j]
			if parent[i] != parent[j] || (!interactive(a.Role) && !interactive(b.Role)) {
				continue
			}
			ab, bb := a.UnclippedBounds, b.UnclippedBounds
			if ab.W <= 0 || ab.H <= 0 || bb.W <= 0 || bb.H <= 0 {
				continue
			}
			if ab.X < bb.X+bb.W && bb.X < ab.X+ab.W &&
				ab.Y < bb.Y+bb.H && bb.Y < ab.Y+ab.H {
				continue
			}
			above := bb.Y+bb.H <= ab.Y
			sameBand := bb.Y < ab.Y+ab.H && ab.Y < bb.Y+bb.H
			left := sameBand && bb.X+bb.W <= ab.X
			if above || left {
				bad++
				t.Errorf("%s: %v %q at %v reads after %v %q at %v, but sits before it",
					face, b.Role, b.Name, bb, a.Role, a.Name, ab)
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
