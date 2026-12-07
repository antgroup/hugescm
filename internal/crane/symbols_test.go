package crane

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/crane/lsp"
)

type fakeSymbolSource struct {
	hoverMarkdown bool
	note, hint    string
	ready         bool
	rows          []symbolEntry
	err           error
	ws            []lsp.Symbol
	locs          []lsp.Location
	refs          []lsp.Location
	hover         string
	completes     []lsp.CompletionItem
	formatEdits   []lsp.TextEdit

	mu      sync.Mutex
	wsQuery string
	compAt  [2]int // line, byte column of the last completion request
	compN   int
}

func (f *fakeSymbolSource) Ready(string) (string, string, bool) {
	return f.note, f.hint, f.ready
}

func (f *fakeSymbolSource) WorkspaceReady() (string, string, bool) {
	return f.note, f.hint, f.ready
}

func (f *fakeSymbolSource) Symbols(context.Context, string, string, string) ([]symbolEntry, error) {
	return f.rows, f.err
}

func (f *fakeSymbolSource) WorkspaceSymbols(_ context.Context, _ string, query string) ([]lsp.Symbol, error) {
	f.mu.Lock()
	f.wsQuery = query
	f.mu.Unlock()
	return f.ws, f.err
}

func (f *fakeSymbolSource) lastWorkspaceQuery() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.wsQuery
}

func (f *fakeSymbolSource) Definition(context.Context, string, string, string, int, int) ([]lsp.Location, error) {
	return f.locs, f.err
}

func (f *fakeSymbolSource) References(context.Context, string, string, string, int, int) ([]lsp.Location, error) {
	return f.refs, f.err
}

func (f *fakeSymbolSource) Hover(context.Context, string, string, string, int, int) (lsp.HoverResult, error) {
	return lsp.HoverResult{Text: f.hover, Markdown: f.hoverMarkdown}, f.err
}

func (f *fakeSymbolSource) Completion(_ context.Context, _ string, _, _ string, line, col int) ([]lsp.CompletionItem, error) {
	f.mu.Lock()
	f.compAt = [2]int{line, col}
	f.compN++
	f.mu.Unlock()
	return f.completes, f.err
}

func (f *fakeSymbolSource) Format(context.Context, string, string, string) ([]lsp.TextEdit, error) {
	return f.formatEdits, f.err
}

func (f *fakeSymbolSource) lastCompletionAt() (int, int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.compAt[0], f.compAt[1], f.compN
}

func TestSymbolPickerFiltersAndJumps(t *testing.T) {
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 8)
	wt := app.tab()
	app.openCodeTab(wt, "code.go")
	pump(tr, 8)
	ft := wt.activeFileTab()
	if ft == nil || ft.ed == nil {
		t.Fatalf("the code tab's editor never landed: %+v", ft)
	}

	app.symbols = &fakeSymbolSource{ready: true, rows: []symbolEntry{
		{Name: "dirty", Kind: "func", Line: 3, Col: 5, Detail: "func dirty()"},
		{Name: "f6", Kind: "func", Line: 2, Col: 0, Detail: "func f6()"},
	}}
	tr.Key(ui.Cmd|ui.Shift, ui.KeyO)
	pump(tr, 4)
	if !app.symbolOpen {
		t.Fatalf("the picker never opened: %v", tr.Texts())
	}
	if _, ok := tr.Find("Go to symbols"); !ok {
		t.Fatalf("the picker panel missing: %v", tr.Texts())
	}
	if _, ok := tr.Find("Symbol dirty"); !ok {
		t.Fatalf("the dirty row missing: %v", tr.Texts())
	}
	if _, ok := tr.Find("Symbol f6"); !ok {
		t.Fatalf("the f6 row missing: %v", tr.Texts())
	}

	// The filter narrows the rows; only f6 survives.
	tr.Type("f6")
	pump(tr, 4)
	if _, ok := tr.Find("Symbol f6"); !ok {
		t.Fatalf("f6 filtered away: %v", tr.Texts())
	}
	if _, ok := tr.Find("Symbol dirty"); ok {
		t.Fatalf("dirty survived the f6 query: %v", tr.Texts())
	}

	tr.TypeKey(0, ui.KeyEnter, "")
	pump(tr, 8)
	if app.symbolOpen {
		t.Fatal("Enter left the picker open")
	}
	if pos := ft.ed.CursorPos(); pos.Line != 2 || pos.Col != 0 {
		t.Fatalf("caret at %+v, want 2:0", pos)
	}
}

