package search

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestParseMatch(t *testing.T) {
	line := []byte(`{"type":"match","data":{"path":{"text":"./internal/a.go"},"lines":{"text":"func alpha() {}\r\n"},"line_number":7,"submatches":[{"match":{"text":"alpha"},"start":5,"end":10}]}}`)
	h, ok := parseMatch(line)
	if !ok {
		t.Fatal("a match record did not parse")
	}
	if h.Path != "internal/a.go" || h.Line != 6 || h.Col != 5 {
		t.Errorf("hit = %+v", h)
	}
	if h.Text != "func alpha() {}" || len(h.Submatches) != 1 || h.Submatches[0] != (Span{5, 10}) {
		t.Errorf("text = %q spans %+v", h.Text, h.Submatches)
	}
	// The stream's other records are not hits.
	for _, other := range []string{
		`{"type":"begin","data":{"path":{"text":"./a.go"}}}`,
		`{"type":"end","data":{"path":{"text":"./a.go"}}}`,
		`{"type":"summary","data":{}}`,
		`not json`,
	} {
		if _, ok := parseMatch([]byte(other)); ok {
			t.Errorf("non-match record parsed as a hit: %s", other)
		}
	}
}

func writeFixture(t *testing.T, dir, name, body string) {
	t.Helper()
	full := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSearchWithRipgrep(t *testing.T) {
	if _, ok := resolve(); !ok {
		t.Skip("ripgrep unavailable")
	}
	dir := t.TempDir()
	// ripgrep honors .gitignore inside a repository, marked by .git.
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, dir, "a.go", "package a\n\nfunc Alpha() {}\n")
	writeFixture(t, dir, "sub/b.txt", "nothing\nalpha twice alpha\n")
	writeFixture(t, dir, ".gitignore", "ignored.txt\n")
	writeFixture(t, dir, "ignored.txt", "alpha\n")
	writeFixture(t, dir, "binary.dat", "\x00alpha\n")

	hits, capped, err := Search(context.Background(), dir, "alpha", 100)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if capped {
		t.Errorf("a small scan reported capped")
	}
	if len(hits) != 2 {
		t.Fatalf("hits = %d, want 2: %+v", len(hits), hits)
	}
	if hits[0].Path != "a.go" || hits[0].Line != 2 || hits[0].Col != 5 {
		t.Errorf("first hit = %+v", hits[0])
	}
	if hits[1].Path != "sub/b.txt" || hits[1].Line != 1 ||
		len(hits[1].Submatches) != 2 || hits[1].Text != "alpha twice alpha" {
		t.Errorf("second hit = %+v", hits[1])
	}

	// Smart case: an uppercase query is sensitive, so only Alpha matches.
	hits, _, err = Search(context.Background(), dir, "Alpha", 100)
	if err != nil {
		t.Fatalf("sensitive search: %v", err)
	}
	if len(hits) != 1 || hits[0].Path != "a.go" || len(hits[0].Submatches) != 1 {
		t.Errorf("sensitive hits = %+v", hits)
	}

	// A missing term is an empty answer, not a failure.
	hits, _, err = Search(context.Background(), dir, "zzz-no-such-text", 100)
	if err != nil || len(hits) != 0 {
		t.Errorf("missing term = %d hits, err %v", len(hits), err)
	}

	// The cap stops the scan.
	hits, capped, err = Search(context.Background(), dir, "alpha", 1)
	if err != nil {
		t.Fatalf("capped search: %v", err)
	}
	if !capped || len(hits) != 1 {
		t.Errorf("cap = %v with %d hits", capped, len(hits))
	}
}

