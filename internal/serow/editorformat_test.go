package serow

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/lsp"
)

func TestApplyTextEdits(t *testing.T) {
	text := "package main\n\nvar 你好=1\n"
	// Line 2 is "var 你好=1"; 你好 sits at UTF-16 columns 4..6.
	edit := lsp.TextEdit{StartLine: 2, StartChar: 4, EndLine: 2, EndChar: 6, NewText: "世界"}
	out, mapped, offsetOK, ok := applyTextEdits(text, []lsp.TextEdit{edit}, 26)
	if !ok || !offsetOK {
		t.Fatalf("apply ok=%v offsetOK=%v", ok, offsetOK)
	}
	if want := "package main\n\nvar 世界=1\n"; out != want {
		t.Fatalf("out = %q, want %q", out, want)
	}
	if mapped != 26 {
		t.Fatalf("caret after the edit = %d, want 26", mapped)
	}
	// A caret inside the replaced range falls back to its line/column.
	_, mapped, offsetOK, ok = applyTextEdits(text, []lsp.TextEdit{edit}, 20)
	if !ok || offsetOK {
		t.Fatalf("inside-caret ok=%v offsetOK=%v", ok, offsetOK)
	}
	if mapped != 18+len("世界") {
		t.Fatalf("inside caret mapped = %d", mapped)
	}
	// Overlapping edits are refused rather than spliced blindly.
	over := []lsp.TextEdit{
		{StartLine: 2, StartChar: 0, EndLine: 2, EndChar: 5, NewText: "a"},
		{StartLine: 2, StartChar: 3, EndLine: 2, EndChar: 8, NewText: "b"},
	}
	if _, _, _, ok := applyTextEdits(text, over, 0); ok {
		t.Fatal("overlapping edits were accepted")
	}
	// No edits is a no-op.
	out, mapped, offsetOK, ok = applyTextEdits(text, nil, 7)
	if !ok || !offsetOK || out != text || mapped != 7 {
		t.Fatalf("empty edits = %q/%d/%v/%v", out, mapped, offsetOK, ok)
	}
}

func TestFormatDocumentCommand(t *testing.T) {
	tr, tab, _ := openTabFlow(t)
	app.openCodeTab(tab, "top.go")
	pump(tr, 8)
	ft := tab.activeFileTab()
	if ft == nil || ft.ed == nil {
		t.Fatalf("the code tab never built: %+v", ft)
	}
	if !ft.ed.Focused() {
		t.Fatalf("the editor does not hold the keyboard")
	}
	line := "// root known line"
	app.symbol.src = &fakeSymbolSource{ready: true, formatEdits: []lsp.TextEdit{{
		StartLine: 2, StartChar: 0, EndLine: 2, EndChar: len(line), NewText: "// formatted line",
	}}}
	tr.Key(ui.Shift|ui.Alt, ui.KeyF)
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && !strings.Contains(ft.ed.Buffer.String(), "// formatted line") {
		pump(tr, 2)
	}
	if got := ft.ed.Buffer.String(); !strings.Contains(got, "// formatted line") {
		t.Fatalf("the format chord did not reach the buffer: %q", got)
	}
	if !ft.dirty() {
		t.Fatal("formatting did not dirty the buffer")
	}
	if !tr.HasText("Formatted") {
		t.Fatalf("no format toast: %v", tr.Texts())
	}
}

// TestFormatDocumentWithGopls is the end-to-end check: the chord, the
// manager and the real server, with the edits landing on the buffer.
func TestFormatDocumentWithGopls(t *testing.T) {
	isolateGoplsHome(t)
	if _, _, ok := lsp.Ready("main.go"); !ok {
		t.Skip("gopls unavailable")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Charlie")
	gitRun(t, dir, "config", "user.email", "c@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	text := "package main\n\nfunc main() {\n\tx:=1\n\t_ = x\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/fmtui\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "fmt fixture")

	resetAppState()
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
	tr.Key(ui.Shift|ui.Alt, ui.KeyF)
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		pump(tr, 2)
		if strings.Contains(ft.ed.Buffer.String(), "x := 1") {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("gopls formatting never landed: %q", ft.ed.Buffer.String())
}
