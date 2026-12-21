package serow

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

	"github.com/antgroup/hugescm/internal/serow/lsp"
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
	defFn         func(line, col int) []lsp.Location
	hover         string
	completes     []lsp.CompletionItem
	formatEdits   []lsp.TextEdit
	signature     lsp.SignatureHelp
	actions       []lsp.CodeAction
	renames       map[string][]lsp.TextEdit

	mu         sync.Mutex
	wsQuery    string
	compAt     [2]int // line, byte column of the last completion request
	compN      int
	sigAt      [2]int // line, byte column of the last signature-help request
	sigN       int
	codeAt     [2]int // line, byte column of the last code-action request
	codeN      int
	renameAt   [2]int
	renameName string
	renameN    int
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

func (f *fakeSymbolSource) Definition(_ context.Context, _ string, _, _ string, line, col int) ([]lsp.Location, error) {
	if f.defFn != nil {
		return f.defFn(line, col), f.err
	}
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

func (f *fakeSymbolSource) SignatureHelp(_ context.Context, _ string, _, _ string, line, col int) (lsp.SignatureHelp, error) {
	f.mu.Lock()
	f.sigAt = [2]int{line, col}
	f.sigN++
	f.mu.Unlock()
	return f.signature, f.err
}

func (f *fakeSymbolSource) CodeActions(_ context.Context, _ string, _, _ string, line, col int) ([]lsp.CodeAction, error) {
	f.mu.Lock()
	f.codeAt = [2]int{line, col}
	f.codeN++
	f.mu.Unlock()
	return f.actions, f.err
}

func (f *fakeSymbolSource) lastCodeActionAt() (int, int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.codeAt[0], f.codeAt[1], f.codeN
}

func (f *fakeSymbolSource) Rename(_ context.Context, _ string, _, _, newName string, line, col int) (map[string][]lsp.TextEdit, error) {
	f.mu.Lock()
	f.renameAt = [2]int{line, col}
	f.renameName = newName
	f.renameN++
	f.mu.Unlock()
	return f.renames, f.err
}

func (f *fakeSymbolSource) lastRename() (int, int, string, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.renameAt[0], f.renameAt[1], f.renameName, f.renameN
}

func (f *fakeSymbolSource) lastSignatureAt() (int, int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sigAt[0], f.sigAt[1], f.sigN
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 8)
	wt := app.tab()
	app.openCodeTab(wt, "code.go")
	pump(tr, 8)
	ft := wt.activeFileTab()
	if ft == nil || ft.ed == nil {
		t.Fatalf("the code tab's editor never landed: %+v", ft)
	}

	app.symbol.src = &fakeSymbolSource{ready: true, rows: []symbolEntry{
		{Name: "dirty", Kind: "func", Line: 3, Col: 5, Detail: "func dirty()"},
		{Name: "f6", Kind: "func", Line: 2, Col: 0, Detail: "func f6()"},
	}}
	tr.Key(ui.Cmd|ui.Shift, ui.KeyO)
	pump(tr, 4)
	if !app.symbol.open.Peek() {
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

	tr.Key(0, ui.KeyEnter)
	pump(tr, 8)
	if app.symbol.open.Peek() {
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 8)
	wt := app.tab()
	app.openCodeTab(wt, "code.go")
	pump(tr, 8)
	app.symbol.src = &fakeSymbolSource{
		ready: false,
		note:  "gopls is not installed",
		hint:  "Install it with: go install golang.org/x/tools/gopls@latest",
	}
	tr.Key(ui.Cmd|ui.Shift, ui.KeyO)
	pump(tr, 4)
	if !app.symbol.open.Peek() || app.symbol.fetchOn {
		t.Fatalf("missing server state: open=%v fetching=%v", app.symbol.open.Peek(), app.symbol.fetchOn)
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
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
	tr.Key(0, ui.KeyEnter)
	pump(tr, 8)
	if app.symbol.open.Peek() {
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 8)
	wt := app.tab()
	app.openCodeTab(wt, "main.go")
	pump(tr, 8)

	fake := &fakeSymbolSource{ready: true, ws: []lsp.Symbol{
		{Name: "otherHelper", Kind: 12, Line: 2, Col: 5,
			Path: filepath.Join(dir, "other.go"), UTF16: true},
	}}
	app.symbol.src = fake
	app.invalidate()
	tr.Key(ui.Cmd, ui.KeyT)
	pump(tr, 4)
	if !app.symbol.open.Peek() || app.symbol.mode != symbolWorkspaceMode {
		t.Fatalf("workspace picker: open=%v mode=%v", app.symbol.open.Peek(), app.symbol.mode)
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
	tr.Key(0, ui.KeyEnter)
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 8)
	wt := app.tab()
	app.openCodeTab(wt, "main.go")
	pump(tr, 8)
	ft := wt.activeFileTab()
	if ft == nil || ft.ed == nil {
		t.Fatalf("editor missing: %+v", ft)
	}
	app.symbol.src = &fakeSymbolSource{ready: true, locs: []lsp.Location{{
		Path: filepath.Join(dir, "other.go"), Line: 2, Character: 5,
	}}}
	ft.ed.GoTo(editor.Pos{Line: 2, Col: 14}) // otherHelper's call
	ft.focusEd = true
	app.invalidate()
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 8)
	wt := app.tab()
	app.openCodeTab(wt, "main.go")
	pump(tr, 8)
	ft := wt.activeFileTab()
	if ft == nil || ft.ed == nil {
		t.Fatalf("editor missing: %+v", ft)
	}
	app.symbol.src = &fakeSymbolSource{ready: true, refs: []lsp.Location{
		{Path: filepath.Join(dir, "main.go"), Line: 2, Character: 14},
		{Path: filepath.Join(dir, "other.go"), Line: 4, Character: 5},
	}}
	ft.ed.GoTo(editor.Pos{Line: 4, Col: 5}) // otherHelper's declaration
	ft.focusEd = true
	app.invalidate()
	pump(tr, 4)
	tr.Key(ui.Shift, ui.KeyF12)
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if app.symbol.open.Peek() {
			break
		}
		pump(tr, 2)
		time.Sleep(20 * time.Millisecond)
	}
	if !app.symbol.open.Peek() || app.symbol.mode != symbolReferencesMode {
		t.Fatalf("the references picker never opened: open=%v mode=%v texts=%v",
			app.symbol.open.Peek(), app.symbol.mode, tr.Texts())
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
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
	app.symbol.src = &fakeSymbolSource{ready: true, hover: "HOVER: func otherHelper()"}
	waitInitialLoads(t, tr, wt)
	ver := app.ver.Peek()
	ft.ed.OnHover(editor.HoverRequest{Offset: off, Version: ft.ed.Buffer.Version()})
	pump(tr, 8)
	if !tr.HasText("HOVER: func otherHelper()") {
		t.Fatalf("hover text absent: %v", tr.Texts())
	}
	if got := app.ver.Peek(); got != ver {
		t.Fatalf("a hover landing rebuilt the page (ver %d -> %d)", ver, got)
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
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
	app.symbol.src = &fakeSymbolSource{ready: true, hoverMarkdown: true,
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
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
	app.symbol.src = &fakeSymbolSource{ready: true, locs: []lsp.Location{{
		Path: extPath, Line: 2, Character: 5,
	}}}
	ft.focusEd = true
	app.invalidate()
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

// TestSymbolFloatSurvivesRebuild pins the float's new mount: it lives
// outside the page's rebuild, so typing filters in place and a page
// remount never takes its field, rows or keyboard down.
func TestSymbolFloatSurvivesRebuild(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 8)
	wt := app.tab()
	app.openCodeTab(wt, "code.go")
	pump(tr, 8)
	app.symbol.src = &fakeSymbolSource{ready: true, rows: []symbolEntry{
		{Name: "dirty", Kind: "func", Line: 3, Col: 5, Detail: "func dirty()"},
		{Name: "f6", Kind: "func", Line: 2, Col: 0, Detail: "func f6()"},
	}}
	tr.Key(ui.Cmd|ui.Shift, ui.KeyO)
	pump(tr, 4)
	if _, ok := tr.Find("Go to symbols"); !ok {
		t.Fatalf("the picker panel missing: %v", tr.Texts())
	}
	if !tr.Focused("Filter symbols") {
		t.Fatalf("the picker's field never took the keyboard: %v", tr.Texts())
	}
	ver := app.ver.Peek()
	// Typing filters the mounted rows through the query binding; the page
	// no longer rebuilds per keystroke.
	tr.Type("f6")
	pump(tr, 4)
	if got := app.ver.Peek(); got != ver {
		t.Fatalf("typing in the picker rebuilt the page (ver %d -> %d)", ver, got)
	}
	if _, ok := tr.Find("Symbol f6"); !ok {
		t.Fatalf("f6 filtered away: %v", tr.Texts())
	}
	if _, ok := tr.Find("Symbol dirty"); ok {
		t.Fatalf("dirty survived the f6 query: %v", tr.Texts())
	}
	if !tr.Focused("Filter symbols") {
		t.Fatalf("typing lost the field's keyboard")
	}
	// A rebuild of the page (a theme flip, a landing elsewhere) still
	// leaves the float and its keyboard standing.
	app.invalidate()
	pump(tr, 4)
	if _, ok := tr.Find("Go to symbols"); !ok {
		t.Fatalf("the page rebuild took the float down: %v", tr.Texts())
	}
	if !tr.Focused("Filter symbols") {
		t.Fatalf("the page rebuild took the field's keyboard")
	}
}

// TestSymbolAsyncDoesNotRebuild pins the workspace query's async path: a
// new key refetches and updates the mounted rows without a page rebuild.
func TestSymbolAsyncDoesNotRebuild(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	dir := symbolNavRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 8)
	wt := app.tab()
	app.openCodeTab(wt, "main.go")
	pump(tr, 8)
	fake := &fakeSymbolSource{ready: true, ws: []lsp.Symbol{
		{Name: "otherHelper", Kind: 12, Line: 2, Col: 5, Path: filepath.Join(dir, "other.go"), UTF16: true},
	}}
	app.symbol.src = fake
	app.invalidate()
	tr.Key(ui.Cmd, ui.KeyT)
	pump(tr, 4)
	if !app.symbol.open.Peek() || app.symbol.mode != symbolWorkspaceMode {
		t.Fatalf("workspace picker: open=%v mode=%v", app.symbol.open.Peek(), app.symbol.mode)
	}
	ver := app.ver.Peek()
	tr.Type("other")
	pump(tr, 8)
	if got := app.ver.Peek(); got != ver {
		t.Fatalf("a workspace query rebuilt the page (ver %d -> %d)", ver, got)
	}
	if q := fake.lastWorkspaceQuery(); q != "other" {
		t.Fatalf("server query %q", q)
	}
	if !tr.HasText("otherHelper") {
		t.Fatalf("the fetched row never showed: %v", tr.Texts())
	}
	if !tr.Focused("Search workspace symbols…") {
		t.Fatalf("the workspace field lost its keyboard")
	}
}

// TestDefinitionRetriesAtPointerWhenCaretIsStale pins the context-menu
// repair: mygo opens the menu on a secondary press without moving the
// caret, so the request can arrive at 0:0; the empty answer retries where
// the pointer was, and the jump follows the symbol aimed at.
func TestDefinitionRetriesAtPointerWhenCaretIsStale(t *testing.T) {
	resetAppState()
	dir := symbolNavRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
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
		t.Fatalf("fixture changed: %q", text)
	}
	caret, ok := ft.ed.Rect(off)
	if !ok {
		t.Fatal("the helper call has no rect")
	}
	editorRect, ok := tr.Find("Code editor")
	if !ok {
		t.Fatalf("editor rect missing: %v", tr.Texts())
	}
	tr.MoveTo(ui.Point{X: editorRect.X + caret.X + 2, Y: editorRect.Y + caret.Y + caret.H/2})
	pump(tr, 3)
	if wt.ptrState != ft.ed || wt.ptrAt.IsZero() {
		t.Fatalf("the pointer never reached the editor: state=%v at=%v", wt.ptrState == ft.ed, !wt.ptrAt.IsZero())
	}

	var retried [2]int
	fake := &fakeSymbolSource{ready: true}
	fake.defFn = func(line, col int) []lsp.Location {
		if line == 0 && col == 0 {
			return nil // the stale caret answers nothing
		}
		retried = [2]int{line, col}
		return []lsp.Location{{Path: filepath.Join(dir, "other.go"), Line: 2, Character: 5}}
	}
	app.symbol.src = fake
	// The menu would call with the caret it never moved.
	app.requestDefinition(wt, "main.go", ft.ed, 0)
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if cur := wt.activeFileTab(); cur != nil && cur.path == "other.go" {
			break
		}
		pump(tr, 2)
		time.Sleep(20 * time.Millisecond)
	}
	cur := wt.activeFileTab()
	if cur == nil || cur.path != "other.go" {
		t.Fatalf("the pointer retry did not jump: active=%+v retried=%v", cur, retried)
	}
	if retried[0] != 2 {
		t.Fatalf("the retry landed on line %d, want the helper call's line 2 (%v)", retried[0], retried)
	}
}

