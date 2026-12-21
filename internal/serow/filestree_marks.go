package serow

// filestree_marks.go projects the status snapshots onto the Files tree:
// one letter per changed file, a dot on every directory above one.

import (
	"strings"

	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
)

// treeMarks is one frame's flattened status decoration.
type treeMarks struct {
	files map[string]string // file path -> status letter
	dirs  map[string]bool   // directories holding changed files
}

// treeStatusSnapshots reads the merged-ready status sections in one
// critical section.
func (t *workspaceTab) treeStatusSnapshots() (staged, unstaged []git.FileEntry) {
	if t == nil {
		return nil, nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.staged, t.unstaged
}

// newTreeMarks folds the two status sections into the tree's decoration.
func newTreeMarks(staged, unstaged []git.FileEntry) treeMarks {
	m := treeMarks{files: map[string]string{}, dirs: map[string]bool{}}
	for _, e := range files.MergeChanges(staged, unstaged) {
		letter := treeMarkLetter(e)
		if letter == "" {
			continue
		}
		path := e.Path
		if dir, ok := strings.CutSuffix(path, "/"); ok {
			// Porcelain folds a fully untracked directory into one "dir/"
			// row; the directory itself carries the mark.
			m.dirs[dir] = true
			path = dir
		} else {
			m.files[path] = letter
		}
		for i := strings.LastIndexByte(path, '/'); i > 0; i = strings.LastIndexByte(path[:i], '/') {
			m.dirs[path[:i]] = true
		}
	}
	return m
}

// at returns the decoration a row carries: a status letter on a file, a
// dot on a directory holding a changed file, "" on a clean row. The tree
// reads it through a signal, so a landing repaints the mark in place.
func (m treeMarks) at(path string, dir bool) string {
	if dir {
		if m.dirs[path] {
			return "•"
		}
		return ""
	}
	return m.files[path]
}

// mark decorates one flattened row.
func (m treeMarks) mark(r *filesRow) {
	r.Mark = m.at(r.Path, r.Dir)
}

// treeMarkLetter folds a merged row's two marks into one letter, the
// worktree side first: an unstaged change is the one the user sees on
// disk. Untracked reads U, a conflict pair reads C.
func treeMarkLetter(e git.FileEntry) string {
	a, b := files.RawMark(e, 0), files.RawMark(e, 1)
	if treeConflictMark(a, b) {
		return "C"
	}
	if l := treeStatusLetter(b); l != "" {
		return l
	}
	return treeStatusLetter(a)
}

// treeConflictMark reports a porcelain unmerged pair.
func treeConflictMark(a, b byte) bool {
	switch string([]byte{a, b}) {
	case "DD", "AU", "UD", "UA", "DU", "AA", "UU":
		return true
	}
	return false
}

// treeStatusLetter maps one porcelain mark to the tree's letter, "" for
// clean or ignored.
func treeStatusLetter(m byte) string {
	switch m {
	case ' ', '!':
		return ""
	case '?':
		return "U"
	}
	return string(m)
}
