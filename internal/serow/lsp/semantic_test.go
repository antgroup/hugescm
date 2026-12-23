package lsp

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseSemanticTokensRelative(t *testing.T) {
	text := "package main\n\nfunc f() {}\n"
	legend := []string{"keyword", "function", "variable"}
	// package(0:0,7) main(0:8,4) func(2:0,4) f(2:5,1)
	raw := []byte(`{"data":[
		0,0,7,0,0,
		0,8,4,2,0,
		2,0,4,0,0,
		0,5,1,1,0
	]}`)
	got := parseSemanticTokens(raw, text, legend)
	want := []SemanticToken{
		{Start: 0, End: 7, Type: "keyword"},
		{Start: 8, End: 12, Type: "variable"},
		{Start: 14, End: 18, Type: "keyword"},
		{Start: 19, End: 20, Type: "function"},
	}
	if len(got) != len(want) {
		t.Fatalf("tokens = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("token %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestParseSemanticTokensUTF16AndInvalid(t *testing.T) {
	// "a😀b": a at 0, the emoji spans two UTF-16 units and four bytes.
	text := "a😀b\n"
	legend := []string{"variable"}
	got := parseSemanticTokens([]byte(`{"data":[0,1,2,0,0]}`), text, legend)
	if len(got) != 1 || got[0].Start != 1 || got[0].End != 5 {
		t.Fatalf("emoji token = %+v, want 1..5", got)
	}
	for _, raw := range []string{"", "null", `{}`, `{"data":[0,0]}`} {
		if toks := parseSemanticTokens([]byte(raw), text, legend); len(toks) != 0 {
			t.Errorf("raw %q parsed to %+v", raw, toks)
		}
	}
}

func TestInitializeResultLegend(t *testing.T) {
	c := &client{}
	c.setInitializeResult([]byte(`{"capabilities":{"semanticTokensProvider":{"legend":{"tokenTypes":["namespace","function"]}}}}`))
	c.mu.Lock()
	got := append([]string(nil), c.semTypes...)
	c.mu.Unlock()
	if len(got) != 2 || got[1] != "function" {
		t.Fatalf("legend = %v", got)
	}
	c2 := &client{}
	c2.setInitializeResult([]byte(`{"capabilities":{}}`))
	c2.mu.Lock()
	defer c2.mu.Unlock()
	if len(c2.semTypes) != 0 {
		t.Fatalf("missing provider left a legend: %v", c2.semTypes)
	}
}

func TestGoplsSemanticTokens(t *testing.T) {
	isolateGoplsHome(t)
	spec, _ := SpecFor("main.go")
	if _, ok := resolve(spec); !ok {
		t.Skip("gopls unavailable")
	}
	dir := t.TempDir()
	text := "package main\n\nfunc add(a int, b int) int {\n\treturn a + b\n}\n\nfunc main() {\n\t_ = add(1, 2)\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/sem\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "main.go")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &Manager{}
	defer m.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	toks, err := m.SemanticTokens(ctx, dir, path, text)
	if err != nil {
		t.Fatalf("semantic tokens: %v", err)
	}
	if len(toks) == 0 {
		t.Fatal("gopls returned no semantic tokens")
	}
	has := func(wantText, wantType string) bool {
		for _, tk := range toks {
			if tk.Start >= 0 && tk.End <= len(text) && tk.Start < tk.End &&
				text[tk.Start:tk.End] == wantText && (wantType == "" || tk.Type == wantType) {
				return true
			}
		}
		return false
	}
	if !has("func", "keyword") {
		t.Fatalf("no keyword token for func: %+v", toks)
	}
	if !has("add", "function") {
		t.Fatalf("no function token for add: %+v", toks)
	}
	// A changed buffer gets a fresh set that includes the new function.
	next := text + "\nfunc mul(a int) int { return a * 2 }\n"
	toks2, err := m.SemanticTokens(ctx, dir, path, next)
	if err != nil {
		t.Fatalf("semantic tokens after edit: %v", err)
	}
	has2 := false
	for _, tk := range toks2 {
		if tk.Start >= 0 && tk.End <= len(next) && tk.Start < tk.End &&
			next[tk.Start:tk.End] == "mul" && tk.Type == "function" {
			has2 = true
			break
		}
	}
	if !has2 {
		t.Fatalf("edited buffer has no function token for mul: %+v", toks2)
	}
}
