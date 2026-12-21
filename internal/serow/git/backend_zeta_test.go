package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/antgroup/hugescm/modules/plumbing"
	"github.com/antgroup/hugescm/pkg/zeta"
)

// TestZetaCommitHonorsDates pins the author/committer date overrides:
// the two environment variables steer different signatures.
func TestZetaCommitHonorsDates(t *testing.T) {
	dir := newTestRepo(t)
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_DATE, "2020-01-02T03:04:05+0000")
	t.Setenv(zeta.ENV_ZETA_COMMITTER_DATE, "2021-02-03T04:05:06+0000")
	b, err := OpenZetaBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	if err := writeWorktreeFile(dir+"/dated.txt", "dated\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := b.Stage(context.Background(), "dated.txt"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := b.CommitStaged(context.Background(), "dated commit"); err != nil {
		t.Fatalf("commit: %v", err)
	}
	hash, err := b.Repo().Revision(context.Background(), "HEAD")
	if err != nil {
		t.Fatalf("revision: %v", err)
	}
	commit, err := b.Repo().ODB().Commit(context.Background(), hash)
	if err != nil {
		t.Fatalf("commit object: %v", err)
	}
	if got := commit.Author.When.UTC().Format(time.RFC3339); got != "2020-01-02T03:04:05Z" {
		t.Errorf("author date = %s", got)
	}
	if got := commit.Committer.When.UTC().Format(time.RFC3339); got != "2021-02-03T04:05:06Z" {
		t.Errorf("committer date = %s", got)
	}
}

