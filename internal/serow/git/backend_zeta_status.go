package git

// backend_zeta_status.go is the zeta backend's status, stage/discard,
// commit and branch half.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/antgroup/hugescm/modules/plumbing"
	"github.com/antgroup/hugescm/modules/zeta/object"
	"github.com/antgroup/hugescm/pkg/zeta"
)

func (b *ZetaBackend) Status(ctx context.Context) ([]FileEntry, []FileEntry, error) {
	st, err := b.wt.Status(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	return b.splitStatus(ctx, st)
}

// StatusPaths is the watcher's incremental read: status scoped to the
// touched root-relative paths, with both diffs pruned to their
// directories.
func (b *ZetaBackend) StatusPaths(ctx context.Context, paths []string) ([]FileEntry, []FileEntry, error) {
	if len(paths) == 0 {
		return nil, nil, nil
	}
	st, err := b.wt.StatusPaths(ctx, paths)
	if err != nil {
		return nil, nil, err
	}
	return b.splitStatus(ctx, st)
}

// splitStatus folds rename pairs and splits zeta's status map into the
// staged and unstaged rows both Status reads share.
func (b *ZetaBackend) splitStatus(ctx context.Context, st zeta.Status) ([]FileEntry, []FileEntry, error) {
	b.pairStatusRenames(ctx, st)
	var staged, unstaged []FileEntry
	for path, fs := range st {
		e := FileEntry{Path: path, Marks: string(rune(fs.Staging)) + string(rune(fs.Worktree))}
		if fs.Staging == zeta.Renamed && fs.Extra != "" {
			// zeta's status map keys a staged rename by its new path and
			// carries the old one in Extra; the view wants it as Orig so
			// discard/unstage can restore both sides.
			e.Orig = fs.Extra
		}
		// Untracked files count as (? ?): unstaged, like git's ??.
		if fs.Staging != zeta.Unmodified && fs.Staging != zeta.Untracked {
			staged = append(staged, e)
		}
		if fs.Worktree != zeta.Unmodified || (fs.Staging == zeta.Untracked && fs.Staging == fs.Worktree) {
			unstaged = append(unstaged, e)
		}
	}
	return staged, unstaged, nil
}

// pairStatusRenames folds a staged delete+add that share one blob and
// mode into a rename row (Extra carries the old path), the shape git's
// status reports. Only UNIQUE hash pairs fold: a blob shared by several
// paths (empty files, duplicates) has no honest one-to-one answer.
func (b *ZetaBackend) pairStatusRenames(ctx context.Context, st zeta.Status) {
	var dels, adds []string
	for path, fs := range st {
		switch fs.Staging {
		case zeta.Deleted:
			dels = append(dels, path)
		case zeta.Added:
			adds = append(adds, path)
		}
	}
	if len(dels) == 0 || len(adds) == 0 {
		return
	}
	head, err := b.zetaHeadCommit(ctx)
	if err != nil || head == nil {
		return
	}
	tree, err := b.repo.ODB().Tree(ctx, head.Tree)
	if err != nil {
		return
	}
	idx, err := b.repo.ODB().Index()
	if err != nil {
		return
	}
	type blobKey struct {
		hash plumbing.Hash
		mode uint32
	}
	byOld := map[blobKey][]string{}
	for _, p := range dels {
		e, err := tree.FindEntry(ctx, p)
		if err != nil || e == nil {
			continue
		}
		k := blobKey{e.Hash, uint32(e.Mode)}
		byOld[k] = append(byOld[k], p)
	}
	byNew := map[blobKey][]string{}
	for _, p := range adds {
		e, err := idx.Entry(p)
		if err != nil || e == nil {
			continue
		}
		k := blobKey{e.Hash, uint32(e.Mode)}
		byNew[k] = append(byNew[k], p)
	}
	for k, olds := range byOld {
		fresh := byNew[k]
		if len(olds) != 1 || len(fresh) != 1 {
			continue
		}
		newPath, oldPath := fresh[0], olds[0]
		st[newPath].Staging = zeta.Renamed
		st[newPath].Extra = oldPath
		delete(st, oldPath)
	}
}

// BranchList walks ReferencesEx's heads (the same source the ref
// decorations chip from): local branches only, HEAD excluded.
func (b *ZetaBackend) BranchList(ctx context.Context) ([]string, error) {
	ex, err := b.repo.ReferencesEx(ctx)
	if err != nil {
		return nil, err
	}
	names := []string{}
	seen := map[string]bool{}
	for _, list := range ex.M {
		for _, r := range list {
			if !strings.HasPrefix(string(r.Name), "refs/heads/") {
				continue
			}
			name := strings.TrimPrefix(strings.TrimPrefix(string(r.Name), "refs/heads/"), "refs/")
			if name != "" && !seen[name] {
				names = append(names, name)
				seen[name] = true
			}
		}
	}
	return names, nil
}

// BranchTips is BranchList's ordering face (W5 Z2): the same heads,
// each carrying its tip commit's committer time so the picker can put
// the recently touched branches first. A head whose commit cannot be
// read keeps its row with a zero time (it sorts last, never vanishes).
func (b *ZetaBackend) BranchTips(ctx context.Context) ([]BranchTip, error) {
	ex, err := b.repo.ReferencesEx(ctx)
	if err != nil {
		return nil, err
	}
	tips := []BranchTip{}
	seen := map[string]bool{}
	for hash, list := range ex.M {
		for _, r := range list {
			if !strings.HasPrefix(string(r.Name), "refs/heads/") {
				continue
			}
			name := strings.TrimPrefix(strings.TrimPrefix(string(r.Name), "refs/heads/"), "refs/")
			if name == "" || seen[name] {
				continue
			}
			tip := BranchTip{Name: name}
			if cm, cerr := b.repo.ODB().Commit(ctx, hash); cerr == nil {
				tip.Tip = cm.Committer.When
			}
			tips = append(tips, tip)
			seen[name] = true
		}
	}
	return tips, nil
}

// UpstreamStatus rides zeta's origin tracking ref (refs/remotes/<remote>/
// <branch>, the ref DoFetch's branch pass writes). The ahead/behind
// counts split the two sides at their merge base: one ctime walk from
// HEAD, one from the tracking tip, both stopping at the shared base.
func (b *ZetaBackend) UpstreamStatus(ctx context.Context) (Upstream, error) {
	branch, err := b.Branch(ctx)
	if err != nil {
		return Upstream{}, err
	}
	if branch == "" || branch == "unborn HEAD" || strings.HasPrefix(branch, "detached ") {
		return Upstream{}, nil
	}
	current, err := b.repo.Current()
	if err != nil {
		return Upstream{}, fmt.Errorf("resolve HEAD: %w", err)
	}
	if current == nil || current.Hash().IsZero() {
		return Upstream{}, nil
	}
	ref := b.trackingRef(branch)
	if ref == nil || ref.Type() != plumbing.HashReference || ref.Hash().IsZero() {
		return Upstream{}, nil // no upstream: silent
	}
	upstream := strings.TrimPrefix(string(ref.Name()), "refs/remotes/")
	head := current.Hash()
	tail := ref.Hash()
	if head == tail {
		return Upstream{Name: upstream}, nil
	}
	headCommit, err := b.repo.ODB().Commit(ctx, head)
	if err != nil {
		return Upstream{}, fmt.Errorf("read HEAD commit: %w", err)
	}
	tailCommit, err := b.repo.ODB().Commit(ctx, tail)
	if err != nil {
		return Upstream{}, fmt.Errorf("read upstream commit: %w", err)
	}
	// The drift is counted from the merge base, not from the other
	// tip: a diverged pair shares ancestors that belong to neither
	// side's own stretch (walking from the remote tip while ignoring
	// only HEAD's tip would count the shared base as "behind").
	bases, err := headCommit.MergeBase(ctx, tailCommit)
	if err != nil {
		return Upstream{}, fmt.Errorf("merge base: %w", err)
	}
	if len(bases) == 0 {
		return Upstream{}, nil // unrelated histories: no honest count
	}
	base := bases[0].Hash
	ahead, err := zetaWalkCount(ctx, headCommit, base)
	if err != nil {
		return Upstream{}, err
	}
	behind, err := zetaWalkCount(ctx, tailCommit, base)
	if err != nil {
		return Upstream{}, err
	}
	return Upstream{Name: upstream, Ahead: ahead, Behind: behind}, nil
}

// trackingRef answers the branch's remote tracking ref: origin first
// (zeta's fetch/pull pass), any other remote's same-named ref after.
func (b *ZetaBackend) trackingRef(branch string) *plumbing.Reference {
	if ref, err := b.repo.Reference(plumbing.NewRemoteReferenceName(plumbing.Origin, branch)); err == nil {
		return ref
	}
	db, err := b.repo.References()
	if err != nil {
		return nil
	}
	for _, ref := range db.References() {
		if ref.Name().IsRemote() && strings.HasSuffix(string(ref.Name()), "/"+branch) {
			return ref
		}
	}
	return nil
}

// zetaWalkCount counts the commits reachable from the commit but not
// from ignore — one side of the ahead/behind pair (ignore is the merge
// base), walked in ctime order with zeta's own iterator.
func zetaWalkCount(ctx context.Context, from *object.Commit, ignore plumbing.Hash) (int, error) {
	if from.Hash == ignore {
		return 0, nil
	}
	iter := object.NewCommitIterCTime(from, nil, []plumbing.Hash{ignore})
	defer iter.Close()
	n := 0
	for {
		if _, err := iter.Next(ctx); err != nil {
			if errors.Is(err, io.EOF) {
				return n, nil
			}
			return n, err
		}
		n++
	}
}

// CheckoutBranch rides zeta's own switch.
func (b *ZetaBackend) CheckoutBranch(ctx context.Context, name string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	return b.repo.SwitchBranch(ctx, name, &zeta.SwitchOptions{})
}

// CreateBranch rides zeta's SwitchNewBranch: the ref is cut at HEAD
// and the worktree follows it (the CLI's `switch -c`).
func (b *ZetaBackend) CreateBranch(ctx context.Context, name string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	return b.repo.SwitchNewBranch(ctx, name, "HEAD", &zeta.SwitchOptions{})
}

func (b *ZetaBackend) CommitAll(ctx context.Context, msg string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_, err := b.wt.Commit(ctx, &zeta.CommitOptions{All: true, Message: []string{msg}})
	return err
}

// Branch returns the short branch name.
func (b *ZetaBackend) Branch(ctx context.Context) (string, error) {
	head, err := b.repo.RDB().HEAD()
	if err != nil {
		if errors.Is(err, plumbing.ErrReferenceNotFound) {
			return "unborn HEAD", nil
		}
		return "unborn HEAD", fmt.Errorf("read HEAD: %w", err)
	}
	if head == nil {
		return "unborn HEAD", nil
	}
	if head.Type() == plumbing.HashReference {
		if h := head.Hash(); !h.IsZero() {
			return "detached " + h.String()[:7], nil
		}
		return "unborn HEAD", nil
	}
	if ref, err := b.repo.Current(); err != nil {
		if errors.Is(err, plumbing.ErrReferenceNotFound) {
			return "unborn HEAD", nil
		}
		return "unborn HEAD", fmt.Errorf("resolve HEAD: %w", err)
	} else if ref != nil && !ref.Hash().IsZero() {
		return head.Target().Short(), nil
	}
	return "unborn HEAD", nil
}

// CommitStaged commits the checked index set.
func (b *ZetaBackend) CommitStaged(ctx context.Context, msg string) error {
	return b.CommitStagedWith(ctx, msg, CommitOptions{})
}

// CommitStagedWith commits the checked index set; signing is unsupported
// (CapSignCommit is false) and refused rather than faked.
func (b *ZetaBackend) CommitStagedWith(ctx context.Context, msg string, opts CommitOptions) error {
	if opts.Sign {
		return errors.New("zeta commit signing is not supported")
	}
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_, err := b.wt.Commit(ctx, &zeta.CommitOptions{
		All:               false,
		Message:           []string{msg},
		AllowEmptyCommits: opts.AllowEmpty,
	})
	return err
}

// CommitTemplate has no zeta counterpart; the template prefill is empty.
func (b *ZetaBackend) CommitTemplate(ctx context.Context) (string, error) {
	return "", nil
}

func (b *ZetaBackend) Stage(ctx context.Context, path string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	return b.wt.AddWithOptions(ctx, &zeta.AddOptions{Path: path})
}

// Unstage drops one path (and a rename's source) from the index,
// relative to HEAD. Two ways down: a tracked-modified path resets its
// index entry back to HEAD's (ResetSpec matches HEAD's tree only),
// while a staged brand-new file — in the index but in no HEAD tree —
// gets the `git rm --cached` treatment (worktree_status.go's Remove
// with Cached), which is also the only option under an unborn HEAD.
// Known aftermath: zeta's index-only commits keep their head long, so
// the UI reflects the post-status truth either way.
func (b *ZetaBackend) Unstage(ctx context.Context, path, orig string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	return b.unstage(ctx, path, orig)
}

// unstage is Unstage's body; the caller holds writeMu (Discard reuses
// it while holding the same lock).
func (b *ZetaBackend) unstage(ctx context.Context, path, orig string) error {
	hash, err := b.repo.Revision(ctx, "HEAD")
	if err != nil {
		// An unborn HEAD has no tree to reset against; its index can
		// only empty through the cached remove, as a fresh repo's
		// staged paths are all additions.
		if cur, cerr := b.repo.Current(); cerr != nil || cur == nil || cur.Hash().IsZero() {
			return b.unstageCached(ctx, path)
		}
		return err
	}
	paths := []string{path}
	if orig != "" {
		// A rename's source has to come back into the index too; the
		// target side below finds no HEAD entry and falls through to the
		// cached remove.
		paths = append(paths, orig)
	}
	if err := b.wt.ResetSpec(ctx, hash, paths); err != nil {
		return err
	}
	// The reset left the entry standing? It was an addition the HEAD
	// tree knows nothing of — drop it from the index, keeping the
	// worktree copy.
	st, err := b.wt.Status(ctx, false)
	if err != nil {
		return err
	}
	if fs, ok := st[path]; ok && fs.Staging == zeta.Added {
		return b.unstageCached(ctx, path)
	}
	return nil
}

// unstageCached drops path from the index alone — `git rm --cached`
// semantics (zeta's Remove with Cached and Force).
func (b *ZetaBackend) unstageCached(ctx context.Context, path string) error {
	return b.wt.Remove(ctx, []string{path}, &zeta.RemoveOptions{Cached: true, Force: true})
}

// AmendLast rewords the tip; the author comes from the repo config.
func (b *ZetaBackend) AmendLast(ctx context.Context, msg string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	cur, err := b.repo.Current()
	if err != nil || cur == nil || cur.Hash().IsZero() {
		return errors.New("nothing to amend: no commit on HEAD")
	}
	_, err = b.wt.Commit(ctx, &zeta.CommitOptions{Amend: true, Message: []string{msg}})
	return err
}

// UndoLast soft-resets to the tip's parent: zeta's SoftReset moves the
// branch ref alone and touches neither index nor worktree, which is
// git reset --soft's contract -- the change returns to the working
// set with its staged part still staged.
func (b *ZetaBackend) UndoLast(ctx context.Context) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	cur, err := b.repo.Current()
	if err != nil || cur == nil || cur.Hash().IsZero() {
		return errors.New("nothing to undo: no commit on HEAD")
	}
	entry, err := b.repo.ODB().ParseRevExhaustive(ctx, cur.Hash())
	if err != nil {
		return fmt.Errorf("resolve HEAD: %w", err)
	}
	if len(entry.Parents) == 0 {
		return errors.New("the tip has no parent: the first commit stays")
	}
	return b.wt.Reset(ctx, &zeta.ResetOptions{Mode: zeta.SoftReset, Commit: entry.Parents[0]})
}

