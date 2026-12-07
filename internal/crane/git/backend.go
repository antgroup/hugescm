package git

// backend.go — the VCS abstraction: one interface, two backends. Zeta
// repositories run in process through pkg/zeta; plain git repositories
// go through the git CLI via modules/command, the same wrapping the rest
// of this repo does in modules/git. Open probes .zeta first, then git.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/antgroup/hugescm/internal/tree"
	"github.com/antgroup/hugescm/modules/zeta/object"
)

// TreeEntry is one row of the Files tree.
type TreeEntry = tree.Entry

// MaxReaderBytes caps the reader at 10MB; bigger blobs return no content.
const MaxReaderBytes int64 = 10 << 20

// MaxHexBytes caps the hex reader at 10MB with a labeled cut.
const MaxHexBytes int64 = 10 << 20

// MaxBlameBytes caps the inline blame annotation: a larger file has no
// line the cursor can wait on, and zeta's full-file walk would not pay.
const MaxBlameBytes int64 = 2 << 20

// MissingStamp is the save baseline for a path that did not exist when
// the buffer was loaded. A hash never equals it, so the two cases stay
// distinct in WriteFileChecked.
const MissingStamp = "\x00missing"

// ErrFileChanged reports a save whose disk baseline moved: the file was
// changed by another process after the buffer read it.
var ErrFileChanged = errors.New("file changed on disk")

// Stamp hashes one file's bytes for the save baseline.
func Stamp(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// StampFile hashes a file on disk without reading it whole: a moved
// baseline must be detected even when another process grew the file.
func StampFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close() //nolint:errcheck
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// BlameLine is one line's last touch, as the reader's inline annotation
// shows it. Uncommitted marks a line HEAD does not hold (an addition or
// an edit); the other fields are empty then.
type BlameLine struct {
	Author      string
	Summary     string
	Hash        string
	When        time.Time
	Uncommitted bool
}

// BlobSniffLen is the binary probe's window: a NUL byte in the first
// 8KB marks a non-text blob, the same heuristic git's own tooling runs.
const BlobSniffLen = 8 << 10

// errUnbornHead marks the no-commits state: the Files tree answers it
// as its own empty state (the same shape Commits holds), never a banner.
var errUnbornHead = errors.New("the repository has no commits yet")

// ErrorsIsUnborn reads the unborn marker back.
func ErrorsIsUnborn(err error) bool {
	return errors.Is(err, errUnbornHead)
}

// sortTreeEntries sorts dirs first, then names.
func sortTreeEntries(entries []TreeEntry) {
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.Dir != b.Dir {
			return a.Dir
		}
		return a.Name < b.Name
	})
}

// sparseAt reports whether a path falls OUTSIDE the sparse-checkout's
// kept directories (SparseDirs, the exported source lstree.go:466
// reads): an empty list keeps everything — zeta's own flat matcher
// (modules/merkletrie/noder/sparse.go: NewSparseMatcher + isSparseMatch),
// rebuilt here so pkg/zeta stays the only spoke. Tree paths are always
// forward-slash, so path.Clean (never filepath) — Windows keeps answering
// with the same prefixes. dir says which kind of row the caller marks: a
// directory answers for itself, a file for its parent directory — the
// matcher's Match reads path.Dir of the entry path.
//
// The kept dirs are normalized to Clean(d)+"/": the boundaries walk the
// slash, so a kept "src" does NOT swallow a "src-tauri/" sibling (the
// non-slash check used to), and a kept "docs/deep" keeps its own
// ancestor "docs" and its sibling files (parent "docs" prefix-matches).
func sparseAt(sparseDirs []string, entry string, dir bool) bool {
	if len(sparseDirs) == 0 {
		return false
	}
	basis := entry
	if !dir {
		basis = path.Dir(entry)
	}
	if basis == "." {
		return false // the matcher's dot parent: a root file is never sparse
	}
	p := basis + "/"
	for _, d := range sparseDirs {
		d = path.Clean(d)
		if d == "." {
			continue
		}
		d += "/"
		if strings.HasPrefix(p, d) || strings.HasPrefix(d, p) {
			return false
		}
	}
	return true
}

// PathIsBinary runs the 8KB NUL sniff over content.
func PathIsBinary(content []byte) bool {
	n := min(len(content), BlobSniffLen)
	return bytes.IndexByte(content[:n], 0) >= 0
}

