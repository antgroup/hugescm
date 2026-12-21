package git

// backend_zeta_conflict.go is the in-process HugeSCM backend's merge
// state: zeta keeps no unmerged index stages, so conflicts are found by
// the marker blocks its merge driver wrote into unmerged worktree
// files. The three sides come from the commits the operation names.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/pelletier/go-toml/v2"

	"github.com/antgroup/hugescm/internal/serow/fsutil"
	"github.com/antgroup/hugescm/modules/plumbing"
	"github.com/antgroup/hugescm/pkg/zeta"
	zodb "github.com/antgroup/hugescm/pkg/zeta/odb"
)

// conflictScanMaxBytes caps the worktree read that looks for markers: a
// larger file's conflict stays a terminal job rather than a silent miss.
const conflictScanMaxBytes = 16 << 20

// zetaRebaseMetadata is the subset of REBASE-MD the resolver reads.
type zetaRebaseMetadata struct {
	REBASE_HEAD plumbing.Hash
	ONTO        plumbing.Hash
	STOPPED     plumbing.Hash
	LAST        plumbing.Hash
	MERGE_TREE  plumbing.Hash
}

// zetaReplayMetadata is the subset of REPLAY-MD the resolver reads.
type zetaReplayMetadata struct {
	BASE    plumbing.Hash
	LAST    plumbing.Hash
	Command string
}

// zetaMetaExists reports one state file under the zeta dir.
func (b *ZetaBackend) zetaMetaExists(name string) bool {
	_, err := os.Stat(filepath.Join(b.repo.ODB().Root(), name))
	return err == nil
}

// MergeState reads the in-progress operation and scans the changed
// worktree files for marker blocks.
func (b *ZetaBackend) MergeState(ctx context.Context) (MergeState, error) {
	st := MergeState{Ours: "HEAD"}
	switch {
	case b.zetaMetaExists(string(zodb.MERGE_HEAD)):
		st.Kind = "merge"
	case b.zetaMetaExists(zeta.REBASE_MD):
		st.Kind = "rebase"
	case b.zetaMetaExists(zeta.REPLAY_MD):
		st.Kind = "replay"
	default:
		return MergeState{}, nil
	}
	switch st.Kind {
	case "merge":
		if hash, err := b.repo.ODB().ResolveSpecReference(zodb.MERGE_HEAD); err == nil {
			st.Theirs = hash.String()
		}
	case "rebase":
		var md zetaRebaseMetadata
		if err := b.readZetaMetadata(zeta.REBASE_MD, &md); err == nil {
			st.Ours, st.Theirs = md.LAST.String(), md.STOPPED.String()
		}
	case "replay":
		var md zetaReplayMetadata
		if err := b.readZetaMetadata(zeta.REPLAY_MD, &md); err == nil {
			st.Ours, st.Theirs = md.BASE.String(), md.LAST.String()
			if md.Command != "" {
				st.Kind = md.Command
			}
		}
	}
	if st.Theirs != "" {
		if base := b.zetaMergeBase(ctx, st.Ours, st.Theirs); base != "" {
			st.Base = base
		}
	}
	st.Files = b.zetaConflictFiles(ctx)
	return st, nil
}

// readZetaMetadata decodes one TOML state file.
func (b *ZetaBackend) readZetaMetadata(name string, v any) error {
	data, err := os.ReadFile(filepath.Join(b.repo.ODB().Root(), name))
	if err != nil {
		return err
	}
	return toml.Unmarshal(data, v)
}

// zetaMergeBase resolves the merge base of two revisions, "" when it
// does not resolve (an unrelated history, a malformed state file).
func (b *ZetaBackend) zetaMergeBase(ctx context.Context, a, c string) string {
	ca, err := b.commitAtRev(ctx, a)
	if err != nil {
		return ""
	}
	cb, err := b.commitAtRev(ctx, c)
	if err != nil {
		return ""
	}
	bases, err := ca.MergeBase(ctx, cb)
	if err != nil || len(bases) == 0 {
		return ""
	}
	return bases[0].Hash.String()
}

