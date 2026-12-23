package serow

// codeaction_test.go pins the code-action menu: the chord asks at the
// caret, Enter applies the chosen action's edit as one buffer change, an
// empty answer says so, and Escape takes the menu down.

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/lsp"
)

func TestCodeActionsMenuApplies(t *testing.T) {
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
	if !ft.ed.Focused() {
		t.Fatalf("the editor does not hold the keyboard")
	}

	fake := &fakeSymbolSource{ready: true, actions: []lsp.CodeAction{{
		Title: "Add missing import",
		Edits: []lsp.TextEdit{{StartLine: 0, StartChar: 0, EndLine: 0, EndChar: 0, NewText: "// fixed\n"}},
	}}}
	app.symbol.src = fake

	before := ui.Untrack(ft.ed.Cursor)
	tr.Key(ui.Cmd, ui.KeyPeriod)
	pump(tr, 8)
	if !tr.HasText("Add missing import") {
		t.Fatalf("the code-action menu did not open: %v", tr.Texts())
	}
	diagnosticsPNG(t, tr, "code-actions.png")
	pos := ft.ed.Buffer.Pos(before)
	if line, col, n := fake.lastCodeActionAt(); n == 0 || line != pos.Line || col != pos.Col {
		t.Fatalf("request at %d:%d (n=%d), want %d:%d", line, col, n, pos.Line, pos.Col)
	}

	// Enter takes the only row: the edit lands at the top of the buffer
	// and the menu goes.
	tr.Key(0, ui.KeyEnter)
	pump(tr, 6)
	if !strings.HasPrefix(ft.ed.Buffer.String(), "// fixed\n") {
		t.Fatalf("the action's edit did not land: %q", ft.ed.Buffer.String())
	}
	if tr.HasText("Add missing import") {
		t.Fatalf("the menu stayed after picking: %v", tr.Texts())
	}
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && !ft.ed.Focused() {
		pump(tr, 1)
	}
	if !ft.ed.Focused() {
		t.Fatal("the editor did not regain the keyboard after the menu")
	}

	// An empty answer says so instead of opening an empty menu.
	fake.actions = nil
	tr.Key(ui.Cmd, ui.KeyPeriod)
	waitFrameText(t, tr, "No code actions here")

	// The dark appearance gets its own plate.
	fake.actions = []lsp.CodeAction{{
		Title: "Add missing import",
		Edits: []lsp.TextEdit{{StartLine: 0, StartChar: 0, EndLine: 0, EndChar: 0, NewText: "// fixed\n"}},
	}}
	tr.SetDark(true)
	pump(tr, 3)
	tr.Key(ui.Cmd, ui.KeyPeriod)
	pump(tr, 8)
	if !tr.HasText("Add missing import") {
		t.Fatalf("the menu did not open in the dark appearance: %v", tr.Texts())
	}
	diagnosticsPNG(t, tr, "code-actions-dark.png")
	tr.Key(0, ui.KeyEscape)
	pump(tr, 2)
	tr.SetDark(false)
	pump(tr, 2)
}
