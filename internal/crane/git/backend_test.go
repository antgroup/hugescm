package git

// backend_test.go covers repository backends, sync and PTY sizing.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui/shader"

	"github.com/antgroup/hugescm/modules/plumbing"
	"github.com/antgroup/hugescm/pkg/zeta"
)

// mustBranch reads Branch for tests: the unborn/detached names are
// values, so only a genuine read failure fails the test.
func mustBranch(t *testing.T, b RepoBackend) string {
	t.Helper()
	name, err := b.Branch(context.Background())
	if err != nil {
		t.Fatalf("branch: %v", err)
	}
	return name
}

func TestParsePorcelainZ(t *testing.T) {
	z := "\x00"
	out := "M  staged.go" + z + " M modified.go" + z + "?? untracked.go" + z +
		"A  added.go" + z + "D  gone.go" + z +
		"R  new.go" + z + "old.go" + z + "AM mixed.go" + z + "MM twice.go" + z
	staged, unstaged := splitPorcelainEntries(parsePorcelainZ(out))
	if len(staged) != 6 {
		t.Fatalf("staged = %d, want 6: %+v", len(staged), staged)
	}
	if len(unstaged) != 4 {
		t.Fatalf("unstaged = %d, want 4: %+v", len(unstaged), unstaged)
	}
	if staged[3].Path != "new.go" || staged[3].Marks != "R " || staged[3].Orig != "old.go" {
		t.Errorf("rename row = %+v", staged[3])
	}
	// Paths with spaces round-trip unquoted through -z.
	quoted := "R  renamed space.txt" + z + "plain space.txt"
	rz := parsePorcelainZ(quoted)
	if len(rz) != 1 || rz[0].Path != "renamed space.txt" || rz[0].Orig != "plain space.txt" {
		t.Errorf("quoted rename parsed = %+v", rz)
	}
	// Non-ASCII names survive: -z never quotes or octal-escapes.
	cjk := "?? 日本語.txt"
	if got := parsePorcelainZ(cjk); len(got) != 1 || got[0].Path != "日本語.txt" {
		t.Errorf("cjk path parsed = %+v", got)
	}
	if unstaged[0].Path != "modified.go" || unstaged[1].Path != "untracked.go" {
		t.Errorf("unstaged rows = %+v", unstaged)
	}
}

// TestWriteFileRooted pins the save primitive: the mode survives, a
// symlink keeps pointing at its target, escapes are refused and no temp
// file is left behind.
func TestWriteFileRooted(t *testing.T) {
	dir := t.TempDir()
	tool := filepath.Join(dir, "tool.sh")
	if err := os.WriteFile(tool, []byte("old\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeFileRooted(dir, "tool.sh", []byte("new\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	if body, err := os.ReadFile(tool); err != nil || string(body) != "new\n" {
		t.Fatalf("write left %q, %v", body, err)
	}
	if info, err := os.Stat(tool); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("mode after write = %v, %v; want 0755", info.Mode(), err)
	}
	// A symlink keeps its meaning: the target takes the content.
	target := filepath.Join(dir, "real.txt")
	if err := os.WriteFile(target, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.txt")
	if err := os.Symlink("real.txt", link); err != nil {
		t.Skipf("symlinks unsupported here: %v", err)
	}
	if err := writeFileRooted(dir, "link.txt", []byte("two\n")); err != nil {
		t.Fatalf("write link: %v", err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the symlink became a regular file: %v, %v", info.Mode(), err)
	}
	if body, err := os.ReadFile(target); err != nil || string(body) != "two\n" {
		t.Errorf("the symlink target = %q, %v; want two", body, err)
	}
	// A symlink whose target leaves the repository is refused.
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "out-link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := writeFileRooted(dir, "out-link.txt", []byte("x")); err == nil {
		t.Error("an outward symlink was written through")
	}
	if body, err := os.ReadFile(outside); err != nil || string(body) != "keep\n" {
		t.Errorf("the outside target changed: %q, %v", body, err)
	}
	if err := writeFileRooted(dir, "../escape.txt", []byte("x")); err == nil {
		t.Error("a parent escape was accepted")
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if strings.Contains(e.Name(), ".crane-") {
			t.Errorf("a temp file survived: %s", e.Name())
		}
	}
}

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

// TestWorktreeReadRejectsEscape keeps repo-relative reads inside root.
func TestWorktreeReadRejectsEscape(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"a.txt": "one\n"})
	b, err := OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	if _, _, _, _, _, err := b.ReadBlobAt(context.Background(), "", "../outside.txt", 1<<20); err == nil {
		t.Error("ReadBlobAt read outside the repository")
	}
	if _, _, _, _, err := b.ReadRawAt(context.Background(), "", "../outside.txt", 1<<20); err == nil {
		t.Error("ReadRawAt read outside the repository")
	}
	if _, _, _, _, _, err := b.ReadBlobAt(context.Background(), "", "/etc/passwd", 1<<20); err == nil {
		t.Error("an absolute path was accepted")
	}
}

