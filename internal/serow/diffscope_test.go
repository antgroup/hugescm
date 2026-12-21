package serow

// diffscope_test.go covers the comparison side following the status
// (A3): a pinned side that vanishes moves the viewer to the surviving
// side, while All, explicit empty scopes and partially staged files hold.

import (
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/egoist/mygo/ui"
)

// scopeEntries names the first of a side's rows; nil stands for an
// absent row.
func scopeEntries(paths ...string) []git.FileEntry {
	out := make([]git.FileEntry, len(paths))
	for i, p := range paths {
		out[i] = git.FileEntry{Path: p}
	}
	return out
}

func TestFollowDiffMode(t *testing.T) {
	both := scopeEntries("a.go")
	none := []git.FileEntry(nil)
	cases := []struct {
		name                     string
		prevStaged, prevUnstaged []git.FileEntry
		staged, unstaged         []git.FileEntry
		mode, want               diffMode
	}{
		{
			name:       "worktree side vanished, staged survives",
			prevStaged: both, prevUnstaged: both, staged: both, unstaged: none,
			mode: diffWorktree, want: diffStaged,
		},
		{
			name:       "staged side vanished, worktree survives",
			prevStaged: both, prevUnstaged: both, staged: none, unstaged: both,
			mode: diffStaged, want: diffWorktree,
		},
		{
			name:       "All has no side to follow",
			prevStaged: both, prevUnstaged: both, staged: none, unstaged: both,
			mode: diffAll, want: diffAll,
		},
		{
			name:       "auto follows the row by itself",
			prevStaged: both, prevUnstaged: both, staged: both, unstaged: none,
			mode: diffAuto, want: diffAuto,
		},
		{
			name:       "an explicitly empty scope stays",
			prevStaged: both, prevUnstaged: none, staged: both, unstaged: none,
			mode: diffWorktree, want: diffWorktree,
		},
		{
			name:       "the pinned side that survives stays",
			prevStaged: both, prevUnstaged: both, staged: both, unstaged: both,
			mode: diffWorktree, want: diffWorktree,
		},
		{
			name:       "a vanished side with no other side stays",
			prevStaged: both, prevUnstaged: both, staged: none, unstaged: none,
			mode: diffWorktree, want: diffWorktree,
		},
	}
	for _, tc := range cases {
		if got := followDiffMode(tc.prevStaged, tc.prevUnstaged, tc.staged, tc.unstaged, "a.go", tc.mode); got != tc.want {
			t.Errorf("%s: follow = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// waitStatus loads the status until ok reports the landed snapshot.
func waitStatus(t *testing.T, tr *ui.Tester, tab *workspaceTab, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if ok() {
			pump(tr, 2)
			return
		}
		tab.loadStatus()
		pump(tr, 2)
	}
	t.Fatalf("the status never reached the wanted sides: staged %v unstaged %v",
		tab.stagedSnapshot(), tab.unstagedSnapshot())
}

// stagedOnly stages the fixture's worktree edit, so code.go is in the
// index alone.
func stagedOnly(t *testing.T, tr *ui.Tester, tab *workspaceTab, dir string) {
	t.Helper()
	gitRun(t, dir, "add", "code.go")
	waitStatus(t, tr, tab, func() bool {
		return hasPath(tab.stagedSnapshot(), "code.go") && !hasPath(tab.unstagedSnapshot(), "code.go")
	})
}

// TestDiffTabScopeFollowsStatus pins a file diff tab to the worktree
// side, stages the file underneath it, and watches the tab follow the
// staged side, then reset the index and watch it follow back.
func TestDiffTabScopeFollowsStatus(t *testing.T) {
	tr, tab, dir := openDiffFlow(t)
	waitDiffKey(t, tr, tab, diffKey("code.go", true))
	app.openDiffTab(tab, "code.go", true)
	pump(tr, 4)
	ft := tab.activeFileTab()
	if ft == nil || ft.kind != fileDiff {
		t.Fatalf("the diff tab never opened: %+v", ft)
	}
	ft.diffMode = diffWorktree
	app.invalidate()
	pump(tr, 2)
	waitDiffKey(t, tr, tab, diffKey("code.go", false))

	// Stage the worktree edit: its side vanishes, the tab follows Staged.
	stagedOnly(t, tr, tab, dir)
	if ft.diffMode != diffStaged {
		t.Errorf("after staging, the pinned tab is on %v, want Staged", ft.diffMode)
	}
	waitDiffKey(t, tr, tab, diffKey("code.go", true))

	// Reset the index: the staged side vanishes, the tab follows back.
	gitRun(t, dir, "reset", "-q", "HEAD", "--", "code.go")
	waitStatus(t, tr, tab, func() bool {
		return !hasPath(tab.stagedSnapshot(), "code.go") && hasPath(tab.unstagedSnapshot(), "code.go")
	})
	if ft.diffMode != diffWorktree {
		t.Errorf("after the reset, the pinned tab is on %v, want Worktree", ft.diffMode)
	}
	waitDiffKey(t, tr, tab, diffKey("code.go", false))
}

// TestChangesPaneScopeFollowsStatus rides the same rule on the Changes
// pane, whose pinned side lives on the workspace tab. A row click opens
// the file's tab, so close it first: the pane owns the face without one.
func TestChangesPaneScopeFollowsStatus(t *testing.T) {
	tr, tab, dir := openDiffFlow(t)
	waitDiffKey(t, tr, tab, diffKey("code.go", true))
	for len(tab.openFiles) > 0 {
		app.closeFileTab(tab, 0)
	}
	pump(tr, 4)
	if tab.selFile != "code.go" {
		t.Fatalf("the Changes selection left with the tab: %q", tab.selFile)
	}
	tab.diffMode, tab.diffModePath = diffWorktree, "code.go"
	app.invalidate()
	pump(tr, 2)
	waitDiffKey(t, tr, tab, diffKey("code.go", false))

	stagedOnly(t, tr, tab, dir)
	if tab.diffMode != diffStaged {
		t.Errorf("after staging, the Changes pane is on %v, want Staged", tab.diffMode)
	}
	waitDiffKey(t, tr, tab, diffKey("code.go", true))
}

// TestDiffScopeFollowGuards pins the two sides that must not move: All,
// and an explicitly opened empty scope whose side was already gone when
// the status landed.
func TestDiffScopeFollowGuards(t *testing.T) {
	tr, tab, dir := openDiffFlow(t)
	waitDiffKey(t, tr, tab, diffKey("code.go", true))
	app.openDiffTab(tab, "code.go", true)
	pump(tr, 4)
	ft := tab.activeFileTab()
	if ft == nil || ft.kind != fileDiff {
		t.Fatalf("the diff tab never opened: %+v", ft)
	}

	// All rides the header's pin across the vanish.
	ft.diffMode = diffAll
	app.invalidate()
	pump(tr, 2)
	waitDiffKey(t, tr, tab, diffAll.key("code.go"))
	stagedOnly(t, tr, tab, dir)
	if ft.diffMode != diffAll {
		t.Errorf("All followed a vanished side: %v", ft.diffMode)
	}

	// An empty scope opened after the side was already gone stays: pin
	// Worktree on the staged-only file, let the status land twice, then
	// change another file's staging so the follow rule would move it.
	ft.diffMode = diffWorktree
	app.invalidate()
	pump(tr, 2)
	waitDiffKey(t, tr, tab, diffKey("code.go", false))
	if err := writeWorktreeFile(dir+"/other.txt", "other\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "other.txt")
	waitStatus(t, tr, tab, func() bool {
		return hasPath(tab.stagedSnapshot(), "other.txt") && !hasPath(tab.unstagedSnapshot(), "code.go")
	})
	if ft.diffMode != diffWorktree {
		t.Errorf("an explicitly empty Worktree scope followed to %v", ft.diffMode)
	}
}
