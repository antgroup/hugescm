package serow

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/lsp"
)

// TestDiagTallySignal pins the status bar's count as a signal: a landing
// publishes the tally, and clearing the document zeroes it.
func TestDiagTallySignal(t *testing.T) {
	resetAppState()
	app.ensureDiagnosticsSignals()
	st := &editor.State{Buffer: editor.NewBuffer("package main\n")}
	st.SetDiagnostics(st.Buffer.Version(), []editor.Diagnostic{
		{Severity: editor.SeverityError},
		{Severity: editor.SeverityWarning, Message: "unused"},
		{Severity: editor.SeverityWarning, Message: "shadowed"},
		{Severity: editor.SeverityInfo, Message: "not counted"},
	})
	app.diag.st = st
	app.publishDiagCount()
	if got, want := app.diag.count.Peek(), (diagCounts{errs: 1, warns: 2}); got != want {
		t.Fatalf("tally %+v, want %+v", got, want)
	}
	app.diag.st = nil
	app.publishDiagCount()
	if got := app.diag.count.Peek(); got != (diagCounts{}) {
		t.Fatalf("cleared tally %+v", got)
	}
}

// TestDiagLandingDoesNotRebuild pins the landing seam: an answer signals
// the tally and the editor; the page, and any menu or click in flight,
// stands.
func TestDiagLandingDoesNotRebuild(t *testing.T) {
	resetAppState()
	app.diag.mu.Lock()
	app.diag.gen = 9
	app.diag.mu.Unlock()
	app.rebuildDirty.Store(false)
	app.landDiag(9, "main.go", 3, 1, "package main\n", nil)
	if app.rebuildDirty.Load() {
		t.Fatal("a diagnostics landing asked for a page rebuild")
	}
}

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

// TestDiagnosticsPublishAndClear is the end-to-end check: gopls's error
// reaches the editor and status bar, then a fix clears it.
func TestDiagnosticsPublishAndClear(t *testing.T) {
	isolateGoplsHome(t)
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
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
	pump(tr, 2)
	if len(ft.ed.GutterMarks) == 0 || ft.ed.GutterMarks[0].Icon != editor.GutterError {
		t.Fatalf("the diagnostic gutter mark never appeared: %+v", ft.ed.GutterMarks)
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
	pump(tr, 2)
	if len(ft.ed.GutterMarks) != 0 {
		t.Fatalf("the cleared diagnostics kept gutter marks: %+v", ft.ed.GutterMarks)
	}
	if tr.HasText("1 error") {
		t.Fatalf("the status bar kept the stale count: %v", tr.Texts())
	}
}
