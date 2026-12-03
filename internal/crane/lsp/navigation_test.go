package lsp

import (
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
