package git

// types.go holds the row and report shapes the views bind.

import (
	"strings"
	"time"
)

// FileEntry is one row of a changes section. Orig names a rename/copy's
// source path when the backend pairs the two sides (git status R/C).
type FileEntry struct {
	Path  string
	Marks string
	Orig  string
}

// RefKind tells a decoration chip's voice: a local branch or a tag.
type RefKind uint8

const (
	RefBranch RefKind = iota // refs/heads
	RefTag                   // refs/tags
)

// Ref is one decoration on a commit.
type Ref struct {
	Name string
	Kind RefKind
}

// CommitRow is one row of the history graph.
type CommitRow struct {
	Hash    string
	Parents []string
	Author  string
	When    time.Time
	Message string
	Body    string
	Refs    []Ref // decorations on this commit (branches, tags)
}

// CommitQuery asks for one page of HEAD's history. Skip counts the rows
// matching Text, so a search pages through its matches the same way the
// unfiltered history pages through commits.
type CommitQuery struct {
	Limit int    // rows to return; 0 answers none
	Skip  int    // matching rows to drop before the page
	Text  string // case-insensitive message/author substring, or a hash prefix; "" = all
}

// matchesCommit reports whether row answers a text filter already folded
// to lower case. A hash prefix answers the row it names, so typing a
// short hash finds the commit without a second backend probe.
func matchesCommit(row CommitRow, needle string) bool {
	if needle == "" {
		return true
	}
	if strings.HasPrefix(strings.ToLower(row.Hash), needle) {
		return true
	}
	if strings.Contains(strings.ToLower(row.Author), needle) {
		return true
	}
	if strings.Contains(strings.ToLower(row.Message), needle) {
		return true
	}
	return strings.Contains(strings.ToLower(row.Body), needle)
}

// CommitFile is one file of a commit's changeset.
type CommitFile struct {
	Path string
	Mark string // A/M/D/R(C); empty when the backend cannot tell
	Adds int
	Dels int
	Old  string // rename source path when present
}

// CompareFile is one row of a reference comparison's changeset. Path
// is the head-side path (a rename's new name), Old its base-side source
// path when the backend paired one.
type CompareFile struct {
	Path string
	Mark string // A/M/D/R
	Adds int
	Dels int
	Old  string
}

// CommitOptions are the composer's per-commit switches. The zero value
// is the plain commit: staged set, hooks run, unsigned.
type CommitOptions struct {
	AllowEmpty bool
	Sign       bool
	NoVerify   bool
}

// StashOptions are the stash-push switches. The zero value keeps the
// default: the whole working set, untracked files included.
type StashOptions struct {
	Message    string
	StagedOnly bool
}

// StashRow is one stash entry.
type StashRow struct {
	Index   int
	HashHex string
	Message string
	Author  string
	When    time.Time
}

// BranchTip is one picker row's sort key: the branch and its tip time.
type BranchTip struct {
	Name string
	Tip  time.Time
}
