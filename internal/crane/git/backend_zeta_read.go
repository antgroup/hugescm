package git

// backend_zeta_read.go is the zeta backend's tree and blob reader half.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/antgroup/hugescm/modules/plumbing"
	idxpkg "github.com/antgroup/hugescm/modules/plumbing/format/index"
	"github.com/antgroup/hugescm/modules/zeta/object"
)

// ---- the Files view's verbs ----

// zetaHeadCommit resolves HEAD to its commit, spawning the unborn case
// separately: Revision errors on an unborn HEAD and Current's zero hash
// confirms it — the same shape Commits holds for a freshly Init'd repo.
func (b *ZetaBackend) zetaHeadCommit(ctx context.Context) (*object.Commit, error) {
	hash, err := b.repo.Revision(ctx, "HEAD")
	if err != nil {
		if cur, cerr := b.repo.Current(); cerr != nil || cur == nil || cur.Hash().IsZero() {
			return nil, nil // unborn
		}
		return nil, err
	}
	entry, err := b.repo.ODB().ParseRevExhaustive(ctx, hash)
	if err != nil {
		return nil, err
	}
	return entry, nil
}

// TreeHead names the commit whose tree the Files view walks. An unborn
// HEAD is an error here (the empty answer belongs to TreeDir, whose
// caller shows the no-commits state, not a banner).
func (b *ZetaBackend) TreeHead(ctx context.Context) (string, error) {
	entry, err := b.zetaHeadCommit(ctx)
	if err != nil {
		return "", err
	}
	if entry == nil {
		return "", errUnbornHead
	}
	return entry.Hash.String(), nil
}

// TreeDir lists one directory of the HEAD tree — one ODB.Tree per
// call, the lazy listing; never Repository.LsTree, which prints to
// os.Stdout. The sparse mark comes from repo.Core.SparseDirs (the
// exported field lstree's own filter reads).
func (b *ZetaBackend) TreeDir(ctx context.Context, dir string) ([]TreeEntry, error) {
	entry, err := b.zetaHeadCommit(ctx)
	if err != nil {
		return nil, err
	}
	if entry == nil {
		return nil, nil // unborn HEAD: the empty list, no banner
	}
	root, err := b.repo.ODB().Tree(ctx, entry.Tree)
	if err != nil {
		return nil, err
	}
	tree := root
	if dir != "" {
		e, err := root.FindEntry(ctx, dir)
		if err != nil || e.Type() != object.TreeObject {
			return nil, fmt.Errorf("%s: no such directory in the HEAD tree", dir)
		}
		tree, err = b.repo.ODB().Tree(ctx, e.Hash)
		if err != nil {
			return nil, err
		}
	}
	rows := make([]TreeEntry, 0, len(tree.Entries))
	for _, e := range tree.Entries {
		p := e.Name
		if dir != "" {
			p = dir + "/" + e.Name
		}
		rows = append(rows, TreeEntry{
			Name:   e.Name,
			Dir:    e.Type() == object.TreeObject,
			Sparse: sparseAt(b.repo.Core.SparseDirs, p, e.Type() == object.TreeObject),
			Size:   e.Size,
		})
	}
	sortTreeEntries(rows)
	return rows, nil
}

// ReadBlob reads committed content, capped at maxBytes.
func (b *ZetaBackend) ReadBlob(ctx context.Context, path string, maxBytes int64) ([]byte, bool, bool, int64, error) {
	entry, err := b.zetaHeadCommit(ctx)
	if err != nil {
		return nil, false, false, 0, err
	}
	if entry == nil {
		return nil, false, false, 0, fmt.Errorf("the repository has no commits yet")
	}
	root, err := b.repo.ODB().Tree(ctx, entry.Tree)
	if err != nil {
		return nil, false, false, 0, err
	}
	e, err := root.FindEntry(ctx, path)
	if err != nil || e.Type() != object.BlobObject {
		return nil, false, false, 0, fmt.Errorf("%s: not a file in the HEAD tree", path)
	}
	blob, err := b.repo.ODB().Blob(ctx, e.Hash)
	if err != nil {
		return nil, false, false, 0, err
	}
	defer blob.Close() //nolint:errcheck
	fullSize := blob.Size
	if fullSize > maxBytes {
		return nil, false, true, fullSize, nil
	}
	content, err := io.ReadAll(blob.Contents)
	if err != nil {
		return nil, false, false, fullSize, err
	}
	if PathIsBinary(content) {
		// binary marks a non-text blob; content stays nil
		return nil, true, false, fullSize, nil
	}
	return content, false, false, fullSize, nil
}

