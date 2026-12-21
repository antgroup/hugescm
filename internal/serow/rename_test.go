package serow

// rename_test.go pins symbol rename: F2 prompts with the name under the
// caret, the server's workspace edit is written under the repository
// fence, open clean editors take the new text, and a dirty target
// refuses instead of racing.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/lsp"
)

// renameFixture opens the navigation repository's main.go with the caret
// on word, and returns the editor, the tab, and the word's offset.
func renameFixture(t *testing.T, word string) (*ui.Tester, *workspaceTab, string, int) {
	t.Helper()
	resetAppState()
	t.Cleanup(resetAppState)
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
	off := strings.Index(ft.ed.Buffer.String(), word)
	if off < 0 {
		t.Fatalf("fixture text lost %q", word)
	}
	ft.ed.GoTo(ft.ed.Buffer.Pos(off + 1))
	pump(tr, 2)
	return tr, wt, dir, off
}

func TestRenameSymbolWritesWorkspaceEdit(t *testing.T) {
	const word = "otherHelper"
	tr, wt, dir, off := renameFixture(t, word)
	ft := wt.activeFileTab()
	pos := ft.ed.Buffer.Pos(off)
	abs := filepath.Join(dir, "main.go")
	fake := &fakeSymbolSource{ready: true, renames: map[string][]lsp.TextEdit{
		abs: {{
			StartLine: pos.Line, StartChar: pos.Col,
			EndLine: pos.Line, EndChar: pos.Col + len(word),
			NewText: "renamedHelper",
		}},
	}}
	app.symbol.src = fake

	tr.Key(0, ui.KeyF2)
	pump(tr, 6)
	if !app.fileOpOpen.Peek() || !tr.HasText("Rename symbol") {
		t.Fatalf("the rename prompt did not open: %v", tr.Texts())
	}
	if got := app.fileOpText.Peek(); got != word {
		t.Fatalf("prompt text = %q, want the symbol %q", got, word)
	}
	diagnosticsPNG(t, tr, "rename-symbol.png")

	app.fileOpText.Set("renamedHelper")
	tr.Key(0, ui.KeyEnter)
	pump(tr, 10)
	if line, col, name, n := fake.lastRename(); n != 1 || name != "renamedHelper" || line != pos.Line || col != pos.Col {
		t.Fatalf("rename request %q at %d:%d (n=%d), want renamedHelper at %d:%d", name, line, col, n, pos.Line, pos.Col)
	}
	if app.fileOpOpen.Peek() {
		t.Fatalf("the prompt stayed open after a successful rename")
	}
	body, err := os.ReadFile(abs)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "renamedHelper") || strings.Contains(string(body), word) {
		t.Fatalf("disk text was not renamed: %q", body)
	}
	if got := ft.ed.Buffer.String(); !strings.Contains(got, "renamedHelper") {
		t.Fatalf("the open editor did not take the new text: %q", got)
	}
	if ft.dirty() {
		t.Fatalf("the renamed buffer reads dirty")
	}
}

func TestRenameSymbolRefusesDirtyTarget(t *testing.T) {
	const word = "otherHelper"
	tr, wt, dir, off := renameFixture(t, word)
	ft := wt.activeFileTab()
	// Make the target dirty before the prompt: its version at open is
	// current, so the dirty gate, not the version check, must refuse.
	ft.ed.GoTo(ft.ed.Buffer.Pos(ft.ed.Buffer.Len()))
	pump(tr, 1)
	tr.Type("x")
	pump(tr, 2)
	ft.ed.GoTo(ft.ed.Buffer.Pos(off + 1))
	pump(tr, 2)
	if !ft.ed.Focused() {
		t.Fatalf("the editor lost the keyboard after the edit")
	}
	pos := ft.ed.Buffer.Pos(off)
	abs := filepath.Join(dir, "main.go")
	fake := &fakeSymbolSource{ready: true, renames: map[string][]lsp.TextEdit{
		abs: {{
			StartLine: pos.Line, StartChar: pos.Col,
			EndLine: pos.Line, EndChar: pos.Col + len(word),
			NewText: "renamedHelper",
		}},
	}}
	app.symbol.src = fake

	tr.Key(0, ui.KeyF2)
	pump(tr, 6)
	app.fileOpText.Set("renamedHelper")
	tr.Key(0, ui.KeyEnter)
	pump(tr, 10)
	body, err := os.ReadFile(abs)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "renamedHelper") {
		t.Fatalf("a dirty target was renamed on disk: %q", body)
	}
	if !strings.Contains(app.fileOpErr, "Save or discard") {
		_, _, name, n := fake.lastRename()
		t.Fatalf("the refusal was not explained inline: err=%q n=%d name=%q busy=%v active=%v open=%v", app.fileOpErr, n, name, app.symbolRename.busy, app.symbolRename.active, app.fileOpOpen.Peek())
	}
}

func TestRenameHelpers(t *testing.T) {
	if !validSymbolName("hello") || !validSymbolName("_x1") || !validSymbolName("你好") {
		t.Fatalf("valid names were refused")
	}
	for _, name := range []string{"", "1x", "a b", "a-b", "a.b"} {
		if validSymbolName(name) {
			t.Errorf("validSymbolName(%q) = true", name)
		}
	}
	root := string(filepath.Separator) + filepath.Join("repo")
	if rel, ok := renameRel(root, filepath.Join(root, "a", "b.go")); !ok || rel != "a/b.go" {
		t.Errorf("renameRel inside = %q/%v", rel, ok)
	}
	if _, ok := renameRel(root, filepath.Join(root, "..", "x.go")); ok {
		t.Errorf("renameRel accepted an outside path")
	}
}