func TestSearchMatchOptions(t *testing.T) {
	if _, ok := resolve(); !ok {
		t.Skip("ripgrep unavailable")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, dir, "a.txt", "Alpha alpha ALPHA\nalpha1 alpha_ (alpha)\n")
	matches := func(m MatchOptions, query string) (int, error) {
		t.Helper()
		hits, _, err := SearchWith(context.Background(), dir, query, Options{Max: 100, Match: m})
		if err != nil {
			return 0, err
		}
		n := 0
		for _, h := range hits {
			n += len(h.Submatches)
		}
		return n, nil
	}
	cases := []struct {
		name   string
		query  string
		m      MatchOptions
		want   int
		wantOK bool
	}{
		{"smart case lowers", "alpha", MatchOptions{}, 6, true},
		{"forced case", "alpha", MatchOptions{CaseSensitive: true}, 4, true},
		{"whole word", "alpha", MatchOptions{WholeWord: true}, 4, true},
		{"regex", `alph[a]`, MatchOptions{Regex: true}, 6, true},
		{"regex anchored", `alpha$`, MatchOptions{Regex: true}, 1, true},
		{"invalid regex", `alpha(`, MatchOptions{Regex: true}, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := matches(tc.m, tc.query)
			if (err == nil) != tc.wantOK {
				t.Fatalf("err = %v, want ok %v", err, tc.wantOK)
			}
			if err == nil && got != tc.want {
				t.Errorf("matches = %d, want %d", got, tc.want)
			}
		})
	}
}

// TestSearchReplaceAgree pins the replace's consistency: for every
// grammar combination, the replacements equal the matches the search
// reported on the same bytes.
func TestSearchReplaceAgree(t *testing.T) {
	if _, ok := resolve(); !ok {
		t.Skip("ripgrep unavailable")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "Alpha alpha alpha1\nalpha_ (alpha) alpha\n"
	writeFixture(t, dir, "a.txt", body)
	cases := []struct {
		name  string
		query string
		m     MatchOptions
	}{
		{"literal", "alpha", MatchOptions{}},
		{"case", "alpha", MatchOptions{CaseSensitive: true}},
		{"whole word", "alpha", MatchOptions{WholeWord: true}},
		{"case and word", "alpha", MatchOptions{CaseSensitive: true, WholeWord: true}},
		{"regex", `al\w+`, MatchOptions{Regex: true}},
		{"regex word", `al\w+`, MatchOptions{Regex: true, WholeWord: true}},
		{"regex class", `[a]lpha`, MatchOptions{Regex: true}},
		{"regex escape", `\x41lpha`, MatchOptions{Regex: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hits, _, err := SearchWith(context.Background(), dir, tc.query, Options{Max: 100, Match: tc.m})
			if err != nil {
				t.Fatalf("search: %v", err)
			}
			want := 0
			for _, h := range hits {
				want += len(h.Submatches)
			}
			repl, err := NewReplacer(tc.query, "Z", tc.m)
			if err != nil {
				t.Fatalf("replacer: %v", err)
			}
			_, n := repl.Replace([]byte(body))
			if n != want {
				t.Errorf("replace rewrote %d, search reported %d", n, want)
			}
		})
	}
}

func TestSearchWithGlobs(t *testing.T) {
	if _, ok := resolve(); !ok {
		t.Skip("ripgrep unavailable")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, dir, "a.go", "alpha\n")
	writeFixture(t, dir, "b.md", "alpha\n")
	writeFixture(t, dir, "sub/c.go", "alpha\n")

	paths := func(opt Options) []string {
		t.Helper()
		hits, _, err := SearchWith(context.Background(), dir, "alpha", opt)
		if err != nil {
			t.Fatalf("search: %v", err)
		}
		var out []string
		for _, h := range hits {
			out = append(out, h.Path)
		}
		return out
	}
	if got := paths(Options{Include: "*.go"}); len(got) != 2 || got[0] != "a.go" || got[1] != "sub/c.go" {
		t.Errorf("include *.go = %v", got)
	}
	if got := paths(Options{Include: "*.go", Exclude: "sub/**"}); len(got) != 1 || got[0] != "a.go" {
		t.Errorf("include *.go, exclude sub = %v", got)
	}
	if got := paths(Options{Include: "sub/"}); len(got) != 1 || got[0] != "sub/c.go" {
		t.Errorf("include folder = %v", got)
	}
	if got := paths(Options{Exclude: "*.md"}); len(got) != 2 {
		t.Errorf("exclude *.md = %v", got)
	}
}

func TestParseGlobs(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"*.go", []string{"*.go"}},
		{" *.go , *.md ", []string{"*.go", "*.md"}},
		{"src/", []string{"src/**"}},
		{"{a,b}.go", []string{"{a,b}.go"}},
		{"[a,b].go, x", []string{"[a,b].go", "x"}},
		{`a\,b, c`, []string{`a\,b`, "c"}},
		{"a,,b,", []string{"a", "b"}},
	}
	for _, tc := range cases {
		got := ParseGlobs(tc.in)
		if len(got) != len(tc.want) {
			t.Errorf("ParseGlobs(%q) = %v, want %v", tc.in, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("ParseGlobs(%q)[%d] = %q, want %q", tc.in, i, got[i], tc.want[i])
			}
		}
	}
}

