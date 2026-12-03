package crane

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/crane/lsp"
)

func TestEditorDiagnosticsOffsets(t *testing.T) {
	text := "你好 x\nvar y = 1\n"
	ds := []lsp.Diagnostic{
		{StartLine: 0, StartCharacter: 3, EndLine: 0, EndCharacter: 4,
			Severity: 1, Message: "x is wrong", Source: "gopls"},
	}
	got := editorDiagnostics(text, ds)
	if len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
	// 你好 is two 3-byte runes and a space: x starts at byte 7.
	if got[0].Start != 7 || got[0].End != 8 {
		t.Fatalf("offsets %+v, want 7..8", got[0])
	}
	if got[0].Severity != editor.SeverityError {
		t.Fatalf("severity %v", got[0].Severity)
	}
}

func TestDiagnosticsClearEmpty(t *testing.T) {
	if got := editorDiagnostics("package main\n", nil); got != nil {
		t.Fatalf("empty diagnostics %+v", got)
	}
}

func diagRepo(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Charlie")
	gitRun(t, dir, "config", "user.email", "c@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/diag\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "the diagnostics fixture")
	return dir
}

// TestDumpDiagnostics paints the underline and status fact with the
// real server; it skips where gopls is unavailable.
func TestDumpDiagnostics(t *testing.T) {
	if note, _, ok := lsp.Ready("main.go"); !ok {
		t.Skip(note)
	}
	out := "../../bin/crane"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	bad := "package main\n\nfunc main() {\n\tvar x int = \"bad\"\n\t_ = x\n}\n"
	for _, dark := range []bool{true, false} {
		suffix := "light"
		if dark {
			suffix = "dark"
		}
		resetAppState()
		if err := app.openTab(diagRepo(t, bad)); err != nil {
			t.Fatal(err)
		}
		tr := ui.NewTester(app.view, 1100, 720)
		tr.SetDark(dark)
		pump(tr, 8)
		wt := app.tab()
		app.openCodeTab(wt, "main.go")
		pump(tr, 10)
		ft := wt.activeFileTab()
		if ft == nil || ft.ed == nil {
			t.Fatalf("%s: editor missing: %+v", suffix, ft)
		}
		deadline := time.Now().Add(slowWait(30 * time.Second))
		for time.Now().Before(deadline) && len(ft.ed.Diagnostics()) == 0 {
			pump(tr, 2)
			time.Sleep(30 * time.Millisecond)
		}
		if len(ft.ed.Diagnostics()) == 0 {
			t.Fatalf("%s: diagnostics never arrived: %v", suffix, tr.Texts())
		}
		if !tr.HasText("1 error") {
			t.Fatalf("%s: status fact missing: %v", suffix, tr.Texts())
		}
		writeShot(t, out+"/diagnostics-"+suffix+".png", tr)
	}
}

// TestDiagnosticsPublishAndClear is the end-to-end check: gopls's error
// reaches the editor and status bar, then a fix clears it.
func TestDiagnosticsPublishAndClear(t *testing.T) {
	if note, _, ok := lsp.Ready("main.go"); !ok {
		t.Skip(note)
	}
	bad := "package main\n\nfunc main() {\n\tvar x int = \"bad\"\n\t_ = x\n}\n"
	good := "package main\n\nfunc main() {\n\tvar x int = 1\n\t_ = x\n}\n"
	resetAppState()
	dir := diagRepo(t, bad)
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

	deadline := time.Now().Add(slowWait(30 * time.Second))
	for time.Now().Before(deadline) && len(ft.ed.Diagnostics()) == 0 {
		pump(tr, 2)
		time.Sleep(30 * time.Millisecond)
	}
	if len(ft.ed.Diagnostics()) == 0 {
		t.Fatalf("gopls diagnostics never arrived: %v", tr.Texts())
	}
	if !tr.HasText("1 error") {
		t.Fatalf("the status bar lost the error count: %v", tr.Texts())
	}

	ft.ed.Buffer.Set(good)
	deadline = time.Now().Add(slowWait(30 * time.Second))
	for time.Now().Before(deadline) && len(ft.ed.Diagnostics()) > 0 {
		pump(tr, 2)
		time.Sleep(40 * time.Millisecond)
	}
	if len(ft.ed.Diagnostics()) != 0 {
		t.Fatalf("diagnostics survived the fix: %+v", ft.ed.Diagnostics())
	}
	if tr.HasText("1 error") {
		t.Fatalf("the status bar kept the stale count: %v", tr.Texts())
	}
}
