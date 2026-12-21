package git

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/antgroup/hugescm/pkg/zeta"
)

// TestWorktreeReadRejectsEscape keeps repo-relative reads inside root.
func TestWorktreeReadRejectsEscape(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"a.txt": "one\n"})
	b, err := OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	if _, err := b.ReadBlobAt(context.Background(), "", "../outside.txt", 1<<20); err == nil {
		t.Error("ReadBlobAt read outside the repository")
	}
	if _, err := b.ReadRawAt(context.Background(), "", "../outside.txt", 1<<20); err == nil {
		t.Error("ReadRawAt read outside the repository")
	}
	if _, err := b.ReadBlobAt(context.Background(), "", "/etc/passwd", 1<<20); err == nil {
		t.Error("an absolute path was accepted")
	}
}

// TestGitBackendEndToEnd drives the git backend on a scratch worktree.
func TestGitBackendEndToEnd(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "--initial-branch=main")
	run("config", "user.name", "Tester")
	run("config", "user.email", "tester@example.com")
	if err := writeRepoFile(dir, "hello.txt", "hello world\nsecond line\n"); err != nil {
		t.Fatalf("write file: %v", err)
	}
	run("add", ".")
	run("commit", "-q", "-m", "initial commit")
	run("commit", "-q", "--allow-empty", "-m", "empty one\n\nbody of it\n")
	if err := writeRepoFile(dir, "hello.txt", "hello world\nsecond line\nthird line\n"); err != nil {
		t.Fatalf("write file: %v", err)
	}

	b, err := OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if b.Kind() != "git" || b.Root() == "" {
		t.Fatalf("kind/root = %s/%s", b.Kind(), b.Root())
	}

	staged, unstaged, err := b.Status(context.Background())
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if len(staged) != 0 || len(unstaged) != 1 || unstaged[0].Path != "hello.txt" {
		t.Fatalf("status = %+v / %+v", staged, unstaged)
	}

	commits, err := b.Commits(context.Background(), CommitQuery{Limit: 10})
	if err != nil {
		t.Fatalf("commits: %v", err)
	}
	if len(commits) != 2 || commits[0].Message != "empty one" || commits[0].Body != "body of it" {
		t.Fatalf("commits = %d, %+v", len(commits), commits[0])
	}
	if branch := mustBranch(t, b); branch != "main" {
		t.Errorf("branch = %q, want main", branch)
	}
	if time.Since(commits[0].When).Hours() > 24 {
		t.Errorf("first commit when = %v", commits[0].When)
	}

	// The diff contract rides ReadBlobAt: index versus worktree sides.
	wOld, err := b.ReadBlobAt(context.Background(), "", "hello.txt", 1<<20)
	if err != nil || wOld.Missing || wOld.Binary || wOld.Truncated {
		t.Fatalf("worktree blob: missing=%v bin=%v tr=%v size=%d err=%v", wOld.Missing, wOld.Binary, wOld.Truncated, wOld.Size, err)
	}
	if string(wOld.Content) != "hello world\nsecond line\nthird line\n" {
		t.Fatalf("worktree blob = %q", wOld.Content)
	}
	iOld, err := b.ReadBlobAt(context.Background(), ":0:", "hello.txt", 1<<20)
	if err != nil || iOld.Missing || iOld.Size == 0 {
		t.Fatalf("index blob: missing=%v size=%d err=%v", iOld.Missing, iOld.Size, err)
	}
	hOld, err := b.ReadBlobAt(context.Background(), "HEAD", "hello.txt", 1<<20)
	if err != nil || hOld.Size == 0 {
		t.Fatalf("HEAD blob: %v", err)
	}
	if string(iOld.Content) != string(hOld.Content) {
		t.Errorf("before staging, the index side must equal HEAD's blob:\n %q vs %q", iOld.Content, hOld.Content)
	}

	// Stash round trip.
	if err := writeRepoFile(dir, "hello.txt", "wip\n"); err != nil {
		t.Fatalf("write file: %v", err)
	}
	run("add", ".")
	run("stash", "-q")
	rows, err := b.Stashes(context.Background())
	if err != nil || len(rows) != 1 {
		t.Fatalf("stashes = %d, %v", len(rows), err)
	}
	sdiff, _ := b.StashDiff(context.Background(), 0)
	if _, adds, _, serr := ParseStashPatch(sdiff); serr != nil || adds <= 0 {
		t.Errorf("stash diff: + %d adds, err %v", adds, serr)
	}
	if err := b.StashApply(context.Background(), 0, true); err != nil {
		t.Fatalf("stash pop: %v", err)
	}
	rows, err = b.Stashes(context.Background())
	if err != nil || len(rows) != 0 {
		t.Errorf("stashes after pop = %d, %v", len(rows), err)
	}

	// CommitAll.
	if err := b.CommitAll(context.Background(), "all changes\n\nin one go\n"); err != nil {
		t.Fatalf("commitAll: %v", err)
	}
	commits, err = b.Commits(context.Background(), CommitQuery{Limit: 10})
	if err != nil || len(commits) != 3 || commits[0].Message != "all changes" || commits[0].Author != "Tester" {
		t.Fatalf("commits after commitAll = %d, %+v, %v", len(commits), commits[0], err)
	}
	staged, unstaged, err = b.Status(context.Background())
	if err != nil || len(staged)+len(unstaged) != 0 {
		t.Errorf("status after commitAll = %+v / %+v, %v", staged, unstaged, err)
	}

	// Stage / unstage a modified tracked file flips the sections.
	if err := writeRepoFile(dir, "hello.txt", "hello world\nsecond line\nfourth line\n"); err != nil {
		t.Fatalf("write file: %v", err)
	}
	staged, unstaged, err = b.Status(context.Background())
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
	if err != nil || len(staged) != 0 || len(unstaged) != 1 {
		t.Errorf("status after unstage = %+v / %+v, %v", staged, unstaged, err)
	}

	// Stage / unstage a brand-new file returns it to '??'.
	if err := writeRepoFile(dir, "new.txt", "brand new\n"); err != nil {
		t.Fatalf("write file: %v", err)
	}
	if err := b.Stage(context.Background(), "new.txt"); err != nil {
		t.Fatalf("stage new: %v", err)
	}
	staged, unstaged, err = b.Status(context.Background())
	if err != nil || len(staged) != 1 || staged[0].Marks[0] != 'A' {
		t.Errorf("status after stage new = %+v / %+v, %v", staged, unstaged, err)
	}
	if err := b.Unstage(context.Background(), "new.txt", ""); err != nil {
		t.Fatalf("unstage new: %v", err)
	}
	staged, unstaged, err = b.Status(context.Background())
	if err != nil || len(staged) != 0 || len(unstaged) != 2 ||
		unstaged[0].Path == unstaged[1].Path {
		t.Errorf("status after unstage new = %+v / %+v, %v", staged, unstaged, err)
	}

	// Discard restores the committed content after the stash pop.
	if err := b.Discard(context.Background(), "hello.txt", "", false); err != nil {
		t.Fatalf("discard: %v", err)
	}
	body, err := os.ReadFile(dir + "/hello.txt")
	if err != nil {
		t.Fatalf("read discarded: %v", err)
	}
	if string(body) != "wip\n" {
		t.Errorf("discarded content = %q", body)
	}
	staged, unstaged, err = b.Status(context.Background())
	if err != nil || len(unstaged) != 1 || unstaged[0].Path != "new.txt" {
		t.Errorf("status after discard = %+v / %+v, %v", staged, unstaged, err)
	}
	assertStagedDiscard(t, b, dir, "wip\n")
	// A staged rename carries its source path, so discard restores both
	// sides in one verb (both backends pair status renames).
	gitRun(t, dir, "mv", "hello.txt", "renamed.txt")
	staged, _, err = b.Status(context.Background())
	if err != nil || len(staged) != 1 || staged[0].Path != "renamed.txt" || staged[0].Orig != "hello.txt" {
		t.Fatalf("staged rename status = %+v, %v", staged, err)
	}
	if err := b.Discard(context.Background(), staged[0].Path, staged[0].Orig, true); err != nil {
		t.Fatalf("discard staged rename: %v", err)
	}
	if body, err := os.ReadFile(dir + "/hello.txt"); err != nil || string(body) != "wip\n" {
		t.Errorf("rename discard left %q, %v; want the HEAD copy", body, err)
	}
	if _, err := os.Stat(dir + "/renamed.txt"); !os.IsNotExist(err) {
		t.Errorf("the rename target survived the discard: %v", err)
	}
	if staged, unstaged, err := b.Status(context.Background()); err != nil ||
		hasPath(staged, "hello.txt") || hasPath(staged, "renamed.txt") ||
		hasPath(unstaged, "hello.txt") || hasPath(unstaged, "renamed.txt") {
		t.Errorf("status after rename discard = %+v / %+v, %v", staged, unstaged, err)
	}
	// Unstage takes the same pair: the rename leaves the index whole and
	// its two sides return to the working set (new.txt was already there).
	gitRun(t, dir, "mv", "hello.txt", "renamed.txt")
	staged, _, err = b.Status(context.Background())
	if err != nil || len(staged) != 1 || staged[0].Orig != "hello.txt" {
		t.Fatalf("staged rename status = %+v, %v", staged, err)
	}
	if err := b.Unstage(context.Background(), staged[0].Path, staged[0].Orig); err != nil {
		t.Fatalf("unstage staged rename: %v", err)
	}
	staged, unstaged, err = b.Status(context.Background())
	if err != nil || len(staged) != 0 || !hasPath(unstaged, "hello.txt") || !hasPath(unstaged, "renamed.txt") {
		t.Errorf("status after rename unstage = %+v / %+v, %v", staged, unstaged, err)
	}
}

