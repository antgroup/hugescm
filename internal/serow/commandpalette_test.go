package serow

// commandpalette_test.go covers the Command Palette: the Ctrl/Cmd+Shift+P
// entry, the Command Center's '>' mode, filtering and Enter, the current
// chord hints with rebinds and disabled actions, the session's recent
// section and the context gates that keep repository verbs out.

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/keymap"
)

// openPalette presses the command palette chord and waits for the float.
func openPalette(t *testing.T, tr *ui.Tester) {
	t.Helper()
	tr.Key(ui.Cmd|ui.Shift, ui.KeyP)
	pump(tr, 4)
	if !app.commandCenter.open.Peek() {
		t.Fatalf("the command palette did not open: %v", tr.Texts())
	}
	if q := app.commandCenter.query.Peek(); q != ">" {
		t.Fatalf("the palette's query = %q, want the command prefix", q)
	}
}

// TestCommandPaletteOpensFiltersAndSwitchesView drives the entry chord,
// filtering, Enter on a view verb, the chord hints and both PNG frames.
func TestCommandPaletteOpensFiltersAndSwitchesView(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{
		"main.go":   "package main\n",
		"notes.txt": "notes\n",
	})
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 8)

	openPalette(t, tr)
	for _, want := range []string{
		"Command palette", "Command Center",
		app.keyLabel("command_palette"), app.keyLabel("command_center"),
	} {
		if !tr.HasText(want) {
			t.Errorf("the palette lacks %q: %v", want, tr.Texts())
		}
	}
	writePNG(t, "command-palette-command", tr)

	// A typed query filters down to the view group; unmatched verbs hide.
	tr.Type("view")
	pump(tr, 3)
	if app.commandCenter.query.Peek() != ">view" {
		t.Fatalf("query = %q, want >view", app.commandCenter.query.Peek())
	}
	for _, want := range []string{"History", "Changes", "Files"} {
		if !tr.HasText(want) {
			t.Errorf("the view filter lacks %q: %v", want, tr.Texts())
		}
	}
	if tr.HasText("New terminal window") {
		t.Errorf("a non-view command survived the view filter: %v", tr.Texts())
	}
	tr.Key(0, ui.KeyEscape)
	pump(tr, 3)
	if app.commandCenter.open.Peek() {
		t.Fatalf("Esc did not close the palette")
	}

	// Enter on the History row switches the view and closes the float.
	tr.Key(ui.Cmd|ui.Shift, ui.KeyP)
	pump(tr, 4)
	tr.Type("history")
	pump(tr, 3)
	if !tr.HasText("History") {
		t.Fatalf("the history filter matched no command: %v", tr.Texts())
	}
	tr.Key(0, ui.KeyEnter)
	pump(tr, 4)
	wt := app.tab()
	if app.commandCenter.open.Peek() {
		t.Errorf("Enter left the palette open")
	}
	if wt.viewSel != viewHistory {
		t.Errorf("view = %v, want History", wt.viewSel)
	}

	// The file-mode Command Center is unchanged; record its frame too.
	tr.Key(ui.Cmd, ui.KeyP)
	pump(tr, 4)
	waitCCDone(t, tr, wt)
	if !tr.HasText("main.go") {
		t.Fatalf("the file mode lost its rows: %v", tr.Texts())
	}
	writePNG(t, "command-palette-files", tr)
	// The palette chord closes the open file list; the next press opens
	// the command list.
	tr.Key(ui.Cmd|ui.Shift, ui.KeyP)
	pump(tr, 4)
	if app.commandCenter.open.Peek() {
		t.Fatalf("the palette chord did not close the file list")
	}
	openPalette(t, tr)
	tr.Key(0, ui.KeyEscape)
	pump(tr, 3)
}