// RepoBackend is what the desktop views need from a repository. Every
// method that touches the repository takes the caller's ctx first:
// closing a tab cancels it, and each call runs under the caller's own
// deadline (repoReadTimeout / repoWriteTimeout / repoNetTimeout).
type RepoBackend interface {
	Kind() string // "zeta" or "git"
	Root() string
	// Status splits the worktree's changes into staged and unstaged rows.
	Status(ctx context.Context) (staged, unstaged []FileEntry, err error)
	// ReadBlobAt reads a path's content at a revision, capped at maxBytes
	// (E2's two-sided feeding: every diff view gets the pair of texts
	// instead of parsing a patch). The rev forms:
	//
	//	""       — the worktree file
	//	"HEAD"   — HEAD's tree
	//	":0:"    — the index
	//	"stash@{i}" / "stash@{i}^" — the stash entry / its parent
	//	otherwise — a commit hash, its tree
	//
	// missing marks a path absent from that rev (an untracked file on
	// the index side, a staged deletion on HEAD's): the SIDE is empty,
	// not an error. Over the cap, truncated=true and content is nil —
	// never a tail (the ReadBlob law). binary marks a non-text side
	// (content nil); fullSize is the blob's real size, truncated or not.
	// Backend failures surface as the error alone.
	ReadBlobAt(ctx context.Context, rev, path string, maxBytes int64) (content []byte, missing, binary, truncated bool, fullSize int64, err error)

	// ReadRawAt reads a path's bytes at a revision with no text sniff.
	ReadRawAt(ctx context.Context, rev, path string, maxBytes int64) (content []byte, missing, truncated bool, fullSize int64, err error)
	// StageLines stages selected worktree lines into the index.
	StageLines(ctx context.Context, path string, newSide bool, start, end int) error
	// Commits walks HEAD's history, newest first, in date order. One
	// page at a time: Skip pages through the rows matching Text, and an
	// empty Text walks the unfiltered history.
	Commits(ctx context.Context, q CommitQuery) ([]CommitRow, error)
	// FileCommits walks HEAD for commits touching path, newest first.
	FileCommits(ctx context.Context, path string, limit int) ([]CommitRow, error)
	// BlameLine names the last commit touching one line of a worktree
	// file. text is the buffer's content as the face shows it, so an
	// unsaved edit still maps to its line (a changed line answers
	// Uncommitted); line is zero-based. A nil text blames the file on
	// disk. The zero BlameLine with a nil error means no annotation
	// (the line does not exist, or the file is unreadable here).
	BlameLine(ctx context.Context, path string, line int, text []byte) (BlameLine, error)
	// CommitFiles lists a commit's changeset (the detail card's stat
	// rows): one row per file with its status letter and line counts,
	// FIRST-PARENT relative — a merge's changeset is what it brought in
	// beyond its first parent (GitHub's merge view), a root's is
	// everything it added. firstParent = "" marks a root commit.
	CommitFiles(ctx context.Context, hash, firstParent string) ([]CommitFile, error)

	// RefDecorations maps hash → refs (the log's decorations: local
	// branches and tags; remotes do not decorate here — they are not
	// checkout targets in v1). Each ref names its kind so the chips can
	// tell a branch from a tag. The walk's rows chip them in the same
	// order the ref list is sorted in.
	RefDecorations(ctx context.Context) (map[string][]Ref, error)
	// Stashes lists the stash ref's entries; Index i names stash@{i}.
	Stashes(ctx context.Context) ([]StashRow, error)
	// StashDiff renders stash@{i}'s patch against its parent.
	StashDiff(ctx context.Context, i int) (string, error)
	// StashApply applies (and pops when pop) stash@{i}.
	StashApply(ctx context.Context, i int, pop bool) error
	// Branch names the repository's current branch; an unborn HEAD
	// still knows its branch name. err reports a failed read, never the
	// unborn or detached state (those are names, not errors).
	Branch(ctx context.Context) (string, error)

	// BranchList names the local branches (refs/heads, HEAD aside):
	// the picker's rows; the caller orders HEAD's branch first.
	BranchList(ctx context.Context) ([]string, error)

	// BranchTips names the local branches WITH their tips' committer
	// times — the picker's recent-first ordering (W5 Z2). An unborn or
	// detached HEAD names no branch and never becomes a row.
	BranchTips(ctx context.Context) ([]BranchTip, error)

	// UpstreamStatus reports the current branch's upstream tracking:
	// the short upstream name ("origin/main") and the commits ahead of
	// / behind it. ok=false with a nil error when the branch has no
	// upstream — the status bar and the picker stay silent rather than
	// invent a zero. A real read failure returns err with ok=false.
	UpstreamStatus(ctx context.Context) (upstream string, ahead, behind int, ok bool, err error)

	// CheckoutBranch switches the worktree to a local branch. The
	// dirty-tree gate belongs above the verb (the picker's confirm):
	// the backend refuses nothing and hides nothing.
	CheckoutBranch(ctx context.Context, name string) error

	// CreateBranch makes a local branch at HEAD and switches the
	// worktree to it — the picker's "type to create" verb. The branch
	// starts where the worktree already stands, so a dirty set carries
	// over untouched (no stash gate); a bad or duplicate name is the
	// backend's error, word for word.
	CreateBranch(ctx context.Context, name string) error
	// CommitAll stages tracked changes and commits them.
	CommitAll(ctx context.Context, msg string) error
	// CommitStaged commits the index as it stands: the included set the
	// user checked, nothing from the worktree beside it.
	CommitStaged(ctx context.Context, msg string) error
	// Stage adds one path's worktree changes to the index.
	Stage(ctx context.Context, path string) error
	// Unstage drops one path from the index, relative to HEAD. orig names
	// a rename's source path when the backend paired one; both sides then
	// leave the index together.
	Unstage(ctx context.Context, path, orig string) error
	// Discard reverts one path. staged=false restores the worktree from
	// HEAD and leaves the index alone; staged=true returns both the index
	// and the worktree to HEAD, so a path staged only in the index loses
	// its change too. A staged addition (a path HEAD never knew) leaves
	// the worktree as well — discard, not unstage, is allowed to delete.
	// orig names a rename's source path when the backend paired one; both
	// sides then return to HEAD.
	Discard(ctx context.Context, path, orig string, staged bool) error
	// AmendLast rewords the tip commit's message, keeping its content,
	// parents and (where the plumbing honors it) author.
	AmendLast(ctx context.Context, msg string) error
	// UndoLast soft-resets the tip: the commit leaves the history and
	// its changes return to the working set, the staged part still
	// staged. A root commit (no parent) is an error.
	UndoLast(ctx context.Context) error
	// StashCreate tucks the whole working set away -- untracked files
	// included (git -u; zeta StashPushOptions.U), or the header's
	// "Stash all changes" would promise more than it does. A clean
	// tree is an error. A stash message is a git-side courtesy: zeta's
	// stash names itself ("WIP on ..."), the capability matrix notes
	// the gap.
	StashCreate(ctx context.Context, msg string) error
	// StashDrop deletes stash@{i}.
	StashDrop(ctx context.Context, i int) error

	// the Files view's verbs
	//
	// TreeHead names the commit the tree shows.
	TreeHead(ctx context.Context) (hash string, err error)
	// TreeDir lists one directory of the HEAD tree; "" is the root.
	TreeDir(ctx context.Context, dir string) ([]TreeEntry, error)
	// ReadBlob reads a committed path, capped at maxBytes.
	ReadBlob(ctx context.Context, path string, maxBytes int64) (content []byte, binary, truncated bool, fullSize int64, err error)

	// WriteFile writes a worktree file in place.
	WriteFile(ctx context.Context, path string, content []byte) error
	// WriteFileChecked writes only while the file still carries expected:
	// a Stamp of its bytes, or MissingStamp for a path that did not
	// exist. expected "" opts out (the legacy unchecked verb). A moved
	// baseline returns ErrFileChanged and leaves the file untouched.
	WriteFileChecked(ctx context.Context, path string, content []byte, expected string) error

	// Doctor runs the repository health checks.
	Doctor(ctx context.Context) (DoctorReport, error)

	// the doctor's action verbs
	DoctorGC(ctx context.Context) error
	DoctorIgnore(ctx context.Context, dirs []string) error
	DoctorFetch(ctx context.Context) error
	DoctorAbort(ctx context.Context) error
	CanDoctorAbort() bool

	// the availability bits, truthful per backend kind
	CanAmend() bool
	CanUndo() bool
	CanStashCreate() bool
	CanStashDrop() bool
	Close() error
}

