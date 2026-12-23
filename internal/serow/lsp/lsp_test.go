package lsp

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

func isolateGoplsHome(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "darwin" {
		t.Setenv("HOME", t.TempDir())
	}
}

func TestReadFrame(t *testing.T) {
	for _, wire := range []string{
		"Content-Length: 5\r\n\r\nhello",
		"content-length: 5\n\nhello",
		"Content-Type: application/vscode-jsonrpc; charset=utf-8\r\nContent-Length: 5\r\n\r\nhello",
	} {
		got, err := readFrame(bufio.NewReader(strings.NewReader(wire)))
		if err != nil {
			t.Fatalf("%q: %v", wire, err)
		}
		if string(got) != "hello" {
			t.Fatalf("%q: got %q", wire, got)
		}
	}
}

func TestParseDocumentSymbolsHierarchical(t *testing.T) {
	text := "package main\n\ntype Server struct {\n    Name string\n}\n\nfunc (s *Server) Serve() error {\n    return nil\n}\n"
	raw := []byte(`[
		{"name":"Server","detail":"type Server struct","kind":23,
		 "range":{"start":{"line":2,"character":5},"end":{"line":4,"character":1}},
		 "selectionRange":{"start":{"line":2,"character":5},"end":{"line":2,"character":11}},
		 "children":[
			{"name":"Name","detail":"string","kind":8,
			 "range":{"start":{"line":3,"character":4},"end":{"line":3,"character":15}},
			 "selectionRange":{"start":{"line":3,"character":4},"end":{"line":3,"character":8}}}
		 ]},
		{"name":"Serve","detail":"func (s *Server) Serve() error","kind":6,
		 "range":{"start":{"line":6,"character":0},"end":{"line":8,"character":1}},
		 "selectionRange":{"start":{"line":6,"character":17},"end":{"line":6,"character":22}}}
	]`)
	syms, err := parseSymbols(raw, text)
	if err != nil {
		t.Fatal(err)
	}
	if len(syms) != 3 {
		t.Fatalf("got %d symbols: %+v", len(syms), syms)
	}
	if syms[0].Name != "Server" || syms[0].Depth != 0 || syms[0].Line != 2 || syms[0].Col != 5 {
		t.Fatalf("Server: %+v", syms[0])
	}
	if syms[1].Name != "Name" || syms[1].Depth != 1 || syms[1].Line != 3 || syms[1].Col != 4 {
		t.Fatalf("field: %+v", syms[1])
	}
	if syms[2].Name != "Serve" || syms[2].Depth != 0 || syms[2].Line != 6 || syms[2].Col != 17 {
		t.Fatalf("method: %+v", syms[2])
	}
}

func TestParseSymbolInformation(t *testing.T) {
	text := "package main\n\nfunc helper() {}\n"
	raw := []byte(`[
		{"name":"helper","kind":12,"location":{"uri":"file:///x.go",
		 "range":{"start":{"line":2,"character":5},"end":{"line":2,"character":11}}}}
	]`)
	syms, err := parseSymbols(raw, text)
	if err != nil {
		t.Fatal(err)
	}
	if len(syms) != 1 || syms[0].Name != "helper" || syms[0].Line != 2 || syms[0].Col != 5 || syms[0].Depth != 0 {
		t.Fatalf("got %+v", syms)
	}
}

func TestUTF16ColumnToByte(t *testing.T) {
	if got := utf16ColumnToByte([]string{"// 你好 world"}, 0, 5); got != 9 {
		t.Fatalf("CJK: got %d, want 9", got)
	}
	if got := utf16ColumnToByte([]string{"a😀b"}, 0, 3); got != 5 {
		t.Fatalf("emoji: got %d, want 5", got)
	}
	if got := utf16ColumnToByte([]string{"abc"}, 0, 0); got != 0 {
		t.Fatalf("zero: got %d", got)
	}
	if got := utf16ColumnToByte([]string{"abc"}, 5, 1); got != 0 {
		t.Fatalf("line out of range: got %d", got)
	}
}

func TestSpecFor(t *testing.T) {
	spec, ok := SpecFor("main.go")
	if !ok || spec.Command != "gopls" || spec.LanguageID != "go" {
		t.Fatalf("go spec: %+v ok=%v", spec, ok)
	}
	if _, ok := SpecFor("README.md"); ok {
		t.Fatal("markdown must not claim a server")
	}
	if note, _, ok := Ready("README.md"); ok || note == "" {
		t.Fatalf("unsupported ready note: %q ok=%v", note, ok)
	}
}

func TestManagerRejectsUnsupported(t *testing.T) {
	m := &Manager{}
	defer m.Close()
	if _, err := m.Symbols(context.Background(), t.TempDir(), "notes.txt", ""); err == nil {
		t.Fatal("a text file was accepted")
	}
}