// ReadBlobAt reads a path's blob at one revision (E2: the diff faces'
// two-sided feeding). The rev forms the interface documents; the
// committed forms all resolve to a commit whose tree the path digs
// into, while "" reads the worktree file itself and ":0:" the index's
// stored hash.
func (b *ZetaBackend) ReadBlobAt(ctx context.Context, rev, path string, maxBytes int64) ([]byte, bool, bool, bool, int64, error) {
	switch rev {
	case "":
		if RepoPathEscapes(path) {
			return nil, false, false, false, 0, fmt.Errorf("%s: outside the repository", path)
		}
		fd, err := os.Open(filepath.Join(b.root, filepath.FromSlash(path)))
		if err != nil {
			if os.IsNotExist(err) {
				return nil, true, false, false, 0, nil // deleted from the worktree
			}
			return nil, false, false, false, 0, err
		}
		defer fd.Close() //nolint:errcheck
		st, err := fd.Stat()
		if err != nil {
			return nil, false, false, false, 0, err
		}
		if st.Size() > maxBytes {
			return nil, false, false, true, st.Size(), nil
		}
		content, err := io.ReadAll(fd)
		if err != nil {
			return nil, false, false, false, st.Size(), err
		}
		if PathIsBinary(content) {
			return nil, false, true, false, st.Size(), nil
		}
		return content, false, false, false, st.Size(), nil
	case ":0:":
		idx, err := b.repo.ODB().Index()
		if err != nil {
			return nil, false, false, false, 0, err
		}
		e, err := idx.Entry(path)
		if err != nil {
			if errors.Is(err, idxpkg.ErrEntryNotFound) {
				return nil, true, false, false, 0, nil // the path is new on the index side
			}
			return nil, false, false, false, 0, err
		}
		return b.blobAtHash(ctx, e.Hash, maxBytes)
	default:
		entry, err := b.commitAtRev(ctx, rev)
		if err != nil {
			return nil, false, false, false, 0, err
		}
		return b.blobAtCommitTree(ctx, entry, path, maxBytes)
	}
}

// ReadRawAt is the media reader's feed: ReadBlobAt without the text
// sniff. The worktree side returns a head when the file outruns the
// cap (a labeled hex dump); committed sides stay all-or-nothing.
func (b *ZetaBackend) ReadRawAt(ctx context.Context, rev, path string, maxBytes int64) ([]byte, bool, bool, int64, error) {
	switch rev {
	case "":
		if RepoPathEscapes(path) {
			return nil, false, false, 0, fmt.Errorf("%s: outside the repository", path)
		}
		fd, err := os.Open(filepath.Join(b.root, filepath.FromSlash(path)))
		if err != nil {
			if os.IsNotExist(err) {
				return nil, true, false, 0, nil // deleted from the worktree: the empty side
			}
			return nil, false, false, 0, err
		}
		defer fd.Close() //nolint:errcheck
		st, err := fd.Stat()
		if err != nil {
			return nil, false, false, 0, err
		}
		content, err := io.ReadAll(io.LimitReader(fd, maxBytes))
		if err != nil {
			return nil, false, false, st.Size(), err
		}
		return content, false, st.Size() > int64(len(content)), st.Size(), nil
	case ":0:":
		idx, err := b.repo.ODB().Index()
		if err != nil {
			return nil, false, false, 0, err
		}
		e, err := idx.Entry(path)
		if err != nil {
			if errors.Is(err, idxpkg.ErrEntryNotFound) {
				return nil, true, false, 0, nil
			}
			return nil, false, false, 0, err
		}
		return b.rawBlobAtHash(ctx, e.Hash, maxBytes)
	default:
		entry, err := b.commitAtRev(ctx, rev)
		if err != nil {
			return nil, false, false, 0, err
		}
		return b.rawBlobAtCommitTree(ctx, entry, path, maxBytes)
	}
}

// rawBlobAtCommitTree is blobAtCommitTree without the sniff.
func (b *ZetaBackend) rawBlobAtCommitTree(ctx context.Context, entry *object.Commit, path string, maxBytes int64) ([]byte, bool, bool, int64, error) {
	if entry == nil {
		return nil, true, false, 0, nil
	}
	root, err := b.repo.ODB().Tree(ctx, entry.Tree)
	if err != nil {
		return nil, false, false, 0, err
	}
	e, err := root.FindEntry(ctx, path)
	if err != nil || e.Type() != object.BlobObject {
		return nil, true, false, 0, nil
	}
	return b.rawBlobAtHash(ctx, e.Hash, maxBytes)
}