// TestGitFileCommitsFollowsRename pins git's --follow wiring: the walk
// from either end of a rename reaches the commits made under the other
// name, and a file name with pathspec magic characters stays literal.
func TestGitFileCommitsFollowsRename(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := scratchGitRepo(t, map[string]string{"hello.txt": "hello\n"})
	gitRun(t, dir, "mv", "hello.txt", "renamed.txt")
	gitRun(t, dir, "commit", "-q", "-m", "rename hello")
	if err := writeWorktreeFile(dir+"/renamed.txt", "hello there\n"); err != nil {
		t.Fatalf("write edit: %v", err)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "edit renamed")
	// A literal '*' in the name must not become a pathspec wildcard.
	if err := writeWorktreeFile(dir+"/star*.txt", "star\n"); err != nil {
		t.Fatalf("write star: %v", err)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "add star")

	b, err := OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	for path, want := range map[string][]string{
		"renamed.txt": {"edit renamed", "rename hello", "initial"},
		"hello.txt":   {"rename hello", "initial"},
	} {
		rows, err := b.FileCommits(context.Background(), path, 10)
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
	rows, err := b.FileCommits(context.Background(), "star*.txt", 10)
	if err != nil {
		t.Fatalf("file commits star: %v", err)
	}
	if len(rows) != 1 || rows[0].Message != "add star" {
		t.Errorf("literal path walk = %+v, want just the add", rows)
	}
}

// TestLayoutGraphLaneReuse pins slot recycling so the head zone stays
// narrow.

// TestLayoutGraphDiamondZombie pins full diamond reclaim.

// TestGitCommitFilesAndDecorations pins changesets and ref decorations.
func TestGitCommitFilesAndDecorations(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if o, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, o)
		}
	}
	run("init", "-q", "--initial-branch=main")
	run("config", "user.name", "Tester")
	run("config", "user.email", "tester@example.com")
	run("config", "commit.gpgsign", "false")
	_ = writeRepoFile(dir, "a.txt", "one\n")
	_ = writeRepoFile(dir, "d/b.txt", "bee\n")
	run("add", ".")
	run("commit", "-q", "-m", "root")
	// The rename commit scores its counts under the new name.
	run("mv", "a.txt", "a-renamed.txt")
	_ = writeRepoFile(dir, "c.txt", "see\n")
	run("add", ".")
	run("commit", "-q", "-m", "rename + add")
	// The merge changeset reads as first-parent's.
	run("checkout", "-qb", "feature")
	_ = writeRepoFile(dir, "d/b.txt", "bee\nv2\n")
	run("add", ".")
	run("commit", "-q", "-m", "side")
	run("checkout", "-q", "main")
	run("merge", "-q", "--no-ff", "-m", "merge feature", "feature")

	b, err := OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	hash := func(rev string) string {
		h, err := b.gitOut(context.Background(), "rev-parse", rev)
		if err != nil {
			t.Fatalf("rev-parse %s: %v", rev, err)
		}
		return h
	}
	root, rename, merge := hash("main~2"), hash("main~1"), hash("main")

	cfRoot, err := b.CommitFiles(context.Background(), root, "")
	if err != nil || len(cfRoot) != 2 {
		t.Fatalf("root changeset = %v, %v; want both seeded files", cfRoot, err)
	}
	for _, f := range cfRoot {
		if f.Mark != "A" || f.Adds < 1 || f.Dels != 0 {
			t.Errorf("root row %v, want A with adds", f)
		}
	}
	cfRename, err := b.CommitFiles(context.Background(), rename, root)
	if err != nil || len(cfRename) != 3 {
		t.Fatalf("rename changeset = %v, %v; want the three rows (--no-renames reads the mv honestly)", cfRename, err)
	}
	var reborn *CommitFile
	for i := range cfRename {
		if cfRename[i].Path == "a-renamed.txt" && cfRename[i].Mark == "A" {
			reborn = &cfRename[i]
		}
	}
	if reborn == nil || reborn.Adds != 1 {
		t.Errorf("the reborn file row missing: %+v", cfRename)
	}
	for i := range cfRename {
		if cfRename[i].Path == "a.txt" && cfRename[i].Mark != "D" {
			t.Errorf("the deleted side = %+v, want D", cfRename[i])
		}
	}
	// The merge answers its first parent, not the branch tip.
	cfMerge, err := b.CommitFiles(context.Background(), merge, hash("main~1"))
	if err != nil || len(cfMerge) != 1 || cfMerge[0].Path != "d/b.txt" || cfMerge[0].Mark != "M" {
		t.Errorf("merge changeset = %v, %v; want exactly the branch's file, first-parent relative", cfMerge, err)
	}

	run("tag", "-a", "-m", "tag v1", "v1", "main~1")
	run("tag", "light", "main~2")
	refs, err := b.RefDecorations(context.Background())
	if err != nil {
		t.Fatalf("refs: %v", err)
	}
	if got := refs[merge]; len(got) != 1 || got[0].Name != "main" || got[0].Kind != RefBranch {
		t.Errorf("the merge's decorations = %v, want main as a branch", got)
	}
	if got := refs[hash("feature")]; len(got) != 1 || got[0].Name != "feature" || got[0].Kind != RefBranch {
		t.Errorf("the branch tip's decorations = %v, want feature", got)
	}
	if got := refs[hash("main~1")]; len(got) != 1 || got[0].Name != "v1" || got[0].Kind != RefTag {
		t.Errorf("main~1's decorations = %v, want v1 as a tag (the annotated tag peeled onto it, once)", got)
	}
	if got := refs[hash("main~2")]; len(got) != 1 || got[0].Name != "light" || got[0].Kind != RefTag {
		t.Errorf("main~2's decorations = %v, want the lightweight tag once", got)
	}
}

