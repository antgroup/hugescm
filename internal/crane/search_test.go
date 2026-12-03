package crane

// search_test.go covers the workspace search float, its jump and its
// counted replace.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	rgsearch "github.com/antgroup/hugescm/internal/crane/search"
)

// fakeSearchSource is the search seam for UI tests.
type fakeSearchSource struct {
	ready      bool
	note, hint string
	hits       []searchHit
	capped     bool
	err        error

	mu      sync.Mutex
	queries []string
	maxes   []int
}

func (f *fakeSearchSource) Ready() (string, string, bool) { return f.note, f.hint, f.ready }

func (f *fakeSearchSource) Search(_ context.Context, _ string, query string, max int) ([]searchHit, bool, error) {
	f.mu.Lock()
	f.queries = append(f.queries, query)
	f.maxes = append(f.maxes, max)
	f.mu.Unlock()
	return f.hits, f.capped, f.err
}

func (f *fakeSearchSource) lastQuery() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.queries) == 0 {
		return ""
	}
	return f.queries[len(f.queries)-1]
}

// waitCodeEditor pumps until the tab's code editor for path lands.
func waitCodeEditor(t *testing.T, tr *ui.Tester, tab *workspaceTab, path string) *fileTab {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		for i := range tab.openFiles {
			ft := &tab.openFiles[i]
			if ft.kind == fileCode && ft.path == path && ft.ed != nil {
				pump(tr, 2)
				return ft
			}
		}
		pump(tr, 2)
	}
	t.Fatalf("the code tab never built %q", path)
	return nil
}

// openSearchPanel opens the float through its window shortcut.
func openSearchPanel(t *testing.T, tr *ui.Tester) {
	t.Helper()
	tr.Key(ui.Cmd|ui.Shift, ui.KeyF)
	pump(tr, 4)
	if !app.searchOpen {
		t.Fatalf("the search float never opened: %v", tr.Texts())
	}
	if _, ok := tr.Find("Workspace search"); !ok {
		t.Fatalf("the search panel missing: %v", tr.Texts())
	}
}

// TestSearchPickerFindsAndJumps types a query into the float and takes
// the landed row: the code tab opens with the caret on the match.
func TestSearchPickerFindsAndJumps(t *testing.T) {
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 8)
	wt := app.tab()
	fake := &fakeSearchSource{ready: true, hits: []searchHit{{
		Path: "code.go", Line: 3, Col: 5, Text: "func f6() {}",
		Spans: []searchSpan{{5, 7}},
	}}}
	app.searchSrc = fake
	openSearchPanel(t, tr)

	tr.Type("f6")
	pump(tr, 14) // the 180 ms debounce and the landing frame
	if got := fake.lastQuery(); got != "f6" {
		t.Fatalf("the source saw query %q, want f6", got)
	}
	if _, ok := tr.Find("Match code.go:4"); !ok {
		t.Fatalf("the match row missing: %v", tr.Texts())
	}
	if !tr.HasText("1 match in 1 file") {
		t.Errorf("the tally missing: %v", tr.Texts())
	}

	tr.TypeKey(0, ui.KeyEnter, "")
	pump(tr, 10)
	if app.searchOpen {
		t.Fatal("Enter left the search float open")
	}
	ft := wt.activeFileTab()
	if ft == nil || ft.kind != fileCode || ft.path != "code.go" || ft.ed == nil {
		t.Fatalf("the match opened no code tab: %+v", ft)
	}
	if pos := ft.ed.CursorPos(); pos.Line != 3 || pos.Col != 5 {
		t.Fatalf("caret at %+v, want 3:5", pos)
	}
}

// TestSearchPickerMissingRipgrep pins the honest panel when rg is absent.
func TestSearchPickerMissingRipgrep(t *testing.T) {
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 8)
	app.searchSrc = &fakeSearchSource{
		ready: false,
		note:  "ripgrep (rg) is not installed",
		hint:  "Install it with: brew install ripgrep",
	}
	openSearchPanel(t, tr)
	if !tr.HasText("ripgrep (rg) is not installed") {
		t.Errorf("the missing-server note missing: %v", tr.Texts())
	}
	if !tr.HasText("brew install ripgrep") {
		t.Errorf("the install hint missing: %v", tr.Texts())
	}
}

// TestSearchLineView pins the row's trimming: indentation goes, a long
// line keeps its first match in view and the spans move with it.
func TestSearchLineView(t *testing.T) {
	// Leading indentation is dropped and the span follows.
	text, hits := searchLineView("\t\tfoo bar", []searchSpan{{2, 5}}, 80)
	if text != "foo bar" || len(hits) != 3 || hits[0] != 0 || hits[2] != 2 {
		t.Errorf("trim = %q %v", text, hits)
	}
	// A long line windows around its first match, with ellipses.
	long := strings.Repeat("a", 200) + "needle" + strings.Repeat("b", 200)
	text, hits = searchLineView(long, []searchSpan{{200, 206}}, 60)
	if !strings.HasPrefix(text, "…") || !strings.Contains(text, "needle") || !strings.HasSuffix(text, "…") {
		t.Errorf("window = %q", text)
	}
	runes := []rune(text)
	for _, h := range hits {
		if h < 0 || h >= len(runes) {
			t.Errorf("hit %d outside %d runes", h, len(runes))
		}
	}
	if got := string(runes[hits[0] : hits[len(hits)-1]+1]); got != "needle" {
		t.Errorf("highlighted %q, want needle", got)
	}
	// Multibyte text keeps the spans on the right runes.
	text, hits = searchLineView("héllo 世界", []searchSpan{{7, 13}}, 80)
	if text != "héllo 世界" || len(hits) != 2 {
		t.Errorf("unicode = %q %v", text, hits)
	}
}

