package git

// backend_zeta.go is the in-process zeta backend's base: construction,
// identity, capabilities, close and file writes.

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"

	"github.com/antgroup/hugescm/modules/plumbing"
	"github.com/antgroup/hugescm/pkg/zeta"
	"github.com/antgroup/hugescm/pkg/zeta/odb"
)

// ---- zeta ----

// Repo exposes the zeta repository the diagnostics and tests inspect.
func (b *ZetaBackend) Repo() *zeta.Repository { return b.repo }

// ZetaBackend serves a zeta repository in process.
type ZetaBackend struct {
	repo   *zeta.Repository
	wt     *zeta.Worktree
	root   string
	cancel context.CancelFunc
	// writeMu serializes the worktree's write verbs — Stage, Unstage,
	// StageLines, Discard, CommitAll/CommitStaged, AmendLast, UndoLast,
	// StashCreate/StashApply/StashDrop, CheckoutBranch, CreateBranch,
	// WriteFile. Each reads, edits and rewrites shared state (the index,
	// the refs); two interleaved lose updates or tear a read. Reads stay
	// unlocked.
	writeMu sync.Mutex
	// blameMu guards the blame caches: one full-file walk per (HEAD,
	// path), plus the blamed commits' subjects. A blame walk covers the
	// whole history, so the reader's cursor moves must not repeat it.
	blameMu        sync.Mutex
	blameCache     map[string]*zeta.BlameResult
	blameSummaries map[plumbing.Hash]string
}

// zetaUpFrom walks from dir to the filesystem root answering the first
// ancestor that is a zeta repository, "" for none. The probe is a pure
// stat (odb.IsZetaDir on each ancestor's .zeta), so a siteline over a
// plain git repository never reaches zeta.Open -- whose failure path
// (die_error, pkg/zeta repository.go) prints unconditionally to
// stderr, and we swallowed the error but not its noise.
func zetaUpFrom(dir string) string {
	dir = filepath.Clean(dir)
	for {
		if odb.IsZetaDir(dir) || odb.IsZetaDir(filepath.Join(dir, ".zeta")) {
			// The same two shapes pkg/zeta itself accepts (misc.go's
			// walk): dir IS the repository dir, or it carries .zeta.
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// OpenZetaBackend probes dir for a zeta repository and opens it.
func OpenZetaBackend(dir string) (*ZetaBackend, error) {
	if zetaUpFrom(dir) == "" {
		// The silent pre-check answered: no zeta repository at or above
		// dir (the usual case when a git repo shares the machine).
		return nil, fmt.Errorf("%s: not a zeta repository", dir)
	}
	ctx, cancel := context.WithCancel(context.Background())
	repo, err := zeta.Open(ctx, &zeta.OpenOptions{Worktree: dir, Quiet: true})
	if err != nil {
		cancel()
		return nil, err
	}
	root := repo.BaseDir()
	if root == "" {
		root = dir
	}
	return &ZetaBackend{repo: repo, wt: repo.Worktree(), root: root, cancel: cancel}, nil
}

func (b *ZetaBackend) Kind() string { return "zeta" }
func (b *ZetaBackend) Root() string { return b.root }

func (b *ZetaBackend) CanAmend() bool           { return true }
func (b *ZetaBackend) CanUndo() bool            { return true }
func (b *ZetaBackend) CanStashCreate() bool     { return true }
func (b *ZetaBackend) CanStashDrop() bool       { return true }
func (b *ZetaBackend) CanStashMessage() bool    { return true }
func (b *ZetaBackend) CanStashStagedOnly() bool { return true }
func (b *ZetaBackend) CanRemoteManage() bool    { return true }
func (b *ZetaBackend) CanSetUpstream() bool     { return false }
func (b *ZetaBackend) CanPushTags() bool        { return true }
func (b *ZetaBackend) CanEmptyCommit() bool     { return true }
func (b *ZetaBackend) CanSignCommit() bool      { return false }
func (b *ZetaBackend) CanSkipHooks() bool       { return false }

func (b *ZetaBackend) Close() error {
	err := b.repo.Close()
	b.cancel()
	return err
}

func (b *ZetaBackend) WriteFile(ctx context.Context, path string, content []byte) error {
	return b.WriteFileChecked(ctx, path, content, "")
}

func (b *ZetaBackend) WriteFileChecked(ctx context.Context, path string, content []byte, expected string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	return writeFileRootedChecked(b.root, path, content, expected)
}
