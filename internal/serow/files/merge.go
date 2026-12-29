package files

// merge.go folds the status backends' staged/unstaged rows into the
// Changes list's one-row-per-path shape.

import (
	"slices"
	"strings"

	"github.com/antgroup/hugescm/internal/serow/git"
)

// WalkChanges visits the merged rows in path order without building
// them: path and the staged/unstaged marks at index 0/1. Both inputs are
// sorted by path; unsorted input falls back to a stable sort.
func WalkChanges(staged, unstaged []git.FileEntry, fn func(path string, a, b byte, orig string)) {
	staged, unstaged = sortedByPath(staged), sortedByPath(unstaged)
	i, j := 0, 0
	for i < len(staged) || j < len(unstaged) {
		var path string
		switch {
		case j >= len(unstaged) || (i < len(staged) && staged[i].Path < unstaged[j].Path):
			path = staged[i].Path
		case i >= len(staged) || unstaged[j].Path < staged[i].Path:
			path = unstaged[j].Path
		default:
			path = staged[i].Path
		}
		a, b := byte(' '), byte(' ')
		var orig string
		for i < len(staged) && staged[i].Path == path {
			a = RawMark(staged[i], 0)
			if staged[i].Orig != "" {
				orig = staged[i].Orig
			}
			i++
		}
		for j < len(unstaged) && unstaged[j].Path == path {
			b = RawMark(unstaged[j], 1)
			j++
		}
		fn(path, a, b, orig)
	}
}

func sortedByPath(entries []git.FileEntry) []git.FileEntry {
	if slices.IsSortedFunc(entries, comparePath) {
		return entries
	}
	sorted := slices.Clone(entries)
	slices.SortStableFunc(sorted, comparePath)
	return sorted
}

func comparePath(a, b git.FileEntry) int { return strings.Compare(a.Path, b.Path) }

// MergeChanges folds staged and unstaged entries into one row list.
func MergeChanges(staged, unstaged []git.FileEntry) []git.FileEntry {
	if len(staged) == 0 && len(unstaged) == 0 {
		return nil
	}
	rows := make([]git.FileEntry, 0, len(staged)+len(unstaged))
	WalkChanges(staged, unstaged, func(path string, a, b byte, orig string) {
		marks := [2]byte{a, b}
		rows = append(rows, git.FileEntry{Path: path, Marks: string(marks[:]), Orig: orig})
	})
	return rows
}

// ChangedCount returns how many distinct paths the two sides hold.
func ChangedCount(staged, unstaged []git.FileEntry) int {
	n := 0
	WalkChanges(staged, unstaged, func(string, byte, byte, string) { n++ })
	return n
}

// HasChanges reports whether either side holds any entry.
func HasChanges(staged, unstaged []git.FileEntry) bool {
	return len(staged) > 0 || len(unstaged) > 0
}

// RawMark reads a marks string at i verbatim, ' ' past the end.
func RawMark(e git.FileEntry, i int) byte {
	if i < len(e.Marks) {
		return e.Marks[i]
	}
	return ' '
}