func TestSymbolPickerMissingServer(t *testing.T) {
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 8)
	wt := app.tab()
	app.openCodeTab(wt, "code.go")
	pump(tr, 8)
	app.symbols = &fakeSymbolSource{
		ready: false,
		note:  "gopls is not installed",
		hint:  "Install it with: go install golang.org/x/tools/gopls@latest",
	}
	tr.Key(ui.Cmd|ui.Shift, ui.KeyO)
	pump(tr, 4)
	if !app.symbolOpen || app.symbolLoading {
		t.Fatalf("missing server state: open=%v loading=%v", app.symbolOpen, app.symbolLoading)
	}
	if !tr.HasText("gopls is not installed") {
		t.Fatalf("the missing-server note absent: %v", tr.Texts())
	}
	if !tr.HasText("Install it with:") {
		t.Fatalf("the install hint absent: %v", tr.Texts())
	}
}

func TestSymbolEntryMethodOwner(t *testing.T) {
	e := symbolEntryOf(lsp.Symbol{
		Name:   "Serve",
		Kind:   6,
		Detail: "func (s *Server) Serve() error",
		Line:   6,
		Col:    17,
	}, "")
	if e.Name != "(*Server).Serve" {
		t.Fatalf("owner name %q", e.Name)
	}
	if e.Kind != "method" {
		t.Fatalf("kind %q", e.Kind)
	}
	// A detail without a receiver keeps the plain name.
	e = symbolEntryOf(lsp.Symbol{Name: "main", Kind: 12, Detail: "func main()"}, "")
	if e.Name != "main" || e.Kind != "func" {
		t.Fatalf("plain function: %+v", e)
	}
}

func TestSymbolRowsFor(t *testing.T) {
	rows := []symbolEntry{
		{Name: "alpha"},
		{Name: "beta"},
		{Name: "alphabet"},
	}
	got, capped := symbolRowsFor(rows, "")
	if len(got) != 3 || capped {
		t.Fatalf("empty query: %d capped=%v", len(got), capped)
	}
	got, capped = symbolRowsFor(rows, "alpha")
	if len(got) != 2 || capped {
		t.Fatalf("alpha query: %+v", got)
	}
	if got[0].Name != "alpha" {
		t.Fatalf("ranking put %q first", got[0].Name)
	}
	got, _ = symbolRowsFor(rows, "zzz")
	if len(got) != 0 {
		t.Fatalf("no-match query returned %+v", got)
	}
}

// symbolGoplsRepo is a clean single-package module: gopls can load it
// without the mixed fixture packages.
func symbolGoplsRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Charlie")
	gitRun(t, dir, "config", "user.email", "c@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	text := "package main\n\nimport \"fmt\"\n\ntype Server struct {\n\tName string\n}\n\nfunc (s *Server) Serve() error {\n\tfmt.Println(s.Name)\n\treturn nil\n}\n\nfunc main() {\n\tvar s Server\n\t_ = s.Serve()\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/symbols\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "the symbol fixture")
	return dir
}

// TestSymbolPickerWithGopls is the end-to-end check: the real server
// answer reaches the picker and Enter moves the caret. It skips where
// gopls is not installed, which is also the runtime's honest state.
func TestSymbolPickerWithGopls(t *testing.T) {
	if note, _, ok := lsp.Ready("main.go"); !ok {
		t.Skip(note)
	}
	resetAppState()
	dir := symbolGoplsRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 8)
	wt := app.tab()
	app.openCodeTab(wt, "main.go")
	pump(tr, 10)
	ft := wt.activeFileTab()
	if ft == nil || ft.ed == nil {
		t.Fatalf("the editor never landed: %+v", ft)
	}
	tr.Key(ui.Cmd|ui.Shift, ui.KeyO)
	deadline := time.Now().Add(slowWait(20 * time.Second))
	for time.Now().Before(deadline) && !tr.HasText("(*Server).Serve") {
		pump(tr, 2)
		time.Sleep(20 * time.Millisecond)
	}
	if !tr.HasText("(*Server).Serve") {
		t.Fatalf("gopls symbols never reached the picker: %v", tr.Texts())
	}
	// The receiver query matches only the method row.
	tr.Type("(*Server)")
	pump(tr, 4)
	tr.TypeKey(0, ui.KeyEnter, "")
	pump(tr, 8)
	if app.symbolOpen {
		t.Fatal("Enter left the picker open")
	}
	if pos := ft.ed.CursorPos(); pos.Line != 8 || pos.Col != 17 {
		t.Fatalf("caret at %+v, want 8:17", pos)
	}
}

