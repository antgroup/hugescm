package git

// backend_zeta_remote_targets.go maps the per-remote/per-branch verbs
// onto zeta's single configured remote and implicit origin tracking:
// only "origin" and the current branch exist, and URL/upstream editing
// is unsupported and refused honestly.

import (
	"context"
	"fmt"
	"strings"

	"github.com/antgroup/hugescm/modules/plumbing"
)

// FetchRemote fetches zeta's single configured remote; another remote
// name is refused.
func (b *ZetaBackend) FetchRemote(ctx context.Context, remote string) error {
	if r := strings.TrimSpace(remote); r != "" && r != plumbing.Origin {
		return fmt.Errorf("zeta repositories use a single configured remote")
	}
	return b.Fetch(ctx)
}

// PullFromRemote pulls zeta's single origin remote into the current
// branch; another remote or branch is refused.
func (b *ZetaBackend) PullFromRemote(ctx context.Context, remote, branch string) error {
	if r := strings.TrimSpace(remote); r != "" && r != plumbing.Origin {
		return fmt.Errorf("zeta repositories use a single configured remote")
	}
	branch = strings.TrimSpace(branch)
	if branch != "" {
		cur, err := b.Branch(ctx)
		if err != nil {
			return err
		}
		if branch != cur {
			return fmt.Errorf("zeta pull only supports the current branch")
		}
	}
	return b.Pull(ctx)
}

// PushToRemote pushes the current branch to zeta's single origin remote;
// another remote or branch is refused.
func (b *ZetaBackend) PushToRemote(ctx context.Context, remote, branch string) error {
	if r := strings.TrimSpace(remote); r != "" && r != plumbing.Origin {
		return fmt.Errorf("zeta repositories use a single configured remote")
	}
	branch = strings.TrimSpace(branch)
	if branch != "" {
		cur, err := b.Branch(ctx)
		if err != nil {
			return err
		}
		if branch != cur {
			return fmt.Errorf("zeta push only supports the current branch")
		}
	}
	return b.Push(ctx)
}

// SetUpstream is unsupported: zeta tracks origin branches by name and
// carries no per-branch upstream configuration.
func (b *ZetaBackend) SetUpstream(ctx context.Context, localBranch, remote, remoteBranch string) error {
	return fmt.Errorf("zeta repositories do not support setting an upstream branch")
}

// SetRemoteURL rewrites zeta's single origin remote URL.
func (b *ZetaBackend) SetRemoteURL(ctx context.Context, name, url string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	name = strings.TrimSpace(name)
	if name != plumbing.Origin || strings.TrimSpace(b.repo.Core.Remote) == "" {
		return fmt.Errorf("remote %q does not exist", name)
	}
	if strings.TrimSpace(url) == "" {
		return fmt.Errorf("remote name and URL are required")
	}
	normalized, err := zetaRemoteURL(url)
	if err != nil {
		return err
	}
	return b.writeZetaRemote(normalized)
}
