package git

// backend_git_remote.go — the git CLI's remote and ref verbs: fetch,
// pull, push, remote-branch checkout and tag management. Every network
// verb runs without a terminal: a GUI has no stdin to answer a prompt,
// and an editor must never open for a merge message.

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/antgroup/hugescm/modules/command"
)

// gitNonInteractive keeps a network or commit verb from stopping on a
// prompt. GIT_TERMINAL_PROMPT=0 refuses git's own terminal prompts;
// GIT_MERGE_AUTOEDIT=no keeps the merge message at its generated
// default; GIT_EDITOR=true does the same for every other editor launch.
var gitNonInteractive = []string{
	"GIT_TERMINAL_PROMPT=0",
	"GIT_MERGE_AUTOEDIT=no",
	"GIT_EDITOR=true",
}

// gitNet runs one git command with the non-interactive environment.
func (b *GitBackend) gitNet(ctx context.Context, args ...string) (string, error) {
	cmd := command.NewFromOptions(ctx, &command.RunOpts{
		RepoPath: b.root,
		ExtraEnv: gitNonInteractive,
	}, b.gitBin, args...)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %v", args[0], command.FromError(err))
	}
	return strings.TrimSuffix(string(out), "\n"), nil
}

// Fetch updates every remote's tracking refs with a prune. It holds the
// backend's write lock: the ref updates race local verbs otherwise.
func (b *GitBackend) Fetch(ctx context.Context) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_, err := b.gitNet(ctx, "fetch", "--all", "--prune")
	return err
}

// Pull integrates the current branch's upstream following the
// repository's configured policy (pull.rebase / pull.ff). A conflict is
// classified so the banner can point at the terminal instead of dumping
// git's merge text.
func (b *GitBackend) Pull(ctx context.Context) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	up, err := b.UpstreamStatus(ctx)
	if err != nil {
		return err
	}
	if !up.Configured() {
		return ErrNoUpstream
	}
	return b.runPullLocked(ctx, b.pullPolicyArgs(ctx))
}

// pullPolicyArgs starts a pull command honoring pull.rebase/pull.ff;
// modern git refuses a divergent pull until one is configured, so the
// historical merge default is passed explicitly when neither is set.
func (b *GitBackend) pullPolicyArgs(ctx context.Context) []string {
	args := []string{"pull"}
	hasPolicy := func(key string) bool {
		out, err := b.gitOut(ctx, "config", "--get", key)
		return err == nil && strings.TrimSpace(out) != ""
	}
	if !hasPolicy("pull.rebase") && !hasPolicy("pull.ff") {
		args = append(args, "--no-rebase")
	}
	return args
}

// runPullLocked runs a prepared pull and classifies a conflict.
func (b *GitBackend) runPullLocked(ctx context.Context, args []string) error {
	if _, err := b.gitNet(ctx, args...); err != nil {
		if ctx.Err() == nil {
			if unmerged, uerr := b.gitNet(ctx, "diff", "--name-only", "--diff-filter=U"); uerr == nil && strings.TrimSpace(unmerged) != "" {
				return fmt.Errorf("%w: %v", ErrPullConflicts, err)
			}
		}
		return err
	}
	return nil
}

// Push publishes the current branch. Without an upstream it picks the
// first remote (origin preferred) and starts tracking it, so the first
// push of a new branch is one verb.
func (b *GitBackend) Push(ctx context.Context) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	return b.pushLocked(ctx)
}

// pushLocked is Push with the backend's write lock already held.
func (b *GitBackend) pushLocked(ctx context.Context) error {
	branch, err := b.Branch(ctx)
	if err != nil {
		return err
	}
	if branch == "" || branch == "unborn HEAD" || strings.HasPrefix(branch, "detached") {
		return fmt.Errorf("push: no branch checked out")
	}
	args := []string{"push"}
	up, uerr := b.UpstreamStatus(ctx)
	if uerr != nil {
		return uerr
	}
	if !up.Configured() {
		remote, rerr := b.preferredRemote(ctx)
		if rerr != nil {
			return rerr
		}
		args = append(args, "--set-upstream", remote, branch)
	}
	if _, err := b.gitNet(ctx, args...); err != nil {
		return classifyPushErr(err)
	}
	return nil
}

