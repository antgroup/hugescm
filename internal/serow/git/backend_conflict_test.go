package git

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/pkg/zeta"
)

// conflictingGitRepo builds a repository whose main and side branches
// edit the same line, then leaves a merge conflict in the worktree.
func conflictingGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tester@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	if err := writeWorktreeFile(filepath.Join(dir, "a.txt"), "one\ntwo\nthree\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "base")
	gitRun(t, dir, "branch", "side")
	gitRun(t, dir, "switch", "-q", "side")
	if err := writeWorktreeFile(filepath.Join(dir, "a.txt"), "one\nSIDE\nthree\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "commit", "-q", "-am", "side")
	gitRun(t, dir, "switch", "-q", "main")
	if err := writeWorktreeFile(filepath.Join(dir, "a.txt"), "one\nMAIN\nthree\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "commit", "-q", "-am", "main")
	cmd := exec.Command("git", "-C", dir, "merge", "side")
	if err := cmd.Run(); err == nil {
		t.Fatal("merge unexpectedly clean")
	}
	return dir
}

func openGitBackend(t *testing.T, dir string) *GitBackend {
	t.Helper()
	b, err := OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = b.Close() })
	return b
}

func TestGitMergeStateAndResolveOurs(t *testing.T) {
	dir := conflictingGitRepo(t)
	b := openGitBackend(t, dir)
	ctx := context.Background()

	st, err := b.MergeState(ctx)
	if err != nil {
		t.Fatalf("merge state: %v", err)
	}
	if st.Kind != "merge" || !st.Active() {
		t.Fatalf("kind = %q", st.Kind)
	}
	if len(st.Files) != 1 || st.Files[0].Path != "a.txt" || st.Files[0].Code != "UU" {
		t.Fatalf("files = %+v", st.Files)
	}
	if st.Ours != "HEAD" || st.Theirs != "MERGE_HEAD" || st.Base == "" {
		t.Fatalf("sides = ours %q theirs %q base %q", st.Ours, st.Theirs, st.Base)
	}

	// The worktree carries the marker block the inline resolver edits.
	body, err := os.ReadFile(filepath.Join(dir, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	blocks := ParseConflictBlocks(string(body))
	if len(blocks) != 1 {
		t.Fatalf("blocks = %+v", blocks)
	}
	if got := blocks[0].Take(ConflictSideOurs); got != "MAIN\n" {
		t.Errorf("ours block = %q", got)
	}
	if got := blocks[0].Take(ConflictSideTheirs); got != "SIDE\n" {
		t.Errorf("theirs block = %q", got)
	}
	if got := blocks[0].Take(ConflictSideBoth); got != "MAIN\nSIDE\n" {
		t.Errorf("both block = %q", got)
	}

	if err := b.ResolveConflict(ctx, "a.txt", ConflictOurs); err != nil {
		t.Fatalf("resolve ours: %v", err)
	}
	st, err = b.MergeState(ctx)
	if err != nil {
		t.Fatalf("state after resolve: %v", err)
	}
	if st.Unresolved() != 0 {
		t.Fatalf("unresolved after resolve = %d", st.Unresolved())
	}
	body, _ = os.ReadFile(filepath.Join(dir, "a.txt"))
	if string(body) != "one\nMAIN\nthree\n" {
		t.Errorf("resolved content = %q", body)
	}

	if err := b.ContinueOperation(ctx); err != nil {
		t.Fatalf("continue: %v", err)
	}
	st, err = b.MergeState(ctx)
	if err != nil || st.Active() {
		t.Fatalf("state after continue = %+v, %v", st, err)
	}
	out := gitRun(t, dir, "log", "-1", "--pretty=%s|%p")
	if !strings.HasPrefix(out, "Merge") && !strings.Contains(out, " ") {
		t.Fatalf("merge commit = %q", out)
	}
}

func TestGitConflictResolveTheirsAndAbort(t *testing.T) {
	dir := conflictingGitRepo(t)
	b := openGitBackend(t, dir)
	ctx := context.Background()

	if err := b.ResolveConflict(ctx, "a.txt", ConflictTheirs); err != nil {
		t.Fatalf("resolve theirs: %v", err)
	}
	body, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
	if string(body) != "one\nSIDE\nthree\n" {
		t.Errorf("theirs content = %q", body)
	}
	if err := b.AbortOperation(ctx); err != nil {
		t.Fatalf("abort: %v", err)
	}
	st, err := b.MergeState(ctx)
	if err != nil || st.Active() {
		t.Fatalf("state after abort = %+v, %v", st, err)
	}
	body, _ = os.ReadFile(filepath.Join(dir, "a.txt"))
	if string(body) != "one\nMAIN\nthree\n" {
		t.Errorf("abort content = %q", body)
	}
}

func TestGitDeleteModifyConflict(t *testing.T) {
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tester@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	if err := writeWorktreeFile(filepath.Join(dir, "gone.txt"), "base\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "base")
	gitRun(t, dir, "branch", "side")
	gitRun(t, dir, "switch", "-q", "side")
	if err := writeWorktreeFile(filepath.Join(dir, "gone.txt"), "side edit\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "commit", "-q", "-am", "side edit")
	gitRun(t, dir, "switch", "-q", "main")
	gitRun(t, dir, "rm", "-q", "gone.txt")
	gitRun(t, dir, "commit", "-q", "-m", "delete")
	cmd := exec.Command("git", "-C", dir, "merge", "side")
	if err := cmd.Run(); err == nil {
		t.Fatal("merge unexpectedly clean")
	}

	b := openGitBackend(t, dir)
	ctx := context.Background()
	st, err := b.MergeState(ctx)
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if len(st.Files) != 1 || st.Files[0].Code != "DU" {
		t.Fatalf("files = %+v", st.Files)
	}
	// Ours deleted the path; keeping ours stages the deletion.
	if err := b.ResolveConflict(ctx, "gone.txt", ConflictOurs); err != nil {
		t.Fatalf("resolve ours: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "gone.txt")); !os.IsNotExist(err) {
		t.Fatalf("file should be gone, stat err = %v", err)
	}
	if err := b.ContinueOperation(ctx); err != nil {
		t.Fatalf("continue: %v", err)
	}
}

func TestConflictSidesAndHunkMatch(t *testing.T) {
	dir := conflictingGitRepo(t)
	b := openGitBackend(t, dir)
	ctx := context.Background()
	ours, theirs, base, err := b.ConflictSides(ctx, "a.txt")
	if err != nil {
		t.Fatalf("sides: %v", err)
	}
	if string(ours.Content) != "one\nMAIN\nthree\n" || string(theirs.Content) != "one\nSIDE\nthree\n" {
		t.Fatalf("ours=%q theirs=%q", ours.Content, theirs.Content)
	}
	if string(base.Content) != "one\ntwo\nthree\n" {
		t.Fatalf("base=%q", base.Content)
	}
	body, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
	blocks := ParseConflictBlocks(string(body))
	hunks := MatchConflictHunks(string(ours.Content), string(theirs.Content), blocks)
	if len(hunks) != 1 || !hunks[0].HasOurs || !hunks[0].HasTheirs {
		t.Fatalf("hunks = %+v", hunks)
	}
	if hunks[0].Ours != (LineRange{Start: 1, End: 2}) || hunks[0].Theirs != (LineRange{Start: 1, End: 2}) {
		t.Fatalf("ranges = %+v", hunks[0])
	}
}

func TestZetaConflictSides(t *testing.T) {
	dir := newTestRepo(t)
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tester@example.com")
	b, err := OpenZetaBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	ctx := context.Background()
	if err := writeWorktreeFile(filepath.Join(dir, "a.txt"), "one\ntwo\nthree\n"); err != nil {
		t.Fatal(err)
	}
	if err := b.Stage(ctx, "a.txt"); err != nil {
		t.Fatal(err)
	}
	if err := b.CommitStaged(ctx, "base"); err != nil {
		t.Fatal(err)
	}
	if err := b.CreateBranch(ctx, "side"); err != nil {
		t.Fatal(err)
	}
	if err := b.CheckoutBranch(ctx, "side"); err != nil {
		t.Fatal(err)
	}
	if err := writeWorktreeFile(filepath.Join(dir, "a.txt"), "one\nSIDE\nthree\n"); err != nil {
		t.Fatal(err)
	}
	if err := b.Stage(ctx, "a.txt"); err != nil {
		t.Fatal(err)
	}
	if err := b.CommitStaged(ctx, "side"); err != nil {
		t.Fatal(err)
	}
	if err := b.CheckoutBranch(ctx, "main"); err != nil {
		t.Fatal(err)
	}
	if err := writeWorktreeFile(filepath.Join(dir, "a.txt"), "one\nMAIN\nthree\n"); err != nil {
		t.Fatal(err)
	}
	if err := b.Stage(ctx, "a.txt"); err != nil {
		t.Fatal(err)
	}
	if err := b.CommitStaged(ctx, "main"); err != nil {
		t.Fatal(err)
	}
	if err := b.wt.Merge(ctx, &zeta.MergeOptions{From: "side", Message: []string{"merge"}}); !errors.Is(err, zeta.ErrHasConflicts) {
		t.Fatalf("merge = %v", err)
	}
	ours, theirs, base, err := b.ConflictSides(ctx, "a.txt")
	if err != nil {
		t.Fatalf("sides: %v", err)
	}
	if string(ours.Content) != "one\nMAIN\nthree\n" || string(theirs.Content) != "one\nSIDE\nthree\n" {
		t.Fatalf("ours=%q theirs=%q", ours.Content, theirs.Content)
	}
	if string(base.Content) != "one\ntwo\nthree\n" {
		t.Fatalf("base=%q", base.Content)
	}
}

func TestParseConflictBlocks(t *testing.T) {
	text := "one\n" +
		"<<<<<<< HEAD\r\n" +
		"MAIN\r\n" +
		"||||||| base\r\n" +
		"BASE\r\n" +
		"=======\r\n" +
		"SIDE\r\n" +
		">>>>>>> side\r\n" +
		"two\n"
	blocks := ParseConflictBlocks(text)
	if len(blocks) != 1 {
		t.Fatalf("blocks = %+v", blocks)
	}
	b := blocks[0]
	if b.Ours != "MAIN\r\n" || b.Base != "BASE\r\n" || b.Theirs != "SIDE\r\n" || !b.HasBase {
		t.Fatalf("sides = %+v", b)
	}
	if got := b.Take(ConflictSideBoth); got != "MAIN\r\nSIDE\r\n" {
		t.Errorf("both = %q", got)
	}
	// A marker without its closing line is left alone, never half-spliced.
	if got := ParseConflictBlocks("<<<<<<< HEAD\nMAIN\n=======\nSIDE\n"); len(got) != 0 {
		t.Fatalf("malformed block parsed: %+v", got)
	}
	if HasConflictMarkers("one\ntwo\n") {
		t.Error("clean text reported markers")
	}
}

func TestGitRebaseConflictContinue(t *testing.T) {
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tester@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	if err := writeWorktreeFile(filepath.Join(dir, "a.txt"), "one\ntwo\nthree\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "base")
	gitRun(t, dir, "branch", "side")
	gitRun(t, dir, "switch", "-q", "side")
	if err := writeWorktreeFile(filepath.Join(dir, "a.txt"), "one\nSIDE\nthree\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "commit", "-q", "-am", "side")
	gitRun(t, dir, "switch", "-q", "main")
	if err := writeWorktreeFile(filepath.Join(dir, "a.txt"), "one\nMAIN\nthree\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "commit", "-q", "-am", "main")
	if err := exec.Command("git", "-C", dir, "rebase", "side").Run(); err == nil {
		t.Fatal("rebase unexpectedly clean")
	}
	b := openGitBackend(t, dir)
	ctx := context.Background()
	st, err := b.MergeState(ctx)
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if st.Kind != "rebase" || len(st.Files) != 1 {
		t.Fatalf("state = %+v", st)
	}
	if err := b.ResolveConflict(ctx, "a.txt", ConflictOurs); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if err := b.ContinueOperation(ctx); err != nil {
		t.Fatalf("continue: %v", err)
	}
	st, err = b.MergeState(ctx)
	if err != nil || st.Active() {
		t.Fatalf("after continue = %+v, %v", st, err)
	}
}

func TestZetaMergeStateResolveAndContinue(t *testing.T) {
	dir := newTestRepo(t)
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tester@example.com")
	b, err := OpenZetaBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	ctx := context.Background()

	if err := writeWorktreeFile(filepath.Join(dir, "a.txt"), "one\ntwo\nthree\n"); err != nil {
		t.Fatal(err)
	}
	if err := b.Stage(ctx, "a.txt"); err != nil {
		t.Fatal(err)
	}
	if err := b.CommitStaged(ctx, "base"); err != nil {
		t.Fatal(err)
	}
	if err := b.CreateBranch(ctx, "side"); err != nil {
		t.Fatal(err)
	}
	if err := b.CheckoutBranch(ctx, "side"); err != nil {
		t.Fatal(err)
	}
	if err := writeWorktreeFile(filepath.Join(dir, "a.txt"), "one\nSIDE\nthree\n"); err != nil {
		t.Fatal(err)
	}
	if err := b.Stage(ctx, "a.txt"); err != nil {
		t.Fatal(err)
	}
	if err := b.CommitStaged(ctx, "side"); err != nil {
		t.Fatal(err)
	}
	if err := b.CheckoutBranch(ctx, "main"); err != nil {
		t.Fatal(err)
	}
	if err := writeWorktreeFile(filepath.Join(dir, "a.txt"), "one\nMAIN\nthree\n"); err != nil {
		t.Fatal(err)
	}
	if err := b.Stage(ctx, "a.txt"); err != nil {
		t.Fatal(err)
	}
	if err := b.CommitStaged(ctx, "main"); err != nil {
		t.Fatal(err)
	}
	err = b.wt.Merge(ctx, &zeta.MergeOptions{From: "side", Message: []string{"merge side"}})
	if !errors.Is(err, zeta.ErrHasConflicts) {
		t.Fatalf("merge = %v, want conflicts", err)
	}

	st, err := b.MergeState(ctx)
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if st.Kind != "merge" || len(st.Files) != 1 || st.Files[0].Path != "a.txt" {
		t.Fatalf("state = %+v", st)
	}
	if st.Theirs == "" || st.Base == "" {
		t.Fatalf("sides = %+v", st)
	}

	if err := b.ResolveConflict(ctx, "a.txt", ConflictTheirs); err != nil {
		t.Fatalf("resolve theirs: %v", err)
	}
	st, err = b.MergeState(ctx)
	if err != nil || st.Unresolved() != 0 {
		t.Fatalf("after resolve = %+v, %v", st, err)
	}
	body, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
	if string(body) != "one\nSIDE\nthree\n" {
		t.Errorf("resolved = %q", body)
	}
	if err := b.ContinueOperation(ctx); err != nil {
		t.Fatalf("continue: %v", err)
	}
	st, err = b.MergeState(ctx)
	if err != nil || st.Active() {
		t.Fatalf("after continue = %+v, %v", st, err)
	}
	hash, err := b.repo.Revision(ctx, "HEAD")
	if err != nil {
		t.Fatalf("head: %v", err)
	}
	commit, err := b.repo.ODB().Commit(ctx, hash)
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if len(commit.Parents) != 2 {
		t.Errorf("merge parents = %d", len(commit.Parents))
	}
}