func TestReplaceAt(t *testing.T) {
	r, err := NewReplacer("alpha", "Beta", MatchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	content := []byte("alpha one Alpha two\n")
	out, n, ok := r.ReplaceAt(content, 0)
	if !ok || n != 1 || string(out) != "Beta one Alpha two\n" {
		t.Errorf("ReplaceAt(0) = %q (%d, %v)", out, n, ok)
	}
	// The second match starts at 10; the case-insensitive rule sees it.
	out, n, ok = r.ReplaceAt(content, 10)
	if !ok || n != 1 || string(out) != "alpha one Beta two\n" {
		t.Errorf("ReplaceAt(10) = %q (%d, %v)", out, n, ok)
	}
	// A stale offset that no longer starts a match is refused.
	if _, _, ok := r.ReplaceAt([]byte("xxxx\n"), 0); ok {
		t.Error("a stale offset replaced text")
	}
	if _, _, ok := r.ReplaceAt(content, len(content)+1); ok {
		t.Error("an out-of-range offset replaced text")
	}
}

func TestReplacer(t *testing.T) {
	cases := []struct {
		name        string
		query, repl string
		m           MatchOptions
		in          string
		out         string
		n           int
	}{
		{"sensitive", "Alpha", "Beta", MatchOptions{}, "Alpha alpha\n", "Beta alpha\n", 1},
		{"smart case insensitive", "alpha", "Beta", MatchOptions{}, "Alpha alpha\n", "Beta Beta\n", 2},
		{"forced sensitive", "alpha", "Beta", MatchOptions{CaseSensitive: true}, "Alpha alpha\n", "Alpha Beta\n", 1},
		{"literal dollars", "cost", "$1", MatchOptions{}, "cost cost\n", "$1 $1\n", 2},
		{"empty query", "", "x", MatchOptions{}, "unchanged\n", "unchanged\n", 0},
		{"deletion", "alpha ", "", MatchOptions{}, "alpha beta\n", "beta\n", 1},
		{"unicode case", "ä", "o", MatchOptions{}, "Ä ä\n", "o o\n", 2},
		{"whole word skips glued", "alpha", "X", MatchOptions{WholeWord: true}, "alpha alpha1 alpha_ (alpha)\n", "X alpha1 alpha_ (X)\n", 2},
		{"whole word punctuation edge needs space", "a-", "X", MatchOptions{WholeWord: true}, "a-b c-a-d\n", "a-b c-a-d\n", 0},
		{"whole word punctuation holds", "c++", "X", MatchOptions{WholeWord: true}, "use c++ here\n", "use X here\n", 1},
		{"regex alternation", "al(pha|to)", "X", MatchOptions{Regex: true}, "alpha alto delta\n", "X X delta\n", 2},
		{"regex keeps literal dollars", `a\d+`, "$1", MatchOptions{Regex: true}, "a1 a22\n", "$1 $1\n", 2},
		{"regex whole word", `\d+`, "N", MatchOptions{Regex: true, WholeWord: true}, "x1 22 y\n", "x1 N y\n", 1},
		{"regex smart case", `al.ha`, "X", MatchOptions{Regex: true}, "alpha ALPHA\n", "X X\n", 2},
		{"regex escape reads as its literal", `\x41lpha`, "X", MatchOptions{Regex: true}, "alpha Alpha\n", "alpha X\n", 1},
		{"regex assertion is not a literal", `\Bfoo`, "X", MatchOptions{Regex: true}, "afoo AFoo\n", "aX AX\n", 2},
		{"regex forced sensitive", `al.ha`, "X", MatchOptions{Regex: true, CaseSensitive: true}, "alpha ALPHA\n", "X ALPHA\n", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, err := NewReplacer(tc.query, tc.repl, tc.m)
			if err != nil {
				t.Fatal(err)
			}
			out, n := r.Replace([]byte(tc.in))
			if string(out) != tc.out || n != tc.n {
				t.Errorf("Replace = %q (%d), want %q (%d)", out, n, tc.out, tc.n)
			}
		})
	}
}
