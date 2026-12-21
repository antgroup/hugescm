package serow

// i18n_views_test.go records the remaining workbench views in Chinese,
// so catalog gaps show up in the pixels instead of hiding behind copy
// assertions.

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/i18n"
)

// TestTerminalSeatLabelLocalized keeps the seat's default name with the
// catalog while program titles pass through.
func TestTerminalSeatLabelLocalized(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	i18n.SetLanguage("zh-CN")
	if got := terminalSeatLabel("Terminal 3"); got != "终端 3" {
		t.Errorf("seat label = %q", got)
	}
	for _, raw := range []string{"vim README.md", "Terminal", "Terminal x"} {
		if got := terminalSeatLabel(raw); got != raw {
			t.Errorf("%q changed to %q", raw, got)
		}
	}
}

// TestAccessibilityLabelsTranslated gates the labels a screen reader
// reads on a Chinese UI.
func TestAccessibilityLabelsTranslated(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	i18n.SetLanguage("zh-CN")
	for _, label := range []string{
		"Cancel", "Save", "Refresh", "Go back", "Go forward",
		"Close terminal pane", "Close search bar", "Search files",
		"Minimize Pane", "Stage line", "Terminal dir", "Clear file filter",
		"Cancel status refresh", "Re-run the health checks",
		"Restore the default shortcut", "Save shortcut",
		"Repository map", "diff overview", "Diff options", "Ignore whitespace",
		"Collapse unchanged", "Expand unchanged",
	} {
		if !i18n.Has(label) {
			t.Errorf("a11y label %q has no zh-CN entry", label)
		}
	}
}

// TestDialogAndLinkCopyTranslated gates the verb surfaces outside the
// menus the frame tests read: the stash drop's dialog button, the
// terminal pane's find toggle and the terminal link menu.
func TestDialogAndLinkCopyTranslated(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	i18n.SetLanguage("zh-CN")
	for _, label := range []string{
		"Drop", "Find in this pane", "Open link", "Copy link address",
	} {
		if !i18n.Has(label) {
			t.Errorf("UI copy %q has no zh-CN entry", label)
		}
	}
}

func TestChineseViewFrames(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	app.setSettingLanguage("zh-CN")
	repo := dumpGitRepo(t)
	if err := app.openTab(repo); err != nil {
		t.Fatalf("open: %v", err)
	}
	tb := app.tab()
	for _, v := range []struct {
		view viewKind
		name string
	}{
		{viewHistory, "history-zh"},
		{viewStashes, "stashes-zh"},
		{viewGraph, "graph-zh"},
		{viewFiles, "files-zh"},
	} {
		tb.mu.Lock()
		tb.viewSel = v.view
		tb.mu.Unlock()
		app.invalidate()
		tr := ui.NewTester(app.view, float32(1100), float32(720))
		tr.SetDark(true)
		pump(tr, 10)
		writePNG(t, v.name, tr)
	}
}
