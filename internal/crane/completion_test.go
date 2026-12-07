package crane

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/crane/lsp"
)

// completionFixture opens the navigation repository's main.go and parks
// the caret after word at the first occurrence of the given text.
func completionFixture(t *testing.T, tr **ui.Tester, word string) (*workspaceTab, *fileTab, int) {
	t.Helper()
	dir := symbolNavRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	*tr = ui.NewTester(app.view, 1100, 720)
	(*tr).SetDark(true)
	pump(*tr, 8)
	wt := app.tab()
	app.openCodeTab(wt, "main.go")
	pump(*tr, 8)
	ft := wt.activeFileTab()
	if ft == nil || ft.ed == nil {
		t.Fatalf("editor missing: %+v", ft)
	}
	off := strings.Index(ft.ed.Buffer.String(), word)
	if off < 0 {
		t.Fatalf("fixture text lost %q: %q", word, ft.ed.Buffer.String())
	}
	return wt, ft, off + len(word)
}

func TestCompletionMenuShowsAndInserts(t *testing.T) {
	resetAppState()
	var tr *ui.Tester
	_, ft, off := completionFixture(t, &tr, "otherHelper")
	ft.ed.GoTo(ft.ed.Buffer.Pos(off))
	fake := &fakeSymbolSource{ready: true, completes: []lsp.CompletionItem{
		{Label: "otherHelperX", Kind: 3, Detail: "func otherHelperX()", InsertText: "otherHelperX", StartOffset: -1},
		{Label: "otherHelperY", Kind: 3, Detail: "func otherHelperY()", InsertText: "otherHelperY", StartOffset: -1},
	}}
	app.symbols = fake
	ft.ed.OnCompletion(editor.CompletionRequest{
		Offset: off, Prefix: "otherHelper", Version: ft.ed.Buffer.Version(), Explicit: true,
	})
	pump(tr, 8)
	if !tr.HasText("otherHelperX") {
		t.Fatalf("the completion list did not open: %v", tr.Texts())
	}
	line, col, n := fake.lastCompletionAt()
	pos := ft.ed.Buffer.Pos(off)
	if n == 0 || line != pos.Line || col != pos.Col {
		t.Fatalf("request position = %d:%d (n=%d), want %d:%d", line, col, n, pos.Line, pos.Col)
	}
	// Enter accepts the selected (first) item, replacing the typed word.
	tr.Key(0, ui.KeyEnter)
	pump(tr, 4)
	if got := ft.ed.Buffer.String(); !strings.Contains(got, "otherHelperX()") {
		t.Fatalf("completion was not inserted: %q", got)
	}
	if tr.HasText("otherHelperY") {
		t.Fatalf("the list stayed open after accepting: %v", tr.Texts())
	}
}

func TestCompletionDropsStaleVersion(t *testing.T) {
	resetAppState()
	var tr *ui.Tester
	_, ft, off := completionFixture(t, &tr, "otherHelper")
	ft.ed.GoTo(ft.ed.Buffer.Pos(off))
	app.symbols = &fakeSymbolSource{ready: true, completes: []lsp.CompletionItem{
		{Label: "ZzzCompletion", Kind: 3, InsertText: "ZzzCompletion", StartOffset: -1},
	}}
	ft.ed.OnCompletion(editor.CompletionRequest{
		Offset: off, Prefix: "otherHelper", Version: ft.ed.Buffer.Version(), Explicit: true,
	})
	// The text moves before the answer lands; the list must be dropped.
	ft.ed.Insert("!")
	pump(tr, 8)
	if tr.HasText("ZzzCompletion") {
		t.Fatalf("a stale completion list was shown: %v", tr.Texts())
	}
}

func TestCompletionMissingServerIsExplicit(t *testing.T) {
	resetAppState()
	var tr *ui.Tester
	_, ft, off := completionFixture(t, &tr, "otherHelper")
	app.symbols = &fakeSymbolSource{
		ready: false,
		note:  "gopls is not installed",
		hint:  "Install it with: go install golang.org/x/tools/gopls@latest",
	}
	ft.ed.OnCompletion(editor.CompletionRequest{
		Offset: off, Prefix: "otherHelper", Version: ft.ed.Buffer.Version(), Explicit: true,
	})
	pump(tr, 6)
	if !tr.HasText("gopls is not installed") || !tr.HasText("Install it with:") {
		t.Fatalf("the missing-server note absent: %v", tr.Texts())
	}
}

// TestCompletionWithGopls is the end-to-end check: the code tab's hook,
// the manager and the real server, with the answer landing on the frame.
// It skips where gopls is not installed.
func TestCompletionWithGopls(t *testing.T) {
	if _, _, ok := lsp.Ready("main.go"); !ok {
		t.Skip("gopls unavailable")
	}
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Charlie")
	gitRun(t, dir, "config", "user.email", "c@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	text := "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"hi\")\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/done\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "the completion fixture")

	resetAppState()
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
		t.Fatalf("editor missing: %+v", ft)
	}
	off := strings.Index(ft.ed.Buffer.String(), "fmt.Println") + len("fmt.")
	ft.ed.GoTo(ft.ed.Buffer.Pos(off))
	ft.ed.OnCompletion(editor.CompletionRequest{
		Offset: off, Version: ft.ed.Buffer.Version(), Explicit: true,
	})
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		pump(tr, 2)
		if tr.HasText("Sprintf") { // a fmt member the buffer does not carry
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("gopls completion never opened: %v", tr.Texts())
}

// TestDumpCodeCompletion writes the editor's completion menu in both
// themes for eyeball evidence; the fake items keep gopls out of the shot.
func TestDumpCodeCompletion(t *testing.T) {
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
		var tr *ui.Tester
		_, ft, off := completionFixture(t, &tr, "otherHelper")
		// Park after "oth" so the menu shows a realistic filtered list.
		off -= len("erHelper")
		ft.ed.GoTo(ft.ed.Buffer.Pos(off))
		tr.SetDark(dark)
		app.symbols = &fakeSymbolSource{ready: true, completes: []lsp.CompletionItem{
			{Label: "otherHelper", Kind: 3, Detail: "func otherHelper()", Documentation: "otherHelper runs the other side's helper.", InsertText: "otherHelper", StartOffset: -1},
			{Label: "otherHelperSync", Kind: 3, Detail: "func otherHelperSync(ctx context.Context) error", InsertText: "otherHelperSync", StartOffset: -1},
			{Label: "otherHelperAsync", Kind: 3, Detail: "func otherHelperAsync() <-chan struct{}", InsertText: "otherHelperAsync", StartOffset: -1},
			{Label: "otherHelperResult", Kind: 6, Detail: "var otherHelperResult Result", InsertText: "otherHelperResult", StartOffset: -1},
			{Label: "otherHelperKey", Kind: 14, Detail: "const otherHelperKey = \"other-helper\"", InsertText: "otherHelperKey", StartOffset: -1},
		}}
		ft.ed.OnCompletion(editor.CompletionRequest{
			Offset: off, Prefix: "oth", Version: ft.ed.Buffer.Version(), Explicit: true,
		})
		pump(tr, 8)
		if !tr.HasText("otherHelperSync") {
			t.Fatalf("%s: completion list absent: %v", suffix, tr.Texts())
		}
		writeShot(t, out+"/completion-"+suffix+".png", tr)
	}
}