// TestGitBackendCommitStaged commits the index, not the worktree.
func TestGitBackendCommitStaged(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	base := "hello world\n"
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if o, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, o)
		}
	}
	run("init", "-q", "--initial-branch=main")
	run("config", "user.name", "Tester")
	run("config", "user.email", "tester@example.com")
	run("config", "commit.gpgsign", "false")
	if err := writeRepoFile(dir, "hello.txt", base); err != nil {
		t.Fatalf("write: %v", err)
	}
	run("add", ".")
	run("commit", "-q", "-m", "initial")

	if err := writeRepoFile(dir, "hello.txt", base+"dirty\n"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	if err := writeRepoFile(dir, "new.txt", "fresh\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	b, err := OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := b.Stage(context.Background(), "new.txt"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := b.CommitStaged(context.Background(), "only the staged one"); err != nil {
		t.Fatalf("commit staged: %v", err)
	}
	commits, err := b.Commits(context.Background(), CommitQuery{Limit: 5})
	if err != nil || len(commits) == 0 || commits[0].Message != "only the staged one" {
		t.Fatalf("commits after CommitStaged = %v, %v", commits, err)
	}
	names, err := exec.Command("git", "-C", dir, "show", "--name-only", "--pretty=format:").CombinedOutput()
	if err != nil {
		t.Fatalf("show: %v", err)
	}
	if !strings.Contains(string(names), "new.txt") || strings.Contains(string(names), "hello.txt") {
		t.Errorf("the staged-only commit touched %q", names)
	}
	staged, unstaged, err := b.Status(context.Background())
	if err != nil || len(staged) != 0 || len(unstaged) != 1 || unstaged[0].Path != "hello.txt" {
		t.Errorf("status after CommitStaged = %+v / %+v, %v", staged, unstaged, err)
	}
}