// TestCommandCenterCommandPrefixStashes pins the '>' prefix inside the
// file-mode Command Center: the list switches to commands and Enter runs
// the picked one against a real repository.
func TestCommandCenterCommandPrefixStashes(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"main.go": "package main\n"})
	if err := writeWorktreeFile(dir+"/main.go", "package main\n// dirty\n"); err != nil {
		t.Fatal(err)
	}
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 8)
	tr.Key(ui.Cmd, ui.KeyP)
	pump(tr, 4)
	waitCCDone(t, tr, app.tab())

	tr.Type(">stash")
	pump(tr, 4)
	if _, ok := tr.Find("Stash all changes (including untracked)"); !ok {
		t.Fatalf(">stash matched no stash command: %v", tr.Texts())
	}
	// Backspacing the filter keeps the command list; removing the prefix
	// returns to the file list.
	for range len("stash") {
		tr.Key(0, ui.KeyBackspace)
	}
	pump(tr, 3)
	if q := app.commandCenter.query.Peek(); q != ">" {
		t.Fatalf("removing the filter left query %q", q)
	}
	if _, ok := tr.Find("Command palette"); !ok && tr.HasText("Command palette") == false {
		t.Fatalf("the bare > lost the command list: %v", tr.Texts())
	}
	tr.Key(0, ui.KeyBackspace)
	pump(tr, 3)
	if app.commandCenter.query.Peek() != "" {
		t.Fatalf("clearing the prefix left query %q", app.commandCenter.query.Peek())
	}
	if !tr.HasText("main.go") {
		t.Fatalf("removing > never returned to the file list: %v", tr.Texts())
	}

	// Type the prefix again and trigger the first match.
	tr.Type(">stash")
	pump(tr, 4)
	tr.Key(0, ui.KeyEnter)
	pump(tr, 2)
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 2)
		if strings.TrimSpace(gitRun(t, dir, "stash", "list")) != "" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := strings.TrimSpace(gitRun(t, dir, "stash", "list")); got == "" {
		t.Fatalf(">stash Enter never created a stash: %v", tr.Texts())
	}
}

// TestCommandPaletteKeyHintsFollowRebind pins the current chord hint
// after a rebind and "Unassigned" for a disabled action.
func TestCommandPaletteKeyHintsFollowRebind(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"main.go": "package main\n"})
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 8)

	km, errs := keymap.Resolve(map[string]string{
		"command_palette": "Ctrl+Alt+J",
		"next_tab":        "",
	})
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	app.setKeymap(km)
	pump(tr, 4)

	// The old chord is dead; the rebound one opens the palette.
	tr.Key(ui.Cmd|ui.Shift, ui.KeyP)
	pump(tr, 3)
	if app.commandCenter.open.Peek() {
		t.Fatal("the old palette chord still opened the float")
	}
	tr.Key(ui.Ctrl|ui.Alt, ui.KeyJ)
	pump(tr, 4)
	if !app.commandCenter.open.Peek() {
		t.Fatalf("the rebound palette chord did not open: %v", tr.Texts())
	}
	tr.Type("palette")
	pump(tr, 3)
	if !tr.HasText(app.keyLabel("command_palette")) {
		t.Errorf("the row kept the stale chord: %v", tr.Texts())
	}
	tr.Key(0, ui.KeyEscape)
	pump(tr, 3)

	// A disabled action stays runnable by name and reads Unassigned.
	tr.Key(ui.Ctrl|ui.Alt, ui.KeyJ)
	pump(tr, 4)
	tr.Type("next file")
	pump(tr, 3)
	if _, ok := tr.Find("Next file tab"); !ok || !tr.HasText("Unassigned") {
		t.Errorf("the disabled action lost its row or its Unassigned hint: %v", tr.Texts())
	}
	tr.Key(0, ui.KeyEscape)
	pump(tr, 3)
}

