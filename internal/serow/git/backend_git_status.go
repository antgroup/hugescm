package git

// backend_git_status.go is the git backend's status, stage/discard,
// commit and branch half.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func (b *GitBackend) Status(ctx context.Context) ([]FileEntry, []FileEntry, error) {
	// --no-optional-locks keeps a read-only status from rewriting the index
	// and its lock; that churn is what used to wake the repository watcher.
	out, err := b.gitOut(ctx, "--no-optional-locks", "status", "--porcelain", "-z")
	if err != nil {
		return nil, nil, err
	}
	staged, unstaged := splitPorcelainEntries(parsePorcelainZ(out))
	return staged, unstaged, nil
}

// StatusPaths is the watcher's incremental read: status scoped to the
// touched root-relative paths. --literal-pathspecs keeps odd names (globs,
// magic) verbatim; -- ends option parsing.
func (b *GitBackend) StatusPaths(ctx context.Context, paths []string) ([]FileEntry, []FileEntry, error) {
	if len(paths) == 0 {
		return nil, nil, nil
	}
	args := make([]string, 0, 6+len(paths))
	args = append(args, "--no-optional-locks", "--literal-pathspecs",
		"status", "--porcelain", "-z", "--")
	args = append(args, paths...)
	out, err := b.gitOut(ctx, args...)
	if err != nil {
		return nil, nil, err
	}
	staged, unstaged := splitPorcelainEntries(parsePorcelainZ(out))
	return staged, unstaged, nil
}

// BranchList reads the local heads once: for-each-ref's short names,
// mixed with the symbolic HEAD's branch (unborn repos list it too —
// the picker's rows are every branch that exists or is being born).
func (b *GitBackend) BranchList(ctx context.Context) ([]string, error) {
	out, err := b.gitOut(ctx, "for-each-ref", "--format=%(refname:short)", "refs/heads/")
	if err != nil {
		return nil, err
	}
	names := []string{}
	seen := map[string]bool{}
	for n := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
		if n != "" && !seen[n] {
			names = append(names, n)
			seen[n] = true
		}
	}
	if head, err := b.Branch(ctx); err == nil && head != "" && !strings.HasPrefix(head, "detached") {
		if !seen[head] && head != "unborn HEAD" {
			names = append(names, head)
		}
	}
	return names, nil
}

// BranchTips reads the local heads with their tips' committer times in
// one for-each-ref pass — the picker's recent-first ordering (W5 Z2).
func (b *GitBackend) BranchTips(ctx context.Context) ([]BranchTip, error) {
	out, err := b.gitOut(ctx, "for-each-ref",
		"--format=%(refname:short)%09%(committerdate:unix)", "refs/heads/")
	if err != nil {
		return nil, err
	}
	tips := []BranchTip{}
	seen := map[string]bool{}
	for line := range strings.SplitSeq(out, "\n") {
		name, stamp, ok := strings.Cut(line, "\t")
		sec, err := strconv.ParseInt(strings.TrimSpace(stamp), 10, 64)
		if !ok || name == "" || err != nil || seen[name] {
			continue
		}
		tips = append(tips, BranchTip{Name: name, Tip: time.Unix(sec, 0)})
		seen[name] = true
	}
	return tips, nil
}

// UpstreamStatus asks git for the branch's upstream and the two-sided
// rev-list count — the same pair the diagnostics remote check reads.
func (b *GitBackend) UpstreamStatus(ctx context.Context) (Upstream, error) {
	// The verified probe tells "no upstream configured" (silent) from a
	// real read failure.
	if _, err := b.gitOut(ctx, "rev-parse", "--verify", "--quiet", "@{upstream}"); err != nil {
		return Upstream{}, nil
	}
	name, err := b.gitOut(ctx, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}")
	if err != nil {
		return Upstream{}, err
	}
	if name == "" {
		return Upstream{}, nil
	}
	out, err := b.gitOut(ctx, "rev-list", "--left-right", "--count", "HEAD...@{upstream}")
	if err != nil {
		return Upstream{}, err
	}
	cols := strings.Split(out, "\t")
	if len(cols) != 2 {
		return Upstream{}, fmt.Errorf("rev-list --left-right --count: %q", out)
	}
	ahead, errA := strconv.Atoi(strings.TrimSpace(cols[0]))
	behind, errB := strconv.Atoi(strings.TrimSpace(cols[1]))
	if errA != nil || errB != nil {
		return Upstream{}, fmt.Errorf("rev-list --left-right --count: %q", out)
	}
	return Upstream{Name: name, Ahead: ahead, Behind: behind}, nil
}