// TestGitBackendUnbornCommitStaged mirrors the empty-repo branch.
func TestGitBackendUnbornCommitStaged(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if o, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, o)
		}
	}
	run("init", "-q", "--initial-branch=main")
	run("config", "user.name", "Tester")
	run("config", "user.email", "tester@example.com")
	if err := writeWorktreeFile(dir+"/hello.txt", "hello world\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	b, err := OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if branch := mustBranch(t, b); branch != "unborn HEAD" {
		t.Errorf("an unborn HEAD says so: %q", branch)
	}
	if err := b.Stage(context.Background(), "hello.txt"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := b.CommitStaged(context.Background(), "first light"); err != nil {
		t.Fatalf("commit staged on unborn HEAD: %v", err)
	}
	if branch := mustBranch(t, b); branch != "main" {
		t.Errorf("branch after the first commit = %q, want main", branch)
	}
	commits, err := b.Commits(context.Background(), CommitQuery{Limit: 5})
	if err != nil || len(commits) != 1 || commits[0].Message != "first light" {
		t.Fatalf("commits after the first CommitStaged = %v, %v", commits, err)
	}
	staged, unstaged, err := b.Status(context.Background())
	if err != nil || len(staged)+len(unstaged) != 0 {
		t.Errorf("status after the first commit = %+v / %+v, %v", staged, unstaged, err)
	}
}

// TestGitBackendDetached expects the detached hash answer.
func TestGitBackendDetached(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if o, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, o)
		}
	}
	run("init", "-q", "--initial-branch=main")
	run("config", "user.name", "Tester")
	run("config", "user.email", "tester@example.com")
	if err := writeRepoFile(dir, "hello.txt", "hello world\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	run("add", ".")
	run("commit", "-q", "-m", "initial")
	b, err := OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if branch := mustBranch(t, b); branch != "main" {
		t.Fatalf("branch before detach = %q", branch)
	}
	run("checkout", "-q", "--detach")
	hash, err := b.gitOut(context.Background(), "rev-parse", "--short=7", "HEAD")
	if err != nil {
		t.Fatalf("rev-parse: %v", err)
	}
	if branch := mustBranch(t, b); branch != "detached "+hash {
		t.Errorf("detached branch = %q, want detached %s", branch, hash)
	}
}

// TestOpenBackendDetection covers nearest-backend detection.
func TestOpenBackendDetection(t *testing.T) {
	// Pure git.
	gitDir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if o, err := exec.Command("git", append([]string{"-C", gitDir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, o)
		}
	}
	run("init", "-q", "--initial-branch=main")
	b, err := OpenBackend(gitDir)
	if err != nil {
		t.Fatalf("pure git: %v", err)
	}
	if b.Kind() != "git" || filepath.Clean(b.Root()) != filepath.Clean(gitDir) {
		t.Fatalf("pure git = %s/%q", b.Kind(), b.Root())
	}

	// Pure zeta.
	zetaDir := newTestRepo(t)
	b, err = OpenBackend(zetaDir)
	if err != nil {
		t.Fatalf("pure zeta: %v", err)
	}
	if b.Kind() != "zeta" {
		t.Fatalf("pure zeta kind = %s", b.Kind())
	}

	// Neither.
	neitherDir := t.TempDir()
	if _, err := OpenBackend(neitherDir); err == nil ||
		!strings.Contains(err.Error(), "no zeta or git repository") {
		t.Errorf("neither repository: err = %v, want the banner's message", err)
	}

	// Subdirectories climb UP to the worktree root.
	za := newTestRepo(t)
	if err := writeWorktreeFile(za+"/sub/inner.txt", "x\n"); err != nil {
		t.Fatalf("write sub: %v", err)
	}
	b, err = OpenBackend(za + "/sub")
	if err != nil || b.Kind() != "zeta" || filepath.Clean(b.Root()) != filepath.Clean(za) {
		t.Errorf("zeta subdirectory = %v/%s/%q", err, b.Kind(), b.Root())
	}
	ga := t.TempDir()
	run = func(args ...string) {
		t.Helper()
		if o, err := exec.Command("git", append([]string{"-C", ga}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, o)
		}
	}
	run("init", "-q", "--initial-branch=main")
	if err := writeWorktreeFile(ga+"/deep/er/inner.txt", "x\n"); err != nil {
		t.Fatalf("write deep: %v", err)
	}
	b, err = OpenBackend(ga + "/deep/er")
	if err != nil || b.Kind() != "git" || filepath.Clean(b.Root()) != filepath.Clean(ga) {
		t.Errorf("git subdirectory = %v/%s/%q", err, b.Kind(), b.Root())
	}
}

