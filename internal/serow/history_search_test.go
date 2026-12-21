package serow

// history_search_test.go pins the wired search: the filter row types
// into the walk, the debounce lands the matches, and the list shows them.

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestHistorySearchWiresTheWalk(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	dir := scratchGitRepo(t, map[string]string{"a.txt": "a\n"})
	for i := range 6 {
		msg := fmt.Sprintf("commit %d", i)
		if i%2 == 0 {
			msg += " needle"
		}
		gitRun(t, dir, "commit", "--allow-empty", "-q", "-m", msg)
	}
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	tab.viewSel = viewHistory
	app.invalidate()
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)

	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tab.mu.Lock()
		loaded := tab.historyLoaded
		tab.mu.Unlock()
		if loaded {
			break
		}
		pump(tr, 1)
	}
	pump(tr, 2) // the frame after the load paints the filter row
	if _, ok := tr.Find("Search history"); !ok {
		t.Fatalf("the History filter row never showed: %v", tr.Texts())
	}
	if err := tr.Click("Search history"); err != nil {
		t.Fatalf("focus the search field: %v", err)
	}
	tr.Type("needle")

	deadline = time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tab.mu.Lock()
		query, rows := tab.historyQuery, len(tab.graphData.c)
		tab.mu.Unlock()
		if query == "needle" && rows == 3 {
			break
		}
		pump(tr, 1)
	}
	tab.mu.Lock()
	query, rows := tab.historyQuery, len(tab.graphData.c)
	tab.mu.Unlock()
	if query != "needle" || rows != 3 {
		t.Fatalf("search landed query %q with %d rows, want needle / 3", query, rows)
	}
	pump(tr, 3)
	if _, ok := tr.Find("commit 4 needle"); !ok {
		t.Fatalf("the newest match never rendered: %v", tr.Texts())
	}
}

// TestSessionCarriesHistoryFilter pins the search field's round trip:
// it is saved with the tab and seeds the restored walk's query.
func TestSessionCarriesHistoryFilter(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	dir := scratchGitRepo(t, map[string]string{"a.txt": "a\n"})
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	tab.historyFilter.Set("needle")
	d := app.sessionSnapshot()
	if len(d.Tabs) != 1 || d.Tabs[0].HistoryFilter != "needle" {
		t.Fatalf("saved filter = %+v", d.Tabs)
	}
	fresh := &workspaceTab{app: app}
	app.applySessionTab(fresh, d.Tabs[0])
	if fresh.historyFilter.Peek() != "needle" || fresh.historyQuery != "needle" {
		t.Errorf("restored filter/query = %q / %q", fresh.historyFilter.Peek(), fresh.historyQuery)
	}
}