// CheckoutBranch rides git switch.
func (b *GitBackend) CheckoutBranch(ctx context.Context, name string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_, err := b.gitOut(ctx, "switch", name)
	return err
}

// CreateBranch rides git switch -c: the branch is cut at HEAD and the
// worktree follows, dirty edits carried as git carries them.
func (b *GitBackend) CreateBranch(ctx context.Context, name string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_, err := b.gitOut(ctx, "switch", "-c", name)
	return err
}

// splitNUL splits a NUL-terminated record run into its records: git's
// -z answers end EVERY record with a NUL (no trailing newline), so the
// split is the run, not the run plus an empty tail.
func splitNUL(run string) []string {
	return strings.Split(strings.TrimSuffix(run, "\x00"), "\x00")
}

// parseNumstatCount reads a numstat count; a binary file scores "-" there,
// and unknown text counts as 0 — the row still lists its path.
func parseNumstatCount(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}

func (b *GitBackend) CommitAll(ctx context.Context, msg string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_, err := b.gitCommitOut(ctx, "commit", "-a", "--no-verify", "-m", msg)
	return err
}

// Branch returns the short branch name.
func (b *GitBackend) Branch(ctx context.Context) (string, error) {
	// Attached (a branch or detached) only when some commit resolves;
	// an unborn HEAD has none, whatever its symbolic name says.
	if !b.headExists(ctx) {
		return "unborn HEAD", nil
	}
	if name, err := b.gitOut(ctx, "symbolic-ref", "--short", "HEAD"); err == nil && name != "" {
		return name, nil
	}
	h, err := b.gitOut(ctx, "rev-parse", "--short=7", "HEAD")
	if err != nil {
		return "unborn HEAD", err
	}
	return "detached " + h, nil
}

// CommitStaged commits the index without the worktree.
func (b *GitBackend) CommitStaged(ctx context.Context, msg string) error {
	return b.CommitStagedWith(ctx, msg, CommitOptions{})
}

// CommitStagedWith commits the index with the composer's switches.
func (b *GitBackend) CommitStagedWith(ctx context.Context, msg string, opts CommitOptions) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	args := []string{"commit"}
	if opts.AllowEmpty {
		args = append(args, "--allow-empty")
	}
	if opts.Sign {
		args = append(args, "-S")
	}
	if opts.NoVerify {
		args = append(args, "--no-verify")
	}
	args = append(args, "-m", msg)
	_, err := b.gitCommitOut(ctx, args...)
	return err
}