// TestCommandPaletteHidesRepoCommandsWithoutRepo pins the welcome state:
// the palette opens without a tab and the repository verbs stay hidden.
func TestCommandPaletteHidesRepoCommandsWithoutRepo(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 6)

	openPalette(t, tr)
	for _, hidden := range []string{"Switch branch", "Fetch", "Pull", "Push tags", "Stash all changes"} {
		if tr.HasText(hidden) {
			t.Errorf("the welcome palette offered repository verb %q: %v", hidden, tr.Texts())
		}
	}
	if len(initKindsFn()) > 0 && !tr.HasText("Initialize repository…") {
		t.Errorf("the welcome palette lost Initialize repository…: %v", tr.Texts())
	}
	if len(cloneKindsFn()) > 0 && !tr.HasText("Clone repository…") {
		t.Errorf("the welcome palette lost Clone repository…: %v", tr.Texts())
	}
	tr.Key(0, ui.KeyEscape)
	pump(tr, 3)
	if app.commandCenter.open.Peek() {
		t.Errorf("Esc did not close the welcome palette")
	}
}

// TestCommandPaletteHidesUnsupportedCapabilities proves the backend bits
// gate the remote palette verbs like they gate the sync menu.
func TestCommandPaletteHidesUnsupportedCapabilities(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"main.go": "package main\n"})
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 8)
	wt := app.tab()
	wt.mu.Lock()
	old := wt.backend
	wt.backend = noRemoteCapsBackend{RepoBackend: old}
	wt.mu.Unlock()
	t.Cleanup(func() {
		wt.mu.Lock()
		wt.backend = old
		wt.mu.Unlock()
	})
	app.invalidate()
	pump(tr, 4)

	openPalette(t, tr)
	tr.Type("push tags")
	pump(tr, 3)
	if _, ok := tr.Find("Push tags"); ok {
		t.Errorf("an unsupported backend still offered Push tags: %v", tr.Texts())
	}
	if !tr.HasText("No matches") {
		t.Errorf("the filtered palette did not report no matches: %v", tr.Texts())
	}
	tr.Key(0, ui.KeyEscape)
	pump(tr, 3)

	openPalette(t, tr)
	tr.Type("manage remotes")
	pump(tr, 3)
	if _, ok := tr.Find("Manage remotes…"); ok {
		t.Errorf("an unsupported backend still offered Manage remotes…: %v", tr.Texts())
	}
	tr.Key(0, ui.KeyEscape)
	pump(tr, 3)
}

// TestCommandPaletteRowsPure pins the row builder: recent commands lead
// under their own section, prefix matches outrank scattered fuzzy hits,
// and the query matches a group name.
func TestCommandPaletteRowsPure(t *testing.T) {
	cmds := []paletteCommand{
		{id: "view_history", group: "View", label: "History"},
		{id: "git_push_tags", group: "Git", label: "Push tags"},
		{id: "stash_all", group: "Stash", label: "Stash all changes (including untracked)"},
		{id: "stash_message", group: "Stash", label: "Stash with message…"},
		{id: "git_fetch", group: "Git", label: "Fetch"},
	}
	// Recent first, then the rest without duplicates.
	rows := ccBuildCommandRows(cmds, "", []string{"stash_all", "gone"})
	if len(rows) != len(cmds) {
		t.Fatalf("rows = %d, want %d", len(rows), len(cmds))
	}
	if rows[0].cmdID != "stash_all" || rows[0].group != "Recently used" {
		t.Errorf("first row = %+v, want the recent stash_all", rows[0])
	}
	for _, r := range rows[1:] {
		if r.cmdID == "stash_all" {
			t.Errorf("a recent command repeated in the main list")
		}
	}
	// A leading label match beats a scattered fuzzy one.
	rows = ccBuildCommandRows(cmds, "stash", nil)
	if len(rows) < 2 || rows[0].cmdID != "stash_all" {
		t.Fatalf("stash rows = %+v, want stash_all first", rows)
	}
	// The group name matches every member of the group.
	rows = ccBuildCommandRows(cmds, "view", nil)
	if len(rows) != 1 || rows[0].cmdID != "view_history" {
		t.Errorf("view rows = %+v, want the view command", rows)
	}
}
