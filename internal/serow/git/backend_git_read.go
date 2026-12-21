package git

// backend_git_read.go is the git backend's tree and blob reader half.

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/antgroup/hugescm/modules/command"
)

// ---- the Files view's verbs ----

// headExists probes HEAD the way git itself checks it: a ref that does
// not resolve is the unborn state, not an error.
func (b *GitBackend) headExists(ctx context.Context) bool {
	_, err := b.gitOut(ctx, "rev-parse", "--verify", "--quiet", "HEAD")
	return err == nil
}

// revExists reports whether a revision resolves; missing-side reads use
// it to tell "the path is absent at a valid revision" (an empty side)
// from "the revision itself is gone" (a real error).
func (b *GitBackend) revExists(ctx context.Context, rev string) bool {
	_, err := b.gitOut(ctx, "rev-parse", "--verify", "--quiet", rev)
	return err == nil
}

// TreeHead names the commit whose tree the Files view walks.
func (b *GitBackend) TreeHead(ctx context.Context) (string, error) {
	out, err := b.gitOut(ctx, "rev-parse", "--verify", "--quiet", "HEAD")
	if err != nil || out == "" {
		return "", errUnbornHead // the unborn marker, not a CLI quote
	}
	return out, nil
}

// TreeDir lists one directory of the HEAD tree via `git ls-tree -z -l
// --full-tree`: -z keeps git's quoting off (the -z rule every backend
// call here already lives by), -l puts the blob size on the line, and
// the dir argument pinpoints the one lazy listing. git answers an
// unknown dir (or a file applied with a trailing slash) with an EMPTY
// zero-exit run — legal, since git trees never nest an empty subtree —
// an empty non-root listing is an unknown-dir error.
func (b *GitBackend) TreeDir(ctx context.Context, dir string) ([]TreeEntry, error) {
	args := []string{"ls-tree", "-z", "-l", "--full-tree", "HEAD"}
	if dir != "" {
		args = append(args, dir+"/")
	}
	out, err := b.gitOut(ctx, args...)
	if err != nil {
		if !b.headExists(ctx) {
			return nil, nil // unborn HEAD: the empty list, no banner
		}
		return nil, err
	}
	if out == "" && dir != "" {
		return nil, fmt.Errorf("%s: no such directory in the HEAD tree", dir)
	}
	entries := []TreeEntry{}
	for _, rec := range splitNUL(out) {
		head, path, ok := strings.Cut(rec, "\t")
		if !ok || path == "" {
			continue
		}
		fields := strings.Fields(head) // mode type oid [size|-, the -l answer]
		if len(fields) < 3 {
			continue
		}
		isDir := fields[1] == "tree"
		name := path
		if i := strings.LastIndexByte(path, '/'); i >= 0 {
			name = path[i+1:]
		}
		e := TreeEntry{Name: name, Dir: isDir}
		if !isDir && len(fields) >= 4 && fields[3] != "-" {
			e.Size = parseDecimal(fields[3])
		}
		entries = append(entries, e)
	}
	sortTreeEntries(entries)
	return entries, nil
}

// ReadBlob reads committed content, capped at maxBytes.
func (b *GitBackend) ReadBlob(ctx context.Context, path string, maxBytes int64) (Blob, error) {
	kind, err := b.gitOut(ctx, "cat-file", "-t", "HEAD:"+path)
	if err != nil {
		return Blob{}, fmt.Errorf("%s: not a file in the HEAD tree", path)
	}
	if strings.TrimSpace(kind) != "blob" {
		return Blob{}, fmt.Errorf("%s: not a file in the HEAD tree", path)
	}
	sizeOut, err := b.gitOut(ctx, "cat-file", "-s", "HEAD:"+path)
	if err != nil {
		return Blob{}, err
	}
	fullSize := parseDecimal(sizeOut)
	if fullSize > maxBytes {
		return Blob{Truncated: true, Size: fullSize}, nil
	}
	cmd := command.New(ctx, b.root, b.gitBin, "cat-file", "blob", "HEAD:"+path)
	raw, err := cmd.Output()
	if err != nil {
		return Blob{Size: fullSize}, fmt.Errorf("git cat-file: %v", command.FromError(err))
	}
	if int64(len(raw)) > maxBytes {
		// The size probe raced a HEAD move: still no tail.
		return Blob{Truncated: true, Size: int64(len(raw))}, nil
	}
	if PathIsBinary(raw) {
		// binary marks a non-text blob; content stays nil
		return Blob{Binary: true, Size: fullSize}, nil
	}
	return Blob{Content: raw, Size: fullSize}, nil
}

// stageRev reports one of a conflict's index stages.
func stageRev(rev string) bool {
	return rev == ":1:" || rev == ":2:" || rev == ":3:"
}

// ReadBlobAt reads a path's blob at one revision (E2: the diff faces'
// two-sided feeding). The committed forms all resolve to `cat-file`
// rev:path syntax — the rev expression passes to git verbatim, which
// understands hashes, HEAD, stash@{i} and ^ suffixes natively — while
// "" reads the worktree file itself and ":0:" the index entry.
func (b *GitBackend) ReadBlobAt(ctx context.Context, rev, path string, maxBytes int64) (Blob, error) {
	if rev == "" {
		return b.readWorktreeBlob(path, maxBytes)
	}
	spec := blobSpec(rev, path)
	// Existence probe first: -e exits 1 for an absent path (the honest
	// empty side), other failures (unborn HEAD, bad rev) are real errors.
	if _, err := b.gitOut(ctx, "cat-file", "-e", spec); err != nil {
		// A path absent at a valid revision is the honest empty side; a
		// revision that does not resolve is a real error. An unborn HEAD
		// answers the empty side, not a banner.
		if b.blobMissingSide(ctx, rev) {
			return Blob{Missing: true}, nil
		}
		return Blob{}, err
	}
	return b.readCommittedBlob(ctx, spec, maxBytes)
}