// CommitTemplate reads git's commit.template file; a relative path is
// relative to the repository root, as git documents, and a leading ~
// expands to the home directory.
func (b *GitBackend) CommitTemplate(ctx context.Context) (string, error) {
	val, ok, err := DiagnosticGitConfigValue(ctx, b.root, "commit.template")
	if err != nil || !ok || strings.TrimSpace(val) == "" {
		return "", err
	}
	p := strings.TrimSpace(val)
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, herr := os.UserHomeDir(); herr == nil {
			rest := strings.TrimPrefix(strings.TrimPrefix(p, "~"), "/")
			rest = strings.TrimPrefix(rest, `\`)
			p = filepath.Join(home, rest)
		}
	} else if !filepath.IsAbs(p) {
		p = filepath.Join(b.root, p)
	}
	data, rerr := os.ReadFile(p)
	if rerr != nil {
		return "", fmt.Errorf("commit template: %w", rerr)
	}
	return strings.TrimRight(string(data), "\r\n"), nil
}

func (b *GitBackend) Stage(ctx context.Context, path string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_, err := b.gitOut(ctx, "add", "--", path)
	return err
}

// Unstage resets the path (and a rename's source) to HEAD's index.
func (b *GitBackend) Unstage(ctx context.Context, path, orig string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	args := []string{"reset", "HEAD", "--"}
	if orig != "" {
		args = append(args, orig)
	}
	_, err := b.gitOut(ctx, append(args, path)...)
	return err
}

// AmendLast rewords the tip: git's --amend keeps the author, the
// tree and the parents on its own.
func (b *GitBackend) AmendLast(ctx context.Context, msg string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_, err := b.gitCommitOut(ctx, "commit", "--amend", "--no-verify", "-m", msg)
	return err
}

// UndoLast is reset --soft HEAD~1: the change returns to the working
// set with its staged part still staged; a root commit (or unborn
// HEAD) errors from git itself.
func (b *GitBackend) UndoLast(ctx context.Context) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_, err := b.gitOut(ctx, "reset", "--soft", "HEAD~1")
	return err
}

// Discard reverts one path; staged also returns the index to HEAD.
func (b *GitBackend) Discard(ctx context.Context, path, orig string, staged bool) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	if !staged {
		// restore from HEAD keeps the staged copy, the same semantics zeta's
		// Restore{Source: HEAD, Worktree: true} has — `git checkout --` would
		// copy the index, and a staged discard would keep the change instead.
		_, err := b.gitOut(ctx, "restore", "--source=HEAD", "--worktree", "--", path)
		return err
	}
	if orig != "" {
		// A staged rename: restoring the source and deleting the target in
		// one command returns both sides to HEAD.
		_, err := b.gitOut(ctx, "restore", "--source=HEAD", "--staged", "--worktree", "--", orig, path)
		return err
	}
	// A path HEAD never knew is a staged addition: `restore --staged`
	// cannot match it, and discard means the worktree file leaves too
	// (`git rm` drops both sides). A HEAD copy means both sides restore.
	if _, err := b.gitOut(ctx, "cat-file", "-e", "HEAD:"+path); err != nil {
		_, rmErr := b.gitOut(ctx, "rm", "-f", "--", path)
		return rmErr
	}
	_, err := b.gitOut(ctx, "restore", "--source=HEAD", "--staged", "--worktree", "--", path)
	return err
}

// parsePorcelainZ reads `git status --porcelain -z` records: "XY path"
// NUL-separated, quoting never applied; rename and copy records carry
// the ORIGINAL path in a second field that follows.
func parsePorcelainZ(out string) []FileEntry {
	var entries []FileEntry
	fields := strings.Split(out, "\x00")
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if len(f) < 4 {
			continue
		}
		marks, path := f[:2], f[3:]
		orig := ""
		// Rename/copy: the next record is the original path; keep it as
		// Orig so a staged discard can restore both sides.
		if marks[0] == 'R' || marks[0] == 'C' {
			if i+1 < len(fields) {
				i++
				orig = fields[i]
			}
		}
		entries = append(entries, FileEntry{Path: path, Marks: marks, Orig: orig})
	}
	return entries
}

// splitPorcelainEntries routes porcelain rows: the index status drives
// the staged section, the worktree status the unstaged one — a mixed
// row like AM or MM belongs in both. Untracked (?, ?) rides unstaged;
// ignored (!!) never appears without --ignored.
func splitPorcelainEntries(entries []FileEntry) (staged, unstaged []FileEntry) {
	for _, e := range entries {
		// An unmerged pair carries no index version to stage: the path
		// belongs to the conflict side alone, never the staged list.
		if _, conflict := conflictCode(e.Marks); conflict {
			unstaged = append(unstaged, e)
			continue
		}
		if m := e.Marks[0]; m != ' ' && m != '?' && m != '!' {
			staged = append(staged, e)
		}
		if m := e.Marks[1]; m != ' ' && m != '!' {
			unstaged = append(unstaged, e)
		}
	}
	return staged, unstaged
}