// rawBlobAtHash reads a stored blob whole, up to the cap: over it the
// object stays unread (the committed no-tail law).
func (b *ZetaBackend) rawBlobAtHash(ctx context.Context, hash plumbing.Hash, maxBytes int64) ([]byte, bool, bool, int64, error) {
	blob, err := b.repo.ODB().Blob(ctx, hash)
	if err != nil {
		return nil, false, false, 0, err
	}
	defer blob.Close() //nolint:errcheck
	fullSize := blob.Size
	if fullSize > maxBytes {
		return nil, false, true, fullSize, nil
	}
	content, err := io.ReadAll(blob.Contents)
	if err != nil {
		return nil, false, false, fullSize, err
	}
	return content, false, false, fullSize, nil
}

// commitAtRev resolves a rev expression into a commit: "HEAD" (nil for
// an unborn repo), "stash@{i}" and "stash@{i}^" through the stash
// reflog (the ^ walks to the entry's first parent), anything else
// through the generic revision resolver as a commit hash.
func (b *ZetaBackend) commitAtRev(ctx context.Context, rev string) (*object.Commit, error) {
	if rev == "HEAD" {
		entry, err := b.zetaHeadCommit(ctx)
		if err != nil {
			return nil, err
		}
		if entry == nil {
			return nil, fmt.Errorf("the repository has no commits yet")
		}
		return entry, nil
	}
	if i := strings.Index(rev, "stash@{"); i >= 0 {
		rest := rev[i+len("stash@{"):]
		j := strings.IndexByte(rest, '}')
		if j < 0 {
			return nil, fmt.Errorf("bad stash revision %q", rev)
		}
		n, err := strconv.Atoi(rest[:j])
		if err != nil {
			return nil, fmt.Errorf("bad stash revision %q", rev)
		}
		hash, err := b.stashHash(n)
		if err != nil {
			return nil, err
		}
		cc, err := b.repo.ODB().ParseRevExhaustive(ctx, hash)
		if err != nil {
			return nil, err
		}
		// The ^ suffix: the stash entry's first parent (the base commit
		// the working set was stashed away from).
		if strings.HasPrefix(rev[i+len("stash@{")+j:], "^") {
			if len(cc.Parents) == 0 {
				return nil, nil // parentless stash: the caller treats nil as the empty tree
			}
			return b.repo.ODB().ParseRevExhaustive(ctx, cc.Parents[0])
		}
		return cc, nil
	}
	hash, err := b.repo.Revision(ctx, rev)
	if err != nil {
		return nil, err
	}
	return b.repo.ODB().ParseRevExhaustive(ctx, hash)
}

// blobAtCommitTree digs path out of one commit's tree: a missing path
// is the honest empty side (E2's semantics), not an error.
func (b *ZetaBackend) blobAtCommitTree(ctx context.Context, entry *object.Commit, path string, maxBytes int64) ([]byte, bool, bool, bool, int64, error) {
	if entry == nil {
		return nil, true, false, false, 0, nil
	}
	root, err := b.repo.ODB().Tree(ctx, entry.Tree)
	if err != nil {
		return nil, false, false, false, 0, err
	}
	e, err := root.FindEntry(ctx, path)
	if err != nil || e.Type() != object.BlobObject {
		return nil, true, false, false, 0, nil // absent from this tree
	}
	return b.blobAtHash(ctx, e.Hash, maxBytes)
}

// blobAtHash reads one stored blob through the ODB, the cap and the
// binary sniff riding ReadBlob's own law.
func (b *ZetaBackend) blobAtHash(ctx context.Context, hash plumbing.Hash, maxBytes int64) ([]byte, bool, bool, bool, int64, error) {
	blob, err := b.repo.ODB().Blob(ctx, hash)
	if err != nil {
		return nil, false, false, false, 0, err
	}
	defer blob.Close() //nolint:errcheck
	fullSize := blob.Size
	if fullSize > maxBytes {
		return nil, false, false, true, fullSize, nil
	}
	content, err := io.ReadAll(blob.Contents)
	if err != nil {
		return nil, false, false, false, fullSize, err
	}
	if PathIsBinary(content) {
		return nil, false, true, false, fullSize, nil
	}
	return content, false, false, false, fullSize, nil
}