// TestOpenBackendNestedNearestWins prefers the deeper git checkout.
func TestOpenBackendNestedNearestWins(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	zetaRoot := newTestRepo(t)
	nested := filepath.Join(zetaRoot, "proj", "vendor", "lib")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	run := func(args ...string) {
		t.Helper()
		if o, err := exec.Command("git", append([]string{"-C", nested}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, o)
		}
	}
	run("init", "-q", "--initial-branch=main")
	run("config", "user.name", "Tester")
	run("config", "user.email", "tester@example.com")

	b, err := OpenBackend(nested)
	if err != nil {
		t.Fatalf("open nested: %v", err)
	}
	if b.Kind() != "git" {
		t.Errorf("nested open kind = %s, want git (nearest wins)", b.Kind())
	}
	if filepath.Clean(b.Root()) != filepath.Clean(nested) {
		t.Errorf("nested open root = %q, want %q", b.Root(), nested)
	}

	// Opening outside the nested checkout resolves to zeta.
	outside := filepath.Join(zetaRoot, "other")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatalf("mkdir other: %v", err)
	}
	b, err = OpenBackend(outside)
	if err != nil || b.Kind() != "zeta" || filepath.Clean(b.Root()) != filepath.Clean(zetaRoot) {
		t.Errorf("zeta side of the nest = %v/%s/%q", err, b.Kind(), b.Root())
	}
}

// TestOpenBackendSameRootTie prefers zeta at equal depth.
func TestOpenBackendSameRootTie(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := newTestRepo(t) // zeta worktree
	run := func(args ...string) {
		t.Helper()
		if o, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, o)
		}
	}
	run("init", "-q", "--initial-branch=gitmain") // .git lands beside .zeta
	b, err := OpenBackend(dir)
	if err != nil {
		t.Fatalf("open both: %v", err)
	}
	if b.Kind() != "zeta" {
		t.Errorf("both kinds in one directory: kind = %s, want zeta (the written-down tie)", b.Kind())
	}
}

// TestOpenBackendScenarios pins the three detection shapes.
func TestOpenBackendScenarios(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	// The .zeta marker may be a directory.
	za := newTestRepo(t)
	if st, serr := os.Stat(filepath.Join(za, ".zeta")); serr != nil || !st.IsDir() {
		t.Fatalf(".zeta = %v, want a directory", serr)
	}
	b, err := OpenBackend(za)
	if err != nil {
		t.Errorf(".zeta directory form failed to open: %v", err)
	} else if b.Kind() != "zeta" || filepath.Clean(b.Root()) != filepath.Clean(za) {
		t.Errorf(".zeta directory form = %s/%q", b.Kind(), b.Root())
	}

	// A nested git repo resolves to the nearest root.
	parent := t.TempDir()
	run := func(dir string, args ...string) {
		t.Helper()
		if o, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, o)
		}
	}
	run(parent, "init", "-q", "--initial-branch=main")
	run(parent, "config", "user.name", "Tester")
	run(parent, "config", "user.email", "tester@example.com")
	if err := writeWorktreeFile(parent+"/seed.txt", "seed\n"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	run(parent, "add", ".")
	run(parent, "commit", "-qm", "seed")
	child := filepath.Join(parent, "modules", "lib")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatalf("mkdir child: %v", err)
	}
	run(child, "init", "-q", "--initial-branch=main")
	run(child, "config", "user.name", "Tester")
	run(child, "config", "user.email", "tester@example.com")
	b, err = OpenBackend(child)
	if err != nil {
		t.Errorf("git sub-repo failed to open: %v", err)
	} else if b.Kind() != "git" || filepath.Clean(b.Root()) != filepath.Clean(child) {
		t.Errorf("git sub-repo = %s/%q", b.Kind(), b.Root())
	}
	b, err = OpenBackend(filepath.Join(parent, "modules"))
	if err != nil {
		t.Errorf("parent side failed to open: %v", err)
	} else if b.Kind() != "git" || filepath.Clean(b.Root()) != filepath.Clean(parent) {
		t.Errorf("parent side of the sub-repo = %s/%q", b.Kind(), b.Root())
	}

	// A linked worktree's .git pointer resolves to its own root.
	linked := filepath.Join(parent, "twigs", "one")
	run(parent, "worktree", "add", "-q", linked, "-b", "twig")
	b, err = OpenBackend(linked)
	if err != nil {
		t.Errorf("linked worktree failed to open: %v", err)
	} else if b.Kind() != "git" || filepath.Clean(b.Root()) != filepath.Clean(linked) {
		t.Errorf("linked worktree = %s/%q", b.Kind(), b.Root())
	}
}

