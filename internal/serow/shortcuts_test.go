package serow

// shortcuts_test.go pins the cheat sheet: every row has a key, the
// dialog lists the registered chips, and Esc closes it.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestShortcutGroups(t *testing.T) {
	groups := app.shortcutGroups()
	if len(groups) < 4 {
		t.Fatalf("groups = %d, want the global/files/editor/terminal set", len(groups))
	}
	for _, g := range groups {
		if g.Title == "" || len(g.Rows) == 0 {
			t.Errorf("empty group %+v", g)
		}
		for _, r := range g.Rows {
			if r.Action == "" || r.Keys == "" {
				t.Errorf("%s: row %+v lacks an action or key", g.Title, r)
			}
			if strings.Contains(r.Keys, "  ") {
				t.Errorf("%s: %q has a double space", r.Action, r.Keys)
			}
		}
	}
}

// TestShortcutsCheatSheet drives Cmd+/ and Escape over a real repo frame.
func TestShortcutsCheatSheet(t *testing.T) {
	dir := dumpGitRepo(t)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 8)

	tr.Key(ui.Cmd, ui.KeySlash)
	pump(tr, 3)
	if !app.help.open.Peek() {
		t.Fatal("Cmd+/ did not open the cheat sheet")
	}
	for _, want := range []string{"KEYBOARD SHORTCUTS", "Command Center", "New terminal tab", "Esc to close"} {
		if !tr.HasText(want) {
			t.Errorf("the cheat sheet lacks %q: %v", want, tr.Texts())
		}
	}
	out := "../../bin/serow"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{true, false} {
		tr.SetDark(dark)
		pump(tr, 2)
		name := "shortcuts-light.png"
		if dark {
			name = "shortcuts-dark.png"
		}
		writeShot(t, filepath.Join(out, name), tr)
	}
	tr.Key(0, ui.KeyEscape)
	pump(tr, 3)
	if app.help.open.Peek() {
		t.Fatal("Escape did not close the cheat sheet")
	}
}
