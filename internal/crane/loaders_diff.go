package crane

// loaders_diff.go holds the fallback diff face's loader and snapshots.

import (
	"strings"
	"sync"

	"github.com/antgroup/hugescm/internal/crane/files"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/diff"
)

// blobSide is one side of a two-sided read.
type blobSide struct {
	content                []byte
	missing, binary, trunc bool
	size                   int64
	err                    error
}

// diffMode is a diff face's comparison side. auto follows the file's
// included state; the other three are the header's explicit choices.
type diffMode uint8

const (
	diffAuto diffMode = iota
	diffStaged
	diffWorktree
	diffAll
)

// resolve folds auto onto the row's side.
func (m diffMode) resolve(included bool) diffMode {
	if m != diffAuto {
		return m
	}
	if included {
		return diffStaged
	}
	return diffWorktree
}

// followDiffMode follows a file across the index when the side a viewer
// was pinned to vanished with the status. It only moves when that side
// was there before and the other side is there now: an explicitly opened
// empty scope stays, a partially staged file stays on either side, and
// All has no side to follow.
func followDiffMode(prevStaged, prevUnstaged, staged, unstaged []git.FileEntry, path string, mode diffMode) diffMode {
	var cur, prev, other []git.FileEntry
	switch mode {
	case diffWorktree:
		cur, prev, other = unstaged, prevUnstaged, staged
	case diffStaged:
		cur, prev, other = staged, prevStaged, unstaged
	default:
		return mode
	}
	if hasPath(cur, path) || !hasPath(prev, path) || !hasPath(other, path) {
		return mode
	}
	if mode == diffWorktree {
		return diffStaged
	}
	return diffWorktree
}

// key names the loaded pair for this mode.
func (m diffMode) key(path string) string {
	switch m {
	case diffStaged:
		return diffKey(path, true)
	case diffAll:
		return "A:" + path
	default:
		return diffKey(path, false)
	}
}

// modeOfDiffKey reads a diff key's side back.
func modeOfDiffKey(key string) diffMode {
	switch {
	case strings.HasPrefix(key, "S:"):
		return diffStaged
	case strings.HasPrefix(key, "A:"):
		return diffAll
	default:
		return diffWorktree
	}
}

// groupDiffPaths is the group review tab's set for one side, in status
// order. A folder prefix narrows it to that subtree.
func (t *workspaceTab) groupDiffPaths(mode diffMode, prefix string) []string {
	if t == nil {
		return nil
	}
	var rows []git.FileEntry
	switch mode {
	case diffStaged:
		rows = t.stagedSnapshot()
	case diffAll:
		rows = files.MergeChanges(t.stagedSnapshot(), t.unstagedSnapshot())
	default:
		rows = t.unstagedSnapshot()
	}
	paths := make([]string, 0, len(rows))
	for _, f := range rows {
		if prefix != "" && f.Path != prefix && !strings.HasPrefix(f.Path, prefix+"/") {
			continue
		}
		paths = append(paths, f.Path)
	}
	return paths
}

// groupLand keeps a group tab's current file on its side: a vanished
// file resumes at the same index, clamped to the new set; an empty set
// leaves no file and the face says so. It returns the current diff key,
// the set and the index (-1 when empty).
func (t *workspaceTab) groupLand(ft *fileTab) (string, []string, int) {
	paths := t.groupDiffPaths(ft.diffMode, ft.groupPrefix)
	current := diffPathOf(ft.path)
	if current != "" {
		for i, p := range paths {
			if p == current {
				ft.groupIndex = i
				return ft.path, paths, i
			}
		}
	}
	if len(paths) == 0 {
		ft.path, ft.groupIndex = "", 0
		return "", paths, -1
	}
	idx := min(max(ft.groupIndex, 0), len(paths)-1)
	ft.groupIndex = idx
	ft.path = ft.diffMode.key(paths[idx])
	return ft.path, paths, idx
}

// label is the header chip's word.
func (m diffMode) label() string {
	switch m {
	case diffStaged:
		return "Staged"
	case diffAll:
		return "All"
	default:
		return "Worktree"
	}
}

// nextDiffMode is the one-chip cycle: Worktree → Staged → All.
func nextDiffMode(m diffMode) diffMode {
	switch m {
	case diffWorktree:
		return diffStaged
	case diffStaged:
		return diffAll
	default:
		return diffWorktree
	}
}

// loadDiff renders a file's diff on one side: staged is HEAD→index,
// worktree is index→disk, all is HEAD→disk.
func (t *workspaceTab) loadDiff(path string, mode diffMode) {
	if t.closed.Load() {
		return
	}
	ctx, cancel := t.readCtx()
	defer cancel()
	t.mu.Lock()
	b := t.backend
	key := mode.key(path)
	if b == nil || path == "" || key == t.diffFile || t.diffBusy {
		t.mu.Unlock()
		return
	}
	t.diffBusy = true
	t.mu.Unlock()
	defer t.invalidate()

	// Two-sided feeding: staged diffs HEAD against the index, unstaged the
	// index against the worktree, all HEAD against the worktree. The two
	// reads are independent; ask for both at once so a file's diff waits
	// for one read, not two.
	oldRev, newRev := ":0:", ""
	switch mode {
	case diffStaged:
		oldRev, newRev = "HEAD", ":0:"
	case diffAll:
		oldRev, newRev = "HEAD", ""
	}
	read := func(rev string) blobSide {
		c, miss, bin, tr, size, err := b.ReadBlobAt(ctx, rev, path, git.MaxReaderBytes)
		return blobSide{content: c, missing: miss, binary: bin, trunc: tr, size: size, err: err}
	}
	var oldS, newS blobSide
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); oldS = read(oldRev) }()
	go func() { defer wg.Done(); newS = read(newRev) }()
	wg.Wait()
	err := oldS.err
	if err == nil {
		err = newS.err
	}
	if err == nil {
		pd := diff.NewPair(oldS.content, newS.content, oldS.missing, oldS.binary, oldS.trunc,
			newS.missing, newS.binary, newS.trunc, oldS.size, newS.size)
		t.mu.Lock()
		t.diffBusy = false
		t.diff, t.diffFile, t.diffStaged, t.diffFailed = pd, key, mode == diffStaged, ""
		t.mu.Unlock()
		return
	}
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	t.diffBusy = false
	t.diffFailed = key
	t.mu.Unlock()
	t.repoErr("diff "+path, err)
}

func diffKey(path string, staged bool) string {
	if staged {
		return "S:" + path
	}
	return "W:" + path
}

// diffPathOf strips a diff key's side prefix; "A:" is the all side.
func diffPathOf(key string) string {
	for _, prefix := range []string{"S:", "W:", "A:"} {
		if rest, ok := strings.CutPrefix(key, prefix); ok {
			return rest
		}
	}
	return key
}

// diffSnapshot hands the pane the last parsed diff, nil before one has
// landed.
func (t *workspaceTab) diffSnapshot() *diff.Pair {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.diff
}

// diffMeta reads the landed diff's key and binary flag, so the pane can
// tell "not read yet" from "an empty diff" and re-aim stale placeholders.
func (t *workspaceTab) diffMeta() (key string, binary bool) {
	if t == nil {
		return "", false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.diffFile, t.diff != nil && t.diff.Binary
}

// diffFailedKey names the diffKey whose load last errored.
func (t *workspaceTab) diffFailedKey() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.diffFailed
}

func (t *workspaceTab) diffBusyNow() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.diffBusy
}
