package serow

// diffmode_test.go pins diff mode cycling, keys and side-following.

import (
	"testing"

	"github.com/antgroup/hugescm/internal/serow/git"
)

func TestDiffModeResolveAndCycle(t *testing.T) {
	if got := diffAuto.resolve(true); got != diffStaged {
		t.Errorf("auto included = %v, want staged", got)
	}
	if got := diffAuto.resolve(false); got != diffWorktree {
		t.Errorf("auto excluded = %v, want worktree", got)
	}
	if got := diffAll.resolve(true); got != diffAll {
		t.Errorf("explicit mode changed: %v", got)
	}
	if diffWorktree.resolve(true) != diffWorktree || diffStaged.resolve(false) != diffStaged {
		t.Error("explicit modes did not pass through resolve")
	}
	if got := nextDiffMode(diffWorktree); got != diffStaged {
		t.Errorf("worktree -> %v", got)
	}
	if got := nextDiffMode(diffStaged); got != diffAll {
		t.Errorf("staged -> %v", got)
	}
	if got := nextDiffMode(diffAll); got != diffWorktree {
		t.Errorf("all -> %v", got)
	}
}

func TestDiffKeys(t *testing.T) {
	if got := diffKey("a.go", true); got != "S:a.go" {
		t.Errorf("staged key = %q", got)
	}
	if got := diffKey("a.go", false); got != "W:a.go" {
		t.Errorf("worktree key = %q", got)
	}
	if got := diffAll.key("a.go"); got != "A:a.go" {
		t.Errorf("all key = %q", got)
	}
	cases := map[string]diffMode{
		"S:a.go": diffStaged,
		"W:a.go": diffWorktree,
		"A:a.go": diffAll,
	}
	for key, want := range cases {
		if got := modeOfDiffKey(key); got != want {
			t.Errorf("modeOfDiffKey(%q) = %v, want %v", key, got, want)
		}
		if got := diffPathOf(key); got != "a.go" {
			t.Errorf("diffPathOf(%q) = %q", key, got)
		}
	}
	if got := diffPathOf("raw.go"); got != "raw.go" {
		t.Errorf("diffPathOf unprefixed = %q", got)
	}
}

func TestFollowDiffMode(t *testing.T) {
	a := []git.FileEntry{{Path: "a.go"}}
	none := []git.FileEntry(nil)
	cases := []struct {
		name                     string
		prevStaged, prevUnstaged []git.FileEntry
		staged, unstaged         []git.FileEntry
		mode                     diffMode
		want                     diffMode
	}{
		{"unstaged vanishes follows to staged", none, a, a, none, diffWorktree, diffStaged},
		{"staged vanishes follows to unstaged", a, none, none, a, diffStaged, diffWorktree},
		{"current side still present stays", none, a, a, a, diffWorktree, diffWorktree},
		{"previous side was absent stays", none, none, a, none, diffWorktree, diffWorktree},
		{"both sides vanish stays", none, a, none, none, diffWorktree, diffWorktree},
		{"all has no side to follow", none, a, a, none, diffAll, diffAll},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := followDiffMode(tc.prevStaged, tc.prevUnstaged, tc.staged, tc.unstaged, "a.go", tc.mode)
			if got != tc.want {
				t.Errorf("followDiffMode = %v, want %v", got, tc.want)
			}
		})
	}
}
