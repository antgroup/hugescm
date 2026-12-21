package lsp

import (
	"strings"
	"testing"
)

func TestParseWorkspaceSymbols(t *testing.T) {
	raw := []byte(`[
		{"name":"Serve","kind":6,"containerName":"Server",
		 "location":{"uri":"file:///repo/main.go",
		 "range":{"start":{"line":8,"character":17},"end":{"line":8,"character":22}}}}
	]`)
	syms := parseWorkspaceSymbols(raw)
	if len(syms) != 1 {
		t.Fatalf("got %+v", syms)
	}
	s := syms[0]
	if s.Name != "Serve" || s.Detail != "Server" || s.Path != "/repo/main.go" ||
		s.Line != 8 || s.Col != 17 || !s.UTF16 {
		t.Fatalf("symbol %+v", s)
	}
}

func TestParseLocations(t *testing.T) {
	// A plain Location[].
	locs := parseLocations([]byte(`[
		{"uri":"file:///repo/a.go","range":{"start":{"line":2,"character":5},"end":{"line":2,"character":9}}}
	]`))
	if len(locs) != 1 || locs[0].Path != "/repo/a.go" || locs[0].Line != 2 || locs[0].Character != 5 {
		t.Fatalf("locations %+v", locs)
	}
	// LocationLink[] uses targetUri/targetSelectionRange.
	locs = parseLocations([]byte(`[
		{"targetUri":"file:///repo/b.go","targetSelectionRange":{"start":{"line":4,"character":1},"end":{"line":4,"character":2}}}
	]`))
	if len(locs) != 1 || locs[0].Path != "/repo/b.go" || locs[0].Line != 4 || locs[0].Character != 1 {
		t.Fatalf("links %+v", locs)
	}
	// A single Location object is also legal.
	locs = parseLocations([]byte(`{"uri":"file:///repo/c.go","range":{"start":{"line":0,"character":0}}}`))
	if len(locs) != 1 || locs[0].Path != "/repo/c.go" {
		t.Fatalf("single %+v", locs)
	}
}

func TestParseHover(t *testing.T) {
	cases := []struct {
		raw  string
		want HoverResult
	}{
		{`"func main()"`, HoverResult{Text: "func main()"}},
		{`{"contents":{"kind":"markdown","value":"**func** main()"}}`, HoverResult{Text: "**func** main()", Markdown: true}},
		{`{"contents":[{"language":"go","value":"func main()"},"more"]}`, HoverResult{Text: "```go\nfunc main()\n```\n\nmore", Markdown: true}},
		{`null`, HoverResult{}},
	}
	for _, tc := range cases {
		if got := parseHover([]byte(tc.raw)); got != tc.want {
			t.Fatalf("%s: got %+v, want %+v", tc.raw, got, tc.want)
		}
	}
}

func TestByteColumnUTF16RoundTrip(t *testing.T) {
	line := "// 你好 world"
	for _, byteCol := range []int{0, 3, 6, 9, 10, 15} {
		u := ByteColumnToUTF16(line, byteCol)
		if got := UTF16ColumnToByte(line, u); got != byteCol {
			t.Fatalf("byte %d -> utf16 %d -> byte %d", byteCol, u, got)
		}
	}
}

// TestServerErrorSurfacesOnEmptyNavigation pins the complaint passthrough:
// a server error seen during a request turns an empty answer into an
// error, while info messages and older complaints stay out.
func TestServerErrorSurfacesOnEmptyNavigation(t *testing.T) {
	c := &client{}
	mark := c.errorMark()
	if got := c.errorSince(mark); got != "" {
		t.Fatalf("fresh client has a note: %q", got)
	}
	c.handleNotification("window/showMessage", []byte(`{"type":3,"message":"just info"}`))
	if got := c.errorSince(mark); got != "" {
		t.Fatalf("info surfaced as an error: %q", got)
	}
	c.handleNotification("window/showMessage", []byte(`{"type":1,"message":"failed to load workspace"}`))
	if got := c.errorSince(mark); got != "failed to load workspace" {
		t.Fatalf("error not surfaced: %q", got)
	}
	next := c.errorMark()
	if got := c.errorSince(next); got != "" {
		t.Fatalf("an old error leaked into a later request: %q", got)
	}
	c.handleNotification("window/logMessage", []byte(`{"type":1,"message":"go: command not found"}`))
	if got := c.errorSince(next); got != "go: command not found" {
		t.Fatalf("log error not surfaced: %q", got)
	}
}

// TestNearestIdentifiers pins the caret fallback: the word beside the
// caret wins, a word under it is not retried, and byte columns survive
// multibyte text.
func TestNearestIdentifiers(t *testing.T) {
	line := "\tlevel := max(term.DetectColorLevel(), term.Level256)"
	// At the end of the line, "Level256" is the nearest word.
	if got := nearestIdentifiers(line, 0, len(line), 2); len(got) == 0 || got[0] != strings.LastIndex(line, "Level256") {
		t.Fatalf("line end: %v, want Level256 first", got)
	}
	// On the quote after Join(, the string's word is one byte away and
	// Join is the next candidate for the second retry.
	join := "\tp2 := path.Join(\"a\", \"b\")"
	quote := strings.Index(join, "(") + 1
	got2 := nearestIdentifiers(join, 0, quote, 2)
	if len(got2) != 2 || got2[0] != strings.Index(join, "\"a\"")+1 || got2[1] != strings.Index(join, "Join") {
		t.Fatalf("after paren: %v, want [a Join]", got2)
	}
	// A caret inside a word does not retry that same word.
	start := strings.Index(join, "Join")
	if got := nearestIdentifiers(join, 0, start+1, 1); len(got) == 1 && got[0] == start {
		t.Fatalf("caret inside Join retried Join: %v", got)
	}
	// Multibyte identifiers keep their byte starts.
	cjk := "x := 匹配值 + y"
	if got := nearestIdentifiers(cjk, 0, len(cjk), 2); len(got) == 0 || got[0] != strings.Index(cjk, "匹配值") {
		t.Fatalf("cjk: %v, want the multibyte word's byte start first", got)
	}
}
