package git

// backend_zeta_ops.go maps the history-operation starts onto pkg/zeta's
// in-process merge, rebase, cherry-pick and revert entry points. A
// conflict stop leaves zeta's metadata in place and maps to
// ErrOperationConflicts so the shared conflict surface resumes it.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/antgroup/hugescm/pkg/zeta"
)

// zetaOperationBranch reports the attached branch a history operation
// needs, refusing detached and unborn HEAD before zeta does.
func (b *ZetaBackend) zetaOperationBranch(ctx context.Context, op string) (string, error) {
	branch, err := b.Branch(ctx)
	if err != nil {
		return "", err
	}
	if branch == "" || branch == "unborn HEAD" || strings.HasPrefix(branch, "detached") {
		return "", fmt.Errorf("%s: check out a branch first", op)
	}
	return branch, nil
}

// zetaOperationErr maps zeta's conflict sentinel onto the shared one.
func zetaOperationErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, zeta.ErrHasConflicts) {
		return fmt.Errorf("%w: %w", ErrOperationConflicts, err)
	}
	return err
}

// zetaEnsureIdle refuses a second operation while one is in progress.
func (b *ZetaBackend) zetaEnsureIdle(ctx context.Context) error {
	st, err := b.MergeState(ctx)
	if err != nil {
		return err
	}
	if st.Active() {
		return ErrOperationActive
	}
	return nil
}

// Merge merges rev into the current branch; zeta's FF mode fast-forwards
// when possible and builds a merge commit when the histories diverged.
func (b *ZetaBackend) Merge(ctx context.Context, rev string) error {
	rev, err := opRevision("merge", rev)
	if err != nil {
		return err
	}
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	if err := b.zetaEnsureIdle(ctx); err != nil {
		return err
	}
	branch, err := b.zetaOperationBranch(ctx, "merge")
	if err != nil {
		return err
	}
	msg := fmt.Sprintf("Merge branch '%s' into %s", rev, branch)
	err = b.wt.Merge(ctx, &zeta.MergeOptions{From: rev, FF: true, Message: []string{msg}})
	return zetaOperationErr(err)
}

// Rebase rebases the current branch onto rev.
func (b *ZetaBackend) Rebase(ctx context.Context, rev string) error {
	rev, err := opRevision("rebase", rev)
	if err != nil {
		return err
	}
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	if err := b.zetaEnsureIdle(ctx); err != nil {
		return err
	}
	if _, err := b.zetaOperationBranch(ctx, "rebase"); err != nil {
		return err
	}
	err = b.wt.Rebase(ctx, &zeta.RebaseOptions{Branch: "HEAD", Upstream: rev})
	return zetaOperationErr(err)
}

// CherryPick applies commit rev onto the current branch.
func (b *ZetaBackend) CherryPick(ctx context.Context, rev string) error {
	rev, err := opRevision("cherry-pick", rev)
	if err != nil {
		return err
	}
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	if err := b.zetaEnsureIdle(ctx); err != nil {
		return err
	}
	if _, err := b.zetaOperationBranch(ctx, "cherry-pick"); err != nil {
		return err
	}
	err = b.wt.CherryPick(ctx, &zeta.CherryPickOptions{From: rev})
	return zetaOperationErr(err)
}

// Revert reverts commit rev on the current branch.
func (b *ZetaBackend) Revert(ctx context.Context, rev string) error {
	rev, err := opRevision("revert", rev)
	if err != nil {
		return err
	}
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	if err := b.zetaEnsureIdle(ctx); err != nil {
		return err
	}
	if _, err := b.zetaOperationBranch(ctx, "revert"); err != nil {
		return err
	}
	err = b.wt.Revert(ctx, &zeta.RevertOptions{From: rev})
	return zetaOperationErr(err)
}