// OpenBackend probes dir for the nearest VCS worktree.
// Nested roots resolve to the deepest one; zeta wins at equal depth.
func OpenBackend(dir string) (RepoBackend, error) {
	zb, zerr := OpenZetaBackend(dir)
	gb, gerr := OpenGitBackend(dir)
	switch {
	case zerr != nil && gerr != nil:
		return nil, fmt.Errorf("%s: no zeta or git repository", dir)
	case gerr != nil:
		return zb, nil
	case zerr != nil:
		return gb, nil
	}
	// Both matched: the deeper root is the nearer one; the tie (same
	// directory) keeps zeta — written down here so the order stays a
	// decision, not an accident.
	if vcsDepth(gb.Root()) > vcsDepth(zb.Root()) {
		_ = zb.Close()
		return gb, nil
	}
	_ = gb.Close()
	return zb, nil
}

// vcsDepth counts a root's path segments: the more segments, the closer
// the root sits to the directory that opened it.
func vcsDepth(root string) int {
	return len(strings.Split(filepath.Clean(root), string(os.PathSeparator)))
}

// commitRowOf projects a parsed commit onto a row.
func commitRowOf(cm *object.Commit) CommitRow {
	msg := strings.TrimRight(cm.Message, "\n")
	subj, body := msg, ""
	if before, after, ok := strings.Cut(msg, "\n"); ok {
		subj, body = before, strings.TrimSpace(after)
	}
	parents := make([]string, 0, len(cm.Parents))
	for _, p := range cm.Parents {
		parents = append(parents, p.String())
	}
	return CommitRow{
		Hash:    cm.Hash.String(),
		Parents: parents,
		Author:  cm.Author.Name,
		When:    cm.Author.When,
		Message: subj,
		Body:    body,
	}
}