// TestParseGitLog reads framed commit records.
func TestParseGitLog(t *testing.T) {
	q := func(b byte) string { return string(rune(b)) }
	out := "h1" + q(0x1f) + "" + q(0x1f) + "Ada" + q(0x1f) + "1700000000" +
		q(0x1f) + "first" + q(0x1f) + "body one" + q(0x1e) +
		"h2" + q(0x1f) + "h1" + q(0x1f) + "Bob" + q(0x1f) + "1700010000" +
		q(0x1f) + "second" + q(0x1e)
	rows := parseGitLog(out)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if rows[0].Hash != "h1" || rows[0].Author != "Ada" || rows[0].Message != "first" || rows[0].Body != "body one" {
		t.Errorf("row 0 = %+v", rows[0])
	}
	if len(rows[1].Parents) != 1 || rows[1].Parents[0] != "h1" {
		t.Errorf("row 1 parents = %+v", rows[1].Parents)
	}
	if rows[1].When.Unix() != 1700010000 {
		t.Errorf("row 1 when = %v", rows[1].When)
	}
}

func TestParseGitStashes(t *testing.T) {
	q := func(b byte) string { return string(rune(b)) }
	out := "stash@{0}" + q(0x1f) + "abc123" + q(0x1f) + "WIP first" + q(0x1f) + "Ada" +
		q(0x1f) + "1700000000" + q(0x1e)
	rows := parseGitStashes(out)
	if len(rows) != 1 || rows[0].Index != 0 || rows[0].HashHex != "abc123" || rows[0].Message != "WIP first" {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[0].When.Unix() != 1700000000 {
		t.Errorf("when = %v", rows[0].When)
	}
}

func TestSplitSubject(t *testing.T) {
	if s, b := splitSubject("subject\n\nbody"); s != "subject" || b != "body" {
		t.Errorf("splitSubject = %q / %q", s, b)
	}
	if _, b := splitSubject("subject"); b != "" {
		t.Errorf("no-body split = %q", b)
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
	wOld, wMiss, wBin, wTr, wSize, err := b.ReadBlobAt(context.Background(), "", "hello.txt", 1<<20)
	if err != nil || wMiss || wBin || wTr {
		t.Fatalf("worktree blob: missing=%v bin=%v tr=%v size=%d err=%v", wMiss, wBin, wTr, wSize, err)
	}
	if string(wOld) != "hello world\nsecond line\nthird line\n" {
		t.Fatalf("worktree blob = %q", wOld)
	}
	iOld, iMiss, _, _, iSize, err := b.ReadBlobAt(context.Background(), ":0:", "hello.txt", 1<<20)
	if err != nil || iMiss || iSize == 0 {
		t.Fatalf("index blob: missing=%v size=%d err=%v", iMiss, iSize, err)
	}
	hOld, _, _, _, hSize, err := b.ReadBlobAt(context.Background(), "HEAD", "hello.txt", 1<<20)
	if err != nil || hSize == 0 {
		t.Fatalf("HEAD blob: %v", err)
	}
	if string(iOld) != string(hOld) {
		t.Errorf("before staging, the index side must equal HEAD's blob:\n %q vs %q", iOld, hOld)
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

// assertStagedDiscard checks Discard(path, true) on a backend: a staged
// edit loses both sides, a staged addition leaves the worktree too, and
// a staged deletion comes back from HEAD.
func assertStagedDiscard(t *testing.T, b RepoBackend, dir, base string) {
	t.Helper()
	path := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	statusHas := func(p string) bool {
		staged, unstaged, err := b.Status(context.Background())
		if err != nil {
			t.Fatalf("status: %v", err)
		}
		for _, sec := range [][]FileEntry{staged, unstaged} {
			for _, e := range sec {
				if e.Path == p {
					return true
				}
			}
		}
		return false
	}
	// A staged edit: the worktree and the index both return to HEAD.
	if err := writeRepoFile(dir, "hello.txt", base+"staged edit\n"); err != nil {
		t.Fatalf("write staged edit: %v", err)
	}
	if err := b.Stage(context.Background(), "hello.txt"); err != nil {
		t.Fatalf("stage edit: %v", err)
	}
	if err := b.Discard(context.Background(), "hello.txt", "", true); err != nil {
		t.Fatalf("discard staged edit: %v", err)
	}
	if body, err := os.ReadFile(path("hello.txt")); err != nil || string(body) != base {
		t.Errorf("staged edit discard left %q, %v; want %q", body, err, base)
	}
	if statusHas("hello.txt") {
		t.Errorf("the staged edit survived the discard")
	}
	// A staged addition: discard deletes the worktree copy too.
	if err := writeRepoFile(dir, "added.txt", "added\n"); err != nil {
		t.Fatalf("write addition: %v", err)
	}
	if err := b.Stage(context.Background(), "added.txt"); err != nil {
		t.Fatalf("stage addition: %v", err)
	}
	if err := b.Discard(context.Background(), "added.txt", "", true); err != nil {
		t.Fatalf("discard staged addition: %v", err)
	}
	if _, err := os.Stat(path("added.txt")); !os.IsNotExist(err) {
		t.Errorf("the staged addition kept its worktree copy: %v", err)
	}
	if statusHas("added.txt") {
		t.Errorf("the staged addition survived the discard")
	}
	// A staged deletion: discard restores the HEAD copy.
	if err := os.Remove(path("hello.txt")); err != nil {
		t.Fatalf("remove tracked file: %v", err)
	}
	if err := b.Stage(context.Background(), "hello.txt"); err != nil {
		t.Fatalf("stage deletion: %v", err)
	}
	if staged, _, err := b.Status(context.Background()); err != nil || len(staged) != 1 || staged[0].Marks[0] != 'D' {
		t.Fatalf("status before the deletion discards = %+v, %v", staged, err)
	}
	if err := b.Discard(context.Background(), "hello.txt", "", true); err != nil {
		t.Fatalf("discard staged deletion: %v", err)
	}
	if body, err := os.ReadFile(path("hello.txt")); err != nil || string(body) != base {
		t.Errorf("staged deletion discard left %q, %v; want %q", body, err, base)
	}
	if statusHas("hello.txt") {
		t.Errorf("the staged deletion survived the discard")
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

func writeRepoFile(dir, name, content string) error {
	return osWriteFile(dir, name, content)
}

// osWriteFile writes a file inside the repo worktree.
func osWriteFile(dir, name, content string) error {
	return writeWorktreeFile(dir+"/"+name, content)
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
	if got := refs[merge]; len(got) != 1 || got[0] != "main" {
		t.Errorf("the merge's decorations = %v, want main", got)
	}
	if got := refs[hash("feature")]; len(got) != 1 || got[0] != "feature" {
		t.Errorf("the branch tip's decorations = %v, want feature", got)
	}
	if got := refs[hash("main~1")]; len(got) != 1 || got[0] != "v1" {
		t.Errorf("main~1's decorations = %v, want v1 (the annotated tag peeled onto it, once)", got)
	}
	if got := refs[hash("main~2")]; len(got) != 1 || got[0] != "light" {
		t.Errorf("main~2's decorations = %v, want the lightweight tag once", got)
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
	if got := refs[tip.Hash]; len(got) != 1 || got[0] != "main" {
		t.Errorf("tip decorations = %v, want main", got)
	}
}

// TestShaderCompileSmoke compiles a fragment shader for every backend.
func TestShaderCompileSmoke(t *testing.T) {
	src := `package main

func Fragment(dst vec4, pos vec2) vec4 {
	v := 0.5 + 0.5*sin(pos.y/8)
	return vec4(v, v, v, 1)
}
`
	if _, err := shader.Compile(src); err != nil {
		t.Fatalf("compile: %v", err)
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
	wNew, wMiss, _, _, _, err := b.ReadBlobAt(context.Background(), "", "hello.txt", 1<<20)
	if err != nil || wMiss {
		t.Fatalf("worktree blob after CommitStaged: %v", err)
	}
	if !strings.Contains(string(wNew), "third") {
		t.Errorf("hello's edit left the worktree altered: %q", wNew)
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

// commitRowsOfBackend reads the tip history.
func commitRowsOfBackend(t *testing.T, b RepoBackend) []CommitRow {
	t.Helper()
	rows, err := b.Commits(context.Background(), CommitQuery{Limit: 10})
	if err != nil {
		t.Fatalf("%s: commits: %v", b.Kind(), err)
	}
	return rows
}

// changedNames is git's own word on what a range moved.
func changedNames(t *testing.T, dir, from, to string) []string {
	t.Helper()
	out := gitRun(t, dir, "diff", "--name-only", from, to)
	return strings.Split(strings.TrimSpace(out), "\n")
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

// TestCreateBranchBothBackends cuts and switches, carrying dirt.
func TestCreateBranchBothBackends(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	for _, kind := range []string{"zeta", "git"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			run := func(args ...string) {
				t.Helper()
				if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v\n%s", args, err, out)
				}
			}
			if kind == "zeta" {
				t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
				t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tester@example.com")
				dir = newTestRepo(t)
			} else {
				run("init", "-q", "--initial-branch=main")
				run("config", "user.name", "Tester")
				run("config", "user.email", "tester@example.com")
			}
			if err := writeRepoFile(dir, "hello.txt", "hello\n"); err != nil {
				t.Fatalf("write: %v", err)
			}
			var b RepoBackend
			var err error
			if kind == "zeta" {
				b, err = OpenZetaBackend(dir)
			} else {
				b, err = OpenGitBackend(dir)
			}
			if err != nil {
				t.Fatalf("open %s: %v", kind, err)
			}
			defer b.Close()
			if err := b.Stage(context.Background(), "hello.txt"); err != nil {
				t.Fatalf("stage: %v", err)
			}
			if err := b.CommitStaged(context.Background(), "initial"); err != nil {
				t.Fatalf("commit: %v", err)
			}
			// A dirty file the create must carry, not stash.
			if err := writeRepoFile(dir, "dirty.txt", "keep me\n"); err != nil {
				t.Fatalf("dirty write: %v", err)
			}
			if err := b.CreateBranch(context.Background(), "topic"); err != nil {
				t.Fatalf("%s: create: %v", kind, err)
			}
			if got := mustBranch(t, b); got != "topic" {
				t.Errorf("%s: branch after create = %q, want topic", kind, got)
			}
			list, err := b.BranchList(context.Background())
			if err != nil {
				t.Fatalf("%s: branch list: %v", kind, err)
			}
			has := func(names []string, want string) bool {
				return slices.Contains(names, want)
			}
			if !has(list, "topic") || !has(list, "main") {
				t.Errorf("%s: branches = %v, want main and topic", kind, list)
			}
			_, unstaged, err := b.Status(context.Background())
			if err != nil {
				t.Fatalf("%s: status: %v", kind, err)
			}
			carried := false
			for _, f := range unstaged {
				if f.Path == "dirty.txt" {
					carried = true
				}
			}
			if !carried {
				t.Errorf("%s: the dirty file did not carry over: %+v", kind, unstaged)
			}
			// The duplicate is the backend's error, not a silent success.
			if err := b.CreateBranch(context.Background(), "topic"); err == nil {
				t.Errorf("%s: creating an existing branch returned nil", kind)
			}
			if err := b.CheckoutBranch(context.Background(), "main"); err != nil {
				t.Fatalf("%s: back to main: %v", kind, err)
			}
			if got := mustBranch(t, b); got != "main" {
				t.Errorf("%s: branch after switching back = %q, want main", kind, got)
			}
		})
	}
}

// TestReadRawAtBothBackends pins the raw media feed.
func TestReadRawAtBothBackends(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	for _, kind := range []string{"zeta", "git"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			run := func(args ...string) {
				t.Helper()
				if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v\n%s", args, err, out)
				}
			}
			if kind == "zeta" {
				t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
				t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tester@example.com")
				dir = newTestRepo(t)
			} else {
				run("init", "-q", "--initial-branch=main")
				run("config", "user.name", "Tester")
				run("config", "user.email", "tester@example.com")
			}
			binary := []byte("PNG\x00\x01\x02payload")
			if err := os.WriteFile(filepath.Join(dir, "blob.bin"), binary, 0o644); err != nil {
				t.Fatalf("write binary: %v", err)
			}
			if err := writeRepoFile(dir, "hello.txt", "hello world\n"); err != nil {
				t.Fatalf("write text: %v", err)
			}
			var b RepoBackend
			var err error
			if kind == "zeta" {
				b, err = OpenZetaBackend(dir)
			} else {
				b, err = OpenGitBackend(dir)
			}
			if err != nil {
				t.Fatalf("open %s: %v", kind, err)
			}
			defer b.Close()
			if err := b.Stage(context.Background(), "blob.bin"); err != nil {
				t.Fatalf("stage binary: %v", err)
			}
			if err := b.Stage(context.Background(), "hello.txt"); err != nil {
				t.Fatalf("stage text: %v", err)
			}
			if err := b.CommitStaged(context.Background(), "media"); err != nil {
				t.Fatalf("commit: %v", err)
			}

			// The worktree bytes: NULs survive, no sniff.
			got, miss, cut, size, err := b.ReadRawAt(context.Background(), "", "blob.bin", 1<<20)
			if err != nil || miss || cut {
				t.Fatalf("worktree raw: miss=%v cut=%v err=%v", miss, cut, err)
			}
			if !bytes.Equal(got, binary) || size != int64(len(binary)) {
				t.Errorf("%s: worktree raw = %q size %d, want bytes %q", kind, got, size, binary)
			}
			// HEAD's copy is the same bytes.
			got, miss, cut, _, err = b.ReadRawAt(context.Background(), "HEAD", "blob.bin", 1<<20)
			if err != nil || miss || cut || !bytes.Equal(got, binary) {
				t.Errorf("%s: HEAD raw = %q miss=%v cut=%v err=%v", kind, got, miss, cut, err)
			}
			// Text is not sniffed or dropped.
			got, _, _, _, err = b.ReadRawAt(context.Background(), "", "hello.txt", 1<<20)
			if err != nil || string(got) != "hello world\n" {
				t.Errorf("%s: text raw = %q err=%v", kind, got, err)
			}
			// The worktree keeps a labeled head; HEAD stays all-or-nothing.
			head, miss, cut, full, err := b.ReadRawAt(context.Background(), "", "hello.txt", 4)
			if err != nil || miss || !cut || string(head) != "hell" || full != int64(len("hello world\n")) {
				t.Errorf("%s: worktree head = %q miss=%v cut=%v full=%d err=%v", kind, head, miss, cut, full, err)
			}
			body, miss, cut, full, err := b.ReadRawAt(context.Background(), "HEAD", "hello.txt", 4)
			if err != nil || miss || !cut || body != nil || full != int64(len("hello world\n")) {
				t.Errorf("%s: HEAD over-cap = %q miss=%v cut=%v full=%d err=%v", kind, body, miss, cut, full, err)
			}
			// A missing side is not an error.
			if _, miss, _, _, err := b.ReadRawAt(context.Background(), "HEAD", "nope.bin", 1<<20); err != nil || !miss {
				t.Errorf("%s: missing side miss=%v err=%v", kind, miss, err)
			}
		})
	}
}

// TestStageLinesBothBackends pins line-level staging on both kinds.
func TestStageLinesBothBackends(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	for _, kind := range []string{"zeta", "git"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			run := func(args ...string) {
				t.Helper()
				if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v\n%s", args, err, out)
				}
			}
			if kind == "zeta" {
				t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
				t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tester@example.com")
				dir = newTestRepo(t)
			} else {
				run("init", "-q", "--initial-branch=main")
				run("config", "user.name", "Tester")
				run("config", "user.email", "tester@example.com")
			}
			if err := writeRepoFile(dir, "hello.txt", "alpha\nbravo\ncharlie\n"); err != nil {
				t.Fatalf("write: %v", err)
			}
			var b RepoBackend
			var err error
			if kind == "zeta" {
				b, err = OpenZetaBackend(dir)
			} else {
				b, err = OpenGitBackend(dir)
			}
			if err != nil {
				t.Fatalf("open %s: %v", kind, err)
			}
			defer b.Close()
			// The base commit goes through the backend; the file is staged first.
			if err := b.Stage(context.Background(), "hello.txt"); err != nil {
				t.Fatalf("stage: %v", err)
			}
			if err := b.CommitStaged(context.Background(), "initial"); err != nil {
				t.Fatalf("commit: %v", err)
			}
			// The worktree edit: one changed line plus two insertions.
			if err := writeRepoFile(dir, "hello.txt", "alpha\nBRAVO\ninsert one\ninsert two\ncharlie\ndelta\n"); err != nil {
				t.Fatalf("edit: %v", err)
			}

			// Staging one new-side line leaves the insertions out.
			if err := b.StageLines(context.Background(), "hello.txt", true, 1, 1); err != nil {
				t.Fatalf("stage new side: %v", err)
			}
			idxC, idxMiss, _, _, _, err := b.ReadBlobAt(context.Background(), ":0:", "hello.txt", 1<<20)
			if err != nil || idxMiss {
				t.Fatalf("index read: %v", err)
			}
			if got := string(idxC); got != "alpha\nBRAVO\ncharlie\n" {
				t.Errorf("%s: the single-line stage wrote %q, want %q", kind, got, "alpha\nBRAVO\ncharlie\n")
			}

			// Staging the two insertions lands them between BRAVO and charlie.
			if err := b.StageLines(context.Background(), "hello.txt", true, 2, 3); err != nil {
				t.Fatalf("stage insertions: %v", err)
			}
			idxC, _, _, _, _, err = b.ReadBlobAt(context.Background(), ":0:", "hello.txt", 1<<20)
			if err != nil {
				t.Fatalf("index read: %v", err)
			}
			if got := string(idxC); got != "alpha\nBRAVO\ninsert one\ninsert two\ncharlie\n" {
				t.Errorf("%s: the insertion stage wrote %q", kind, got)
			}

			// An old-side deletion drops exactly the picked index lines.
			if err := b.StageLines(context.Background(), "hello.txt", false, 1, 1); err != nil {
				t.Fatalf("stage old side: %v", err)
			}
			idxC, _, _, _, _, err = b.ReadBlobAt(context.Background(), ":0:", "hello.txt", 1<<20)
			if err != nil {
				t.Fatalf("index read: %v", err)
			}
			if got := string(idxC); got != "alpha\ninsert one\ninsert two\ncharlie\n" {
				t.Errorf("%s: the old-side deletion wrote %q", kind, got)
			}

			// The binary guard: a NUL-carrying worktree file refuses.
			if err := writeRepoFile(dir, "blob.bin", "PNG\x00payload"); err != nil {
				t.Fatalf("write binary: %v", err)
			}
			if err := b.StageLines(context.Background(), "blob.bin", true, 0, 0); err == nil {
				t.Errorf("%s: binary content staged by lines", kind)
			}

			// The gone-worktree guard.
			if err := os.Remove(dir + "/hello.txt"); err != nil {
				t.Fatalf("remove: %v", err)
			}
			if err := b.StageLines(context.Background(), "hello.txt", true, 0, 0); err == nil {
				t.Errorf("%s: a deleted worktree file staged by lines", kind)
			}
		})
	}
}

// gitRunEnv is gitRun with extra environment — the ordered commits
// below need deterministic committer dates (same-second tips made the
// recent-first assertion a coin flip).
func gitRunEnv(t *testing.T, dir string, env []string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestGitUpstreamStatusAndBranchTips(t *testing.T) {
	dir := syncGitRepo(t)
	b, err := OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()

	upstream, ahead, behind, ok, uerr := b.UpstreamStatus(context.Background())
	if uerr != nil {
		t.Fatalf("upstream: %v", uerr)
	}
	if !ok || upstream != "origin/main" || ahead != 1 || behind != 1 {
		t.Fatalf("upstream = %q %d/%d ok=%v, want origin/main 1/1", upstream, ahead, behind, ok)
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
	if _, _, _, ok, uerr := b.UpstreamStatus(context.Background()); uerr != nil || ok {
		t.Fatalf("older has no upstream; the backend invented one")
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

	upstream, ahead, behind, ok, uerr := b.UpstreamStatus(context.Background())
	if uerr != nil {
		t.Fatalf("upstream: %v", uerr)
	}
	if !ok || upstream != "origin/main" || ahead != 1 || behind != 0 {
		t.Fatalf("zeta upstream = %q %d/%d ok=%v, want origin/main 1/0", upstream, ahead, behind, ok)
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

// TestBlameLineBothKinds pins the inline blame verb: a committed line
// names its commit on both backends, an unsaved edit is Uncommitted,
// and an inserted line does not shift the lines below it.
func TestBlameLineBothKinds(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	for _, kind := range []string{"zeta", "git"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			if kind == "zeta" {
				t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
				t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tester@example.com")
				if _, err := zeta.Init(context.Background(), &zeta.InitOptions{Worktree: dir, Branch: "main"}); err != nil {
					t.Fatalf("init: %v", err)
				}
			} else {
				gitRun(t, dir, "init", "-q", "--initial-branch=main")
				gitRun(t, dir, "config", "user.name", "Tester")
				gitRun(t, dir, "config", "user.email", "tester@example.com")
				gitRun(t, dir, "config", "commit.gpgsign", "false")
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

			const text = "one\ntwo\nthree\n"
			if err := writeRepoFile(dir, "blame.txt", text); err != nil {
				t.Fatal(err)
			}
			if err := b.Stage(context.Background(), "blame.txt"); err != nil {
				t.Fatalf("stage: %v", err)
			}
			if err := b.CommitAll(context.Background(), "first commit"); err != nil {
				t.Fatalf("commit: %v", err)
			}

			committed, err := b.BlameLine(context.Background(), "blame.txt", 0, []byte(text))
			if err != nil {
				t.Fatalf("blame committed: %v", err)
			}
			if committed.Uncommitted || committed.Author != "Tester" || committed.Summary != "first commit" || committed.Hash == "" {
				t.Fatalf("committed line = %+v", committed)
			}

			dirty, err := b.BlameLine(context.Background(), "blame.txt", 1, []byte("one\nTWO\nthree\n"))
			if err != nil {
				t.Fatalf("blame dirty: %v", err)
			}
			if !dirty.Uncommitted {
				t.Fatalf("edited line = %+v, want Uncommitted", dirty)
			}

			shifted, err := b.BlameLine(context.Background(), "blame.txt", 2, []byte("zero\none\ntwo\nthree\n"))
			if err != nil {
				t.Fatalf("blame shifted: %v", err)
			}
			if shifted.Uncommitted || shifted.Hash != committed.Hash {
				t.Fatalf("shifted line = %+v, want the same commit as line 0", shifted)
			}

			if phantom, err := b.BlameLine(context.Background(), "blame.txt", 3, []byte(text)); err != nil || phantom != (BlameLine{}) {
				t.Fatalf("phantom line = %+v, %v", phantom, err)
			}

			if err := writeRepoFile(dir, "new.txt", "local\n"); err != nil {
				t.Fatal(err)
			}
			local, err := b.BlameLine(context.Background(), "new.txt", 0, []byte("local\n"))
			if err != nil {
				t.Fatalf("blame untracked: %v", err)
			}
			if !local.Uncommitted {
				t.Fatalf("untracked line = %+v, want Uncommitted", local)
			}

			// A staged-new file has no HEAD line yet: it is local, not
			// a blame failure.
			if err := writeRepoFile(dir, "staged.txt", "staged\n"); err != nil {
				t.Fatal(err)
			}
			if err := b.Stage(context.Background(), "staged.txt"); err != nil {
				t.Fatalf("stage new: %v", err)
			}
			staged, err := b.BlameLine(context.Background(), "staged.txt", 0, []byte("staged\n"))
			if err != nil {
				t.Fatalf("blame staged-new: %v", err)
			}
			if !staged.Uncommitted {
				t.Fatalf("staged-new line = %+v, want Uncommitted", staged)
			}
		})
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