// readWorktreeBlob reads the working-tree file at path.
func (b *GitBackend) readWorktreeBlob(path string, maxBytes int64) (Blob, error) {
	if RepoPathEscapes(path) {
		return Blob{}, fmt.Errorf("%s: outside the repository", path)
	}
	fd, err := os.Open(filepath.Join(b.root, filepath.FromSlash(path)))
	if err != nil {
		if os.IsNotExist(err) {
			return Blob{Missing: true}, nil // deleted from the worktree
		}
		return Blob{}, err
	}
	defer fd.Close() //nolint:errcheck
	st, err := fd.Stat()
	if err != nil {
		return Blob{}, err
	}
	if st.Size() > maxBytes {
		return Blob{Truncated: true, Size: st.Size()}, nil
	}
	content, err := io.ReadAll(fd)
	if err != nil {
		return Blob{Size: st.Size()}, err
	}
	if PathIsBinary(content) {
		return Blob{Binary: true, Size: st.Size()}, nil
	}
	return Blob{Content: content, Size: st.Size()}, nil
}

// blobSpec names the cat-file object spec for one revision form.
func blobSpec(rev, path string) string {
	switch rev {
	case ":0:":
		// the index's merged entry
		return ":0:" + path
	case ":1:", ":2:", ":3:":
		// a conflict stage: the rev already ends in its colon
		return rev + path
	default:
		return rev + ":" + path
	}
}

// blobMissingSide reports whether an absent path at rev is the honest
// empty side rather than a bad revision error.
func (b *GitBackend) blobMissingSide(ctx context.Context, rev string) bool {
	return stageRev(rev) || rev == ":0:" || (rev == "HEAD" && !b.headExists(ctx)) || b.revExists(ctx, rev)
}

// readCommittedBlob reads one existing committed blob by spec.
func (b *GitBackend) readCommittedBlob(ctx context.Context, spec string, maxBytes int64) (Blob, error) {
	sizeOut, err := b.gitOut(ctx, "cat-file", "-s", spec)
	if err != nil {
		return Blob{}, err
	}
	fullSize := parseDecimal(sizeOut)
	if fullSize > maxBytes {
		return Blob{Truncated: true, Size: fullSize}, nil
	}
	cmd := command.New(ctx, b.root, b.gitBin, "cat-file", "blob", spec)
	raw, err := cmd.Output()
	if err != nil {
		return Blob{Size: fullSize}, fmt.Errorf("git cat-file: %v", command.FromError(err))
	}
	if int64(len(raw)) > maxBytes {
		// The size probe raced a revision move: still no tail.
		return Blob{Truncated: true, Size: int64(len(raw))}, nil
	}
	if PathIsBinary(raw) {
		return Blob{Binary: true, Size: fullSize}, nil
	}
	return Blob{Content: raw, Size: fullSize}, nil
}

// ReadRawAt is the media reader's feed: ReadBlobAt without the text
// sniff. The worktree side returns a head when the file outruns the
// cap (a labeled hex dump); committed sides stay all-or-nothing.
func (b *GitBackend) ReadRawAt(ctx context.Context, rev, path string, maxBytes int64) (Blob, error) {
	if rev == "" {
		if RepoPathEscapes(path) {
			return Blob{}, fmt.Errorf("%s: outside the repository", path)
		}
		fd, err := os.Open(filepath.Join(b.root, filepath.FromSlash(path)))
		if err != nil {
			if os.IsNotExist(err) {
				return Blob{Missing: true}, nil
			}
			return Blob{}, err
		}
		defer fd.Close() //nolint:errcheck
		st, err := fd.Stat()
		if err != nil {
			return Blob{}, err
		}
		content, err := io.ReadAll(io.LimitReader(fd, maxBytes))
		if err != nil {
			return Blob{Size: st.Size()}, err
		}
		return Blob{Content: content, Truncated: st.Size() > int64(len(content)), Size: st.Size()}, nil
	}
	spec := ":0:" + path
	if rev != ":0:" {
		spec = rev + ":" + path
	}
	if _, err := b.gitOut(ctx, "cat-file", "-e", spec); err != nil {
		// A path absent at a valid revision is the honest empty side; a
		// revision that does not resolve is a real error. An unborn HEAD
		// answers the empty side, not a banner.
		if rev == ":0:" || (rev == "HEAD" && !b.headExists(ctx)) || b.revExists(ctx, rev) {
			return Blob{Missing: true}, nil
		}
		return Blob{}, err
	}
	sizeOut, err := b.gitOut(ctx, "cat-file", "-s", spec)
	if err != nil {
		return Blob{}, err
	}
	fullSize := parseDecimal(sizeOut)
	if fullSize > maxBytes {
		return Blob{Truncated: true, Size: fullSize}, nil
	}
	raw, err := command.New(ctx, b.root, b.gitBin, "cat-file", "blob", spec).Output()
	if err != nil {
		return Blob{Size: fullSize}, fmt.Errorf("git cat-file: %v", command.FromError(err))
	}
	if int64(len(raw)) > maxBytes {
		// The size probe raced a revision move: still no tail.
		return Blob{Truncated: true, Size: int64(len(raw))}, nil
	}
	return Blob{Content: raw, Size: fullSize}, nil
}
