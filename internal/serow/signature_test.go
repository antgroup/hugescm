package serow

// signature_test.go pins the signature-help panel: "(" asks the server,
// the answer shows under the caret, "," asks again with the next
// parameter, and Escape takes it down.

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/lsp"
)

func TestSignatureHelpPanel(t *testing.T) {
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

	fake := &fakeSymbolSource{ready: true, signature: lsp.SignatureHelp{
		Signatures: []lsp.Signature{{
			Label: "helper(a int, b string)",
			Parameters: []lsp.SignatureParameter{
				{Label: "a int", Start: 7, End: 12},
				{Label: "b string", Start: 14, End: 22},
			},
		}},
		Active: 0, ActiveParameter: 0,
	}}
	app.symbol.src = fake
	waitInitialLoads(t, tr, wt)

	before := ui.Untrack(ft.ed.Cursor)
	tr.Type("(")
	pump(tr, 8)
	if !tr.HasText("helper(a int, b string)") {
		t.Fatalf("the signature panel did not open: %v", tr.Texts())
	}
	if line, col, n := fake.lastSignatureAt(); n == 0 || line != fsLine(ft.ed, before+1) || col != fsCol(ft.ed, before+1) {
		t.Fatalf("first request at %d:%d (n=%d), want %d:%d", line, col, n, fsLine(ft.ed, before+1), fsCol(ft.ed, before+1))
	}
	diagnosticsPNG(t, tr, "signature-help.png")

	// A comma asks again; the server now names the second parameter.
	// The buffer is already dirty, so the refreshed answer must not
	// rebuild the page.
	ver := app.ver.Peek()
	fake.signature.ActiveParameter = 1
	after := ui.Untrack(ft.ed.Cursor)
	tr.Type(",")
	pump(tr, 8)
	if !tr.HasText("helper(a int, b string)") {
		t.Fatalf("the panel closed on a comma: %v", tr.Texts())
	}
	if line, col, n := fake.lastSignatureAt(); n != 2 || line != fsLine(ft.ed, after+1) || col != fsCol(ft.ed, after+1) {
		t.Fatalf("second request at %d:%d (n=%d), want %d:%d", line, col, n, fsLine(ft.ed, after+1), fsCol(ft.ed, after+1))
	}
	if got := app.ver.Peek(); got != ver {
		t.Fatalf("a signature landing rebuilt the page (ver %d -> %d)", ver, got)
	}

	// Escape takes it down.
	tr.Key(0, ui.KeyEscape)
	pump(tr, 4)
	if tr.HasText("helper(a int, b string)") {
		t.Fatalf("the panel stayed after Escape: %v", tr.Texts())
	}

	// The dark appearance gets its own plate and voices.
	tr.SetDark(true)
	pump(tr, 3)
	tr.Type("(")
	pump(tr, 8)
	if !tr.HasText("helper(a int, b string)") {
		t.Fatalf("the panel did not open in the dark appearance: %v", tr.Texts())
	}
	diagnosticsPNG(t, tr, "signature-help-dark.png")
	tr.Key(0, ui.KeyEscape)
	pump(tr, 2)
	tr.SetDark(false)
	pump(tr, 2)
}

// fsLine and fsCol report the protocol position of a byte offset.
func fsLine(st *editor.State, off int) int {
	return st.Buffer.Pos(off).Line
}

func fsCol(st *editor.State, off int) int {
	return st.Buffer.Pos(off).Col
}
