package git

// backend_zeta_remote.go — the in-process HugeSCM backend's remote and
// ref verbs. pkg/zeta owns the protocol; this file maps its options and
// errors onto the shared remote vocabulary.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/antgroup/hugescm/modules/plumbing"
	"github.com/antgroup/hugescm/pkg/zeta"
)

// Fetch refreshes the current branch's remote-tracking ref. HugeSCM
// fetches one reference at a time by design.
func (b *ZetaBackend) Fetch(ctx context.Context) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_, err := b.repo.DoFetch(ctx, &zeta.DoFetchOptions{FetchAlways: true})
	return err
}

// Pull integrates the current branch's upstream. HugeSCM has no
// pull.rebase switch; its native policy is fast-forward, merge on
// divergence, so the merge message is generated here (a GUI cannot open
// the merge-message editor).
func (b *ZetaBackend) Pull(ctx context.Context) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	up, err := b.UpstreamStatus(ctx)
	if err != nil {
		return err
	}
	if !up.Configured() {
		return ErrNoUpstream
	}
	branch, err := b.Branch(ctx)
	if err != nil {
		return err
	}
	if branch == "" || branch == "unborn HEAD" || strings.HasPrefix(branch, "detached") {
		return ErrNoUpstream
	}
	message := fmt.Sprintf("Merge remote-tracking branch 'origin/%s' into %s", branch, branch)
	err = b.repo.Worktree().Pull(ctx, &zeta.PullOptions{FF: true, Message: message})
	if errors.Is(err, zeta.ErrHasConflicts) {
		return fmt.Errorf("%w: %w", ErrPullConflicts, err)
	}
	return err
}

// Push publishes the current branch, then moves the local tracking ref
// onto it: zeta's push does not update refs/remotes itself, and a stale
// tracking ref would leave the status bar showing "ahead" forever.
func (b *ZetaBackend) Push(ctx context.Context) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	if strings.TrimSpace(b.repo.Core.Remote) == "" {
		return ErrNoRemote
	}
	if err := b.repo.Push(ctx, &zeta.PushOptions{}); err != nil {
		if errors.Is(err, zeta.ErrPushRejected) {
			return fmt.Errorf("%w: %w", ErrPushRejected, err)
		}
		return err
	}
	current, err := b.repo.Current()
	if err != nil || current == nil || !current.Name().IsBranch() {
		return nil
	}
	tracking := plumbing.NewRemoteReferenceName(plumbing.Origin, current.Name().BranchName())
	old, _ := b.repo.Reference(tracking)
	if err := b.repo.Update(plumbing.NewHashReference(tracking, current.Hash()), old); err != nil {
		// The push already landed; a tracking-ref write is a readout
		// repair, not a second failure to report.
		return nil
	}
	return nil
}

// RemoteBranches lists refs/remotes, HEAD aside.
func (b *ZetaBackend) RemoteBranches(ctx context.Context) ([]RemoteBranch, error) {
	ex, err := b.repo.ReferencesEx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []RemoteBranch
	seen := map[string]bool{}
	for _, list := range ex.M {
		for _, r := range list {
			name := string(r.Name)
			if !strings.HasPrefix(name, "refs/remotes/") {
				continue
			}
			short := strings.TrimPrefix(name, "refs/remotes/")
			remote, branch, ok := strings.Cut(short, "/")
			if !ok || remote == "" || branch == "" || branch == "HEAD" || seen[short] {
				continue
			}
			seen[short] = true
			rows = append(rows, RemoteBranch{Remote: remote, Name: branch})
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Remote != rows[j].Remote {
			return rows[i].Remote < rows[j].Remote
		}
		return rows[i].Name < rows[j].Name
	})
	return rows, nil
}

// CheckoutRemoteBranch fetches the branch, creates the local branch at
// FETCH_HEAD, sets it to track, and switches. zeta tracks under origin.
func (b *ZetaBackend) CheckoutRemoteBranch(ctx context.Context, remote, name string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	if remote != "" && remote != plumbing.Origin {
		return fmt.Errorf("checkout remote branch: unsupported remote %q", remote)
	}
	return b.repo.SwitchBranch(ctx, name, &zeta.SwitchOptions{Remote: true})
}

// CheckoutRef detaches HEAD at a tag or any revision.
func (b *ZetaBackend) CheckoutRef(ctx context.Context, ref string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	return b.repo.SwitchDetach(ctx, ref, &zeta.SwitchOptions{})
}

// RenameBranch renames a local branch; HEAD follows it.
func (b *ZetaBackend) RenameBranch(ctx context.Context, from, to string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	return b.repo.MoveBranch(from, to, false)
}

// DeleteBranch removes a local branch.
func (b *ZetaBackend) DeleteBranch(ctx context.Context, name string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	return b.repo.RemoveBranch([]string{name}, false)
}

// Tags lists refs/tags in short-name order.
func (b *ZetaBackend) Tags(ctx context.Context) ([]TagInfo, error) {
	ex, err := b.repo.ReferencesEx(ctx)
	if err != nil {
		return nil, err
	}
	var tags []TagInfo
	seen := map[string]bool{}
	for _, list := range ex.M {
		for _, r := range list {
			name := string(r.Name)
			if !strings.HasPrefix(name, "refs/tags/") {
				continue
			}
			tag := strings.TrimPrefix(name, "refs/tags/")
			if tag == "" || seen[tag] {
				continue
			}
			seen[tag] = true
			tags = append(tags, TagInfo{Name: tag})
		}
	}
	sort.Slice(tags, func(i, j int) bool { return tags[i].Name < tags[j].Name })
	return tags, nil
}

// CreateTag writes a lightweight tag when message is empty and an
// annotated one otherwise.
func (b *ZetaBackend) CreateTag(ctx context.Context, name, target, message string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	if target == "" {
		target = "HEAD"
	}
	opts := &zeta.NewTagOptions{Name: name, Target: target, Annotate: message != ""}
	if message != "" {
		opts.Message = []string{message}
	}
	return b.repo.NewTag(ctx, opts)
}

// DeleteTag removes one tag ref.
func (b *ZetaBackend) DeleteTag(ctx context.Context, name string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	return b.repo.RemoveTag([]string{name})
}
