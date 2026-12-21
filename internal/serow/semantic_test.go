package serow

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/lsp"
)

// TestSemanticEditorTokens pins the LSP-to-editor token type map and
// that unknown kinds keep the lexer's colors.
func TestSemanticEditorTokens(t *testing.T) {
	in := []lsp.SemanticToken{
		{Start: 0, End: 3, Type: "keyword"},
		{Start: 4, End: 8, Type: "function"},
		{Start: 9, End: 12, Type: "struct"},
		{Start: 13, End: 14, Type: "parameter"},
		{Start: 15, End: 16, Type: "unknown"},
		{Start: 20, End: 20, Type: "string"}, // empty range drops
	}
	got := semanticEditorTokens(in)
	want := []editor.SemanticToken{
		{Start: 0, End: 3, Kind: editor.TokenKeyword},
		{Start: 4, End: 8, Kind: editor.TokenFunction},
		{Start: 9, End: 12, Kind: editor.TokenType},
		{Start: 13, End: 14, Kind: editor.TokenVariable},
	}
	if len(got) != len(want) {
		t.Fatalf("tokens = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("token %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if semanticEditorTokens(nil) != nil {
		t.Error("empty input should stay nil")
	}
}

// TestSemanticEmptyAnswerRetriesThenSettles pins the bounded retry for
// empty server answers and that an answer whose token types all map to
// nothing settles at once instead of retrying forever.
func TestSemanticEmptyAnswerRetriesThenSettles(t *testing.T) {
	st := &editor.State{Buffer: editor.NewBuffer("package main\n")}
	a := &App{Host: newHost()}
	a.diag.text = "package main\n"
	a.diag.sem.path, a.diag.sem.st = "a.go", st
	a.diag.mu.Lock()
	a.diag.sem.gen = 1
	a.diag.mu.Unlock()
	land := func(raw int) {
		a.diag.mu.Lock()
		a.diag.sem.landing = &semanticLanding{gen: 1, path: "a.go", st: st, version: 0, raw: raw}
		a.diag.mu.Unlock()
		a.applySemanticLanding()
	}
	for i := 1; i <= semanticEmptyRetryMax; i++ {
		land(0)
		if a.diag.sem.haveApplied {
			t.Fatalf("empty answer settled after %d retries", i)
		}
		if a.diag.sem.retryAt.IsZero() {
			t.Fatalf("empty answer %d did not schedule a retry", i)
		}
	}
	land(0)
	if !a.diag.sem.haveApplied {
		t.Fatal("empty answer kept retrying past the bound")
	}

	// A non-empty server answer whose token types all lack an editor
	// kind is a final empty result, not a loading signal.
	st2 := &editor.State{Buffer: editor.NewBuffer("package main\n")}
	a2 := &App{Host: newHost()}
	a2.diag.text = "package main\n"
	a2.diag.sem.path, a2.diag.sem.st = "a.go", st2
	a2.diag.mu.Lock()
	a2.diag.sem.gen = 1
	a2.diag.mu.Unlock()
	a2.diag.mu.Lock()
	a2.diag.sem.landing = &semanticLanding{gen: 1, path: "a.go", st: st2, version: 0, raw: 1}
	a2.diag.mu.Unlock()
	a2.applySemanticLanding()
	if !a2.diag.sem.haveApplied {
		t.Fatal("a mapped-empty answer did not settle")
	}
}

// TestSemanticTokensLandOnEditor is the end-to-end check with gopls: the
// active code tab's editor receives semantic tokens over its lexer
// colors, and a buffer edit produces a fresh set.
func TestSemanticTokensLandOnEditor(t *testing.T) {
	if note, _, ok := lsp.Ready("main.go"); !ok {
		t.Skip(note)
	}
	body := "package main\n\nfunc add(a int, b int) int {\n\treturn a + b\n}\n"
	resetAppState()
	t.Cleanup(resetAppState)
	dir := diagRepo(t, body)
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
	waitToken := func(text func() string, want string, kind editor.TokenKind, what string) {
		t.Helper()
		deadline := time.Now().Add(slowWait(30 * time.Second))
		for time.Now().Before(deadline) {
			cur := text()
			for _, tk := range ft.ed.SemanticTokens {
				if tk.Start >= 0 && tk.End <= len(cur) && tk.Start < tk.End &&
					cur[tk.Start:tk.End] == want && tk.Kind == kind {
					return
				}
			}
			pump(tr, 2)
			time.Sleep(40 * time.Millisecond)
		}
		t.Fatalf("%s: no semantic token %q kind %v in %+v; diag open=%v disabled=%v syncing=%v ev=%d stv=%d path=%q; sem busy=%v disabled=%v applied=%d have=%v retry=%v path=%q textlen=%d stmatch=%v", what, want, kind, ft.ed.SemanticTokens, app.diag.open, app.diag.disabled, app.diag.syncing, app.diag.editorVersion, ft.ed.Buffer.Version(), app.diag.path, app.diag.sem.busy, app.diag.sem.disabled, app.diag.sem.applied, app.diag.sem.haveApplied, app.diag.sem.retryAt, app.diag.sem.path, len(app.diag.text), app.diag.st == ft.ed)
	}
	waitToken(func() string { return ft.ed.Buffer.String() }, "func", editor.TokenKeyword, "opened")
	waitToken(func() string { return ft.ed.Buffer.String() }, "add", editor.TokenFunction, "opened")

	next := body + "\nfunc mul(a int) int { return a * 2 }\n"
	ft.ed.Buffer.Set(next)
	waitToken(func() string { return next }, "mul", editor.TokenFunction, "after edit")
}

// TestSemanticTickClearsStaleTokensWhileSyncing pins the stale-overlay
// guard: when the buffer moves past the applied semantic token version,
// the old absolute ranges are cleared even while diagnostics are syncing
// or a semantic request is busy, so shifted text never keeps the old
// colors. Tokens for the applied version stay while the document is in
// sync.
func TestSemanticTickClearsStaleTokensWhileSyncing(t *testing.T) {
	newCase := func() (*App, *editor.State) {
		st := &editor.State{Buffer: editor.NewBuffer("package main\n\nvar x = 1\n")}
		st.Buffer.Set("package main\n\nvar x = 1\n// edited\n")
		st.SemanticTokens = []editor.SemanticToken{{Start: 0, End: 7, Kind: editor.TokenKeyword}}
		t := &workspaceTab{
			viewSel:    viewFiles,
			activeFile: 0,
			openFiles:  []fileTab{{kind: fileCode, path: "a.go", ed: st}},
		}
		a := &App{Host: newHost(), tabs: []*workspaceTab{t}, active: 0}
		a.diag.open = true
		a.diag.path, a.diag.st = "a.go", st
		a.diag.editorVersion = st.Buffer.Version()
		a.diag.text = st.Buffer.String()
		a.diag.sem.path, a.diag.sem.st = "a.go", st
		a.diag.sem.haveApplied, a.diag.sem.applied = true, 0
		return a, st
	}

	for _, tc := range []struct {
		name   string
		change func(*App)
	}{
		{"syncing", func(a *App) { a.diag.syncing = true }},
		{"busy", func(a *App) { a.diag.sem.busy = true }},
		{"diagnostics disabled", func(a *App) { a.diag.disabled = true }},
		{"semantic disabled", func(a *App) { a.diag.sem.disabled = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, st := newCase()
			tc.change(a)
			a.semanticTick()
			if len(st.SemanticTokens) != 0 {
				t.Fatalf("%s left %d stale semantic tokens", tc.name, len(st.SemanticTokens))
			}
		})
	}

	// Matching version: the valid overlay survives the sync/busy states.
	a, st := newCase()
	a.diag.sem.applied = st.Buffer.Version()
	a.diag.sem.busy = true
	a.semanticTick()
	if len(st.SemanticTokens) != 1 {
		t.Fatalf("current semantic tokens cleared while busy: %+v", st.SemanticTokens)
	}
}