// TestGoplsNavigation checks definition, hover and workspace symbols
// against the real server; it skips where gopls is not installed.
func TestGoplsNavigation(t *testing.T) {
	isolateGoplsHome(t)
	spec, _ := SpecFor("main.go")
	if _, ok := resolve(spec); !ok {
		t.Skip("gopls unavailable")
	}
	dir := t.TempDir()
	text := "package main\n\nfunc main() { helper() }\n\nfunc helper() {}\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/nav\n\ngo 1.21\n"), 0o644); err != nil {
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

	locs, err := m.Definition(ctx, dir, path, text, 2, 14)
	if err != nil {
		t.Fatalf("definition: %v", err)
	}
	found := false
	for _, loc := range locs {
		if loc.Path == path && loc.Line == 4 && loc.Character == 5 {
			found = true
		}
	}
	if !found {
		t.Fatalf("definition target missing: %+v", locs)
	}

	refs, err := m.References(ctx, dir, path, text, 2, 14)
	if err != nil {
		t.Fatalf("references: %v", err)
	}
	sawCall, sawDecl := false, false
	for _, loc := range refs {
		if loc.Path != path {
			continue
		}
		switch loc.Line {
		case 2:
			sawCall = true
		case 4:
			sawDecl = true
		}
	}
	if !sawCall || !sawDecl {
		t.Fatalf("references missing the call/declaration: %+v", refs)
	}

	tip, err := m.Hover(ctx, dir, path, text, 2, 14)
	if err != nil {
		t.Fatalf("hover: %v", err)
	}
	if !strings.Contains(tip.Text, "helper") {
		t.Fatalf("hover %q does not name helper", tip.Text)
	}
	if !tip.Markdown {
		t.Errorf("gopls hover lost its Markdown kind: %+v", tip)
	}

	syms, err := m.WorkspaceSymbols(ctx, dir, "helper")
	if err != nil {
		t.Fatalf("workspace symbols: %v", err)
	}
	names := map[string]bool{}
	for _, s := range syms {
		names[s.Name] = true
	}
	if !names["helper"] {
		t.Fatalf("workspace symbols missed helper: %+v", syms)
	}

	// A standard-library symbol resolves into GOROOT: Go to Definition
	// must be able to open std files, not just same-module targets.
	stdDir := t.TempDir()
	stdText := "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"x\") }\n"
	if err := os.WriteFile(filepath.Join(stdDir, "go.mod"), []byte("module example.com/std\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdPath := filepath.Join(stdDir, "main.go")
	if err := os.WriteFile(stdPath, []byte(stdText), 0o644); err != nil {
		t.Fatal(err)
	}
	stdLine := 4
	stdCol := strings.Index("func main() { fmt.Println(\"x\") }", "Println")
	stdLocs, err := m.Definition(ctx, stdDir, stdPath, stdText, stdLine, stdCol)
	if err != nil {
		t.Fatalf("std definition: %v", err)
	}
	foundStd := false
	for _, loc := range stdLocs {
		p := filepath.ToSlash(loc.Path)
		if strings.Contains(p, "/src/fmt/") {
			foundStd = true
			break
		}
	}
	if !foundStd {
		t.Fatalf("std definition did not reach GOROOT: %+v", stdLocs)
	}
}

// TestGoplsDiagnostics checks the persistent document lifecycle: a type
// error publishes, a didChange to valid code clears it.
func TestGoplsDiagnostics(t *testing.T) {
	isolateGoplsHome(t)
	spec, _ := SpecFor("main.go")
	if _, ok := resolve(spec); !ok {
		t.Skip("gopls unavailable")
	}
	dir := t.TempDir()
	bad := "package main\n\nfunc main() {\n\tvar x int = \"bad\"\n\t_ = x\n}\n"
	good := "package main\n\nfunc main() {\n\tvar x int = 1\n\t_ = x\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/diag\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "main.go")
	if err := os.WriteFile(path, []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &Manager{}
	defer m.Close()
	events := make(chan PublishDiagnostics, 16)
	m.SetDiagnosticsHandler(func(p PublishDiagnostics) { events <- p })
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	v1, err := m.OpenDocument(ctx, dir, path, bad)
	if err != nil {
		t.Fatal(err)
	}
	waitDiagnostics := func(version int, want bool) PublishDiagnostics {
		t.Helper()
		deadline := time.After(60 * time.Second)
		for {
			select {
			case p := <-events:
				if p.Version != version {
					continue
				}
				if want && len(p.Diagnostics) > 0 {
					return p
				}
				if !want && len(p.Diagnostics) == 0 {
					return p
				}
			case <-deadline:
				t.Fatalf("no diagnostics for version %d (want=%v)", version, want)
			}
		}
	}
	p := waitDiagnostics(v1, true)
	if p.Diagnostics[0].Severity != 1 {
		t.Fatalf("severity %d, want error", p.Diagnostics[0].Severity)
	}

	v2, err := m.ChangeDocument(ctx, dir, path, good)
	if err != nil {
		t.Fatal(err)
	}
	waitDiagnostics(v2, false)
	if err := m.CloseDocument(ctx, dir, path); err != nil {
		t.Fatal(err)
	}
}

// TestGoplsCompletion checks completion against the real server; it
// skips where gopls is not installed.
func TestGoplsCompletion(t *testing.T) {
	isolateGoplsHome(t)
	spec, _ := SpecFor("main.go")
	if _, ok := resolve(spec); !ok {
		t.Skip("gopls unavailable")
	}
	dir := t.TempDir()
	text := "package main\n\nimport \"fmt\"\n\nfunc main() {\n\t_ = fmt.Pr\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/cmp\n\ngo 1.21\n"), 0o644); err != nil {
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

	// The caret sits after "Pr" on line 5 (byte column 11).
	items, err := m.Completion(ctx, dir, path, text, 5, 11)
	if err != nil {
		t.Fatalf("completion: %v", err)
	}
	var printlnItem *CompletionItem
	for i := range items {
		if items[i].Label == "Println" {
			printlnItem = &items[i]
			break
		}
	}
	if printlnItem == nil {
		t.Fatalf("gopls offered no Println: %+v", items)
	}
	if printlnItem.InsertText == "" {
		t.Fatalf("Println carried no insertion text: %+v", *printlnItem)
	}
	if printlnItem.StartOffset != len("package main\n\nimport \"fmt\"\n\nfunc main() {\n\t_ = ")+len("fmt.") {
		t.Fatalf("Println edit start = %d", printlnItem.StartOffset)
	}
}

// TestGoplsDocumentSymbols is the integration check; it skips where
// gopls is not installed, which is also the honest runtime state.
func TestGoplsDocumentSymbols(t *testing.T) {
	isolateGoplsHome(t)
	spec, _ := SpecFor("main.go")
	if _, ok := resolve(spec); !ok {
		t.Skip("gopls unavailable")
	}
	dir := t.TempDir()
	text := "package main\n\nfunc main() { helper() }\n\nfunc helper() {}\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/symbols\n\ngo 1.21\n"), 0o644); err != nil {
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
	syms, err := m.Symbols(ctx, dir, path, text)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, s := range syms {
		names[s.Name] = true
	}
	if !names["main"] || !names["helper"] {
		t.Fatalf("gopls returned no main/helper: %+v", syms)
	}
}

// TestGoplsFormatting checks the whole-document format against the real
// server; it skips where gopls is not installed.
func TestGoplsFormatting(t *testing.T) {
	isolateGoplsHome(t)
	spec, _ := SpecFor("main.go")
	if _, ok := resolve(spec); !ok {
		t.Skip("gopls unavailable")
	}
	dir := t.TempDir()
	text := "package main\n\nfunc main() {\n\tx:=1\n\t_ = x\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/fmt\n\ngo 1.21\n"), 0o644); err != nil {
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
	edits, err := m.Format(ctx, dir, path, text)
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	if len(edits) == 0 {
		t.Fatal("gopls returned no formatting edits")
	}
	if got := applyWireEdits(text, edits); !strings.Contains(got, "x := 1") {
		t.Fatalf("the formatted text lacks x := 1: %q", got)
	}
}

