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
	for _, rec := range splitZ(out) {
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
			e.Size = atoll(fields[3])
		}
		entries = append(entries, e)
	}
	sortTreeEntries(entries)
	return entries, nil
}

// ReadBlob reads committed content, capped at maxBytes.
func (b *GitBackend) ReadBlob(ctx context.Context, path string, maxBytes int64) ([]byte, bool, bool, int64, error) {
	kind, err := b.gitOut(ctx, "cat-file", "-t", "HEAD:"+path)
	if err != nil {
		return nil, false, false, 0, fmt.Errorf("%s: not a file in the HEAD tree", path)
	}
	if strings.TrimSpace(kind) != "blob" {
		return nil, false, false, 0, fmt.Errorf("%s: not a file in the HEAD tree", path)
	}
	sizeOut, err := b.gitOut(ctx, "cat-file", "-s", "HEAD:"+path)
	if err != nil {
		return nil, false, false, 0, err
	}
	fullSize := atoll(sizeOut)
	if fullSize > maxBytes {
		return nil, false, true, fullSize, nil
	}
	cmd := command.New(ctx, b.root, b.gitBin, "cat-file", "blob", "HEAD:"+path)
	raw, err := cmd.Output()
	if err != nil {
		return nil, false, false, fullSize, fmt.Errorf("git cat-file: %v", command.FromError(err))
	}
	if int64(len(raw)) > maxBytes {
		// The size probe raced a HEAD move: still no tail.
		return nil, false, true, int64(len(raw)), nil
	}
	if PathIsBinary(raw) {
		// binary marks a non-text blob; content stays nil
		return nil, true, false, fullSize, nil
	}
	return raw, false, false, fullSize, nil
}

// ReadBlobAt reads a path's blob at one revision (E2: the diff faces'
// two-sided feeding). The committed forms all resolve to `cat-file`
// rev:path syntax — the rev expression passes to git verbatim, which
// understands hashes, HEAD, stash@{i} and ^ suffixes natively — while
// "" reads the worktree file itself and ":0:" the index entry.
func (b *GitBackend) ReadBlobAt(ctx context.Context, rev, path string, maxBytes int64) ([]byte, bool, bool, bool, int64, error) {
	if rev == "" {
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
	}
	spec := ":0:" + path
	if rev != ":0:" {
		spec = rev + ":" + path
	}
	// Existence probe first: -e exits 1 for an absent path (the honest
	// empty side), other failures (unborn HEAD, bad rev) are real errors.
	if _, err := b.gitOut(ctx, "cat-file", "-e", spec); err != nil {
		// A path absent at a valid revision is the honest empty side; a
		// revision that does not resolve is a real error. An unborn HEAD
		// answers the empty side, not a banner.
		if rev == ":0:" || (rev == "HEAD" && !b.headExists(ctx)) || b.revExists(ctx, rev) {
			return nil, true, false, false, 0, nil
		}
		return nil, false, false, false, 0, err
	}
	sizeOut, err := b.gitOut(ctx, "cat-file", "-s", spec)
	if err != nil {
		return nil, false, false, false, 0, err
	}
	fullSize := atoll(sizeOut)
	if fullSize > maxBytes {
		return nil, false, false, true, fullSize, nil
	}
	cmd := command.New(ctx, b.root, b.gitBin, "cat-file", "blob", spec)
	raw, err := cmd.Output()
	if err != nil {
		return nil, false, false, false, fullSize, fmt.Errorf("git cat-file: %v", command.FromError(err))
	}
	if int64(len(raw)) > maxBytes {
		// The size probe raced a revision move: still no tail.
		return nil, false, false, true, int64(len(raw)), nil
	}
	if PathIsBinary(raw) {
		return nil, false, true, false, fullSize, nil
	}
	return raw, false, false, false, fullSize, nil
}

// ReadRawAt is the media reader's feed: ReadBlobAt without the text
// sniff. The worktree side returns a head when the file outruns the
// cap (a labeled hex dump); committed sides stay all-or-nothing.
func (b *GitBackend) ReadRawAt(ctx context.Context, rev, path string, maxBytes int64) ([]byte, bool, bool, int64, error) {
	if rev == "" {
		if RepoPathEscapes(path) {
			return nil, false, false, 0, fmt.Errorf("%s: outside the repository", path)
		}
		fd, err := os.Open(filepath.Join(b.root, filepath.FromSlash(path)))
		if err != nil {
			if os.IsNotExist(err) {
				return nil, true, false, 0, nil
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
			return nil, true, false, 0, nil
		}
		return nil, false, false, 0, err
	}
	sizeOut, err := b.gitOut(ctx, "cat-file", "-s", spec)
	if err != nil {
		return nil, false, false, 0, err
	}
	fullSize := atoll(sizeOut)
	if fullSize > maxBytes {
		return nil, false, true, fullSize, nil
	}
	raw, err := command.New(ctx, b.root, b.gitBin, "cat-file", "blob", spec).Output()
	if err != nil {
		return nil, false, false, fullSize, fmt.Errorf("git cat-file: %v", command.FromError(err))
	}
	if int64(len(raw)) > maxBytes {
		// The size probe raced a revision move: still no tail.
		return nil, false, true, int64(len(raw)), nil
	}
	return raw, false, false, fullSize, nil
}