// RepoPathEscapes reports whether a repo-relative path climbs out of
// the repository (an absolute path or a leading ..).
func RepoPathEscapes(path string) bool {
	clean := filepath.Clean(filepath.FromSlash(path))
	return filepath.IsAbs(clean) || clean == ".." ||
		strings.HasPrefix(clean, ".."+string(filepath.Separator))
}

// withinRoot reports whether full stays under root.
func withinRoot(root, full string) bool {
	rel, err := filepath.Rel(root, full)
	if err != nil {
		return false
	}
	return rel != ".." && !filepath.IsAbs(rel) &&
		!strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// writeFileRooted resolves path under root, refuses escapes, and writes
// atomically: a temp file in the target's directory is renamed over the
// target, so a crash or a full disk never leaves a truncated file. A
// symlink keeps its meaning — the resolved target is written, not
// replaced by a regular file.
func writeFileRooted(root, path string, content []byte) error {
	return writeFileRootedChecked(root, path, content, "")
}

// writeFileRootedChecked is writeFileRooted with a disk baseline: when
// expected is set, the target must still carry it (or still be absent
// for MissingStamp). The check runs before the temp file exists, so a
// moved baseline leaves the target untouched.
func writeFileRootedChecked(root, path string, content []byte, expected string) error {
	clean := filepath.Clean(filepath.FromSlash(path))
	if RepoPathEscapes(path) {
		return fmt.Errorf("%s: outside the repository", path)
	}
	full := filepath.Join(root, clean)
	if info, err := os.Lstat(full); err == nil && info.Mode()&os.ModeSymlink != 0 {
		resolved, rerr := filepath.EvalSymlinks(full)
		if rerr != nil {
			return rerr
		}
		// A symlink is written through, never replaced — but only when
		// its target stays inside the repository.
		if !withinRoot(root, resolved) {
			return fmt.Errorf("%s: resolves outside the repository", path)
		}
		full = resolved
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(full); err == nil {
		mode = info.Mode().Perm()
	}
	dir, name := filepath.Split(full)
	tmp, err := os.CreateTemp(dir, "."+name+".crane-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	// Any failure below leaves the target untouched; only the temp goes.
	fail := func(err error) error {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if _, err := tmp.Write(content); err != nil {
		return fail(err)
	}
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	// The baseline is checked at the last moment, after the temp write:
	// the window another process can slip into stays as small as the
	// rename itself.
	if expected != "" {
		current, err := StampFile(full)
		switch {
		case err == nil:
			if expected == MissingStamp || current != expected {
				return fail(ErrFileChanged)
			}
		case os.IsNotExist(err):
			if expected != MissingStamp {
				return fail(ErrFileChanged)
			}
		default:
			return fail(err)
		}
	}
	if err := os.Rename(tmpName, full); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}
