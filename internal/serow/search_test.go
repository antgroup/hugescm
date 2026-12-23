package serow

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

	rgsearch "github.com/antgroup/hugescm/internal/serow/search"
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
	opts    []searchOptions
}

func (f *fakeSearchSource) Ready() (string, string, bool) { return f.note, f.hint, f.ready }

func (f *fakeSearchSource) Search(_ context.Context, _ string, query string, opt searchOptions) ([]searchHit, bool, error) {
	f.mu.Lock()
	f.queries = append(f.queries, query)
	f.opts = append(f.opts, opt)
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

func (f *fakeSearchSource) lastOpts() searchOptions {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.opts) == 0 {
		return searchOptions{}
	}
	return f.opts[len(f.opts)-1]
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
	if !app.search.open.Peek() {
		t.Fatalf("the search float never opened: %v", tr.Texts())
	}
	if _, ok := tr.Find("Workspace search"); !ok {
		t.Fatalf("the search panel missing: %v", tr.Texts())
	}
}

// openSearchOptionsFixture boots the app with the search float open and
// a fake source, ready for the grammar toggles.
func openSearchOptionsFixture(t *testing.T) (*ui.Tester, *fakeSearchSource) {
	t.Helper()
	resetAppState()
	t.Cleanup(resetAppState)
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 8)
	fake := &fakeSearchSource{ready: true, hits: []searchHit{{
		Path: "code.go", Line: 3, Col: 5, Text: "func f6() {}",
		Spans: []searchSpan{{5, 7}},
	}}}
	app.search.src = fake
	openSearchPanel(t, tr)
	return tr, fake
}

// TestSearchOptionToggles pins the three grammar chips and their keys.
func TestSearchOptionToggles(t *testing.T) {
	tr, fake := openSearchOptionsFixture(t)
	tr.Type("f6")
	pump(tr, 14)
	if fake.lastOpts().match != (rgsearch.MatchOptions{}) {
		t.Fatalf("the default match rule = %+v, want the zero value", fake.lastOpts().match)
	}
	for _, tc := range []struct {
		label string
		check func(rgsearch.MatchOptions) bool
	}{
		{"Aa", func(m rgsearch.MatchOptions) bool { return m.CaseSensitive }},
		{"Word", func(m rgsearch.MatchOptions) bool { return m.WholeWord }},
		{".*", func(m rgsearch.MatchOptions) bool { return m.Regex }},
	} {
		if err := tr.Click(tc.label); err != nil {
			t.Fatalf("click %s: %v", tc.label, err)
		}
		pump(tr, 14)
		if got := fake.lastOpts().match; !tc.check(got) {
			t.Fatalf("after %s the match rule = %+v", tc.label, got)
		}
	}
	// The keyboard shortcuts flip the same toggles from the query field.
	if err := tr.Click("Search across files"); err != nil {
		t.Fatalf("refocus the query: %v", err)
	}
	tr.Key(ui.Alt, ui.KeyR)
	pump(tr, 14)
	if fake.lastOpts().match.Regex {
		t.Errorf("Alt+R did not clear the regex toggle")
	}
	tr.Key(ui.Alt, ui.KeyC)
	pump(tr, 14)
	if fake.lastOpts().match.CaseSensitive {
		t.Errorf("Alt+C did not clear the case toggle")
	}
}

// TestSearchPlanFreezesTheGrammar pins that a counted replace writes
// with the rule it counted.
func TestSearchPlanFreezesTheGrammar(t *testing.T) {
	tr, _ := openSearchOptionsFixture(t)
	tr.Type("f6")
	pump(tr, 14)
	if err := tr.Click(".*"); err != nil {
		t.Fatalf("regex toggle: %v", err)
	}
	pump(tr, 14)
	if err := tr.Click("Replace with…"); err != nil {
		t.Fatalf("focus the replacement: %v", err)
	}
	tr.Type("X")
	if err := tr.Click("Replace All"); err != nil {
		t.Fatalf("replace all: %v", err)
	}
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && !app.searchConfirmOpen() {
		pump(tr, 2)
	}
	plan := app.search.plan
	if plan == nil {
		t.Fatalf("the replace plan never opened: %v", tr.Texts())
	}
	if !plan.match.Regex {
		t.Errorf("the plan froze match %+v, want the regex rule", plan.match)
	}
	if err := tr.Click("Cancel"); err != nil {
		t.Fatalf("cancel: %v", err)
	}
}