// zetaConflictFiles lists the merge's unresolved paths. zeta keeps no
// unmerged index stages: its merge leaves the ours tree in the index
// and the merge result in the worktree, so a path with an unstaged
// change is unresolved until its resolution is staged. A merge starts
// from a clean tree, which makes every worktree change the merge's own.
func (b *ZetaBackend) zetaConflictFiles(ctx context.Context) []ConflictFile {
	_, unstaged, err := b.Status(ctx)
	if err != nil {
		return nil
	}
	files := make([]ConflictFile, 0, len(unstaged))
	for _, row := range unstaged {
		// An untracked file is not a merge path (a merge starts clean);
		// leave it to the ordinary working set.
		if len(row.Marks) >= 2 && row.Marks[1] == '?' {
			continue
		}
		files = append(files, ConflictFile{Path: row.Path, Code: "UU"})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files
}

// ConflictSides reads the three texts the operation names: the current
// side, the incoming side and the merge base.
func (b *ZetaBackend) ConflictSides(ctx context.Context, path string) (Blob, Blob, Blob, error) {
	if RepoPathEscapes(path) {
		return Blob{}, Blob{}, Blob{}, fmt.Errorf("%s: outside the repository", path)
	}
	st, err := b.MergeState(ctx)
	if err != nil {
		return Blob{}, Blob{}, Blob{}, err
	}
	if !st.Active() {
		return Blob{}, Blob{}, Blob{}, ErrNoOperation
	}
	read := func(rev string) (Blob, error) {
		if rev == "" {
			return Blob{Missing: true}, nil
		}
		return b.ReadBlobAt(ctx, rev, path, conflictSideMaxBytes)
	}
	ours, err := read(st.Ours)
	if err != nil {
		return Blob{}, Blob{}, Blob{}, err
	}
	theirs, err := read(st.Theirs)
	if err != nil {
		return Blob{}, Blob{}, Blob{}, err
	}
	base, err := read(st.Base)
	if err != nil {
		return Blob{}, Blob{}, Blob{}, err
	}
	return ours, theirs, base, nil
}

// ResolveConflict keeps one whole side and stages the result. A side
// that lacks the path stages a deletion; ConflictWorktree stages the
// file as the user left it.
func (b *ZetaBackend) ResolveConflict(ctx context.Context, path string, choice ConflictChoice) error {
	if RepoPathEscapes(path) {
		return fmt.Errorf("%s: outside the repository", path)
	}
	full := filepath.Join(b.root, filepath.FromSlash(path))
	if choice == ConflictOurs || choice == ConflictTheirs {
		st, err := b.MergeState(ctx)
		if err != nil {
			return err
		}
		if !st.Active() {
			return ErrNoOperation
		}
		rev := st.Ours
		if choice == ConflictTheirs {
			rev = st.Theirs
		}
		if rev == "" {
			return fmt.Errorf("resolve %s: the chosen side is not recorded", path)
		}
		blob, err := b.ReadRawAt(ctx, rev, path, conflictScanMaxBytes)
		if err != nil {
			return err
		}
		if blob.Truncated {
			return fmt.Errorf("resolve %s: the file is too large to stream into the resolver", path)
		}
		if blob.Missing {
			_ = os.Remove(full)
		} else if err := writeResolvedFile(full, blob.Content); err != nil {
			return err
		}
	}
	if _, err := os.Stat(full); err == nil {
		return b.Stage(ctx, path)
	}
	return b.removeFromIndex(ctx, path)
}

// writeResolvedFile replaces one worktree file, keeping its mode when
// it already existed.
func writeResolvedFile(full string, content []byte) error {
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(full); err == nil {
		mode = fi.Mode().Perm()
	}
	return fsutil.WriteFileAtomic(full, content, mode)
}

// removeFromIndex drops a path the resolution deleted, if the index
// still knows it.
func (b *ZetaBackend) removeFromIndex(ctx context.Context, path string) error {
	idx, err := b.repo.ODB().Index()
	if err != nil {
		return err
	}
	if _, err := idx.Entry(path); err != nil {
		return nil // already gone from the index
	}
	return b.wt.Remove(ctx, []string{path}, &zeta.RemoveOptions{Force: true})
}

// ContinueOperation finishes the operation. A replay whose metadata
// predates its command field stays a terminal job: continue commits
// differently for cherry-pick and revert.
func (b *ZetaBackend) ContinueOperation(ctx context.Context) error {
	st, err := b.MergeState(ctx)
	if err != nil {
		return err
	}
	if !st.Active() {
		return ErrNoOperation
	}
	if st.Unresolved() > 0 {
		return ErrConflictsUnresolved
	}
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	switch st.Kind {
	case "merge":
		message := zetaMergeContinueMessage(ctx, b, st)
		return b.wt.Merge(ctx, &zeta.MergeOptions{Continue: true, Message: []string{message}})
	case "rebase":
		return b.wt.Rebase(ctx, &zeta.RebaseOptions{Continue: true})
	case "cherry-pick":
		return b.wt.CherryPick(ctx, &zeta.CherryPickOptions{Continue: true})
	case "revert":
		return b.wt.Revert(ctx, &zeta.RevertOptions{Continue: true})
	}
	return fmt.Errorf("continue: this %s has no recorded command; finish it in a terminal", st.Kind)
}

// zetaMergeContinueMessage builds the merge commit message a GUI can
// commit with: the branch being merged, read from the state.
func zetaMergeContinueMessage(ctx context.Context, b *ZetaBackend, st MergeState) string {
	branch, _ := b.Branch(ctx)
	theirs := st.Theirs
	if len(theirs) > 12 {
		theirs = theirs[:12]
	}
	if branch == "" {
		branch = "HEAD"
	}
	return fmt.Sprintf("Merge branch '%s' into %s", theirs, branch)
}

// AbortOperation rolls the operation back.
func (b *ZetaBackend) AbortOperation(ctx context.Context) error {
	st, err := b.MergeState(ctx)
	if err != nil {
		return err
	}
	if !st.Active() {
		return ErrNoOperation
	}
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	switch st.Kind {
	case "merge":
		return b.wt.Merge(ctx, &zeta.MergeOptions{Abort: true})
	case "rebase":
		return b.wt.Rebase(ctx, &zeta.RebaseOptions{Abort: true})
	case "cherry-pick", "replay":
		// cherry-pick and revert aborts are the same reset; replay
		// metadata without its command aborts safely either way.
		return b.wt.CherryPick(ctx, &zeta.CherryPickOptions{Abort: true})
	case "revert":
		return b.wt.Revert(ctx, &zeta.RevertOptions{Abort: true})
	}
	return fmt.Errorf("abort: unsupported operation %q", st.Kind)
}
