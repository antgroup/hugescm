package git

// backend_git_stash.go is the git backend's stash half.

import (
	"context"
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

// StashCreate pushes the working set with the message; a clean tree
// errors here because git answers "No local changes to save" with a
// zero exit, which would read as success.
func (b *GitBackend) StashCreate(ctx context.Context, msg string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	staged, unstaged, err := b.Status(ctx)
	if err != nil {
		return err
	}
	if len(staged)+len(unstaged) == 0 {
		return fmt.Errorf("nothing to stash: the working tree is clean")
	}
	_, err = b.gitOut(ctx, "stash", "push", "-u", "-m", msg)
	return err
}

func (b *GitBackend) StashDrop(ctx context.Context, i int) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_, err := b.gitOut(ctx, "stash", "drop", fmt.Sprintf("stash@{%d}", i))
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
			When:    time.Unix(atoll(fields[4]), 0),
		})
	}
	return rows
}