// TestSearchOptionsPNG writes the grammar chips in both appearances.
func TestSearchOptionsPNG(t *testing.T) {
	if testing.Short() {
		t.Skip("png capture")
	}
	for _, dark := range []bool{false, true} {
		tr, _ := openSearchOptionsFixture(t)
		tr.SetDark(dark)
		if err := tr.Click("Aa"); err != nil {
			t.Fatalf("case toggle: %v", err)
		}
		pump(tr, 14)
		if err := tr.Click(".*"); err != nil {
			t.Fatalf("regex toggle: %v", err)
		}
		pump(tr, 14)
		if err := tr.Click("Search across files"); err != nil {
			t.Fatalf("refocus the query: %v", err)
		}
		tr.Type(`f\d`)
		pump(tr, 16)
		name := "light"
		if dark {
			name = "dark"
		}
		writeShot(t, "../../bin/serow/search-options-"+name+".png", tr)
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 8)
	wt := app.tab()
	fake := &fakeSearchSource{ready: true, hits: []searchHit{{
		Path: "code.go", Line: 3, Col: 5, Text: "func f6() {}",
		Spans: []searchSpan{{5, 7}},
	}}}
	app.search.src = fake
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

	tr.Key(0, ui.KeyEnter)
	pump(tr, 10)
	if app.search.open.Peek() {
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 8)
	app.search.src = &fakeSearchSource{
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 8)
	wt := app.tab()
	app.openCodeTab(wt, "one.txt")
	ft := waitCodeEditor(t, tr, wt, "one.txt")
	app.search.src = &fakeSearchSource{ready: true, hits: replaceNeedleHits()}

	openSearchPanel(t, tr)
	tr.Type("needle")
	pump(tr, 14)
	app.search.replaceText.Set("pin")
	app.invalidate()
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 8)
	wt := app.tab()
	app.openCodeTab(wt, "one.txt")
	waitCodeEditor(t, tr, wt, "one.txt")
	ft := wt.activeFileTab()
	ft.ed.Buffer.Set("unsaved needle\n")
	pump(tr, 2)
	app.search.src = &fakeSearchSource{ready: true, hits: replaceNeedleHits()}

	openSearchPanel(t, tr)
	tr.Type("needle")
	pump(tr, 14)
	tr.Click("Replace All")
	pump(tr, 6)
	if app.search.planOpen.Peek() {
		t.Fatal("the replace confirmation opened over a dirty target")
	}
	if !strings.Contains(app.search.note, "Save or close") {
		t.Errorf("the refusal note missing: %q", app.search.note)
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
// TestSearchMatchOptionsReachRipgrep runs the real scan under each
// grammar toggle and reads the tallies.
func TestSearchMatchOptionsReachRipgrep(t *testing.T) {
	if _, _, ok := rgsearch.Ready(); !ok {
		t.Skip("ripgrep unavailable")
	}
	resetAppState()
	t.Cleanup(resetAppState)
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tester@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	if err := writeWorktreeFile(filepath.Join(dir, "a.txt"), "Alpha alpha ALPHA alphaX alpha_\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "seed")
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 8)
	openSearchPanel(t, tr)
	waitTally := func(want string) {
		t.Helper()
		deadline := time.Now().Add(slowWait(8 * time.Second))
		for time.Now().Before(deadline) {
			if tr.HasText(want) {
				return
			}
			pump(tr, 2)
		}
		t.Fatalf("the tally %q never showed: %v", want, tr.Texts())
	}
	tr.Type("alpha")
	waitTally("5 matches in 1 file")
	// Forced case: Alpha and ALPHA drop; alphaX and alpha_ still hold the
	// literal.
	if err := tr.Click("Aa"); err != nil {
		t.Fatalf("case toggle: %v", err)
	}
	waitTally("3 matches in 1 file")
	// Whole word: alphaX and alpha_ lose their trailing boundary.
	if err := tr.Click("Word"); err != nil {
		t.Fatalf("whole-word toggle: %v", err)
	}
	waitTally("1 match in 1 file")
	// Regex rides the same contract: with the case toggle off and the
	// word toggle on, alph. finds the three bare spellings.
	if err := tr.Click("Aa"); err != nil {
		t.Fatalf("case toggle off: %v", err)
	}
	waitTally("3 matches in 1 file")
	if err := tr.Click("Search across files"); err != nil {
		t.Fatalf("refocus the query: %v", err)
	}
	if err := tr.Click(".*"); err != nil {
		t.Fatalf("regex toggle: %v", err)
	}
	pump(tr, 14)
	// Replace the query with a regex; the scan re-runs on each keystroke.
	for range len("alpha") {
		tr.Key(0, ui.KeyBackspace)
	}
	tr.Type("alph.")
	waitTally("3 matches in 1 file")
}

// TestSearchWithRipgrep (the serow seam) lives below with the rest of
// the float's end-to-end tests.
func TestSearchWithRipgrep(t *testing.T) {
	if _, _, ok := rgsearch.Ready(); !ok {
		t.Skip("ripgrep unavailable")
	}
	resetAppState()
	dir := replaceRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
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
// bin/serow for the lead's pixel read.
func TestSearchPNGCaptures(t *testing.T) {
	out := "../../bin/serow"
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
		tr := ui.NewTester(app.view, float32(1100), float32(720))
		tr.SetDark(dark)
		pump(tr, 8)
		app.search.src = &fakeSearchSource{ready: true, hits: replaceNeedleHits()}
		app.invalidate()
		app.search.history = []string{"needle", "alpha"}
		openSearchPanel(t, tr)
		tr.Type("needle")
		pump(tr, 14)
		if err := tr.Click("files to include (e.g. *.go)"); err == nil {
			tr.Type("*.go")
			pump(tr, 14)
		}
		writeShot(t, out+"/search-"+suffix+".png", tr)
		tr.Click("Replace All")
		pump(tr, 6)
		writeShot(t, out+"/search-confirm-"+suffix+".png", tr)
	}
}

// TestSearchGlobFilters pins the include/exclude fields feeding the scan.
func TestSearchGlobFilters(t *testing.T) {
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 8)
	fake := &fakeSearchSource{ready: true, hits: []searchHit{{
		Path: "code.go", Line: 3, Col: 5, Text: "func f6() {}",
		Spans: []searchSpan{{5, 7}},
	}}}
	app.search.src = fake
	openSearchPanel(t, tr)
	tr.Type("f6")
	pump(tr, 14)

	if err := tr.Click("files to include (e.g. *.go)"); err != nil {
		t.Fatalf("include field: %v", err)
	}
	tr.Type("*.go")
	pump(tr, 14)
	if opt := fake.lastOpts(); opt.include != "*.go" {
		t.Errorf("include reached the source as %q", opt.include)
	}
	if err := tr.Click("files to exclude"); err != nil {
		t.Fatalf("exclude field: %v", err)
	}
	tr.Type("vendor/**")
	pump(tr, 14)
	if opt := fake.lastOpts(); opt.exclude != "vendor/**" {
		t.Errorf("exclude reached the source as %q", opt.exclude)
	}
	if opt := fake.lastOpts(); opt.include != "*.go" {
		t.Errorf("the include field was lost: %q", opt.include)
	}
}

