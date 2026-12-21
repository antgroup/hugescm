package serow

// graph_refs_test.go pins the Graph's ref grammar: the checked-out
// branch and HEAD decorate the tip row, tags keep their own voice, and a
// search that hides the tip takes the HEAD pointer with it.

import (
	"os/exec"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// refsFixtureRepo builds main (HEAD) above the root commit, with a
// feature branch and a tag both decorating the root, so every chip kind
// sits on a row the HEAD walk reaches.
func refsFixtureRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := scratchGitRepo(t, map[string]string{"a.txt": "a\n"})
	gitRun(t, dir, "branch", "feature")
	gitRun(t, dir, "tag", "v1")
	gitRun(t, dir, "commit", "--allow-empty", "-q", "-m", "second commit")
	return dir
}

// waitGraphLoaded pumps until the walk lands.
func waitGraphLoaded(t *testing.T, tr *ui.Tester, tab *workspaceTab) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tab.mu.Lock()
		loaded := tab.historyLoaded
		tab.mu.Unlock()
		if loaded {
			pump(tr, 3)
			return
		}
		pump(tr, 1)
	}
	t.Fatal("the history walk never landed")
}

func TestGraphRefGrammar(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	dir := refsFixtureRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	tab.viewSel = viewGraph
	app.invalidate()
	tr := ui.NewTester(app.view, float32(1100), float32(640))
	tr.SetDark(true)
	waitGraphLoaded(t, tr, tab)

	head, ok := tr.Find("HEAD")
	if !ok {
		t.Fatalf("the HEAD label never showed: %v", tr.Texts())
	}
	tip, ok := tr.Find("second commit")
	if !ok {
		t.Fatalf("the tip row never showed: %v", tr.Texts())
	}
	if d := head.Y - tip.Y; d < -sizes().RowH || d > sizes().RowH {
		t.Errorf("the HEAD label sits at Y %.1f, the tip row at %.1f", head.Y, tip.Y)
	}
	for _, want := range []string{"feature", "v1"} {
		if !tr.HasText(want) {
			t.Errorf("the graph lacks the %q chip: %v", want, tr.Texts())
		}
	}
	// A search that hides the tip must not leave a stray HEAD pointer on
	// the first visible match.
	if err := tr.Click("Search history"); err != nil {
		t.Fatalf("focus the search field: %v", err)
	}
	tr.Type("initial")
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tab.mu.Lock()
		query, rows := tab.historyQuery, len(tab.graphData.c)
		tab.mu.Unlock()
		if query == "initial" && rows == 1 {
			break
		}
		pump(tr, 1)
	}
	pump(tr, 3)
	if tr.HasText("HEAD") {
		t.Errorf("the filtered graph still wears a HEAD pointer: %v", tr.Texts())
	}
}

// TestGraphRefsPNG writes the ref grammar in both appearances.
func TestGraphRefsPNG(t *testing.T) {
	if testing.Short() {
		t.Skip("png capture")
	}
	dir := refsFixtureRepo(t)
	for _, dark := range []bool{false, true} {
		resetAppState()
		if err := app.openTab(dir); err != nil {
			t.Fatalf("open: %v", err)
		}
		tab := app.tab()
		tab.viewSel = viewGraph
		app.invalidate()
		tr := ui.NewTester(app.view, float32(1100), float32(720))
		tr.SetDark(dark)
		waitGraphLoaded(t, tr, tab)
		name := "light"
		if dark {
			name = "dark"
		}
		writeShot(t, "../../bin/serow/graph-refs-"+name+".png", tr)
	}
}