// symbolNavRepo is a two-file module for workspace/definition jumps.
func symbolNavRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Charlie")
	gitRun(t, dir, "config", "user.email", "c@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/nav\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mainText := "package main\n\nfunc main() { otherHelper() }\n"
	otherText := "package main\n\nfunc otherHelper() {}\n"
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(mainText), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "other.go"), []byte(otherText), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "the navigation fixture")
	return dir
}

func TestWorkspaceSymbolPickerJumps(t *testing.T) {
	resetAppState()
	dir := symbolNavRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 8)
	wt := app.tab()
	app.openCodeTab(wt, "main.go")
	pump(tr, 8)

	fake := &fakeSymbolSource{ready: true, ws: []lsp.Symbol{
		{Name: "otherHelper", Kind: 12, Line: 2, Col: 5,
			Path: filepath.Join(dir, "other.go"), UTF16: true},
	}}
	app.symbols = fake
	tr.Key(ui.Cmd, ui.KeyT)
	pump(tr, 4)
	if !app.symbolOpen || app.symbolMode != symbolWorkspaceMode {
		t.Fatalf("workspace picker: open=%v mode=%v", app.symbolOpen, app.symbolMode)
	}
	if !tr.HasText("Type to search symbols across the workspace") {
		t.Fatalf("workspace prompt absent: %v", tr.Texts())
	}
	tr.Type("other")
	pump(tr, 8)
	if q := fake.lastWorkspaceQuery(); q != "other" {
		t.Fatalf("server query %q", q)
	}
	if !tr.HasText("otherHelper") {
		t.Fatalf("workspace row absent: %v", tr.Texts())
	}
	tr.TypeKey(0, ui.KeyEnter, "")
	pump(tr, 12)
	ft := wt.activeFileTab()
	if ft == nil || ft.path != "other.go" {
		t.Fatalf("jump landed on %+v", ft)
	}
	if pos := ft.ed.CursorPos(); pos.Line != 2 || pos.Col != 5 {
		t.Fatalf("caret at %+v, want 2:5", pos)
	}
}

func TestDefinitionJumpsWithF12(t *testing.T) {
	resetAppState()
	dir := symbolNavRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 8)
	wt := app.tab()
	app.openCodeTab(wt, "main.go")
	pump(tr, 8)
	ft := wt.activeFileTab()
	if ft == nil || ft.ed == nil {
		t.Fatalf("editor missing: %+v", ft)
	}
	app.symbols = &fakeSymbolSource{ready: true, locs: []lsp.Location{{
		Path: filepath.Join(dir, "other.go"), Line: 2, Character: 5,
	}}}
	ft.ed.GoTo(editor.Pos{Line: 2, Col: 14}) // otherHelper's call
	ft.focusEd = true
	pump(tr, 4)
	tr.Key(0, ui.KeyF12)
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if cur := wt.activeFileTab(); cur != nil && cur.path == "other.go" && cur.ed != nil {
			break
		}
		pump(tr, 2)
		time.Sleep(20 * time.Millisecond)
	}
	cur := wt.activeFileTab()
	if cur == nil || cur.path != "other.go" || cur.ed == nil {
		t.Fatalf("definition did not open other.go: %+v", cur)
	}
	if pos := cur.ed.CursorPos(); pos.Line != 2 || pos.Col != 5 {
		t.Fatalf("caret at %+v, want 2:5", pos)
	}
}

