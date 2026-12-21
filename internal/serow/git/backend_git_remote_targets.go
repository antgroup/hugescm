package git

// backend_git_remote_targets.go adds the per-remote and per-branch
// verbs to the git CLI backend: fetching one remote, pulling and pushing
// an explicit remote/branch, configuring tracking and editing a remote
// URL.

import (
	"context"
	"fmt"
	"strings"
)

// FetchRemote updates one remote's tracking refs with a prune.
func (b *GitBackend) FetchRemote(ctx context.Context, remote string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	remote = strings.TrimSpace(remote)
	if remote == "" {
		return fmt.Errorf("remote name is required")
	}
	if !b.remoteExists(ctx, remote) {
		return fmt.Errorf("remote %q does not exist", remote)
	}
	_, err := b.gitNet(ctx, "fetch", "--prune", remote)
	return err
}

// PullFromRemote pulls an explicit remote/branch into the current
// branch; empty values keep the configured upstream or default remote.
func (b *GitBackend) PullFromRemote(ctx context.Context, remote, branch string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	remote, branch = strings.TrimSpace(remote), strings.TrimSpace(branch)
	if remote == "" && branch == "" {
		up, err := b.UpstreamStatus(ctx)
		if err != nil {
			return err
		}
		if !up.Configured() {
			return ErrNoUpstream
		}
		return b.runPullLocked(ctx, b.pullPolicyArgs(ctx))
	}
	cur, err := b.Branch(ctx)
	if err != nil {
		return err
	}
	if branch == "" {
		if cur == "" || cur == "unborn HEAD" || strings.HasPrefix(cur, "detached") {
			return fmt.Errorf("pull: no branch checked out")
		}
		branch = cur
	}
	if remote == "" {
		if up, uerr := b.UpstreamStatus(ctx); uerr == nil && up.Configured() {
			if r, _, ok := strings.Cut(up.Name, "/"); ok && r != "" {
				remote = r
			}
		}
		if remote == "" {
			remote, err = b.preferredRemote(ctx)
			if err != nil {
				return err
			}
		}
	} else if !b.remoteExists(ctx, remote) {
		return fmt.Errorf("remote %q does not exist", remote)
	}
	args := append(b.pullPolicyArgs(ctx), remote, branch)
	return b.runPullLocked(ctx, args)
}

// PushToRemote publishes branch (empty = current) to remote (empty =
// default) and starts tracking it.
func (b *GitBackend) PushToRemote(ctx context.Context, remote, branch string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	remote, branch = strings.TrimSpace(remote), strings.TrimSpace(branch)
	if remote == "" && branch == "" {
		return b.pushLocked(ctx)
	}
	cur, err := b.Branch(ctx)
	if err != nil {
		return err
	}
	if branch == "" {
		if cur == "" || cur == "unborn HEAD" || strings.HasPrefix(cur, "detached") {
			return fmt.Errorf("push: no branch checked out")
		}
		branch = cur
	} else if _, err := b.gitOut(ctx, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err != nil {
		return fmt.Errorf("branch %q does not exist", branch)
	}
	if remote == "" {
		remote, err = b.preferredRemote(ctx)
		if err != nil {
			return err
		}
	} else if !b.remoteExists(ctx, remote) {
		return fmt.Errorf("remote %q does not exist", remote)
	}
	if _, err := b.gitNet(ctx, "push", "--set-upstream", remote, branch); err != nil {
		return classifyPushErr(err)
	}
	return nil
}

// SetUpstream points localBranch (empty = current) at remote/remoteBranch
// (empty = the local branch name).
func (b *GitBackend) SetUpstream(ctx context.Context, localBranch, remote, remoteBranch string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	localBranch = strings.TrimSpace(localBranch)
	remote = strings.TrimSpace(remote)
	remoteBranch = strings.TrimSpace(remoteBranch)
	if localBranch == "" {
		cur, err := b.Branch(ctx)
		if err != nil {
			return err
		}
		localBranch = cur
	}
	if localBranch == "" || localBranch == "unborn HEAD" || strings.HasPrefix(localBranch, "detached") {
		return fmt.Errorf("set upstream: no local branch checked out")
	}
	if remote == "" {
		return fmt.Errorf("remote name is required")
	}
	if remoteBranch == "" {
		remoteBranch = localBranch
	}
	if _, err := b.gitOut(ctx, "rev-parse", "--verify", "--quiet", "refs/heads/"+localBranch); err != nil {
		return fmt.Errorf("branch %q does not exist", localBranch)
	}
	if !b.remoteExists(ctx, remote) {
		return fmt.Errorf("remote %q does not exist", remote)
	}
	if _, err := b.gitOut(ctx, "rev-parse", "--verify", "--quiet", "refs/remotes/"+remote+"/"+remoteBranch); err != nil {
		return fmt.Errorf("remote branch %s/%s does not exist; fetch first", remote, remoteBranch)
	}
	_, err := b.gitOut(ctx, "branch", "--set-upstream-to="+remote+"/"+remoteBranch, localBranch)
	return err
}

// SetRemoteURL rewrites one configured remote's fetch URL.
func (b *GitBackend) SetRemoteURL(ctx context.Context, name, url string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	name, url = strings.TrimSpace(name), strings.TrimSpace(url)
	if name == "" || url == "" {
		return fmt.Errorf("remote name and URL are required")
	}
	if !b.remoteExists(ctx, name) {
		return fmt.Errorf("remote %q does not exist", name)
	}
	_, err := b.gitOut(ctx, "remote", "set-url", name, url)
	return err
}

// remoteExists reports whether a configured remote of that name exists.
func (b *GitBackend) remoteExists(ctx context.Context, remote string) bool {
	_, err := b.gitOut(ctx, "remote", "get-url", remote)
	return err == nil
}