// replaceRepo builds a two-file repository whose worktree holds a
// needle in each file.
func replaceRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tester@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	if err := writeWorktreeFile(filepath.Join(dir, "one.txt"), "needle one\nkeep\n"); err != nil {
		t.Fatal(err)
	}
	if err := writeWorktreeFile(filepath.Join(dir, "two.txt"), "nothing\nneedle two needle\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "seed")
	return dir
}

// waitFile polls a worktree file until want lands.
func waitFile(t *testing.T, tr *ui.Tester, path, want string) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if body, err := os.ReadFile(path); err == nil && string(body) == want {
			pump(tr, 3)
			return
		}
		pump(tr, 2)
	}
	body, _ := os.ReadFile(path)
	t.Fatalf("%s = %q, want %q", path, body, want)
}

func replaceNeedleHits() []searchHit {
	return []searchHit{
		{Path: "one.txt", Line: 0, Col: 0, Text: "needle one", Spans: []searchSpan{{0, 6}}},
		{Path: "two.txt", Line: 1, Col: 0, Text: "needle two needle", Spans: []searchSpan{{0, 6}, {11, 17}}},
	}
}

// TestSearchReplaceAll counts, confirms and rewrites both files, then
// shows the new text in the open clean tab.
func TestSearchReplaceAll(t *testing.T) {
	resetAppState()
	dir := replaceRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 8)
	wt := app.tab()
	app.openCodeTab(wt, "one.txt")
	ft := waitCodeEditor(t, tr, wt, "one.txt")
	app.searchSrc = &fakeSearchSource{ready: true, hits: replaceNeedleHits()}

	openSearchPanel(t, tr)
	tr.Type("needle")
	pump(tr, 14)
	app.searchReplaceText = "pin"
	tr.Click("Replace All")
	pump(tr, 6)
	if !tr.HasText("3 matches") {
		t.Fatalf("the confirm never counted: %v", tr.Texts())
	}
	tr.Click("Replace")

	waitFile(t, tr, filepath.Join(dir, "one.txt"), "pin one\nkeep\n")
	waitFile(t, tr, filepath.Join(dir, "two.txt"), "nothing\npin two pin\n")
	if body := ft.ed.Buffer.String(); body != "pin one\nkeep\n" {
		t.Errorf("the open tab kept the old text: %q", body)
	}
	if ft.dirty() {
		t.Errorf("the reloaded tab reads dirty")
	}
}

// TestSearchReplaceRefusesDirty edits a target and checks the replace
// stops before any file is rewritten.
func TestSearchReplaceRefusesDirty(t *testing.T) {
	resetAppState()
	dir := replaceRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 8)
	wt := app.tab()
	app.openCodeTab(wt, "one.txt")
	waitCodeEditor(t, tr, wt, "one.txt")
	ft := wt.activeFileTab()
	ft.ed.Buffer.Set("unsaved needle\n")
	pump(tr, 2)
	app.searchSrc = &fakeSearchSource{ready: true, hits: replaceNeedleHits()}

	openSearchPanel(t, tr)
	tr.Type("needle")
	pump(tr, 14)
	tr.Click("Replace All")
	pump(tr, 6)
	if app.searchPlanOpen {
		t.Fatal("the replace confirmation opened over a dirty target")
	}
	if !strings.Contains(app.searchNote, "Save or close") {
		t.Errorf("the refusal note missing: %q", app.searchNote)
	}
	for path, want := range map[string]string{
		"one.txt": "needle one\nkeep\n",
		"two.txt": "nothing\nneedle two needle\n",
	} {
		if body, err := os.ReadFile(filepath.Join(dir, path)); err != nil || string(body) != want {
			t.Errorf("%s changed under a refused replace: %q, %v", path, body, err)
		}
	}
}

// TestSearchWithRipgrep drives the real source end to end; it skips
// where ripgrep is not installed.
func TestSearchWithRipgrep(t *testing.T) {
	if _, _, ok := rgsearch.Ready(); !ok {
		t.Skip("ripgrep unavailable")
	}
	resetAppState()
	dir := replaceRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 8)
	openSearchPanel(t, tr)
	tr.Type("needle")
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if tr.HasText("Match two.txt:2") {
			break
		}
		pump(tr, 3)
	}
	if !tr.HasText("Match two.txt:2") {
		t.Fatalf("ripgrep's rows never landed: %v", tr.Texts())
	}
	if !tr.HasText("Match one.txt:1") {
		t.Errorf("the first file's row missing: %v", tr.Texts())
	}
}

// TestSearchPNGCaptures writes the float on both appearances to
// bin/crane for the lead's pixel read.
func TestSearchPNGCaptures(t *testing.T) {
	out := "../../bin/crane"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{true, false} {
		suffix := "light"
		if dark {
			suffix = "dark"
		}
		resetAppState()
		dir := replaceRepo(t)
		if err := app.openTab(dir); err != nil {
			t.Fatalf("open: %v", err)
		}
		tr := ui.NewTester(app.view, 1100, 720)
		tr.SetDark(dark)
		pump(tr, 8)
		app.searchSrc = &fakeSearchSource{ready: true, hits: replaceNeedleHits()}
		openSearchPanel(t, tr)
		tr.Type("needle")
		pump(tr, 14)
		writeShot(t, out+"/search-"+suffix+".png", tr)
		tr.Click("Replace All")
		pump(tr, 6)
		writeShot(t, out+"/search-confirm-"+suffix+".png", tr)
	}
}