// TestReferencesWithShiftF12 checks the references request and its
// multi-target picker.
func TestReferencesWithShiftF12(t *testing.T) {
	resetAppState()
	dir := symbolNavRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 8)
	wt := app.tab()
	app.openCodeTab(wt, "main.go")
	pump(tr, 8)
	ft := wt.activeFileTab()
	if ft == nil || ft.ed == nil {
		t.Fatalf("editor missing: %+v", ft)
	}
	app.symbols = &fakeSymbolSource{ready: true, refs: []lsp.Location{
		{Path: filepath.Join(dir, "main.go"), Line: 2, Character: 14},
		{Path: filepath.Join(dir, "other.go"), Line: 4, Character: 5},
	}}
	ft.ed.GoTo(editor.Pos{Line: 4, Col: 5}) // otherHelper's declaration
	ft.focusEd = true
	pump(tr, 4)
	tr.Key(ui.Shift, ui.KeyF12)
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if app.symbolOpen {
			break
		}
		pump(tr, 2)
		time.Sleep(20 * time.Millisecond)
	}
	if !app.symbolOpen || app.symbolMode != symbolReferencesMode {
		t.Fatalf("the references picker never opened: open=%v mode=%v texts=%v",
			app.symbolOpen, app.symbolMode, tr.Texts())
	}
	if !tr.HasText("REFERENCES") {
		t.Fatalf("the picker is not labelled References: %v", tr.Texts())
	}
}

func TestHoverShowsServerText(t *testing.T) {
	resetAppState()
	dir := symbolNavRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 8)
	wt := app.tab()
	app.openCodeTab(wt, "main.go")
	pump(tr, 8)
	ft := wt.activeFileTab()
	if ft == nil || ft.ed == nil {
		t.Fatalf("editor missing: %+v", ft)
	}
	text := ft.ed.Buffer.String()
	off := strings.Index(text, "otherHelper")
	if off < 0 {
		t.Fatalf("fixture text lost otherHelper: %q", text)
	}
	app.symbols = &fakeSymbolSource{ready: true, hover: "HOVER: func otherHelper()"}
	ft.ed.OnHover(editor.HoverRequest{Offset: off, Version: ft.ed.Buffer.Version()})
	pump(tr, 8)
	if !tr.HasText("HOVER: func otherHelper()") {
		t.Fatalf("hover text absent: %v", tr.Texts())
	}
}

// TestDumpSymbolPicker writes the picker's dark and light faces for
// eyeball evidence; the fake rows keep gopls out of the shot.
func TestDumpSymbolPicker(t *testing.T) {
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
		dir := filesDumpRepo(t)
		if err := app.openTab(dir); err != nil {
			t.Fatal(err)
		}
		tr := ui.NewTester(app.view, 1100, 720)
		tr.SetDark(dark)
		pump(tr, 8)
		wt := app.tab()
		app.openCodeTab(wt, "src/highlight.go")
		pump(tr, 10)
		fake := &fakeSymbolSource{ready: true, rows: []symbolEntry{
			{Name: "scoreBallot", Kind: "func", Line: 5, Col: 5,
				Detail: "func scoreBallot(weights []float64, limit int) string"},
			{Name: "weights", Kind: "field", Line: 5, Col: 18, Depth: 1},
			{Name: "limit", Kind: "field", Line: 5, Col: 35, Depth: 1},
			{Name: "total", Kind: "var", Line: 6, Col: 1, Depth: 1},
			{Name: "label", Kind: "var", Line: 7, Col: 1, Depth: 1},
			{Name: "i", Kind: "var", Line: 8, Col: 5, Depth: 1},
		}}
		app.symbols = fake
		tr.Key(ui.Cmd|ui.Shift, ui.KeyO)
		pump(tr, 8)
		if !app.symbolOpen {
			t.Fatalf("%s: picker never opened: %v", suffix, tr.Texts())
		}
		writeShot(t, out+"/symbols-"+suffix+".png", tr)

		// The workspace face adds the file meta to the same row grammar.
		app.symbolReset()
		abs := filepath.Join(dir, "src", "highlight.go")
		fake.ws = []lsp.Symbol{
			{Name: "scoreBallot", Kind: 12, Detail: "highlight", Line: 5, Col: 5, Path: abs, UTF16: true},
			{Name: "total", Kind: 13, Detail: "scoreBallot", Line: 6, Col: 1, Path: abs, UTF16: true},
			{Name: "label", Kind: 13, Detail: "scoreBallot", Line: 7, Col: 1, Path: abs, UTF16: true},
		}
		app.workspaceSymbolToggle()
		pump(tr, 4)
		tr.Type("score")
		pump(tr, 8)
		if !app.symbolOpen || app.symbolMode != symbolWorkspaceMode {
			t.Fatalf("%s: workspace picker never opened: %v", suffix, tr.Texts())
		}
		writeShot(t, out+"/workspace-symbols-"+suffix+".png", tr)

		// The multi-target definition face shares the same rows.
		app.symbolReset()
		app.showDefinitionPicker(wt, []lsp.Location{
			{Path: abs, Line: 5, Character: 5},
			{Path: abs, Line: 6, Character: 1},
		}, false)
		pump(tr, 4)
		if !app.symbolOpen || app.symbolMode != symbolLocationsMode {
			t.Fatalf("%s: definition picker never opened: %v", suffix, tr.Texts())
		}
		writeShot(t, out+"/definitions-"+suffix+".png", tr)
	}
}