// TestBackendEditVerbs walks amend, undo, stash and edge errors on both
// kinds.
func TestBackendEditVerbs(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	for _, kind := range []string{"zeta", "git"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			openFresh := func() RepoBackend {
				t.Helper()
				var b RepoBackend
				var err error
				if kind == "zeta" {
					t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
					t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
					b, err = OpenZetaBackend(dir)
				} else {
					b, err = OpenGitBackend(dir)
				}
				if err != nil {
					t.Fatalf("%s open: %v", kind, err)
				}
				return b
			}
			if kind == "git" {
				gitRun(t, dir, "init", "-q", "--initial-branch=main")
				gitRun(t, dir, "config", "user.name", "Tester")
				gitRun(t, dir, "config", "user.email", "tester@example.com")
				gitRun(t, dir, "config", "commit.gpgsign", "false")
			} else {
				// A zeta worktree needs its repository initialized.
				if _, err := zeta.Init(context.Background(), &zeta.InitOptions{Worktree: dir, Branch: "main"}); err != nil {
					t.Fatalf("init: %v", err)
				}
			}
			b := openFresh()
			if !b.CanAmend() || !b.CanUndo() || !b.CanStashCreate() || !b.CanStashDrop() {
				t.Fatalf("capability bits missing: %v %v %v %v",
					b.CanAmend(), b.CanUndo(), b.CanStashCreate(), b.CanStashDrop())
			}

			// Unborn HEAD: the tip edits refuse.
			if err := b.AmendLast(context.Background(), "too soon"); err == nil {
				t.Errorf("amend on unborn HEAD succeeded")
			}
			if err := b.UndoLast(context.Background()); err == nil {
				t.Errorf("undo on unborn HEAD succeeded")
			}

			// The tip: one commit, one file.
			if err := writeRepoFile(dir, "hello.txt", "hello world\nsecond line\n"); err != nil {
				t.Fatalf("write: %v", err)
			}
			if err := b.Stage(context.Background(), "hello.txt"); err != nil {
				t.Fatalf("stage: %v", err)
			}
			if err := b.CommitAll(context.Background(), "initial"); err != nil {
				t.Fatalf("commit: %v", err)
			}

			// The root commit refuses undo; history is read from a fresh backend.
			_ = b.Close()
			b = openFresh()
			if err := b.UndoLast(context.Background()); err == nil {
				t.Errorf("undo on the root commit succeeded")
			}
			ro := commitRowsOfBackend(t, b)
			if len(ro) != 1 || ro[0].Message != "initial" {
				t.Fatalf("history = %+v", ro)
			}

			// The amend rewords the subject with the file set intact.
			if err := writeRepoFile(dir, "more.txt", "more\n"); err != nil {
				t.Fatalf("write more: %v", err)
			}
			if err := b.Stage(context.Background(), "more.txt"); err != nil {
				t.Fatalf("stage more: %v", err)
			}
			if err := b.CommitAll(context.Background(), "second"); err != nil {
				t.Fatalf("commit second: %v", err)
			}
			if kind == "git" {
				// The reword keeps the author.
				gitRun(t, dir, "config", "user.name", "Reworded")
			}
			if err := b.AmendLast(context.Background(), "second, reworded"); err != nil {
				t.Fatalf("amend: %v", err)
			}
			_ = b.Close()
			b = openFresh()
			ro = commitRowsOfBackend(t, b)
			if len(ro) != 2 || ro[0].Message != "second, reworded" || ro[1].Message != "initial" {
				t.Errorf("history after amend = %q / %q", ro[0].Message, ro[1].Message)
			}
			// The file set survives and the tree is clean.
			if body, err := os.ReadFile(dir + "/more.txt"); err != nil || string(body) != "more\n" {
				t.Errorf("the amend lost the file: %v %q", err, body)
			}
			if st, un, err := b.Status(context.Background()); err != nil || len(st)+len(un) != 0 {
				t.Errorf("the amend dirtied the tree: %+v/%+v %v", st, un, err)
			}
			if kind == "git" {
				if names := changedNames(t, dir, "HEAD~1", "HEAD"); len(names) != 1 || names[0] != "more.txt" {
					t.Errorf("the amend moved files: %v", names)
				}
			}
			if kind == "git" {
				if author := gitRun(t, dir, "log", "-1", "--pretty=%an"); author != "Tester" {
					t.Errorf("the amend changed the author: %s", author)
				}
			}

			// UndoLast returns the change to the index and drops history to one.
			if err := b.UndoLast(context.Background()); err != nil {
				t.Fatalf("undo: %v", err)
			}
			_ = b.Close()
			b = openFresh()
			if ro = commitRowsOfBackend(t, b); len(ro) != 1 || ro[0].Message != "initial" {
				t.Errorf("history after undo = %d rows", len(ro))
			}
			st, un, err := b.Status(context.Background())
			if err != nil {
				t.Fatalf("status after undo: %v", err)
			}
			stagedMore := false
			for _, e := range st {
				if e.Path == "more.txt" {
					stagedMore = true
				}
			}
			if !stagedMore || len(st) != 1 || len(un) != 0 {
				t.Errorf("after undo: staged %+v unstaged %+v (want more.txt staged)", st, un)
			}

			// Land the undone change so the stash leg starts clean.
			if err := b.CommitAll(context.Background(), "second"); err != nil {
				t.Fatalf("re-commit: %v", err)
			}
			_ = b.Close()
			b = openFresh()

			// The stash round-trip refuses a clean tree and shows, diffs and drops.
			if err := b.StashCreate(context.Background(), "empty try"); err == nil {
				t.Errorf("stash create on a clean tree succeeded")
			}
			if err := writeRepoFile(dir, "hello.txt", "hello world\nsecond line\nthird\n"); err != nil {
				t.Fatalf("write hello: %v", err)
			}
			// The stash carries the untracked file.
			if err := writeRepoFile(dir, "note.md", "side note\n"); err != nil {
				t.Fatalf("write untracked: %v", err)
			}
			if err := b.StashCreate(context.Background(), "set aside"); err != nil {
				t.Fatalf("stash create: %v", err)
			}
			if st, un, err := b.Status(context.Background()); err != nil || len(st)+len(un) != 0 {
				t.Errorf("the tree did not clean after the stash: %+v/%+v %v", st, un, err)
			}
			_ = b.Close()
			b = openFresh()
			rows, err := b.Stashes(context.Background())
			if err != nil || len(rows) != 1 {
				t.Fatalf("stashes = %d, %v", len(rows), err)
			}
			if d, err := b.StashDiff(context.Background(), 0); err != nil {
				t.Fatalf("stash diff: %v", err)
			} else if _, adds, _, perr := ParseStashPatch(d); perr != nil || adds <= 0 {
				t.Errorf("stash diff has no hunks (%v)", perr)
			}
			// The untracked file rode the stash; read git's own record for it.
			if kind == "git" {
				if names := gitRun(t, dir, "show", "--name-only", "--pretty=format:", "stash@{0}^3"); !strings.Contains(names, "note.md") {
					t.Errorf("the untracked file missed the stash: %q", names)
				}
			}

			// StashDiff parses both stash shapes, with and without untracked
			// files.
			if kind == "git" {
				if err := writeRepoFile(dir, "two.txt", "two\n"); err != nil {
					t.Fatalf("write two: %v", err)
				}
				gitRun(t, dir, "add", "two.txt")
				gitRun(t, dir, "commit", "-q", "-m", "second")
				if err := writeRepoFile(dir, "hello.txt", "tracked-only stash\n"); err != nil {
					t.Fatalf("write tracked stash edit: %v", err)
				}
				gitRun(t, dir, "stash", "push", "-m", "tracked-only")
				if err := writeRepoFile(dir, "three.md", "loose\n"); err != nil {
					t.Fatalf("write loose: %v", err)
				}
				gitRun(t, dir, "stash", "push", "-u", "-m", "with-untracked")
				for _, want := range []string{"hello.txt", "three.md"} {
					d, err := b.StashDiff(context.Background(), 0)
					if err != nil {
						t.Fatalf("%s: stash diff on the -u stash: %v", kind, err)
					}
					if _, adds, dels, perr := ParseStashPatch(d); perr != nil || adds+dels <= 0 {
						t.Fatalf("%s: the -u stash diff has no hunks: %q (%v)", kind, d, perr)
					}
					// After a drop, the tracked-only stash becomes stash@{0} and parses.
					_ = want
				}
				// The untracked section rides the show (-u).
				if d, err := b.StashDiff(context.Background(), 0); err != nil || !strings.Contains(d, "three.md") {
					t.Errorf("%s: the -u stash diff missed the untracked file: %q %v", kind, d, err)
				}
				if err := b.StashDrop(context.Background(), 0); err != nil {
					t.Fatalf("drop -u stash: %v", err)
				}
				if d, err := b.StashDiff(context.Background(), 0); err != nil {
					t.Fatalf("%s: stash diff on the 2-parent stash: %v", kind, err)
				} else if _, adds, dels, perr := ParseStashPatch(d); perr != nil || adds+dels <= 0 {
					t.Errorf("%s: the 2-parent stash diff has no hunks: %q (%v)", kind, d, perr)
				}
			}
			// Drop the shape-B stash so the tail reads an empty stash ref.
			if err := b.StashDrop(context.Background(), 0); err != nil {
				t.Fatalf("stash drop: %v", err)
			}
			if kind == "git" {
				// The git subtest pushed two extra shapes.
				if err := b.StashDrop(context.Background(), 0); err != nil {
					t.Fatalf("set-aside drop: %v", err)
				}
			}
			_ = b.Close()
			b = openFresh()
			if rows, err := b.Stashes(context.Background()); err != nil || len(rows) != 0 {
				t.Errorf("stashes after drop = %d (%v): %+v %q", len(rows), err, rows, gitRun(t, dir, "stash", "list"))
			}
			ro = commitRowsOfBackend(t, b)
			// The git subtest added one more commit for the second shape.
			wantRows := 2
			if kind == "git" {
				wantRows = 3
			}
			if len(ro) != wantRows || ro[0].Message != "second" {
				t.Errorf("history after the batch = %d rows (want %d), tip %q", len(ro), wantRows, ro[0].Message)
			}
			_ = b.Close()
		})
	}
}

