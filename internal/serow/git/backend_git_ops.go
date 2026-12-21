package git

// backend_git_ops.go is the git CLI's history-operation starts: merge,
// rebase, cherry-pick and revert. Each refuses a second operation, runs
// non-interactively without an editor, and classifies a conflict stop so
// the UI lands on the conflict banner instead of an error wall.

import (
	"context"
	"fmt"
	"strings"
)

// opRevision trims and validates a revision argument before it reaches
// git's option parser.
func opRevision(op, rev string) (string, error) {
	rev = strings.TrimSpace(rev)
	if rev == "" {
		return "", fmt.Errorf("%s: no revision given", op)
	}
	if strings.HasPrefix(rev, "-") {
		return "", fmt.Errorf("%s: invalid revision %q", op, rev)
	}
	return rev, nil
}

// opStart runs one history verb under the backend write lock.
func (b *GitBackend) opStart(ctx context.Context, kind string, args ...string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	if st, err := b.MergeState(ctx); err != nil {
		return err
	} else if st.Active() {
		return ErrOperationActive
	}
	_, err := b.gitNet(ctx, args...)
	if err == nil {
		return nil
	}
	if st, serr := b.MergeState(ctx); serr == nil && st.Active() && st.Kind == kind {
		return fmt.Errorf("%w: %v", ErrOperationConflicts, err)
	}
	return err
}

// Merge merges rev into the current branch.
func (b *GitBackend) Merge(ctx context.Context, rev string) error {
	rev, err := opRevision("merge", rev)
	if err != nil {
		return err
	}
	return b.opStart(ctx, "merge", "merge", "--no-edit", rev)
}

// Rebase rebases the current branch onto rev.
func (b *GitBackend) Rebase(ctx context.Context, rev string) error {
	rev, err := opRevision("rebase", rev)
	if err != nil {
		return err
	}
	return b.opStart(ctx, "rebase", "rebase", rev)
}

// CherryPick applies commit rev onto the current branch.
func (b *GitBackend) CherryPick(ctx context.Context, rev string) error {
	rev, err := opRevision("cherry-pick", rev)
	if err != nil {
		return err
	}
	return b.opStart(ctx, "cherry-pick", "cherry-pick", rev)
}

// Revert reverts commit rev on the current branch.
func (b *GitBackend) Revert(ctx context.Context, rev string) error {
	rev, err := opRevision("revert", rev)
	if err != nil {
		return err
	}
	return b.opStart(ctx, "revert", "revert", "--no-edit", rev)
}
