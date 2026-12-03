package git

// backend.go — the VCS abstraction: one interface, two backends. Zeta
// repositories run in process through pkg/zeta; plain git repositories
// go through the git CLI via modules/command, the same wrapping the rest
// of this repo does in modules/git. Open probes .zeta first, then git.

import (
	"bufio"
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
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/antgroup/hugescm/internal/diff"
	"github.com/antgroup/hugescm/internal/tree"
	"github.com/antgroup/hugescm/modules/command"
	"github.com/antgroup/hugescm/modules/diferenco"
	"github.com/antgroup/hugescm/modules/git"
	"github.com/antgroup/hugescm/modules/plumbing"
	idxpkg "github.com/antgroup/hugescm/modules/plumbing/format/index"
	"github.com/antgroup/hugescm/modules/zeta/object"
	"github.com/antgroup/hugescm/modules/zeta/reflog"
	"github.com/antgroup/hugescm/pkg/zeta"
	"github.com/antgroup/hugescm/pkg/zeta/odb"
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

// stampFile hashes a file on disk without reading it whole: a moved
// baseline must be detected even when another process grew the file.
func stampFile(path string) (string, error) {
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

	// RefDecorations maps hash → short ref names (the log's
	// decorations: branches and tags; remotes do not decorate here —
	// they are not checkout targets in v1). The walk's rows chip them
	// in the same order the ref list is sorted in.
	RefDecorations(ctx context.Context) (map[string][]string, error)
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

// ---- zeta ----

// Repo exposes the zeta repository the doctor and tests inspect.
func (b *ZetaBackend) Repo() *zeta.Repository { return b.repo }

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

func (b *ZetaBackend) Status(ctx context.Context) ([]FileEntry, []FileEntry, error) {
	st, err := b.wt.Status(ctx, false)
	if err != nil {
		return nil, nil, err
	}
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

// zetaEmptyTree stands in for a root commit's parent (zeta numbers the
// same universal root tree as git does).
func (b *ZetaBackend) CommitFiles(ctx context.Context, hash, firstParent string) ([]CommitFile, error) {
	if hash == "" {
		return nil, nil
	}
	from := firstParent
	if from == "" {
		from = plumbing.EmptyTree.String()
	}
	// Two text passes, matching the git side's pairing: numstat for
	// the counts (`adds dels name`, space-padded columns), name-status
	// for the letters (`L    name`; zeta scores a rename's row under
	// the OLD name there, so the join keys off numstat's new name).
	tally, err := b.zetaNumstat(ctx, hash, from)
	if err != nil {
		return nil, err
	}
	letters, err := b.zetaNameStatus(ctx, hash, from)
	if err != nil {
		return nil, err
	}
	files := make([]CommitFile, 0, len(tally))
	for _, n := range tally {
		f := CommitFile{Path: n.name, Adds: n.adds, Dels: n.dels}
		if m, ok := letters[n.name]; ok {
			f.Mark = m
		}
		files = append(files, f)
	}
	return files, nil
}

// numLine is one numstat row's tally.
type numLine struct {
	name       string
	adds, dels int
}

func (b *ZetaBackend) zetaNumstat(ctx context.Context, hash, from string) ([]numLine, error) {
	var buf bytes.Buffer
	opts := &zeta.DiffOptions{
		From:    from,
		To:      hash,
		Numstat: true,
		// NewLine: the option's zero value prints a NUL, gluing every
		// row into one line — set it for the text passes.
		NewLine: '\n',
		NewOutput: func(ctx context.Context) (zeta.Printer, error) {
			return zeta.WrapPrinter{WriteCloser: nopCloser{w: &buf}}, nil
		},
	}
	if err := b.wt.DiffContext(ctx, opts); err != nil {
		return nil, err
	}
	var rows []numLine
	for line := range strings.SplitSeq(strings.TrimSuffix(buf.String(), "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// zeta's numstat is three text columns (`adds dels name`) with
		// the number columns SPACE-padded wide; Fields shrugs the
		// padding, and the name re-glues single-spaced (a space in a
		// filename survives as N single parts).
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		rows = append(rows, numLine{name: strings.Join(fields[2:], " "),
			adds: numCount(fields[0]), dels: numCount(fields[1])})
	}
	return rows, nil
}

func (b *ZetaBackend) zetaNameStatus(ctx context.Context, hash, from string) (map[string]string, error) {
	var buf bytes.Buffer
	opts := &zeta.DiffOptions{
		From:       from,
		To:         hash,
		NameStatus: true,
		NewLine:    '\n',
		NewOutput: func(ctx context.Context) (zeta.Printer, error) {
			return zeta.WrapPrinter{WriteCloser: nopCloser{w: &buf}}, nil
		},
	}
	if err := b.wt.DiffContext(ctx, opts); err != nil {
		return nil, err
	}
	letters := map[string]string{}
	for line := range strings.SplitSeq(strings.TrimSuffix(buf.String(), "\n"), "\n") {
		line = strings.TrimSpace(line)
		if len(line) < 2 {
			continue
		}
		mark, name := line[:1], strings.TrimSpace(line[1:])
		if name != "" && mark[0] >= 'A' && mark[0] <= 'Z' {
			letters[name] = mark
		}
	}
	return letters, nil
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
func (b *ZetaBackend) UpstreamStatus(ctx context.Context) (string, int, int, bool, error) {
	branch, err := b.Branch(ctx)
	if err != nil {
		return "", 0, 0, false, err
	}
	if branch == "" || branch == "unborn HEAD" || strings.HasPrefix(branch, "detached ") {
		return "", 0, 0, false, nil
	}
	current, err := b.repo.Current()
	if err != nil {
		return "", 0, 0, false, fmt.Errorf("resolve HEAD: %w", err)
	}
	if current == nil || current.Hash().IsZero() {
		return "", 0, 0, false, nil
	}
	ref := b.trackingRef(branch)
	if ref == nil || ref.Type() != plumbing.HashReference || ref.Hash().IsZero() {
		return "", 0, 0, false, nil // no upstream: silent
	}
	upstream := strings.TrimPrefix(string(ref.Name()), "refs/remotes/")
	head := current.Hash()
	tail := ref.Hash()
	if head == tail {
		return upstream, 0, 0, true, nil
	}
	headCommit, err := b.repo.ODB().Commit(ctx, head)
	if err != nil {
		return "", 0, 0, false, fmt.Errorf("read HEAD commit: %w", err)
	}
	tailCommit, err := b.repo.ODB().Commit(ctx, tail)
	if err != nil {
		return "", 0, 0, false, fmt.Errorf("read upstream commit: %w", err)
	}
	// The drift is counted from the merge base, not from the other
	// tip: a diverged pair shares ancestors that belong to neither
	// side's own stretch (walking from the remote tip while ignoring
	// only HEAD's tip would count the shared base as "behind").
	bases, err := headCommit.MergeBase(ctx, tailCommit)
	if err != nil {
		return "", 0, 0, false, fmt.Errorf("merge base: %w", err)
	}
	if len(bases) == 0 {
		return "", 0, 0, false, nil // unrelated histories: no honest count
	}
	base := bases[0].Hash
	ahead, err := zetaWalkCount(ctx, headCommit, base)
	if err != nil {
		return "", 0, 0, false, err
	}
	behind, err := zetaWalkCount(ctx, tailCommit, base)
	if err != nil {
		return "", 0, 0, false, err
	}
	return upstream, ahead, behind, true, nil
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

func (b *ZetaBackend) RefDecorations(ctx context.Context) (map[string][]string, error) {
	ex, err := b.repo.ReferencesEx(ctx)
	if err != nil {
		return nil, err
	}
	refs := map[string][]string{}
	for h, list := range ex.M {
		for _, r := range list {
			name := string(r.ShortName)
			// The DB's short form keeps the refs/heads|tags prefix on
			// some sources — the chip wants the bare word.
			for _, prefix := range []string{"refs/heads/", "refs/tags/"} {
				if rest, ok := strings.CutPrefix(name, prefix); ok {
					name = rest
				}
			}
			trimmed := strings.TrimPrefix(string(r.Name), "refs/")
			if trimmed == "HEAD" || name == "" || name == "HEAD" ||
				strings.HasPrefix(trimmed, "remote/") || trimmed == string(zeta.StashName) {
				continue
			}
			refs[h.String()] = append(refs[h.String()], name)
		}
	}
	return refs, nil
}

func (b *ZetaBackend) Commits(ctx context.Context, q CommitQuery) ([]CommitRow, error) {
	if q.Limit <= 0 {
		return nil, nil
	}
	hash, err := b.repo.Revision(ctx, "HEAD")
	if err != nil {
		// An unborn HEAD (freshly Init'd repo) has no history yet: the
		// branch reference does not resolve, so the graph is empty
		// rather than an error banner.
		if cur, cerr := b.repo.Current(); cerr != nil || cur == nil || cur.Hash().IsZero() {
			return nil, nil
		}
		return nil, err
	}
	head, err := b.repo.ODB().ParseRevExhaustive(ctx, hash)
	if err != nil {
		return nil, err
	}
	// Topological order, not raw ctime: a timestamp-skewed history must
	// still answer HEAD first (the LAST COMMIT strip and Amend's prefill
	// read c[0] as the tip).
	iter := object.NewCommitIterTopoOrder(head, nil, nil)
	defer iter.Close()
	needle := strings.ToLower(strings.TrimSpace(q.Text))
	skip := max(q.Skip, 0)
	rows := make([]CommitRow, 0, q.Limit)
	for {
		cm, err := iter.Next(ctx)
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return rows, err
		}
		row := commitRowOf(cm)
		if !matchesCommit(row, needle) {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		rows = append(rows, row)
		if len(rows) >= q.Limit {
			break
		}
	}
	return rows, nil
}

// FileCommits walks HEAD for commits touching path.
func (b *ZetaBackend) FileCommits(ctx context.Context, path string, limit int) ([]CommitRow, error) {
	if limit <= 0 || path == "" {
		return nil, nil
	}
	path = strings.TrimSuffix(path, "/") // fold a trailing slash
	entry, err := b.zetaHeadCommit(ctx)
	if err != nil {
		return nil, err
	}
	if entry == nil {
		return nil, nil // unborn: the shape Commits holds
	}
	src := object.NewCommitIterCTime(entry, nil, nil)
	defer src.Close() //nolint:errcheck
	iter := object.NewCommitPathIterFromIter(func(p string) bool { return p == path }, src, false)
	defer iter.Close() //nolint:errcheck
	var rows []CommitRow
	for range limit {
		cm, err := iter.Next(ctx)
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return rows, err
		}
		rows = append(rows, commitRowOf(cm))
	}
	return rows, nil
}

// BlameLine names the last commit touching one line. zeta's blame walks
// history for the whole file, so the walk is cached per (HEAD, path) and
// the face's unsaved buffer is mapped onto it: an unchanged line keeps
// its commit, an edited or added line answers Uncommitted.
func (b *ZetaBackend) BlameLine(ctx context.Context, path string, line int, text []byte) (BlameLine, error) {
	if path == "" || line < 0 {
		return BlameLine{}, nil
	}
	entry, err := b.zetaHeadCommit(ctx)
	if err != nil {
		return BlameLine{}, err
	}
	if entry == nil {
		return BlameLine{Uncommitted: true}, nil // unborn: every line is local
	}
	newLines := blameTextLines(text)
	if text == nil {
		// The disk file stands in for a face that handed no buffer.
		if content, rerr := os.ReadFile(filepath.Join(b.root, filepath.FromSlash(path))); rerr == nil {
			newLines = blameTextLines(content)
		}
	}
	if _, ferr := entry.File(ctx, path); ferr != nil {
		// The path is not in HEAD (a new or untracked file). A worktree
		// file still answers Uncommitted; a missing path has nothing.
		if _, statErr := os.Stat(filepath.Join(b.root, filepath.FromSlash(path))); statErr == nil {
			return BlameLine{Uncommitted: true}, nil
		}
		return BlameLine{}, nil
	}
	res, err := b.blameHead(ctx, entry, path)
	if err != nil {
		return BlameLine{}, err
	}
	oldLines := make([]string, len(res.Lines))
	for i, l := range res.Lines {
		if l != nil {
			oldLines[i] = l.Text
		}
	}
	if text == nil && newLines == nil {
		newLines = oldLines // unreadable disk file: blame HEAD as it stands
	}
	if line >= len(newLines) {
		return BlameLine{}, nil // past the last line: the phantom final row
	}
	mapped := line
	if !slices.Equal(oldLines, newLines) {
		changes, err := diferenco.DiffSlices(ctx, oldLines, newLines, diferenco.Histogram)
		if err != nil {
			return BlameLine{}, err
		}
		align := diff.AlignNewToOld(oldLines, newLines, changes)
		if line >= len(align) || align[line] < 0 {
			return BlameLine{Uncommitted: true}, nil
		}
		mapped = align[line]
	}
	if mapped < 0 || mapped >= len(res.Lines) || res.Lines[mapped] == nil {
		return BlameLine{Uncommitted: true}, nil
	}
	if oldLines[mapped] != newLines[line] {
		// The aligner anchors a modified line on its old neighbour; blame
		// only follows a line whose text actually survived.
		return BlameLine{Uncommitted: true}, nil
	}
	l := res.Lines[mapped]
	return BlameLine{
		Author:  l.AuthorName,
		Summary: b.blameSummary(ctx, l.Hash),
		Hash:    l.Hash.String(),
		When:    l.Date,
	}, nil
}

// blameHead caches one file's full blame at one HEAD.
func (b *ZetaBackend) blameHead(ctx context.Context, entry *object.Commit, path string) (*zeta.BlameResult, error) {
	key := entry.Hash.String() + "\x00" + path
	b.blameMu.Lock()
	res, ok := b.blameCache[key]
	b.blameMu.Unlock()
	if ok {
		return res, nil
	}
	res, err := zeta.Blame(ctx, entry, path)
	if err != nil {
		return nil, err
	}
	b.blameMu.Lock()
	if b.blameCache == nil || len(b.blameCache) >= 8 {
		b.blameCache = map[string]*zeta.BlameResult{}
	}
	b.blameCache[key] = res
	b.blameMu.Unlock()
	return res, nil
}

// blameSummary names the blamed commit's subject, cached by hash: the
// annotation needs one line, not a second history walk.
func (b *ZetaBackend) blameSummary(ctx context.Context, hash plumbing.Hash) string {
	b.blameMu.Lock()
	subj, ok := b.blameSummaries[hash]
	b.blameMu.Unlock()
	if ok {
		return subj
	}
	cm, err := b.repo.ODB().ParseRevExhaustive(ctx, hash)
	if err != nil {
		return ""
	}
	subj, _ = splitSubject(cm.Message)
	b.blameMu.Lock()
	if b.blameSummaries == nil || len(b.blameSummaries) >= 512 {
		b.blameSummaries = map[plumbing.Hash]string{}
	}
	b.blameSummaries[hash] = subj
	b.blameMu.Unlock()
	return subj
}

// blameTextLines splits a buffer the way blame counts lines: a final
// newline ends the last line instead of opening an empty one.
func blameTextLines(text []byte) []string {
	s := strings.TrimSuffix(string(text), "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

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

func (b *ZetaBackend) Stashes(ctx context.Context) ([]StashRow, error) {
	rl, err := reflog.NewDB(b.repo.ZetaDir()).Read(zeta.StashName)
	if err != nil {
		return nil, err
	}
	return stashRowsFromReflog(rl), nil
}

// stashHash resolves stash@{i} through the stash ref's reflog.
func (b *ZetaBackend) stashHash(i int) (plumbing.Hash, error) {
	rl, err := reflog.NewDB(b.repo.ZetaDir()).Read(zeta.StashName)
	if err != nil {
		return plumbing.Hash{}, err
	}
	if i < 0 || i >= len(rl.Entries) {
		return plumbing.Hash{}, fmt.Errorf("stash@{%d} does not exist", i)
	}
	return rl.Entries[i].N, nil
}

func (b *ZetaBackend) StashDiff(ctx context.Context, i int) (string, error) {
	hash, err := b.stashHash(i)
	if err != nil {
		return "", err
	}
	entry, err := b.repo.ODB().ParseRevExhaustive(ctx, hash)
	if err != nil {
		return "", fmt.Errorf("stash@{%d}: %w", i, err)
	}
	if len(entry.Parents) == 0 {
		return "", fmt.Errorf("stash@{%d} has no parent commit", i)
	}
	var buf bytes.Buffer
	opts := &zeta.DiffOptions{
		From:         entry.Parents[0].String(),
		To:           hash.String(),
		ContextLines: 3,
		NewOutput: func(ctx context.Context) (zeta.Printer, error) {
			return zeta.WrapPrinter{WriteCloser: nopCloser{w: &buf}}, nil
		},
	}
	err = b.wt.DiffContext(ctx, opts)
	return buf.String(), err
}

func (b *ZetaBackend) StashApply(ctx context.Context, i int, pop bool) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	rev := fmt.Sprintf("stash@{%d}", i)
	if pop {
		return b.wt.StashPop(ctx, rev)
	}
	return b.wt.StashApply(ctx, rev)
}

func (b *ZetaBackend) CommitAll(ctx context.Context, msg string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_, err := b.wt.Commit(ctx, &zeta.CommitOptions{All: true, Message: []string{msg}})
	return err
}

// CommitStaged commits the checked index set.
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

func (b *ZetaBackend) CommitStaged(ctx context.Context, msg string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_, err := b.wt.Commit(ctx, &zeta.CommitOptions{All: false, Message: []string{msg}})
	return err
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
		return fmt.Errorf("nothing to amend: no commit on HEAD")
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
		return fmt.Errorf("nothing to undo: no commit on HEAD")
	}
	entry, err := b.repo.ODB().ParseRevExhaustive(ctx, cur.Hash())
	if err != nil {
		return fmt.Errorf("resolve HEAD: %w", err)
	}
	if len(entry.Parents) == 0 {
		return fmt.Errorf("the tip has no parent: the first commit stays")
	}
	return b.wt.Reset(ctx, &zeta.ResetOptions{Mode: zeta.SoftReset, Commit: entry.Parents[0]})
}

// StashCreate stashes the working set; a clean tree is refused.
func (b *ZetaBackend) StashCreate(ctx context.Context, msg string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	st, err := b.wt.Status(ctx, false)
	if err != nil {
		return err
	}
	if st.IsClean() {
		return fmt.Errorf("nothing to stash: the working tree is clean")
	}
	_ = msg // zeta's stash names itself; the message is a git-side courtesy
	return b.wt.StashPush(ctx, &zeta.StashPushOptions{U: true})
}

func (b *ZetaBackend) StashDrop(ctx context.Context, i int) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	return b.wt.StashDrop(ctx, fmt.Sprintf("stash@{%d}", i))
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

func (b *ZetaBackend) CanAmend() bool       { return true }
func (b *ZetaBackend) CanUndo() bool        { return true }
func (b *ZetaBackend) CanStashCreate() bool { return true }
func (b *ZetaBackend) CanStashDrop() bool   { return true }

func (b *ZetaBackend) Close() error {
	err := b.repo.Close()
	b.cancel()
	return err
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

// ---- git (CLI through modules/command, the modules/git convention) ----

// GitBackend.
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
}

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

func (b *GitBackend) Commits(ctx context.Context, q CommitQuery) ([]CommitRow, error) {
	if q.Limit <= 0 {
		return nil, nil
	}
	if q.Text == "" {
		out, err := b.gitOut(ctx, "log", "--date-order", "--parents",
			fmt.Sprintf("--skip=%d", max(q.Skip, 0)),
			fmt.Sprintf("--max-count=%d", q.Limit),
			"--pretty=format:%H%x1f%P%x1f%an%x1f%at%x1f%s%x1f%b%x1e")
		if err != nil {
			// An unborn HEAD has no history: probe the ref rather than
			// read git's stderr wording, and show the empty graph.
			if !b.headExists(ctx) {
				return nil, nil
			}
			return nil, err
		}
		return parseGitLog(out), nil
	}
	return b.searchCommits(ctx, q)
}

// searchCommits streams HEAD's log and filters message, author and hash
// prefix in Go, so the page keeps the unfiltered walk's exact order and
// Skip counts matches. It stops reading once the page fills; closing the
// pipe ends git. A hash prefix is just another match, which keeps typing
// a short hash from needing a second backend probe.
func (b *GitBackend) searchCommits(ctx context.Context, q CommitQuery) ([]CommitRow, error) {
	cmd := command.New(ctx, b.root, b.gitBin, "log", "--date-order", "--parents",
		"--pretty=format:%H%x1f%P%x1f%an%x1f%at%x1f%s%x1f%b%x1e")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("git log: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("git log: %v", command.FromError(err))
	}
	waited := false
	defer func() {
		_ = out.Close()
		if !waited {
			_ = cmd.Wait() // a full page closes the pipe; git's SIGPIPE is not an error here
		}
	}()
	needle := strings.ToLower(strings.TrimSpace(q.Text))
	skip := max(q.Skip, 0)
	rows := make([]CommitRow, 0, q.Limit)
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	sc.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		if i := bytes.IndexByte(data, gitRecordSep[0]); i >= 0 {
			return i + 1, data[:i], nil
		}
		if atEOF && len(data) > 0 {
			return len(data), data, nil
		}
		return 0, nil, nil
	})
	for sc.Scan() {
		row, ok := parseGitLogRecord(sc.Text())
		if !ok || !matchesCommit(row, needle) {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		rows = append(rows, row)
		if len(rows) >= q.Limit {
			return rows, nil
		}
	}
	if err := sc.Err(); err != nil {
		if !b.headExists(ctx) {
			return nil, nil
		}
		return nil, fmt.Errorf("git log: %w", err)
	}
	_ = out.Close()
	waitErr := cmd.Wait()
	waited = true
	if waitErr != nil {
		// An unborn HEAD has no history; anything else is a real failure.
		if !b.headExists(ctx) {
			return nil, nil
		}
		return nil, fmt.Errorf("git log: %v", command.FromError(waitErr))
	}
	return rows, nil
}

// FileCommits walks HEAD for commits touching path.
func (b *GitBackend) FileCommits(ctx context.Context, path string, limit int) ([]CommitRow, error) {
	if limit <= 0 || path == "" {
		return nil, nil
	}
	// keep true parents; simplified walks would poison firstParent
	path = strings.TrimSuffix(path, "/") // fold a trailing slash
	out, err := b.gitOut(ctx, "log", "--date-order",
		fmt.Sprintf("--max-count=%d", limit),
		"--pretty=format:%H%x1f%P%x1f%an%x1f%at%x1f%s%x1f%b%x1e",
		"--", ":(top,literal)"+path, ":(exclude,top,literal)"+path+"/")
	if err != nil {
		// The unborn probe rides Commits' own check.
		if !b.headExists(ctx) {
			return nil, nil
		}
		return nil, err
	}
	return parseGitLog(out), nil
}

// BlameLine names the last commit touching one line. The buffer text
// feeds --contents -, so an unsaved edit blames the line the face shows
// (git answers a zero hash for a line HEAD never held).
func (b *GitBackend) BlameLine(ctx context.Context, path string, line int, text []byte) (BlameLine, error) {
	if path == "" || line < 0 {
		return BlameLine{}, nil
	}
	if text != nil && line >= len(blameTextLines(text)) {
		return BlameLine{}, nil // past the last line: the phantom final row
	}
	n := strconv.Itoa(line + 1)
	args := []string{"--literal-pathspecs", "blame", "--line-porcelain"}
	if text != nil {
		args = append(args, "--contents", "-")
	}
	args = append(args, "-L", n+","+n, "--", path)
	var cmd *command.Command
	if text != nil {
		cmd = command.NewFromOptions(ctx, &command.RunOpts{RepoPath: b.root, Stdin: bytes.NewReader(text)}, b.gitBin, args...)
	} else {
		cmd = command.New(ctx, b.root, b.gitBin, args...)
	}
	out, err := cmd.Output()
	if err != nil {
		// git blame refuses paths HEAD does not hold. A staged or
		// untracked file's lines are local, not a failure; a path in
		// HEAD keeps the real error.
		if _, headErr := b.gitOut(ctx, "cat-file", "-e", "HEAD:"+path); headErr != nil {
			if known, _ := b.gitOut(ctx, "ls-files", "--cached", "--others", "--exclude-standard", "--", path); known != "" {
				return BlameLine{Uncommitted: true}, nil
			}
			return BlameLine{}, nil
		}
		return BlameLine{}, fmt.Errorf("git blame: %v", command.FromError(err))
	}
	return parseGitBlame(string(out)), nil
}

// parseGitBlame reads --line-porcelain's header fields for one line.
func parseGitBlame(out string) BlameLine {
	rows := strings.Split(out, "\n")
	head := strings.Fields(rows[0])
	if len(head) == 0 {
		return BlameLine{}
	}
	if strings.Trim(head[0], "0") == "" {
		return BlameLine{Uncommitted: true} // HEAD does not hold this line
	}
	bl := BlameLine{Hash: head[0]}
	for _, row := range rows[1:] {
		key, val, _ := strings.Cut(row, " ")
		switch key {
		case "author":
			bl.Author = val
		case "summary":
			bl.Summary = val
		case "author-time":
			if sec, err := strconv.ParseInt(val, 10, 64); err == nil {
				bl.When = time.Unix(sec, 0)
			}
		}
	}
	return bl
}

// changeset diffs against it, name-status and numstat included.
const gitEmptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

// CommitFiles asks git for the changeset twice — name-status for the
// letters (--no-renames keeps every row one path wide: renames read as
// they truly are, a delete plus an add), numstat for the counts — and
// joins them by path. A merge diffs against nothing here: the caller
// passes the FIRST parent as from (first-parent-relative changesets),
// or "" for a root commit, which then diffs against the empty tree.
func (b *GitBackend) CommitFiles(ctx context.Context, hash, firstParent string) ([]CommitFile, error) {
	if hash == "" {
		return nil, nil
	}
	from := firstParent
	if from == "" {
		from = gitEmptyTree
	}
	status, err := b.gitOut(ctx, "diff", "--name-status", "-z", "--no-renames", from, hash)
	if err != nil || status == "" {
		return nil, err
	}
	num, err := b.gitOut(ctx, "diff", "--numstat", "-z", "--no-renames", from, hash)
	if err != nil {
		return nil, err
	}
	return joinCommitFiles(status, num), nil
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
// rev-list count — the same pair the doctor's remote check reads.
func (b *GitBackend) UpstreamStatus(ctx context.Context) (string, int, int, bool, error) {
	// The verified probe tells "no upstream configured" (silent) from a
	// real read failure.
	if _, err := b.gitOut(ctx, "rev-parse", "--verify", "--quiet", "@{upstream}"); err != nil {
		return "", 0, 0, false, nil
	}
	name, err := b.gitOut(ctx, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}")
	if err != nil {
		return "", 0, 0, false, err
	}
	if name == "" {
		return "", 0, 0, false, nil
	}
	out, err := b.gitOut(ctx, "rev-list", "--left-right", "--count", "HEAD...@{upstream}")
	if err != nil {
		return "", 0, 0, false, err
	}
	cols := strings.Split(out, "\t")
	if len(cols) != 2 {
		return "", 0, 0, false, fmt.Errorf("rev-list --left-right --count: %q", out)
	}
	ahead, errA := strconv.Atoi(strings.TrimSpace(cols[0]))
	behind, errB := strconv.Atoi(strings.TrimSpace(cols[1]))
	if errA != nil || errB != nil {
		return "", 0, 0, false, fmt.Errorf("rev-list --left-right --count: %q", out)
	}
	return name, ahead, behind, true, nil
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

// joinCommitFiles merges git's two -z answers by path (status rows:
// letter, then old + new when a rename slips through; numstat rows:
// adds, dels, path — renames arrive under the NEW name there).
// joinCommitFiles merges git's two -z answers by path. Both come back
// as NUL-TERMINATED record runs (`M\x00path\x00`, `adds\tdels\tpath\x00`):
// the records are walked by INDEX, not by a shrinking field slice — the
// slice form advanced one element per record while a record owns two
// (letter + path), which fed every path back in as a bogus letter. The
// numstat pass calls --no-renames into play (the same flag rides the
// git answers above), so rename rows honestly arrive as one delete and
// one add, never a scored R record to split.
func joinCommitFiles(status, num string) []CommitFile {
	files := []CommitFile{}
	byPath := map[string]int{}
	index := func(path string) int {
		if i, ok := byPath[path]; ok {
			return i
		}
		files = append(files, CommitFile{Path: path})
		byPath[path] = len(files) - 1
		return len(files) - 1
	}
	recs := splitZ(status)
	for i := 0; i < len(recs); i++ {
		letter := recs[i]
		i++
		if len(letter) == 0 || i >= len(recs) {
			break
		}
		fi := index(recs[i])
		files[fi].Mark = letter[:1]
	}
	recs = splitZ(num)
	for _, line := range recs {
		adds, rest, ok1 := strings.Cut(line, "\t")
		dels, path, ok2 := strings.Cut(rest, "\t")
		if !ok1 || !ok2 {
			break
		}
		i := index(path)
		files[i].Adds = numCount(adds)
		files[i].Dels = numCount(dels)
	}
	return files
}

// splitZ splits a NUL-terminated record run into its records: git's
// -z answers end EVERY record with a NUL (no trailing newline), so the
// split is the run, not the run plus an empty tail.
func splitZ(run string) []string {
	return strings.Split(strings.TrimSuffix(run, "\x00"), "\x00")
}

// numCount reads a numstat count; a binary file scores "-" there, and
// unknown text counts as 0 — the row still lists its path.
func numCount(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}

// RefDecorations maps every branch head and (peeled) tag onto its
// commit: one for-each-ref pass, tab-separated objectname / peeled
// objectname / refname. Short names are stripped by hand — for-each-ref
// grew a short-name atom only in newer gits, and the CI pins none.
func (b *GitBackend) RefDecorations(ctx context.Context) (map[string][]string, error) {
	out, err := b.gitOut(ctx, "for-each-ref",
		"--format=%(objectname)%09%(*objectname)%09%(refname)",
		"refs/heads", "refs/tags")
	if err != nil {
		return nil, err
	}
	refs := map[string][]string{}
	for line := range strings.SplitSeq(out, "\n") {
		parts := strings.Split(line, "\t")
		if len(parts) != 3 || parts[2] == "" {
			continue
		}
		name := strings.TrimPrefix(strings.TrimPrefix(parts[2], "refs/heads/"), "refs/tags/")
		if name == "" || name == "HEAD" {
			continue
		}
		// A lightweight tag's objectname and peeled field are the same
		// commit — appending both would chip the tag twice over.
		targets := parts[:2]
		if targets[0] == targets[1] {
			targets = targets[:1]
		}
		for _, h := range targets {
			if h == "" {
				continue
			}
			refs[h] = append(refs[h], name)
		}
	}
	return refs, nil
}

func (b *GitBackend) Stashes(ctx context.Context) ([]StashRow, error) {
	out, err := b.gitOut(ctx, "stash", "list",
		"--pretty=format:%gd%x1f%H%x1f%s%x1f%aN%x1f%at%x1e")
	if err != nil {
		return nil, err
	}
	return parseGitStashes(out), nil
}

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

func (b *GitBackend) CommitAll(ctx context.Context, msg string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_, err := b.gitOut(ctx, "commit", "-a", "--no-verify", "-m", msg)
	return err
}

// CommitStaged commits the index without the worktree.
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

func (b *GitBackend) CommitStaged(ctx context.Context, msg string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_, err := b.gitOut(ctx, "commit", "--no-verify", "-m", msg)
	return err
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
	_, err := b.gitOut(ctx, "commit", "--amend", "--no-verify", "-m", msg)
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

func (b *GitBackend) CanAmend() bool       { return true }
func (b *GitBackend) CanUndo() bool        { return true }
func (b *GitBackend) CanStashCreate() bool { return true }
func (b *GitBackend) CanStashDrop() bool   { return true }

func (b *GitBackend) Close() error { return nil }

// ---- git output parsers ----

// gitFieldSep and gitRecordSep frame fields and records between
// pretty formats, as git tooling does with %x1f / %x1e.
const gitFieldSep = "\x1f"
const gitRecordSep = "\x1e"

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
		if m := e.Marks[0]; m != ' ' && m != '?' && m != '!' {
			staged = append(staged, e)
		}
		if m := e.Marks[1]; m != ' ' && m != '!' {
			unstaged = append(unstaged, e)
		}
	}
	return staged, unstaged
}

// parseGitLog reads --parents --pretty=format framed commits.
func parseGitLog(out string) []CommitRow {
	var rows []CommitRow
	for rec := range strings.SplitSeq(out, gitRecordSep) {
		if row, ok := parseGitLogRecord(rec); ok {
			rows = append(rows, row)
		}
	}
	return rows
}

// parseGitLogRecord parses one %x1e-terminated log record.
func parseGitLogRecord(rec string) (CommitRow, bool) {
	if strings.TrimSpace(rec) == "" {
		return CommitRow{}, false
	}
	fields := strings.SplitN(rec, gitFieldSep, 6)
	// %b may end the record without a trailing separator when empty,
	// so five fields is a subject-only commit.
	if len(fields) < 5 {
		return CommitRow{}, false
	}
	body := ""
	if len(fields) == 6 {
		body = strings.TrimSpace(fields[5])
	}
	row := CommitRow{
		Hash:    strings.TrimSpace(fields[0]),
		Parents: strings.Fields(fields[1]),
		Author:  strings.TrimSpace(fields[2]),
		When:    time.Unix(atoll(fields[3]), 0),
		Message: strings.TrimSpace(fields[4]),
		Body:    body,
	}
	if row.Hash == "" {
		return CommitRow{}, false
	}
	return row, true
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

// splitSubject cuts the message into subject and body at the first
// newline, as a one-line log does.
func splitSubject(msg string) (string, string) {
	msg = strings.TrimSpace(msg)
	if j := strings.IndexByte(msg, '\n'); j >= 0 {
		return msg[:j], strings.TrimSpace(msg[j+1:])
	}
	return msg, ""
}

func atoll(s string) int64 {
	var v int64
	for _, c := range strings.TrimSpace(s) {
		if c < '0' || c > '9' {
			return v
		}
		v = v*10 + int64(c-'0')
	}
	return v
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
		current, err := stampFile(full)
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

func (b *ZetaBackend) WriteFile(ctx context.Context, path string, content []byte) error {
	return b.WriteFileChecked(ctx, path, content, "")
}

func (b *ZetaBackend) WriteFileChecked(ctx context.Context, path string, content []byte, expected string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	return writeFileRootedChecked(b.root, path, content, expected)
}

func (b *GitBackend) WriteFile(ctx context.Context, path string, content []byte) error {
	return b.WriteFileChecked(ctx, path, content, "")
}

func (b *GitBackend) WriteFileChecked(ctx context.Context, path string, content []byte, expected string) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	return writeFileRootedChecked(b.root, path, content, expected)
}