// preferredRemote picks origin when configured, else the first remote.
func (b *GitBackend) preferredRemote(ctx context.Context) (string, error) {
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

// remoteNames lists the configured remotes in git's own order.
func (b *GitBackend) remoteNames(ctx context.Context) ([]string, error) {
	out, err := b.gitOut(ctx, "remote")
	if err != nil {
		return nil, err
	}
	var names []string
	for name := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
		if name = strings.TrimSpace(name); name != "" {
			names = append(names, name)
		}
	}
	return names, nil
}

// RemoteBranches lists refs/remotes, the symbolic HEAD aside.
func (b *GitBackend) RemoteBranches(ctx context.Context) ([]RemoteBranch, error) {
	out, err := b.gitOut(ctx, "for-each-ref", "--format=%(refname:short)", "refs/remotes/")
	if err != nil {
		return nil, err
	}
	var rows []RemoteBranch
	seen := map[string]bool{}
	for name := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
		if name == "" || strings.HasSuffix(name, "/HEAD") {
			continue
		}
		remote, branch, ok := strings.Cut(name, "/")
		if !ok || remote == "" || branch == "" || seen[name] {
			continue
		}
		seen[name] = true
		rows = append(rows, RemoteBranch{Remote: remote, Name: branch})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Remote != rows[j].Remote {
			return rows[i].Remote < rows[j].Remote
		}
		return rows[i].Name < rows[j].Name
	})
	return rows, nil
}

// CheckoutRemoteBranch creates the local branch at the remote one, sets
// it to track, and switches. An existing local branch of the same name
// is switched to instead (the remote listing can outlive a local cut).
func (b *GitBackend) CheckoutRemoteBranch(ctx context.Context, remote, name string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	if _, err := b.gitOut(ctx, "rev-parse", "--verify", "--quiet", "refs/heads/"+name); err == nil {
		_, err = b.gitOut(ctx, "switch", name)
		return err
	}
	_, err := b.gitOut(ctx, "switch", "-c", name, "--track", remote+"/"+name)
	return err
}

// CheckoutRef detaches HEAD at a tag or any revision.
func (b *GitBackend) CheckoutRef(ctx context.Context, ref string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_, err := b.gitOut(ctx, "switch", "--detach", ref)
	return err
}

// RenameBranch renames a local branch; HEAD follows the rename.
func (b *GitBackend) RenameBranch(ctx context.Context, from, to string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_, err := b.gitOut(ctx, "branch", "-m", from, to)
	return err
}

// DeleteBranch removes a local branch. The confirm above the verb owns
// the destructive question; -D matches zeta's unconditional remove.
func (b *GitBackend) DeleteBranch(ctx context.Context, name string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_, err := b.gitOut(ctx, "branch", "-D", name)
	return err
}

// Tags lists refs/tags in short-name order.
func (b *GitBackend) Tags(ctx context.Context) ([]TagInfo, error) {
	out, err := b.gitOut(ctx, "for-each-ref", "--format=%(refname:short)", "refs/tags/")
	if err != nil {
		return nil, err
	}
	var tags []TagInfo
	for name := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
		if name = strings.TrimSpace(name); name != "" {
			tags = append(tags, TagInfo{Name: name})
		}
	}
	sort.Slice(tags, func(i, j int) bool { return tags[i].Name < tags[j].Name })
	return tags, nil
}

// CreateTag writes a lightweight tag when message is empty and an
// annotated one otherwise.
func (b *GitBackend) CreateTag(ctx context.Context, name, target, message string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	if target == "" {
		target = "HEAD"
	}
	args := []string{"tag"}
	if message != "" {
		args = append(args, "-a", "-m", message)
	}
	args = append(args, name, target)
	_, err := b.gitOut(ctx, args...)
	return err
}

// DeleteTag removes one tag ref.
func (b *GitBackend) DeleteTag(ctx context.Context, name string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_, err := b.gitOut(ctx, "tag", "-d", name)
	return err
}