// TestDefinitionMenuUsesRightClickPointer pins the full context-menu
// repair: the caret stays on one symbol while the menu opens over another;
// Go to Definition must ask about the right-clicked symbol rather than the
// old caret's symbol.
func TestDefinitionMenuUsesRightClickPointer(t *testing.T) {
	resetAppState()
	dir := symbolNavRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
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
	lines := strings.Split(text, "\n")
	if len(lines) < 3 {
		t.Fatalf("fixture changed: %q", text)
	}
	ptrOff := strings.Index(text, "otherHelper")
	if ptrOff < 0 {
		t.Fatalf("fixture changed: %q", text)
	}
	ptrCol := strings.Index(lines[2], "otherHelper")
	// Park the caret on main, a different symbol on the same line.
	ft.ed.GoTo(editor.Pos{Line: 2, Col: 5})
	pump(tr, 2)
	caret, ok := ft.ed.Rect(ptrOff)
	if !ok {
		t.Fatal("the helper call has no rect")
	}
	editorRect, ok := tr.Find("Code editor")
	if !ok {
		t.Fatalf("editor rect missing: %v", tr.Texts())
	}
	pt := ui.Point{X: editorRect.X + caret.X + 2, Y: editorRect.Y + caret.Y + caret.H/2}
	var calls [][2]int
	fake := &fakeSymbolSource{ready: true}
	fake.defFn = func(line, col int) []lsp.Location {
		calls = append(calls, [2]int{line, col})
		if line == 2 && col < ptrCol {
			return []lsp.Location{{Path: filepath.Join(dir, "wrong.go"), Line: 0, Character: 0}}
		}
		return []lsp.Location{{Path: filepath.Join(dir, "other.go"), Line: 2, Character: 5}}
	}
	app.symbol.src = fake
	tr.RightClickAt(pt)
	if err := chooseMenu(tr, "Go to Definition"); err != nil {
		t.Fatalf("choose definition: %v (menu %v)", err, tr.Menu())
	}
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		cur := wt.activeFileTab()
		if cur != nil && cur.path == "other.go" {
			break
		}
		pump(tr, 2)
		time.Sleep(20 * time.Millisecond)
	}
	cur := wt.activeFileTab()
	if cur == nil || cur.path != "other.go" {
		t.Fatalf("menu definition landed on %+v, calls=%v", cur, calls)
	}
	if len(calls) == 0 || calls[0] != [2]int{2, ptrCol} {
		t.Fatalf("definition asked at %v, want the right-clicked symbol at 2:%d", calls, ptrCol)
	}
}