// TestJumpActivatesAlreadyOpenTab pins the definition path when the target
// already has a tab but is not the active one: the jump must bring it to
// the front, not park the caret on a hidden seat.
func TestJumpActivatesAlreadyOpenTab(t *testing.T) {
	resetAppState()
	dir := symbolNavRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 8)
	wt := app.tab()
	app.openCodeTab(wt, "main.go")
	app.openCodeTab(wt, "other.go")
	pump(tr, 8)
	if cur := wt.activeFileTab(); cur == nil || cur.path != "other.go" {
		t.Fatalf("setup active tab = %+v", cur)
	}
	app.jumpToEntry(wt, symbolEntry{Path: "main.go", Line: 2, Col: 5})
	pump(tr, 6)
	cur := wt.activeFileTab()
	if cur == nil || cur.path != "main.go" {
		t.Fatalf("jump did not activate the open main.go tab: %+v", cur)
	}
	if pos := cur.ed.CursorPos(); pos.Line != 2 || pos.Col != 5 {
		t.Fatalf("caret at %+v, want 2:5", pos)
	}
}

// TestHoverMarkdownRenders pins the hover card's Markdown seat: fences and
// emphasis render as content, never as their source marks.
func TestHoverMarkdownRenders(t *testing.T) {
	resetAppState()
	dir := symbolNavRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 8)
	wt := app.tab()
	app.openCodeTab(wt, "main.go")
	pump(tr, 8)
	ft := wt.activeFileTab()
	if ft == nil || ft.ed == nil {
		t.Fatalf("editor missing: %+v", ft)
	}
	off := strings.Index(ft.ed.Buffer.String(), "otherHelper")
	app.symbols = &fakeSymbolSource{ready: true, hoverMarkdown: true,
		hover: "### otherHelper\n\n**bold** text\n\n```go\nfunc otherHelper()\n```"}
	ft.ed.OnHover(editor.HoverRequest{Offset: off, Version: ft.ed.Buffer.Version()})
	pump(tr, 10)
	if !tr.HasText("bold") || !tr.HasText("otherHelper") {
		t.Fatalf("markdown hover text absent: %v", tr.Texts())
	}
	for _, text := range tr.Texts() {
		if strings.Contains(text, "```") || strings.Contains(text, "**bold**") {
			t.Fatalf("hover kept its markdown marks: %q", text)
		}
	}
}

// TestDefinitionOpensExternalFile pins the stdlib/module-cache jump: the
// target outside the repository opens as a read-only tab instead of a toast.
func TestDefinitionOpensExternalFile(t *testing.T) {
	resetAppState()
	dir := symbolNavRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 8)
	wt := app.tab()
	app.openCodeTab(wt, "main.go")
	pump(tr, 8)
	extDir := t.TempDir()
	extPath := filepath.Join(extDir, "external.go")
	if err := os.WriteFile(extPath, []byte("package external\n\nfunc Reachable() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ft := wt.activeFileTab()
	app.symbols = &fakeSymbolSource{ready: true, locs: []lsp.Location{{
		Path: extPath, Line: 2, Character: 5,
	}}}
	ft.focusEd = true
	pump(tr, 4)
	tr.Key(0, ui.KeyF12)
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if cur := wt.activeFileTab(); cur != nil && cur.external {
			break
		}
		pump(tr, 2)
	}
	cur := wt.activeFileTab()
	if cur == nil || !cur.external || cur.path != extPath {
		t.Fatalf("external definition did not open a tab: %+v", cur)
	}
	if cur.ed == nil || !cur.ed.ReadOnly || !strings.Contains(cur.ed.Buffer.String(), "func Reachable") {
		t.Fatalf("external tab did not load read-only text: %+v", cur)
	}
	if pos := cur.ed.CursorPos(); pos.Line != 2 || pos.Col != 5 {
		t.Fatalf("external caret at %+v, want 2:5", pos)
	}
	if !tr.HasText("Code editor") {
		t.Fatalf("the external editor never mounted: %v", tr.Texts())
	}
}
