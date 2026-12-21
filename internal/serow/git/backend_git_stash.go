package git

// backend_git_stash.go is the git backend's stash half.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

func (b *GitBackend) Stashes(ctx context.Context) ([]StashRow, error) {
	out, err := b.gitOut(ctx, "stash", "list",
		"--pretty=format:%gd%x1f%H%x1f%s%x1f%aN%x1f%at%x1e")
	if err != nil {
		return nil, err
	}
	return parseGitStashes(out), nil
}

func (b *GitBackend) openStashShow(ctx context.Context, args ...string) (string, error) {
	return b.gitOut(ctx, append([]string{"stash", "show", "--no-color", "-U3", "-p"}, args...)...)
}

// StashDiff goes through git stash show, which lets git interpret the
// stash's own parent chain: a plain `diff stash@{i}^ stash@{i}`
// localized builds refuse ("ambiguous argument", a real failed run on
// a user machine). The -u form adds the untracked section of a
// 3-parent stash but needs git >= 2.32: the first refusal of the flag
// caches the downgrade, and older gits keep answering through the
// tracked-only form (tracked moves only -- the untracked leg is
// cargo the old stash simply did not take). The two-stage
// `stash@{i}^` path stays dead; show never resurrects it.
func (b *GitBackend) StashDiff(ctx context.Context, i int) (string, error) {
	rev := fmt.Sprintf("stash@{%d}", i)
	b.mu.Lock()
	useU := b.stashShowU == nil || *b.stashShowU
	b.mu.Unlock()
	if useU {
		if out, err := b.openStashShow(ctx, "-u", rev); err == nil {
			return out, nil
		} else if stashUUnsupported(err) {
			// Only an unknown-switch refusal is a permanent downgrade; a
			// transient failure must keep trying -u for the next stash.
			b.mu.Lock()
			u := false
			b.stashShowU = &u
			b.mu.Unlock()
		}
	}
	return b.openStashShow(ctx, rev)
}

// stashUUnsupported reports an old git that does not know `stash show -u`.
func stashUUnsupported(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unknown switch") ||
		strings.Contains(msg, "unknown option") ||
		strings.Contains(msg, "unrecognized option")
}

func (b *GitBackend) StashApply(ctx context.Context, i int, pop bool) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	arg := "apply"
	if pop {
		arg = "pop"
	}
	_, err := b.gitOut(ctx, "stash", arg, fmt.Sprintf("stash@{%d}", i))
	return err
}

// StashCreate pushes the working set with the message.
func (b *GitBackend) StashCreate(ctx context.Context, msg string) error {
	return b.StashCreateWith(ctx, StashOptions{Message: msg})
}

// StashCreateWith pushes the working set with the menu's switches. The
// default includes untracked files (-u); StagedOnly keeps the unstaged
// edits in the worktree and never sweeps untracked files. A clean tree
// (or an empty index in staged-only mode) is refused because git
// answers "No local changes to save" with a zero exit.
func (b *GitBackend) StashCreateWith(ctx context.Context, opts StashOptions) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	staged, unstaged, err := b.Status(ctx)
	if err != nil {
		return err
	}
	if opts.StagedOnly {
		if len(staged) == 0 {
			return errors.New("nothing staged to stash")
		}
	} else if len(staged)+len(unstaged) == 0 {
		return errors.New("nothing to stash: the working tree is clean")
	}
	args := []string{"stash", "push"}
	if opts.StagedOnly {
		args = append(args, "--staged")
	} else {
		args = append(args, "-u")
	}
	if msg := strings.TrimSpace(opts.Message); msg != "" {
		args = append(args, "-m", msg)
	}
	_, err = b.gitOut(ctx, args...)
	return err
}

func (b *GitBackend) StashDrop(ctx context.Context, i int) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_, err := b.gitOut(ctx, "stash", "drop", fmt.Sprintf("stash@{%d}", i))
	return err
}

// StashDropAll clears every stash entry; no stash is a no-op.
func (b *GitBackend) StashDropAll(ctx context.Context) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_, err := b.gitOut(ctx, "stash", "clear")
	return err
}

// parseGitStashes reads `stash list --pretty` framed rows; list order is
// stash@{0} first, which the row Index mirrors.
func parseGitStashes(out string) []StashRow {
	var rows []StashRow
	for n, rec := range strings.Split(out, gitRecordSep) {
		if strings.TrimSpace(rec) == "" {
			continue
		}
		fields := strings.SplitN(rec, gitFieldSep, 5)
		if len(fields) < 5 {
			continue
		}
		rows = append(rows, StashRow{
			Index:   n,
			HashHex: strings.TrimSpace(fields[1]),
			Message: fields[2],
			Author:  strings.TrimSpace(fields[3]),
			When:    time.Unix(parseDecimal(fields[4]), 0),
		})
	}
	return rows
}
