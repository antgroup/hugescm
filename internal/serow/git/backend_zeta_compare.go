package git

// backend_zeta_compare.go is the zeta backend's reference comparison
// half. Two revisions go through the same DiffContext passes CommitFiles
// uses; merge-base runs the commit graph walk in process.

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"

	idxpkg "github.com/antgroup/hugescm/modules/plumbing/format/index"
	"github.com/antgroup/hugescm/modules/zeta/object"
)

// CompareFiles lists the changes from base to head. head == "" compares
// the base revision against the worktree. zeta's numstat names a rename
// as `old => new` (or the shared-prefix brace form), while name-status
// scores it under the old path; both shapes fold into one R row here.
func (b *ZetaBackend) CompareFiles(ctx context.Context, base, head string) ([]CompareFile, error) {
	if base == "" {
		return nil, fmt.Errorf("compare: base revision is required")
	}
	tally, err := b.zetaNumstat(ctx, base, head)
	if err != nil {
		return nil, err
	}
	letters, err := b.zetaNameStatus(ctx, base, head)
	if err != nil {
		return nil, err
	}
	files := make([]CompareFile, 0, len(tally))
	for _, n := range tally {
		f := CompareFile{Path: n.name, Adds: n.adds, Dels: n.dels}
		letterPath := f.Path
		if oldPath, newPath, ok := splitZetaRename(n.name); ok {
			f.Old, f.Path = oldPath, newPath
			letterPath = oldPath
		}
		if m, ok := letters[letterPath]; ok {
			f.Mark = m
		} else if m, ok := letters[f.Path]; ok {
			f.Mark = m
		}
		files = append(files, f)
	}
	if head == "" {
		// Working-tree comparison follows `git diff <rev>`: additions
		// that live only in the worktree (untracked) are left out. A
		// staged addition has an index entry and stays.
		idx, err := b.repo.ODB().Index()
		if err != nil {
			return nil, err
		}
		kept := files[:0]
		for _, f := range files {
			if f.Mark == "A" {
				if _, err := idx.Entry(f.Path); err != nil && errors.Is(err, idxpkg.ErrEntryNotFound) {
					continue
				}
			}
			kept = append(kept, f)
		}
		files = kept
	}
	return files, nil
}

// splitZetaRename splits zeta's numstat name into the base and head
// paths when it is a rename pair: `old => new` or
// `prefix/{oldTail => newTail}`.
func splitZetaRename(name string) (oldPath, newPath string, ok bool) {
	before, after, found := strings.Cut(name, " => ")
	if !found {
		return "", "", false
	}
	if strings.HasSuffix(before, "}") {
		if i := strings.IndexByte(before, '{'); i >= 0 {
			prefix := before[:i]
			oldTail := before[i+1 : len(before)-1]
			newTail := strings.TrimSuffix(after, "}")
			return path.Join(prefix, oldTail), path.Join(prefix, newTail), true
		}
	}
	return before, after, true
}

// MergeBase returns the best common ancestor of two revisions; "" when
// the two histories share none. An unresolvable revision is an error.
func (b *ZetaBackend) MergeBase(ctx context.Context, a, bRev string) (string, error) {
	if a == "" || bRev == "" {
		return "", fmt.Errorf("merge-base: both revisions are required")
	}
	ca, err := b.compareCommit(ctx, a)
	if err != nil {
		return "", err
	}
	cb, err := b.compareCommit(ctx, bRev)
	if err != nil {
		return "", err
	}
	bases, err := ca.MergeBase(ctx, cb)
	if err != nil {
		return "", err
	}
	if len(bases) == 0 {
		return "", nil
	}
	return bases[0].Hash.String(), nil
}

// compareCommit resolves a revision expression through zeta's revision
// resolver and parses the commit it names.
func (b *ZetaBackend) compareCommit(ctx context.Context, rev string) (*object.Commit, error) {
	hash, err := b.repo.Revision(ctx, rev)
	if err != nil {
		return nil, err
	}
	return b.repo.ODB().ParseRevExhaustive(ctx, hash)
}
