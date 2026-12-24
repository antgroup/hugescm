package serow

// merge_test.go pins merge-state comparison and banners.

import (
	"testing"

	"github.com/antgroup/hugescm/internal/serow/git"
)

func TestMergeStateEqual(t *testing.T) {
	base := git.MergeState{
		Kind: "merge", Ours: ":2:", Theirs: ":3:", Base: "",
		Files: []git.ConflictFile{{Path: "a.go", Code: "UU"}},
	}
	same := base
	same.Files = append([]git.ConflictFile(nil), base.Files...)
	if !mergeStateEqual(base, same) {
		t.Error("identical states read as different")
	}
	diffs := []struct {
		name string
		edit func(*git.MergeState)
	}{
		{"kind", func(m *git.MergeState) { m.Kind = "rebase" }},
		{"ours", func(m *git.MergeState) { m.Ours = ":1:" }},
		{"theirs", func(m *git.MergeState) { m.Theirs = ":0:" }},
		{"base", func(m *git.MergeState) { m.Base = "abc" }},
		{"file count", func(m *git.MergeState) { m.Files = nil }},
		{"file path", func(m *git.MergeState) { m.Files = []git.ConflictFile{{Path: "b.go", Code: "UU"}} }},
		{"file code", func(m *git.MergeState) { m.Files = []git.ConflictFile{{Path: "a.go", Code: "AA"}} }},
	}
	for _, tc := range diffs {
		t.Run(tc.name, func(t *testing.T) {
			other := base
			other.Files = append([]git.ConflictFile(nil), base.Files...)
			tc.edit(&other)
			if mergeStateEqual(base, other) {
				t.Errorf("%s change read as equal", tc.name)
			}
		})
	}
}

func TestConflictPaths(t *testing.T) {
	st := git.MergeState{Files: []git.ConflictFile{{Path: "a.go"}, {Path: "pkg/b.go"}}}
	got := conflictPaths(st)
	if len(got) != 2 || got[0] != "a.go" || got[1] != "pkg/b.go" {
		t.Errorf("conflictPaths = %v", got)
	}
	if got := conflictPaths(git.MergeState{}); len(got) != 0 {
		t.Errorf("empty conflictPaths = %v", got)
	}
}

func TestMergeKindLabel(t *testing.T) {
	cases := map[string]string{
		"merge":       "Merge",
		"rebase":      "Rebase",
		"cherry-pick": "Cherry-pick",
		"revert":      "Revert",
		"replay":      "Replay",
		"":            "Operation",
		"unknown":     "Operation",
	}
	for kind, want := range cases {
		if got := mergeKindLabel(kind); got != want {
			t.Errorf("mergeKindLabel(%q) = %q, want %q", kind, got, want)
		}
	}
}
