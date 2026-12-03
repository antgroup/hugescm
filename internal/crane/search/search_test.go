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

func TestReplacer(t *testing.T) {
	cases := []struct {
		name        string
		query, repl string
		in          string
		out         string
		n           int
	}{
		{"sensitive", "Alpha", "Beta", "Alpha alpha\n", "Beta alpha\n", 1},
		{"smart case insensitive", "alpha", "Beta", "Alpha alpha\n", "Beta Beta\n", 2},
		{"literal dollars", "cost", "$1", "cost cost\n", "$1 $1\n", 2},
		{"empty query", "", "x", "unchanged\n", "unchanged\n", 0},
		{"deletion", "alpha ", "", "alpha beta\n", "beta\n", 1},
		{"unicode case", "ä", "o", "Ä ä\n", "o o\n", 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, err := NewReplacer(tc.query, tc.repl)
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
