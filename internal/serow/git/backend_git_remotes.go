package git

// backend_git_remotes.go adds remote management and pushing tags to the
// git CLI backend.

import (
	"context"
	"fmt"
	"strings"

	"github.com/antgroup/hugescm/modules/plumbing"
)

// RemoteList lists configured remotes from `git remote -v`'s fetch
// lines, preserving git's own order. A remote with several fetch URLs
// appears once, under its first URL.
func (b *GitBackend) RemoteList(ctx context.Context) ([]Remote, error) {
	out, err := b.gitOut(ctx, "remote", "-v")
	if err != nil {
		return nil, err
	}
	var remotes []Remote
	seen := map[string]bool{}
	for line := range strings.SplitSeq(out, "\n") {
		name, rest, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		url, isFetch := strings.CutSuffix(rest, " (fetch)")
		if !isFetch {
			continue
		}
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		remotes = append(remotes, Remote{Name: name, URL: url})
	}
	return remotes, nil
}

// AddRemote writes remote.<name>.url and its fetch refspec.
func (b *GitBackend) AddRemote(ctx context.Context, name, url string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	name, url = strings.TrimSpace(name), strings.TrimSpace(url)
	if name == "" || url == "" {
		return fmt.Errorf("remote name and URL are required")
	}
	if !plumbing.ValidateBranchName([]byte(name)) {
		return fmt.Errorf("%q is not a valid remote name", name)
	}
	if _, err := b.gitOut(ctx, "remote", "get-url", name); err == nil {
		return fmt.Errorf("remote %q already exists", name)
	}
	_, err := b.gitOut(ctx, "remote", "add", name, url)
	return err
}

// RemoveRemote drops the remote's config, tracking refs and branch
// tracking entries.
func (b *GitBackend) RemoveRemote(ctx context.Context, name string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("remote name is required")
	}
	if _, err := b.gitOut(ctx, "remote", "get-url", name); err != nil {
		return fmt.Errorf("remote %q does not exist", name)
	}
	_, err := b.gitOut(ctx, "remote", "remove", name)
	return err
}

// pushRemoteFor picks the remote that publishes the current branch: the
// branch's configured remote when it resolves, otherwise origin, else
// the first remote.
func (b *GitBackend) pushRemoteFor(ctx context.Context) (string, error) {
	if branch, err := b.Branch(ctx); err == nil && branch != "" &&
		branch != "unborn HEAD" && !strings.HasPrefix(branch, "detached") {
		if remote, rerr := b.gitOut(ctx, "config", "--get", "branch."+branch+".remote"); rerr == nil {
			remote = strings.TrimSpace(remote)
			if remote != "" && remote != "." {
				if _, gerr := b.gitOut(ctx, "remote", "get-url", remote); gerr == nil {
					return remote, nil
				}
			}
		}
	}
	remotes, err := b.remoteNames(ctx)
	if err != nil {
		return "", err
	}
	if len(remotes) == 0 {
		return "", ErrNoRemote
	}
	for _, name := range remotes {
		if name == "origin" {
			return name, nil
		}
	}
	return remotes[0], nil
}

// PushTags pushes every tag ref to the branch's publishing remote.
func (b *GitBackend) PushTags(ctx context.Context) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	remote, err := b.pushRemoteFor(ctx)
	if err != nil {
		return err
	}
	if _, err := b.gitNet(ctx, "push", remote, "--tags"); err != nil {
		return classifyPushErr(err)
	}
	return nil
}

// classifyPushErr wraps a refused ref update as ErrPushRejected; a
// transport failure keeps its own message.
func classifyPushErr(err error) error {
	low := strings.ToLower(err.Error())
	if strings.Contains(low, "non-fast-forward") || strings.Contains(low, "[rejected]") ||
		strings.Contains(low, "fetch first") || strings.Contains(low, "stale info") ||
		strings.Contains(low, "already exists") {
		return fmt.Errorf("%w: %v", ErrPushRejected, err)
	}
	return err
}