// Discard reverts one path; staged also returns the index to HEAD.
// zeta's status never pairs renames, so orig stays unused here.
func (b *ZetaBackend) Discard(ctx context.Context, path, orig string, staged bool) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	if !staged {
		return b.wt.Restore(ctx, &zeta.RestoreOptions{
			Source: "HEAD", Worktree: true, Paths: []string{path},
		})
	}
	// A staged addition has no HEAD copy to restore: discard means the
	// worktree file leaves too (unstage alone would keep it). Read the
	// staging bit before Unstage folds the entry away.
	st, err := b.wt.Status(ctx, false)
	if err != nil {
		return err
	}
	added := false
	if fs, ok := st[path]; ok && fs.Staging == zeta.Added {
		added = true
	}
	if err := b.unstage(ctx, path, orig); err != nil {
		return err
	}
	if added {
		err := os.Remove(filepath.Join(b.root, filepath.FromSlash(path)))
		if err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if orig != "" {
		// The rename's source comes back from HEAD (its index entry was
		// restored by Unstage); the target has no HEAD copy.
		return b.wt.Restore(ctx, &zeta.RestoreOptions{
			Source: "HEAD", Worktree: true, Paths: []string{orig},
		})
	}
	if added {
		return nil
	}
	return b.wt.Restore(ctx, &zeta.RestoreOptions{
		Source: "HEAD", Worktree: true, Paths: []string{path},
	})
}
