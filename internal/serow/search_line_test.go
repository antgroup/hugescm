package serow

// search_line_test.go pins match-row trimming and plan counting.

import (
	"strings"
	"testing"
)

func TestSearchLineView(t *testing.T) {
	// Leading indentation is dropped and spans follow.
	text, hits := searchLineView("\t\tfoo bar", []searchSpan{{2, 5}}, 80)
	if text != "foo bar" || len(hits) != 3 || hits[0] != 0 || hits[2] != 2 {
		t.Errorf("trim = %q %v", text, hits)
	}
	// A long line windows around its first match with ellipses.
	long := strings.Repeat("a", 200) + "needle" + strings.Repeat("b", 200)
	text, hits = searchLineView(long, []searchSpan{{200, 206}}, 60)
	if !strings.HasPrefix(text, "…") || !strings.Contains(text, "needle") || !strings.HasSuffix(text, "…") {
		t.Errorf("window = %q", text)
	}
	runes := []rune(text)
	for _, h := range hits {
		if h < 0 || h >= len(runes) {
			t.Errorf("hit %d outside %d runes", h, len(runes))
		}
	}
	if len(hits) > 0 {
		if got := string(runes[hits[0] : hits[len(hits)-1]+1]); got != "needle" {
			t.Errorf("highlighted %q, want needle", got)
		}
	}
	// Multibyte text keeps spans on the right runes.
	text, hits = searchLineView("héllo 世界", []searchSpan{{7, 13}}, 80)
	if text != "héllo 世界" || len(hits) != 2 {
		t.Errorf("unicode = %q %v", text, hits)
	}
	// CRLF is trimmed from the row.
	if text, _ := searchLineView("x\r\n", nil, 80); text != "x" {
		t.Errorf("CRLF row = %q, want x", text)
	}
}

func TestSearchPlanCounts(t *testing.T) {
	hits := []searchHit{
		{Path: "two.txt", Line: 1, Spans: []searchSpan{{0, 6}, {11, 17}}},
		{Path: "one.txt", Line: 0, Spans: []searchSpan{{0, 6}}},
		{Path: "two.txt", Line: 4, Spans: []searchSpan{{2, 8}}},
		{Path: "empty.txt", Line: 0},
	}
	paths := searchPlanPaths(hits)
	if len(paths) != 3 {
		t.Errorf("paths = %v, want three unique paths", paths)
	}
	seen := map[string]bool{}
	for _, p := range paths {
		if seen[p] {
			t.Errorf("duplicate plan path %q", p)
		}
		seen[p] = true
	}
	for _, want := range []string{"two.txt", "one.txt", "empty.txt"} {
		if !seen[want] {
			t.Errorf("plan path %q missing from %v", want, paths)
		}
	}
	if got := searchPlanMatches(hits); got != 5 {
		t.Errorf("matches = %d, want 5 occurrences (an empty span row counts once)", got)
	}
	if got := searchSummary(hits); got != "5 matches in 3 files" {
		t.Errorf("summary = %q", got)
	}
}