// TestSearchHistoryMenu replays a recent query from the clock menu.
func TestSearchHistoryMenu(t *testing.T) {
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 8)
	fake := &fakeSearchSource{ready: true, hits: []searchHit{{
		Path: "code.go", Line: 3, Col: 5, Text: "func f6() {}",
		Spans: []searchSpan{{5, 7}},
	}}}
	app.search.src = fake
	app.invalidate()
	app.search.history = []string{"f6", "older"}
	openSearchPanel(t, tr)
	if err := tr.Click("Recent searches"); err != nil {
		t.Fatalf("history button: %v", err)
	}
	pump(tr, 2)
	// A press outside the menu dismisses it alone (beta15
	// SwallowOutside), leaving the search dialog open.
	tr.ClickAt(ui.Point{X: 5, Y: 5})
	pump(tr, 2)
	if !app.search.open.Peek() {
		t.Fatal("a press outside the history menu closed the search dialog")
	}
	if err := tr.Click("Recent searches"); err != nil {
		t.Fatalf("history button after dismiss: %v", err)
	}
	pump(tr, 2)
	if err := chooseMenu(tr, "f6"); err != nil {
		t.Fatalf("history item: %v", err)
	}
	pump(tr, 14)
	if app.search.query.Peek() != "f6" || fake.lastQuery() != "f6" {
		t.Errorf("the history pick left query %q (source %q)", app.search.query.Peek(), fake.lastQuery())
	}
}