// applyWireEdits splices protocol edits into text for the test's read.
func applyWireEdits(text string, edits []TextEdit) string {
	lines := strings.Split(text, "\n")
	starts := make([]int, len(lines))
	off := 0
	for i, l := range lines {
		starts[i] = off
		off += len(l) + 1
	}
	byteAt := func(line, char int) int {
		if line >= len(lines) {
			return len(text)
		}
		return starts[line] + UTF16ColumnToByte(lines[line], char)
	}
	type span struct {
		start, end int
		text       string
	}
	spans := make([]span, 0, len(edits))
	for _, e := range edits {
		spans = append(spans, span{start: byteAt(e.StartLine, e.StartChar), end: byteAt(e.EndLine, e.EndChar), text: e.NewText})
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	var b strings.Builder
	last := 0
	for _, s := range spans {
		b.WriteString(text[last:s.start])
		b.WriteString(s.text)
		last = s.end
	}
	b.WriteString(text[last:])
	return b.String()
}

// TestAugmentPathAppendsMissingOnly pins the fallback order: an existing
// PATH keeps its precedence, and only new directories are appended once.
func TestAugmentPathAppendsMissingOnly(t *testing.T) {
	sep := string(os.PathListSeparator)
	if got, want := augmentPath("/a"+sep+"/b", []string{"/a", "/c", "", "/c"}), "/a"+sep+"/b"+sep+"/c"; got != want {
		t.Fatalf("augmentPath = %q, want %q", got, want)
	}
	if got, want := augmentPath("", []string{"/x"}), "/x"; got != want {
		t.Fatalf("empty PATH = %q, want %q", got, want)
	}
}
