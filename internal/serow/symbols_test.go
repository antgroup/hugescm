package serow

// symbols_test.go pins symbol row filtering, paths and method labels.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/antgroup/hugescm/internal/serow/lsp"
)

func TestSymbolRowsFor(t *testing.T) {
	rows := []symbolEntry{
		{Name: "ServeHTTP", Detail: "func (s *Server) ServeHTTP(...)"},
		{Name: "Handler", Detail: "type Handler interface"},
		{Name: "serve", Detail: "func serve()"},
		{Name: "Value", Detail: "serve value helper"},
	}
	got, capped := symbolRowsFor(rows, "")
	if capped || len(got) != len(rows) {
		t.Errorf("empty query = %d rows capped=%v, want all", len(got), capped)
	}
	got, capped = symbolRowsFor(rows, "serve")
	if capped || len(got) != 3 {
		t.Fatalf("query serve = %+v capped=%v, want three rows", got, capped)
	}
	if got[0].Name != "serve" || got[1].Name != "ServeHTTP" || got[2].Name != "Value" {
		t.Errorf("query serve order = %q, %q, %q; name matches then detail fallback",
			got[0].Name, got[1].Name, got[2].Name)
	}
	if got, capped := symbolRowsFor(rows, "hand"); capped || len(got) != 1 || got[0].Name != "Handler" {
		t.Errorf("query hand = %+v capped=%v", got, capped)
	}
	if got, _ := symbolRowsFor(rows, "zzz"); len(got) != 0 {
		t.Errorf("non-matching query = %+v", got)
	}

	// Over the cap: empty query and queries both report truncation.
	var many []symbolEntry
	for i := range symbolCap + 3 {
		many = append(many, symbolEntry{Name: "Sym" + string(rune('A'+i%26))})
	}
	if got, capped := symbolRowsFor(many, ""); len(got) != symbolCap || !capped {
		t.Errorf("empty cap = %d capped=%v, want %d/true", len(got), capped, symbolCap)
	}
	if got, capped := symbolRowsFor(many, "sym"); len(got) != symbolCap || !capped {
		t.Errorf("query cap = %d capped=%v, want %d/true", len(got), capped, symbolCap)
	}
}

func TestSymbolRowsRanking(t *testing.T) {
	rows := []symbolEntry{
		{Name: "zservehandler"},
		{Name: "serve"},
	}
	got, _ := symbolRowsFor(rows, "serve")
	if len(got) != 2 || got[0].Name != "serve" {
		t.Errorf("ranking = %+v, want tight match first", got)
	}
}

func TestRelToRoot(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "src")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(sub, "main.go")
	if err := os.WriteFile(file, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, ext := relToRoot(root, file); ext || got != "src/main.go" {
		t.Errorf("inside root = %q external=%v", got, ext)
	}
	if got, ext := relToRoot(root, filepath.Join(root, "gone.go")); ext || got != "gone.go" {
		t.Errorf("missing file inside root = %q external=%v", got, ext)
	}
	outside := filepath.Join(t.TempDir(), "std.go")
	if got, ext := relToRoot(root, outside); !ext || got != outside {
		t.Errorf("outside root = %q external=%v", got, ext)
	}
	if got, ext := relToRoot("", file); !ext || got != file {
		t.Errorf("empty root = %q external=%v", got, ext)
	}
	if got, ext := relToRoot(root, ""); got != "" || ext {
		t.Errorf("empty path = %q external=%v", got, ext)
	}
}

func TestRelToRootThroughSymlink(t *testing.T) {
	root := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(root, link); err != nil {
		t.Skipf("symlinks unsupported here: %v", err)
	}
	file := filepath.Join(root, "a.go")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, ext := relToRoot(link, file); ext || got != "a.go" {
		t.Errorf("symlinked root = %q external=%v", got, ext)
	}
}

func TestReceiverOwner(t *testing.T) {
	cases := map[string]string{
		"func (s *Server) Serve() error": "*Server",
		"func (Server) Close()":          "Server",
		"func f()":                       "",
		"func () f()":                    "",
		"":                               "",
	}
	for detail, want := range cases {
		if got := receiverOwner(detail); got != want {
			t.Errorf("receiverOwner(%q) = %q, want %q", detail, got, want)
		}
	}
}

func TestSymbolEntryOf(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "server.go")
	if err := os.WriteFile(file, []byte("package p\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := symbolEntryOf(lsp.Symbol{
		Name: "Serve", Detail: "func (s *Server) Serve()", Kind: 6,
		Line: 3, Col: 2, Path: file,
	}, root)
	if got.Name != "(*Server).Serve" || got.Meta != "server.go" || got.Path != "server.go" || got.External {
		t.Errorf("method symbol = %+v", got)
	}
	// A name already carrying its receiver is not wrapped twice.
	got = symbolEntryOf(lsp.Symbol{Name: "(*Server).Serve", Detail: "func (s *Server) Serve()", Kind: 6}, root)
	if got.Name != "(*Server).Serve" {
		t.Errorf("wrapped twice: %q", got.Name)
	}
	outside := filepath.Join(t.TempDir(), "std.go")
	got = symbolEntryOf(lsp.Symbol{Name: "Println", Kind: 12, Path: outside}, root)
	if !got.External || got.Path != outside || got.Meta != "std.go" {
		t.Errorf("external symbol = %+v", got)
	}
}

func TestSymbolKindLabel(t *testing.T) {
	cases := map[int]string{2: "module", 5: "class", 6: "method", 11: "iface", 12: "func", 23: "struct", 99: ""}
	for kind, want := range cases {
		if got := symbolKindLabel(kind); got != want {
			t.Errorf("symbolKindLabel(%d) = %q, want %q", kind, got, want)
		}
	}
}
