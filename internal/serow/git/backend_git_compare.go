package git

// backend_git_compare.go is the git-CLI backend's reference comparison
// half: two -z diff passes (status letters, numstat tallies) and
// merge-base.

import (
	"context"
	"fmt"
	"strings"

	"github.com/antgroup/hugescm/modules/command"
)

// CompareFiles lists the changes from base to head. -M turns a moved
// file into one R row with its old path; head == "" diffs the base
// revision against the worktree. The two passes match CommitFiles'
// shape: --name-status for the letters, --numstat for the counts.
func (b *GitBackend) CompareFiles(ctx context.Context, base, head string) ([]CompareFile, error) {
	if base == "" {
		return nil, fmt.Errorf("compare: base revision is required")
	}
	rangeArgs := []string{base}
	if head != "" {
		rangeArgs = append(rangeArgs, head)
	}
	status, err := b.gitOut(ctx, append([]string{"diff", "--name-status", "-z", "-M"}, rangeArgs...)...)
	if err != nil {
		return nil, err
	}
	num, err := b.gitOut(ctx, append([]string{"diff", "--numstat", "-z", "-M"}, rangeArgs...)...)
	if err != nil {
		return nil, err
	}
	return joinCompareFiles(status, num), nil
}

// joinCompareFiles merges the two NUL-terminated answers by the head-side
// path. Status records are `letter\0path\0`, or `letter\0old\0new\0` for
// a rename/copy; numstat records are `adds\tdels\tpath\0`, or
// `adds\tdels\t\0old\0new\0` for a rename/copy.
func joinCompareFiles(status, num string) []CompareFile {
	rows := []CompareFile{}
	byPath := map[string]int{}
	index := func(path string) int {
		if i, ok := byPath[path]; ok {
			return i
		}
		rows = append(rows, CompareFile{Path: path})
		byPath[path] = len(rows) - 1
		return len(rows) - 1
	}
	if status != "" {
		recs := splitNUL(status)
		for i := 0; i < len(recs); i++ {
			code := recs[i]
			if code == "" {
				continue
			}
			letter := code[:1]
			i++
			if i >= len(recs) {
				break
			}
			oldPath, path := "", recs[i]
			if letter == "R" || letter == "C" {
				oldPath = recs[i]
				i++
				if i >= len(recs) {
					break
				}
				path = recs[i]
			}
			fi := index(path)
			rows[fi].Mark = letter
			rows[fi].Old = oldPath
		}
	}
	if num != "" {
		recs := splitNUL(num)
		for i := 0; i < len(recs); i++ {
			line := recs[i]
			adds, rest, ok1 := strings.Cut(line, "\t")
			dels, path, ok2 := strings.Cut(rest, "\t")
			if !ok1 || !ok2 {
				continue
			}
			if path == "" {
				// A rename/copy numstat carries old and new in the next
				// two records.
				if i+2 >= len(recs) {
					break
				}
				path = recs[i+2]
				i += 2
			}
			fi := index(path)
			rows[fi].Adds = parseNumstatCount(adds)
			rows[fi].Dels = parseNumstatCount(dels)
		}
	}
	return rows
}

// MergeBase returns the best common ancestor of a and b. An exit code
// of 1 is git's unrelated-histories answer; anything else is an error.
func (b *GitBackend) MergeBase(ctx context.Context, a, bRev string) (string, error) {
	if a == "" || bRev == "" {
		return "", fmt.Errorf("merge-base: both revisions are required")
	}
	cmd := command.New(ctx, b.root, b.gitBin, "merge-base", a, bRev)
	out, err := cmd.Output()
	if err != nil {
		if command.FromErrorCode(err) == 1 {
			return "", nil
		}
		return "", fmt.Errorf("git merge-base: %v", command.FromError(err))
	}
	return strings.TrimSpace(string(out)), nil
}
