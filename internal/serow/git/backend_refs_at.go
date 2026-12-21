package git

// backend_refs_at.go creates branch refs at arbitrary commits without
// moving HEAD or the worktree.

import (
	"context"
	"fmt"

	"github.com/antgroup/hugescm/modules/plumbing"
)

// CreateBranchAt writes a local branch ref at rev on the git backend.
func (b *GitBackend) CreateBranchAt(ctx context.Context, name, rev string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	if !plumbing.ValidateBranchName([]byte(name)) {
		return fmt.Errorf("%q is not a valid branch name", name)
	}
	if rev == "" {
		rev = "HEAD"
	}
	if _, err := b.gitOut(ctx, "show-ref", "--verify", "--quiet", "refs/heads/"+name); err == nil {
		return fmt.Errorf("branch %q already exists", name)
	}
	_, err := b.gitOut(ctx, "branch", name, rev)
	return err
}

// CreateBranchAt writes a local branch ref at rev on the zeta backend.
func (b *ZetaBackend) CreateBranchAt(ctx context.Context, name, rev string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	if !plumbing.ValidateBranchName([]byte(name)) {
		return fmt.Errorf("%q is not a valid branch name", name)
	}
	if rev == "" {
		rev = "HEAD"
	}
	if _, err := b.repo.Reference(plumbing.NewBranchReferenceName(name)); err == nil {
		return fmt.Errorf("branch %q already exists", name)
	}
	if err := b.repo.CreateBranch(ctx, name, rev, false, false); err != nil {
		return fmt.Errorf("create branch %q: %w", name, err)
	}
	return nil
}
