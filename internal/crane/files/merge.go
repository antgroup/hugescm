package files

// merge.go folds the status backends' staged/unstaged rows into the
// Changes list's one-row-per-path shape.

import (
	"sort"

	"github.com/antgroup/hugescm/internal/crane/git"
)

// MergeChanges folds staged and unstaged entries into one row list.
func MergeChanges(staged, unstaged []git.FileEntry) []git.FileEntry {
	index := map[string]byte{}
	wtree := map[string]byte{}
	orig := map[string]string{}
	seen := map[string]bool{}
	var rows []git.FileEntry
	add := func(e git.FileEntry) {
		if !seen[e.Path] {
			seen[e.Path] = true
			rows = append(rows, git.FileEntry{Path: e.Path})
		}
	}
	for _, e := range staged {
		index[e.Path] = RawMark(e, 0)
		if e.Orig != "" {
			orig[e.Path] = e.Orig
		}
		add(e)
	}
	for _, e := range unstaged {
		wtree[e.Path] = RawMark(e, 1)
		add(e)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Path < rows[j].Path })
	for i := range rows {
		p := rows[i].Path
		a := byte(' ')
		if m, ok := index[p]; ok {
			a = m
		}
		b := byte(' ')
		if m, ok := wtree[p]; ok {
			b = m
		}
		rows[i].Marks = string(a) + string(b)
		rows[i].Orig = orig[p]
	}
	return rows
}

// RawMark reads a marks string at i verbatim, ' ' past the end.
func RawMark(e git.FileEntry, i int) byte {
	if i < len(e.Marks) {
		return e.Marks[i]
	}
	return ' '
}