// TestSearchSingleReplace rewrites only the match the row names.
func TestSearchSingleReplace(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{
		"a.txt": "needle one\nneedle two\n",
	})
	tr, _ := discardFlow(t, dir)
	fake := &fakeSearchSource{ready: true, hits: []searchHit{{
		Path: "a.txt", Line: 0, Col: 0, Text: "needle one",
		Spans: []searchSpan{{0, 6}},
	}}}
	app.search.src = fake
	openSearchPanel(t, tr)
	tr.Type("needle")
	pump(tr, 14)
	if err := tr.Click("Replace with…"); err != nil {
		t.Fatalf("replace field: %v", err)
	}
	tr.Type("NEEDLE")
	pump(tr, 4)
	if err := tr.Click("Replace the first match on this line"); err != nil {
		t.Fatalf("single replace verb: %v", err)
	}
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		body, err := os.ReadFile(dir + "/a.txt")
		if err == nil && string(body) == "NEEDLE one\nneedle two\n" {
			pump(tr, 6)
			if !app.search.open.Peek() {
				t.Error("the single replace closed the search panel")
			}
			if app.search.replacing {
				t.Error("the single replace never landed its result")
			}
			return
		}
		pump(tr, 2)
	}
	body, _ := os.ReadFile(dir + "/a.txt")
	t.Fatalf("the single replace left %q", body)
}

// TestSearchHistoryRecorded pins that acting on a query remembers it.
func TestSearchHistoryRecorded(t *testing.T) {
	resetAppState()
	app.search.history = []string{"old", "older"}
	app.invalidate()
	app.rememberSearch("new")
	app.rememberSearch("old")
	want := []string{"old", "new", "older"}
	if len(app.search.history) != len(want) {
		t.Fatalf("history = %v", app.search.history)
	}
	for i := range want {
		if app.search.history[i] != want[i] {
			t.Fatalf("history = %v, want %v", app.search.history, want)
		}
	}
}

// TestSearchFloatSurvivesRebuild pins the search float's new mount: it
// lives outside the page's rebuild, so typing updates results in place
// and a page remount never takes its fields or keyboard down.
func TestSearchFloatSurvivesRebuild(t *testing.T) {
	tr, _ := openSearchOptionsFixture(t)
	if !tr.Focused("Search across files") {
		t.Fatalf("the search field never took the keyboard: %v", tr.Texts())
	}
	ver := app.ver.Peek()
	tr.Type("f6")
	pump(tr, 14)
	if got := app.ver.Peek(); got != ver {
		t.Fatalf("typing in the search float rebuilt the page (ver %d -> %d)", ver, got)
	}
	if _, ok := tr.Find("Match code.go:4"); !ok {
		t.Fatalf("the matched row never showed: %v", tr.Texts())
	}
	if !tr.Focused("Search across files") {
		t.Fatalf("typing lost the field's keyboard")
	}
	// A page rebuild still leaves the float and its keyboard standing.
	app.invalidate()
	pump(tr, 4)
	if _, ok := tr.Find("Workspace search"); !ok {
		t.Fatalf("the page rebuild took the search float down: %v", tr.Texts())
	}
	if !tr.Focused("Search across files") {
		t.Fatalf("the page rebuild took the search field's keyboard")
	}
}
