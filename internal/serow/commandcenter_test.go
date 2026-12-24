package serow

// commandcenter_test.go pins the fuzzy matcher and overlay row builders.

import (
	"strings"
	"testing"
)

func sameInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestFuzzyMatch(t *testing.T) {
	cases := []struct {
		path, query string
		want        []int
	}{
		{"src/main.go", "main", []int{4, 5, 6, 7}},
		{"src/main.go", "sain", []int{0, 5, 6, 7}},
		{"src/main.go", "Main", []int{4, 5, 6, 7}},
		{"src/main.go", "xyz", nil},
		{"src/main.go", "main.go", []int{4, 5, 6, 7, 8, 9, 10}},
		{"code.go", "", nil},
	}
	for _, tc := range cases {
		if got := fuzzyMatch(tc.path, tc.query); !sameInts(got, tc.want) {
			t.Errorf("fuzzyMatch(%q, %q) = %v, want %v", tc.path, tc.query, got, tc.want)
		}
	}
}

func TestCcBuildRowsEmptyQuery(t *testing.T) {
	files := []string{"main.go", "notes.txt", "docs/readme.md", "src/alpha.go"}
	recents := []string{"docs/readme.md", "main.go"}
	rows, nRecents, capped := ccBuildRows(files, recents, "")
	if capped {
		t.Error("empty query read as capped")
	}
	if nRecents != 2 {
		t.Errorf("nRecents = %d, want 2", nRecents)
	}
	var got []string
	for _, r := range rows {
		got = append(got, r.path)
		if r.hits != nil {
			t.Errorf("empty-query row %q carries highlights %v", r.path, r.hits)
		}
	}
	want := []string{"docs/readme.md", "main.go", "notes.txt", "src/alpha.go"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("rows = %v, want %v", got, want)
	}
}

func TestCcBuildRowsEmptyCap(t *testing.T) {
	var files []string
	for i := range ccCapEmpty + 5 {
		files = append(files, "d"+strings.Repeat("x", i)+"/f.go")
	}
	rows, nRecents, _ := ccBuildRows(files, nil, "")
	if nRecents != 0 {
		t.Errorf("nRecents = %d, want 0", nRecents)
	}
	if len(rows) != ccCapEmpty {
		t.Errorf("empty query kept %d rows, want cap %d", len(rows), ccCapEmpty)
	}
}

func TestCcBuildRowsQuery(t *testing.T) {
	files := []string{"src/main.go", "main.go", "docs/readme.md"}
	rows, nRecents, capped := ccBuildRows(files, []string{"docs/readme.md"}, "MAIN")
	if nRecents != 0 || capped {
		t.Errorf("nRecents=%d capped=%v", nRecents, capped)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v, want the two main matches", rows)
	}
	if rows[0].path != "main.go" || rows[1].path != "src/main.go" {
		t.Errorf("ranked rows = %q, %q; tighter match should win", rows[0].path, rows[1].path)
	}
	if len(rows[0].hits) != 4 {
		t.Errorf("hits = %v, want four matched runes", rows[0].hits)
	}

	var many []string
	for i := range ccCapQuery + 10 {
		many = append(many, strings.Repeat("z", i)+"target.go")
	}
	rows, _, capped = ccBuildRows(many, nil, "target")
	if len(rows) != ccCapQuery || !capped {
		t.Errorf("query cap rows=%d capped=%v, want %d/true", len(rows), capped, ccCapQuery)
	}
}

func TestCcCommandQueryAndRows(t *testing.T) {
	if !ccIsCommandQuery(">") || !ccIsCommandQuery(">git") || ccIsCommandQuery("git") {
		t.Error("ccIsCommandQuery does not key on the leading '>'")
	}
	cmds := []paletteCommand{
		{id: "a", group: "Git", label: "Stage all", key: "Cmd+A"},
		{id: "b", group: "View", label: "Toggle terminal", key: "Ctrl+`"},
		{id: "c", group: "Git", label: "Stash all changes", key: ""},
	}
	rows := ccBuildCommandRows(cmds, "", []string{"c", "missing", "c", "a"})
	if len(rows) != len(cmds) {
		t.Fatalf("empty palette rows = %d, want %d", len(rows), len(cmds))
	}
	if rows[0].cmdID != "c" || rows[0].group != "Recently used" || rows[1].cmdID != "a" || rows[1].group != "Recently used" {
		t.Errorf("recent section = %+v %+v", rows[0], rows[1])
	}
	if rows[2].cmdID != "b" || rows[2].group != "View" {
		t.Errorf("catalog tail = %+v, want the unseen View command", rows[2])
	}

	filtered := ccBuildCommandRows(cmds, "stash", nil)
	if len(filtered) != 1 || filtered[0].cmdID != "c" {
		t.Errorf("label query = %+v", filtered)
	}
	grouped := ccBuildCommandRows(cmds, "git", nil)
	if len(grouped) != 2 {
		t.Errorf("group query = %+v, want the two Git commands", grouped)
	}
	if none := ccBuildCommandRows(cmds, "no-such-thing", nil); len(none) != 0 {
		t.Errorf("non-matching query = %+v", none)
	}
}