// TestZetaBackendVerbs drives staging verbs through a real zeta
// worktree.
func TestZetaBackendVerbs(t *testing.T) {
	dir := newTestRepo(t)
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")

	b, err := OpenZetaBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	if b.Kind() != "zeta" {
		t.Fatalf("kind = %s", b.Kind())
	}

	// The start commit stages tracked files; the new file goes through
	// Stage.
	if err := writeWorktreeFile(dir+"/hello.txt", "hello world\nsecond line\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := b.Stage(context.Background(), "hello.txt"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := b.CommitAll(context.Background(), "initial"); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if branch := mustBranch(t, b); branch != "main" {
		t.Errorf("branch = %q, want main", branch)
	}

	// Modify a tracked file: Stage moves it to the index, Unstage back.
	if err := writeWorktreeFile(dir+"/hello.txt", "hello world\nsecond line\nthird\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	staged, unstaged, err := b.Status(context.Background())
	if err != nil || len(staged) != 0 || len(unstaged) != 1 {
		t.Fatalf("status before stage = %+v / %+v, %v", staged, unstaged, err)
	}
	if err := b.Stage(context.Background(), "hello.txt"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	staged, unstaged, err = b.Status(context.Background())
	if err != nil || len(staged) != 1 || len(unstaged) != 0 {
		t.Errorf("status after stage = %+v / %+v, %v", staged, unstaged, err)
	}
	if err := b.Unstage(context.Background(), "hello.txt", ""); err != nil {
		t.Fatalf("unstage: %v", err)
	}
	staged, unstaged, err = b.Status(context.Background())
	// An added file keeps its index entry; a modified file unstages cleanly.
	if err != nil || len(staged) != 0 || len(unstaged) != 1 {
		t.Errorf("status after unstage = %+v / %+v, %v", staged, unstaged, err)
	}

	// Discard restores the committed content.
	if err := b.Discard(context.Background(), "hello.txt", "", false); err != nil {
		t.Fatalf("discard: %v", err)
	}
	body, err := os.ReadFile(dir + "/hello.txt")
	if err != nil {
		t.Fatalf("read discarded: %v", err)
	}
	if string(body) != "hello world\nsecond line\n" {
		t.Errorf("discarded content = %q", body)
	}
	staged, unstaged, err = b.Status(context.Background())
	if err != nil || len(staged)+len(unstaged) != 0 {
		t.Errorf("status after discard = %+v / %+v, %v", staged, unstaged, err)
	}
	assertStagedDiscard(t, b, dir, "hello world\nsecond line\n")
}

// TestZetaBackendConcurrentStage pins the tab's write serialization:
// every Stage is an index read-modify-write, so without writeMu two
// goroutines interleave and the later rename drops the other's entry.
func TestZetaBackendConcurrentStage(t *testing.T) {
	dir := newTestRepo(t)
	b, err := OpenZetaBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()

	const n = 12
	paths := make([]string, n)
	for i := range n {
		paths[i] = fmt.Sprintf("file-%02d.txt", i)
		if err := writeWorktreeFile(filepath.Join(dir, paths[i]), paths[i]+"\n"); err != nil {
			t.Fatalf("write %s: %v", paths[i], err)
		}
	}
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for _, p := range paths {
		wg.Go(func() {
			errs <- b.Stage(context.Background(), p)
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent stage: %v", err)
		}
	}

	idx, err := b.Repo().ODB().Index()
	if err != nil {
		t.Fatalf("index: %v", err)
	}
	if len(idx.Entries) != n {
		t.Errorf("index entries = %d, want %d (lost updates)", len(idx.Entries), n)
	}
	staged, unstaged, err := b.Status(context.Background())
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if len(staged) != n || len(unstaged) != 0 {
		t.Errorf("status = %d staged / %d unstaged, want %d/0", len(staged), len(unstaged), n)
	}
}

// TestZetaBackendPairsRename pins the status-side rename pairing: a
// staged move (delete + add sharing one blob) reads as one R row whose
// Orig names the source, and both verbs restore the pair.
func TestZetaBackendPairsRename(t *testing.T) {
	dir := newTestRepo(t)
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	b, err := OpenZetaBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	if err := writeWorktreeFile(dir+"/hello.txt", "hello world\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := b.Stage(context.Background(), "hello.txt"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := b.CommitStaged(context.Background(), "initial"); err != nil {
		t.Fatalf("commit: %v", err)
	}

	stagedRename := func() FileEntry {
		t.Helper()
		if err := os.Rename(dir+"/hello.txt", dir+"/renamed.txt"); err != nil {
			t.Fatalf("rename: %v", err)
		}
		if err := b.Stage(context.Background(), "hello.txt"); err != nil { // record the deletion
			t.Fatalf("stage delete: %v", err)
		}
		if err := b.Stage(context.Background(), "renamed.txt"); err != nil { // record the addition
			t.Fatalf("stage add: %v", err)
		}
		staged, _, err := b.Status(context.Background())
		if err != nil {
			t.Fatalf("status: %v", err)
		}
		if len(staged) != 1 || staged[0].Path != "renamed.txt" ||
			staged[0].Orig != "hello.txt" || staged[0].Marks != "R " {
			t.Fatalf("staged rename status = %+v, want one R row", staged)
		}
		return staged[0]
	}

	row := stagedRename()
	if err := b.Discard(context.Background(), row.Path, row.Orig, true); err != nil {
		t.Fatalf("discard staged rename: %v", err)
	}
	if body, err := os.ReadFile(dir + "/hello.txt"); err != nil || string(body) != "hello world\n" {
		t.Errorf("rename discard left %q, %v; want the HEAD copy", body, err)
	}
	if _, err := os.Stat(dir + "/renamed.txt"); !os.IsNotExist(err) {
		t.Errorf("the rename target survived the discard: %v", err)
	}
	if staged, unstaged, err := b.Status(context.Background()); err != nil ||
		len(staged) != 0 || len(unstaged) != 0 {
		t.Errorf("status after rename discard = %+v / %+v, %v", staged, unstaged, err)
	}

	// Unstage keeps the worktree as-is: the pair returns to the working
	// set as a deletion plus an untracked file.
	row = stagedRename()
	if err := b.Unstage(context.Background(), row.Path, row.Orig); err != nil {
		t.Fatalf("unstage staged rename: %v", err)
	}
	staged, unstaged, err := b.Status(context.Background())
	if err != nil || len(staged) != 0 || !hasPath(unstaged, "hello.txt") || !hasPath(unstaged, "renamed.txt") {
		t.Errorf("status after rename unstage = %+v / %+v, %v", staged, unstaged, err)
	}
}

// TestZetaFileCommitsFollowsRename pins the zeta walk's rename
// following: the history of the new name reaches the commits made under
// the old one, and the old name's history reaches the same chain.
func TestZetaFileCommitsFollowsRename(t *testing.T) {
	dir := newTestRepo(t)
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	b, err := OpenZetaBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	ctx := context.Background()
	if err := writeWorktreeFile(dir+"/hello.txt", "hello\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := b.Stage(ctx, "hello.txt"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := b.CommitStaged(ctx, "initial"); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := os.Rename(dir+"/hello.txt", dir+"/renamed.txt"); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if err := b.Stage(ctx, "hello.txt"); err != nil { // record the deletion
		t.Fatalf("stage delete: %v", err)
	}
	if err := b.Stage(ctx, "renamed.txt"); err != nil { // record the addition
		t.Fatalf("stage add: %v", err)
	}
	if err := b.CommitStaged(ctx, "rename hello"); err != nil {
		t.Fatalf("commit rename: %v", err)
	}
	if err := writeWorktreeFile(dir+"/renamed.txt", "hello there\n"); err != nil {
		t.Fatalf("write edit: %v", err)
	}
	if err := b.Stage(ctx, "renamed.txt"); err != nil {
		t.Fatalf("stage edit: %v", err)
	}
	if err := b.CommitStaged(ctx, "edit renamed"); err != nil {
		t.Fatalf("commit edit: %v", err)
	}

	// The new name reaches every commit; the old name reaches the rename
	// and what came before it (git's --follow has the same ceiling: it
	// does not walk forward past the rename).
	for path, want := range map[string][]string{
		"renamed.txt": {"edit renamed", "rename hello", "initial"},
		"hello.txt":   {"rename hello", "initial"},
	} {
		rows, err := b.FileCommits(ctx, path, 10)
		if err != nil {
			t.Fatalf("file commits %s: %v", path, err)
		}
		var subjects []string
		for _, r := range rows {
			subjects = append(subjects, r.Message)
		}
		if !slices.Equal(subjects, want) {
			t.Errorf("file commits %s = %v, want %v", path, subjects, want)
		}
	}
}

// TestZetaCommitsTipFirstUnderSkew pins the history order: HEAD stays
// row 0 even when a parent carries a LATER committer timestamp (the
// LAST COMMIT strip and Amend's prefill read c[0] as the tip).
func TestZetaCommitsTipFirstUnderSkew(t *testing.T) {
	dir := newTestRepo(t)
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	b, err := OpenZetaBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()

	// The parent gets the FUTURE stamp; the child (tip) an earlier one.
	t.Setenv(zeta.ENV_ZETA_AUTHOR_DATE, "2030-01-01T00:00:00+0000")
	t.Setenv(zeta.ENV_ZETA_COMMITTER_DATE, "2030-01-01T00:00:00+0000")
	if err := writeWorktreeFile(dir+"/a.txt", "a\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := b.Stage(context.Background(), "a.txt"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := b.CommitStaged(context.Background(), "parent"); err != nil {
		t.Fatalf("commit parent: %v", err)
	}
	t.Setenv(zeta.ENV_ZETA_AUTHOR_DATE, "2020-01-01T00:00:00+0000")
	t.Setenv(zeta.ENV_ZETA_COMMITTER_DATE, "2020-01-01T00:00:00+0000")
	if err := writeWorktreeFile(dir+"/b.txt", "b\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := b.Stage(context.Background(), "b.txt"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := b.CommitStaged(context.Background(), "tip"); err != nil {
		t.Fatalf("commit tip: %v", err)
	}

	head, err := b.Repo().Revision(context.Background(), "HEAD")
	if err != nil {
		t.Fatalf("revision: %v", err)
	}
	rows, err := b.Commits(context.Background(), CommitQuery{Limit: 2})
	if err != nil || len(rows) != 2 {
		t.Fatalf("commits = %d, %v", len(rows), err)
	}
	if rows[0].Hash != head.String() || rows[0].Message != "tip" {
		t.Errorf("row 0 = %s %q, want the tip %s", rows[0].Hash, rows[0].Message, head)
	}
	if rows[1].Message != "parent" {
		t.Errorf("row 1 = %q, want parent", rows[1].Message)
	}
}

// TestZetaCommitFiles pins zeta changesets and decorations.
func TestZetaCommitFiles(t *testing.T) {
	dir := newTestRepo(t)
	t.Setenv("ZETA_AUTHOR_NAME", "Tester")
	t.Setenv("ZETA_AUTHOR_EMAIL", "tester@example.com")
	b, err := OpenBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	if b.Kind() != "zeta" {
		t.Fatalf("kind = %s", b.Kind())
	}
	stage := func(name, body string) {
		if err := writeRepoFile(dir, name, body); err != nil {
			t.Fatal(err)
		}
		if err := b.Stage(context.Background(), name); err != nil {
			t.Fatalf("stage %s: %v", name, err)
		}
	}
	stage("one.txt", "1\n")
	if err := b.CommitStaged(context.Background(), "root"); err != nil {
		t.Fatalf("root commit: %v", err)
	}
	stage("one.txt", "1\n2\n")
	stage("two.txt", "2\n")
	if err := b.CommitStaged(context.Background(), "second"); err != nil {
		t.Fatalf("second commit: %v", err)
	}
	rows, err := b.Commits(context.Background(), CommitQuery{Limit: 10})
	if err != nil || len(rows) != 2 {
		t.Fatalf("walk = %d rows, %v", len(rows), err)
	}
	tip, root := rows[0], rows[1]
	second, err := b.CommitFiles(context.Background(), tip.Hash, tip.Parents[0])
	if err != nil || len(second) != 2 {
		t.Fatalf("second commit changeset = %v, %v; want both files", second, err)
	}
	for _, f := range second {
		if f.Path == "one.txt" && (f.Adds != 1 || f.Dels != 0) {
			t.Errorf("one.txt tally = %+v, want +1 −0", f)
		}
		if f.Path == "two.txt" && f.Adds != 1 {
			t.Errorf("two.txt tally = %+v, want +1", f)
		}
	}
	cfRoot, err := b.CommitFiles(context.Background(), root.Hash, "")
	if err != nil || len(cfRoot) != 1 || cfRoot[0].Path != "one.txt" {
		t.Fatalf("root changeset = %v, %v; want the seeded file against the empty tree", cfRoot, err)
	}
	refs, err := b.RefDecorations(context.Background())
	if err != nil {
		t.Fatalf("refs: %v", err)
	}
	if got := refs[tip.Hash]; len(got) != 1 || got[0].Name != "main" || got[0].Kind != RefBranch {
		t.Errorf("tip decorations = %v, want main as a branch", got)
	}
}

// TestZetaBackendCommitStaged commits the index on zeta.
func TestZetaBackendCommitStaged(t *testing.T) {
	dir := newTestRepo(t)
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tester@example.com")

	b, err := OpenZetaBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	if err := writeWorktreeFile(dir+"/hello.txt", "hello world\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := b.Stage(context.Background(), "hello.txt"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := b.CommitAll(context.Background(), "initial"); err != nil {
		t.Fatalf("initial commit: %v", err)
	}
	if err := writeWorktreeFile(dir+"/hello.txt", "hello world\nthird\n"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	if err := writeWorktreeFile(dir+"/new.txt", "fresh\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := b.Stage(context.Background(), "new.txt"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := b.CommitStaged(context.Background(), "index only"); err != nil {
		t.Fatalf("commit staged: %v", err)
	}
	commits, err := b.Commits(context.Background(), CommitQuery{Limit: 5})
	if err != nil || len(commits) == 0 || commits[0].Message != "index only" {
		t.Fatalf("commits after CommitStaged = %v, %v", commits, err)
	}
	// The index commit took the new file; the worktree edit stayed out.
	wNew, err := b.ReadBlobAt(context.Background(), "", "hello.txt", 1<<20)
	if err != nil || wNew.Missing {
		t.Fatalf("worktree blob after CommitStaged: %v", err)
	}
	if !strings.Contains(string(wNew.Content), "third") {
		t.Errorf("hello's edit left the worktree altered: %q", wNew.Content)
	}
	staged, unstaged, err := b.Status(context.Background())
	if err != nil || len(staged) != 0 || len(unstaged) != 1 || unstaged[0].Path != "hello.txt" {
		t.Errorf("status after CommitStaged = %+v / %+v, %v", staged, unstaged, err)
	}
}

// TestZetaBackendUnstageAdded unstages a new file via git rm --cached.
func TestZetaBackendUnstageAdded(t *testing.T) {
	dir := newTestRepo(t)
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tester@example.com")

	b, err := OpenZetaBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	if err := writeWorktreeFile(dir+"/hello.txt", "hello world\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := b.Stage(context.Background(), "hello.txt"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := b.CommitAll(context.Background(), "initial"); err != nil {
		t.Fatalf("initial commit: %v", err)
	}
	if err := writeWorktreeFile(dir+"/added.txt", "fresh\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := b.Stage(context.Background(), "added.txt"); err != nil {
		t.Fatalf("stage added: %v", err)
	}
	staged, _, err := b.Status(context.Background())
	if err != nil || len(staged) != 1 || staged[0].Marks[0] != 'A' {
		t.Fatalf("status before unstage = %+v, %v", staged, err)
	}
	if err := b.Unstage(context.Background(), "added.txt", ""); err != nil {
		t.Fatalf("unstage added: %v", err)
	}
	staged, unstaged, err := b.Status(context.Background())
	if err != nil || len(staged) != 0 {
		t.Fatalf("index after unstage = %+v, %v", staged, err)
	}
	if len(unstaged) != 1 || unstaged[0].Path != "added.txt" || unstaged[0].Marks[1] != '?' {
		t.Errorf("the worktree copy should survive as untracked: %+v, %v", unstaged, err)
	}
	if _, err := os.Stat(dir + "/added.txt"); err != nil {
		t.Errorf("the cached remove ate the worktree copy: %v", err)
	}
}

// TestZetaBackendUnbornCommitStaged covers the empty-repo branch.
func TestZetaBackendUnbornCommitStaged(t *testing.T) {
	dir := newTestRepo(t) // Init only: HEAD is unborn
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tester@example.com")

	b, err := OpenZetaBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	if branch := mustBranch(t, b); branch != "unborn HEAD" {
		t.Errorf("an unborn HEAD says so: %q", branch)
	}
	if err := writeWorktreeFile(dir+"/hello.txt", "hello world\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := b.Stage(context.Background(), "hello.txt"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := b.Unstage(context.Background(), "hello.txt", ""); err != nil {
		t.Fatalf("unstage under unborn HEAD: %v", err)
	}
	staged, _, err := b.Status(context.Background())
	if err != nil || len(staged) != 0 {
		t.Fatalf("the unborn unstage left the index dirty: %+v, %v", staged, err)
	}
	if err := b.Stage(context.Background(), "hello.txt"); err != nil {
		t.Fatalf("restage: %v", err)
	}
	if err := b.CommitStaged(context.Background(), "first light"); err != nil {
		t.Fatalf("commit staged on unborn HEAD: %v", err)
	}
	commits, err := b.Commits(context.Background(), CommitQuery{Limit: 5})
	if err != nil || len(commits) != 1 || commits[0].Message != "first light" {
		t.Fatalf("commits after the first CommitStaged = %v, %v", commits, err)
	}
	if staged, unstaged, err := b.Status(context.Background()); err != nil || len(staged)+len(unstaged) != 0 {
		t.Errorf("status after the first commit = %+v / %+v, %v", staged, unstaged, err)
	}
}

// TestZetaBackendDetached expects the same detached answer.
func TestZetaBackendDetached(t *testing.T) {
	dir := newTestRepo(t)
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tester@example.com")
	b, err := OpenZetaBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	if err := writeWorktreeFile(dir+"/hello.txt", "hello world\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := b.Stage(context.Background(), "hello.txt"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := b.CommitAll(context.Background(), "initial"); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if branch := mustBranch(t, b); branch != "main" {
		t.Fatalf("branch before detach = %q", branch)
	}
	commits, err := b.Commits(context.Background(), CommitQuery{Limit: 1})
	if err != nil || len(commits) != 1 {
		t.Fatalf("commits: %v, %v", commits, err)
	}
	hash := commits[0].Hash
	// zeta's repository dir is .zeta; its HEAD carries the branch.
	if err := writeWorktreeFile(dir+"/.zeta/HEAD", hash+"\n"); err != nil {
		t.Fatalf("detach: %v", err)
	}
	// Reopen the repository so its cached HEAD refreshes.
	b.Close()
	if b, err = OpenZetaBackend(dir); err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer b.Close()
	if branch := mustBranch(t, b); branch != "detached "+hash[:7] {
		t.Errorf("detached branch = %q, want detached %s", branch, hash[:7])
	}
}

func TestZetaUpstreamStatusAndBranchTips(t *testing.T) {
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tester@example.com")
	// The zeta walker books the author's date as the committer's (the
	// repository's own pairing), so the two commits below sit at known,
	// ordered instants.
	setDate := func(v string) {
		old, had := os.LookupEnv(zeta.ENV_ZETA_AUTHOR_DATE)
		os.Setenv(zeta.ENV_ZETA_AUTHOR_DATE, v)
		t.Cleanup(func() {
			if had {
				os.Setenv(zeta.ENV_ZETA_AUTHOR_DATE, old)
			} else {
				os.Unsetenv(zeta.ENV_ZETA_AUTHOR_DATE)
			}
		})
	}
	dir := newTestRepo(t)
	b, err := OpenZetaBackend(dir)
	if err != nil {
		t.Fatalf("open zeta: %v", err)
	}
	defer b.Close()

	setDate("1700000000 +0000")
	if err := writeRepoFile(dir, "a.txt", "a\n"); err != nil {
		t.Fatal(err)
	}
	if err := b.Stage(context.Background(), "a.txt"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := b.CommitStaged(context.Background(), "first"); err != nil {
		t.Fatalf("commit 1: %v", err)
	}
	rows, err := b.Commits(context.Background(), CommitQuery{Limit: 10})
	if err != nil || len(rows) != 1 {
		t.Fatalf("first commit rows = %+v (%v)", rows, err)
	}
	first := plumbing.NewHash(rows[0].Hash)
	// The older branch and the origin tracking ref both stand at the
	// first commit; main moves on.
	if err := b.Repo().Update(plumbing.NewHashReference(
		plumbing.NewBranchReferenceName("older"), first), nil); err != nil {
		t.Fatalf("older ref: %v", err)
	}
	if err := b.Repo().Update(plumbing.NewHashReference(
		plumbing.NewRemoteReferenceName(plumbing.Origin, "main"), first), nil); err != nil {
		t.Fatalf("origin ref: %v", err)
	}
	setDate("1700000100 +0000")
	if err := writeRepoFile(dir, "a.txt", "a\nb\n"); err != nil {
		t.Fatal(err)
	}
	if err := b.Stage(context.Background(), "a.txt"); err != nil {
		t.Fatalf("stage 2: %v", err)
	}
	if err := b.CommitStaged(context.Background(), "second"); err != nil {
		t.Fatalf("commit 2: %v", err)
	}

	upstream, uerr := b.UpstreamStatus(context.Background())
	if uerr != nil {
		t.Fatalf("upstream: %v", uerr)
	}
	if !upstream.Configured() || upstream.Name != "origin/main" || upstream.Ahead != 1 || upstream.Behind != 0 {
		t.Fatalf("zeta upstream = %q %d/%d ok=%v, want origin/main 1/0", upstream.Name, upstream.Ahead, upstream.Behind, upstream.Configured())
	}

	tips, err := b.BranchTips(context.Background())
	if err != nil {
		t.Fatalf("tips: %v", err)
	}
	byName := map[string]time.Time{}
	for _, tip := range tips {
		byName[tip.Name] = tip.Tip
	}
	if _, ok := byName["main"]; !ok {
		t.Fatalf("tips missed main: %+v", tips)
	}
	if older, ok := byName["older"]; !ok || !byName["main"].After(older) {
		t.Fatalf("main's tip should be newer than older's: %+v", tips)
	}
}
