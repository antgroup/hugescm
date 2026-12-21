package git

// backend_git.go is the git-CLI backend's base: construction, identity,
// capabilities, close and the porcelain field separators.

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/antgroup/hugescm/modules/command"
	"github.com/antgroup/hugescm/modules/git"
)

// ---- git (CLI through modules/command, the modules/git convention) ----

// GitBackend serves a git repository through the git command line.
type GitBackend struct {
	root string
	// gitBin resolves the git executable; "git" in production, a
	// scripted stand-in in tests (the old-git -u refusal wants a
	// player).
	gitBin string
	// The stash-show capability, cached across calls (P2 of the
	// real-machine batch): `-u` needs git >= 2.32 -- an old git refuses
	// the flag, and the first refusal pins the downgrade. nil reads as
	// supported; guarded by mu, the loader goroutines race here.
	stashShowU *bool
	mu         sync.Mutex
	// writeMu serializes the worktree's write verbs — Stage, Unstage,
	// StageLines, Discard, CommitAll/CommitStaged, AmendLast, UndoLast,
	// StashCreate/StashApply/StashDrop, CheckoutBranch, CreateBranch,
	// WriteFile — so two goroutines never race git's index.lock or an
	// index read-modify-write. Reads stay unlocked.
	writeMu sync.Mutex
	// commitTimeout bounds commit and amend, whose hooks or signing
	// can wait on a terminal; zero uses commitHookTimeout.
	commitTimeout time.Duration
}

// commitHookTimeout is the default ceiling for a commit or amend with
// hooks or signing: long enough for a lint run, short enough that a
// hung hook fails the composer instead of pinning it.
const commitHookTimeout = 5 * time.Minute

// OpenGitBackend probes dir for a git worktree and opens its CLI backend.
func OpenGitBackend(dir string) (*GitBackend, error) {
	// RevParseWorktree is modules/git's prober for a git worktree; it
	// fails outside any, which shadows the zeta probe of a plain dir.
	root, err := git.RevParseWorktree(context.Background(), dir)
	if err != nil {
		return nil, fmt.Errorf("git probe %s: %v", dir, command.FromError(err))
	}
	return &GitBackend{root: root, gitBin: "git"}, nil
}

func (b *GitBackend) Kind() string { return "git" }
func (b *GitBackend) Root() string { return b.root }

// gitOut runs one git command in the worktree through modules/command,
// trimmed of the trailing newline. Stderr rides the command limit and
// shows up in the error, as RevParseHashFormat does.
func (b *GitBackend) gitOut(ctx context.Context, args ...string) (string, error) {
	cmd := command.New(ctx, b.root, b.gitBin, args...)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %v", args[0], command.FromError(err))
	}
	return strings.TrimSuffix(string(out), "\n"), nil
}

// gitCommitOut runs a commit-like verb without a terminal and under a
// bounded deadline, so hooks cannot read a prompt or hang the composer.
func (b *GitBackend) gitCommitOut(ctx context.Context, args ...string) (string, error) {
	limit := b.commitTimeout
	if limit <= 0 {
		limit = commitHookTimeout
	}
	cctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := command.NewFromOptions(cctx, &command.RunOpts{
		RepoPath: b.root,
		ExtraEnv: gitNonInteractive,
	}, b.gitBin, args...)
	out, err := cmd.Output()
	if err != nil {
		if cctx.Err() == context.DeadlineExceeded && ctx.Err() == nil {
			return "", fmt.Errorf("git %s: timed out after %s (a hook or signing may be waiting for input)", args[0], limit)
		}
		return "", fmt.Errorf("git %s: %v", args[0], command.FromError(err))
	}
	return strings.TrimSuffix(string(out), "\n"), nil
}

func (b *GitBackend) CanAmend() bool           { return true }
func (b *GitBackend) CanUndo() bool            { return true }
func (b *GitBackend) CanStashCreate() bool     { return true }
func (b *GitBackend) CanStashDrop() bool       { return true }
func (b *GitBackend) CanStashMessage() bool    { return true }
func (b *GitBackend) CanStashStagedOnly() bool { return true }
func (b *GitBackend) CanRemoteManage() bool    { return true }
func (b *GitBackend) CanSetUpstream() bool     { return true }
func (b *GitBackend) CanPushTags() bool        { return true }
func (b *GitBackend) CanEmptyCommit() bool     { return true }
func (b *GitBackend) CanSignCommit() bool      { return true }
func (b *GitBackend) CanSkipHooks() bool       { return true }

func (b *GitBackend) Close() error { return nil }

// ---- git output parsers ----

// gitFieldSep and gitRecordSep frame fields and records between
// pretty formats, as git tooling does with %x1f / %x1e.
const gitFieldSep = "\x1f"
const gitRecordSep = "\x1e"

func (b *GitBackend) WriteFile(ctx context.Context, path string, content []byte) error {
	return b.WriteFileChecked(ctx, path, content, "")
}

func (b *GitBackend) WriteFileChecked(ctx context.Context, path string, content []byte, expected string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	return writeFileRootedChecked(b.root, path, content, expected)
}