// TestGitStashShowDowngrade replays an old git's -u refusal and cache.
func TestGitStashShowDowngrade(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := scratchGitRepo(t, map[string]string{"hello.txt": "hello\n"})
	if err := writeRepoFile(dir, "hello.txt", "hello, tracked edit\n"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	if err := writeRepoFile(dir, "loose.md", "loose\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	// The mixed shape: tracked edit plus loose untracked file.
	gitRun(t, dir, "stash", "push", "-u", "-m", "with-untracked")

	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatalf("real git: %v", err)
	}
	shimDir := t.TempDir()
	shim := "#!/bin/sh\n" +
		"for a in \"$@\"; do\n" +
		"\tif [ \"$a\" = \"-u\" ]; then\n" +
		"\t\techo refused >> __COUNT__\n" +
		"\t\techo 'error: unknown switch u' >&2\n" +
		"\t\texit 128\n" +
		"\tfi\n" +
		"done\n" +
		"exec __REALGIT__ \"$@\"\n"
	shim = strings.ReplaceAll(shim, "__COUNT__", shimDir+"/count")
	shim = strings.ReplaceAll(shim, "__REALGIT__", realGit)
	shimPath := shimDir + "/git"
	if err := os.WriteFile(shimPath, []byte(shim), 0o755); err != nil {
		t.Fatalf("shim: %v", err)
	}

	b, err := OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	b.gitBin = shimPath
	if b.stashShowU != nil {
		t.Fatalf("the cache did not start unknown")
	}

	d, err := b.StashDiff(context.Background(), 0)
	t.Logf("CALL1 err=%v len=%d downgraded=%v", err, len(d), b.stashShowU != nil && !*b.stashShowU)
	if err != nil {
		t.Fatalf("call1: %v", err)
	}
	if _, adds, dels, perr := ParseStashPatch(d); perr != nil || adds+dels <= 0 {
		t.Fatalf("call1: the fallback diff has no hunks (%v)", perr)
	}
	// One refusal: the -u form was tried exactly once.
	cnt, rerr := os.ReadFile(shimDir + "/count")
	if rerr != nil || strings.Count(string(cnt), "refused") != 1 {
		t.Fatalf("the shim refused %d times (read %v)", strings.Count(string(cnt), "refused"), rerr)
	}

	// The cached downgrade keeps the second call off -u.
	d2, err2 := b.StashDiff(context.Background(), 0)
	t.Logf("CALL2 err=%v len=%d", err2, len(d2))
	if err2 != nil {
		t.Fatalf("call2: %v", err2)
	}
	cnt2, rerr := os.ReadFile(shimDir + "/count")
	if rerr != nil || strings.Count(string(cnt2), "refused") != 1 {
		t.Fatalf("the -u form was retried after the cache (shim file %q, %v)", string(cnt2), rerr)
	}
	if _, adds, dels, perr := ParseStashPatch(d2); perr != nil || adds+dels <= 0 {
		t.Fatalf("call2: the fallback diff has no hunks (%v)", perr)
	}
}

func TestGitUpstreamStatusAndBranchTips(t *testing.T) {
	dir := syncGitRepo(t)
	b, err := OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()

	upstream, uerr := b.UpstreamStatus(context.Background())
	if uerr != nil {
		t.Fatalf("upstream: %v", uerr)
	}
	if !upstream.Configured() || upstream.Name != "origin/main" || upstream.Ahead != 1 || upstream.Behind != 1 {
		t.Fatalf("upstream = %q %d/%d ok=%v, want origin/main 1/1", upstream.Name, upstream.Ahead, upstream.Behind, upstream.Configured())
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

	// A branch with no upstream stays silent (ok=false), never a fake
	// zero pair.
	gitRun(t, dir, "checkout", "-q", "older")
	if up, uerr := b.UpstreamStatus(context.Background()); uerr != nil || up.Configured() {
		t.Fatalf("older has no upstream; the backend invented one")
	}
}

// TestWriteFileChecked pins the save baseline: a matching stamp writes,
// a moved one refuses and leaves the file alone, and MissingStamp is
// its own expectation.
func TestWriteFileChecked(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	for _, kind := range []string{"zeta", "git"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			if kind == "zeta" {
				if _, err := zeta.Init(context.Background(), &zeta.InitOptions{Worktree: dir, Branch: "main"}); err != nil {
					t.Fatalf("init: %v", err)
				}
			} else {
				gitRun(t, dir, "init", "-q", "--initial-branch=main")
			}
			var b RepoBackend
			var err error
			if kind == "zeta" {
				b, err = OpenZetaBackend(dir)
			} else {
				b, err = OpenGitBackend(dir)
			}
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			t.Cleanup(func() { _ = b.Close() })
			ctx := context.Background()

			if err := writeRepoFile(dir, "note.txt", "first\n"); err != nil {
				t.Fatal(err)
			}
			stamp := Stamp([]byte("first\n"))
			if err := b.WriteFileChecked(ctx, "note.txt", []byte("second\n"), stamp); err != nil {
				t.Fatalf("matching stamp: %v", err)
			}
			if body, err := os.ReadFile(filepath.Join(dir, "note.txt")); err != nil || string(body) != "second\n" {
				t.Fatalf("write landed %q, %v", body, err)
			}

			if err := b.WriteFileChecked(ctx, "note.txt", []byte("third\n"), stamp); !errors.Is(err, ErrFileChanged) {
				t.Fatalf("moved stamp = %v, want ErrFileChanged", err)
			}
			if body, err := os.ReadFile(filepath.Join(dir, "note.txt")); err != nil || string(body) != "second\n" {
				t.Fatalf("refused write touched the file: %q, %v", body, err)
			}

			if err := b.WriteFileChecked(ctx, "new.txt", []byte("new\n"), MissingStamp); err != nil {
				t.Fatalf("missing baseline: %v", err)
			}
			if err := b.WriteFileChecked(ctx, "new.txt", []byte("again\n"), MissingStamp); !errors.Is(err, ErrFileChanged) {
				t.Fatalf("existing file with MissingStamp = %v, want ErrFileChanged", err)
			}
			if err := b.WriteFileChecked(ctx, "ghost.txt", []byte("ghost\n"), Stamp([]byte("ghost\n"))); !errors.Is(err, ErrFileChanged) {
				t.Fatalf("absent file with a hash stamp = %v, want ErrFileChanged", err)
			}
		})
	}
}
