package git

// v6_test.go covers V6's backend switches: commit options (allow empty,
// no-verify, signing capabilities), commit.template, stash options
// (message, staged-only, drop all) and Add to .gitignore paths.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/pkg/zeta"
)

// initKindRepo starts a repository of kind with one committed file.
func initKindRepo(t *testing.T, kind string) (string, *RepoBackend) {
	t.Helper()
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tester@example.com")
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "repo")
	if err := InitRepository(ctx, kind, dir); err != nil {
		t.Fatalf("init %s: %v", kind, err)
	}
	if kind == "git" {
		gitRun(t, dir, "config", "user.name", "Tester")
		gitRun(t, dir, "config", "user.email", "tester@example.com")
		gitRun(t, dir, "config", "commit.gpgsign", "false")
	}
	b, err := OpenBackend(dir)
	if err != nil {
		t.Fatalf("open %s: %v", kind, err)
	}
	t.Cleanup(func() { _ = b.Close() })
	if err := writeRepoFile(dir, "a.txt", "a\n"); err != nil {
		t.Fatal(err)
	}
	if err := writeRepoFile(dir, "b.txt", "b\n"); err != nil {
		t.Fatal(err)
	}
	if err := b.Stage(ctx, "a.txt"); err != nil {
		t.Fatalf("stage a: %v", err)
	}
	if err := b.Stage(ctx, "b.txt"); err != nil {
		t.Fatalf("stage b: %v", err)
	}
	if err := b.CommitStaged(ctx, "initial"); err != nil {
		t.Fatalf("commit initial: %v", err)
	}
	return dir, &b
}

// TestCommitOptionsBothBackends pins allow-empty on both kinds and the
// capability bits (git signs and skips hooks; zeta does neither).
func TestCommitOptionsBothBackends(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		kind string
		sign bool
		hook bool
	}{
		{"git", true, true},
		{"zeta", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			dir, bp := initKindRepo(t, tc.kind)
			b := *bp
			if !b.CanEmptyCommit() || b.CanSignCommit() != tc.sign || b.CanSkipHooks() != tc.hook {
				t.Fatalf("caps empty=%v sign=%v hooks=%v", b.CanEmptyCommit(), b.CanSignCommit(), b.CanSkipHooks())
			}
			// A clean index refuses a plain commit but takes an empty one.
			if err := b.CommitStagedWith(ctx, "nothing", CommitOptions{}); err == nil {
				t.Fatal("clean commit succeeded without allow-empty")
			}
			if err := b.CommitStagedWith(ctx, "empty one", CommitOptions{AllowEmpty: true}); err != nil {
				t.Fatalf("allow-empty commit: %v", err)
			}
			rows, err := b.Commits(ctx, CommitQuery{Limit: 2})
			if err != nil || len(rows) < 2 || rows[0].Message != "empty one" {
				t.Fatalf("commits = %+v (%v)", rows, err)
			}
			if files, err := b.CommitFiles(ctx, rows[0].Hash, rows[0].Parents[0]); err != nil || len(files) != 0 {
				t.Fatalf("empty commit changeset = %+v (%v), want none", files, err)
			}
			if tc.kind == "zeta" {
				if err := b.CommitStagedWith(ctx, "signed", CommitOptions{Sign: true}); err == nil {
					t.Error("zeta signed commit succeeded")
				}
			}

			// Commit template: git reads commit.template; zeta has none.
			tpl, err := b.CommitTemplate(ctx)
			if err != nil || tpl != "" {
				t.Fatalf("unset template = %q (%v)", tpl, err)
			}
			if tc.kind == "git" {
				if err := writeRepoFile(dir, "msg-template.txt", "feat: title\n\nbody line\n"); err != nil {
					t.Fatal(err)
				}
				gitRun(t, dir, "config", "commit.template", "msg-template.txt")
				tpl, err = b.CommitTemplate(ctx)
				if err != nil || tpl != "feat: title\n\nbody line" {
					t.Fatalf("template = %q (%v)", tpl, err)
				}
				gitRun(t, dir, "config", "commit.template", "missing-template.txt")
				if _, err := b.CommitTemplate(ctx); err == nil {
					t.Error("missing template file reported no error")
				}
			}
		})
	}
}

// TestGitCommitNoVerifyHook proves hooks run by default and --no-verify
// skips a failing pre-commit hook.
func TestGitCommitNoVerifyHook(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	ctx := context.Background()
	dir := scratchGitRepo(t, map[string]string{"a.txt": "a\n"})
	b, err := OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	hook := filepath.Join(dir, ".git", "hooks", "pre-commit")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeWorktreeFile(filepath.Join(dir, "a.txt"), "changed\n"); err != nil {
		t.Fatal(err)
	}
	if err := b.Stage(ctx, "a.txt"); err != nil {
		t.Fatal(err)
	}
	if err := b.CommitStaged(ctx, "blocked by hook"); err == nil {
		t.Fatal("a failing pre-commit hook did not block the commit")
	}
	if err := b.CommitStagedWith(ctx, "skipped hook", CommitOptions{NoVerify: true}); err != nil {
		t.Fatalf("no-verify commit: %v", err)
	}
	rows, err := b.Commits(ctx, CommitQuery{Limit: 1})
	if err != nil || len(rows) != 1 || rows[0].Message != "skipped hook" {
		t.Fatalf("tip = %+v (%v)", rows, err)
	}
}

// TestStashOptionsBothBackends pins staged-only (git), message (git),
// default untracked inclusion and drop-all on both kinds.
func TestStashOptionsBothBackends(t *testing.T) {
	ctx := context.Background()
	for _, kind := range []string{"git", "zeta"} {
		t.Run(kind, func(t *testing.T) {
			dir, bp := initKindRepo(t, kind)
			b := *bp
			if !b.CanStashMessage() || !b.CanStashStagedOnly() {
				t.Fatalf("stash caps msg=%v staged=%v, want both", b.CanStashMessage(), b.CanStashStagedOnly())
			}

			// Dirty both ways: a.txt staged, b.txt unstaged, new.txt untracked.
			if err := writeRepoFile(dir, "a.txt", "a staged\n"); err != nil {
				t.Fatal(err)
			}
			if err := writeRepoFile(dir, "b.txt", "b unstaged\n"); err != nil {
				t.Fatal(err)
			}
			if err := writeRepoFile(dir, "new.txt", "new\n"); err != nil {
				t.Fatal(err)
			}
			if err := b.Stage(ctx, "a.txt"); err != nil {
				t.Fatal(err)
			}

			if err := b.StashCreateWith(ctx, StashOptions{StagedOnly: true, Message: "only staged"}); err != nil {
				t.Fatalf("staged-only stash: %v", err)
			}
			stashes, err := b.Stashes(ctx)
			if err != nil || len(stashes) != 1 || !strings.Contains(stashes[0].Message, "only staged") {
				t.Fatalf("stashes = %+v (%v)", stashes, err)
			}
			staged, unstaged, err := b.Status(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if len(staged) != 0 {
				t.Errorf("staged-only left index changes: %+v", staged)
			}
			if !hasPath(unstaged, "b.txt") || !hasPath(unstaged, "new.txt") {
				t.Errorf("staged-only swept other changes: %+v", unstaged)
			}
			if body, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(body) != "a\n" {
				t.Errorf("a.txt = %q, want restored base", body)
			}

			// Default (message path): includes untracked files.
			msg := "with message"
			if err := b.StashCreateWith(ctx, StashOptions{Message: msg}); err != nil {
				t.Fatalf("stash with message: %v", err)
			}
			if _, err := os.Stat(filepath.Join(dir, "new.txt")); !os.IsNotExist(err) {
				t.Errorf("default stash left the untracked file behind (err=%v)", err)
			}
			stashes, err = b.Stashes(ctx)
			if err != nil || len(stashes) == 0 {
				t.Fatalf("stashes after default = %+v (%v)", stashes, err)
			}
			if !strings.Contains(stashes[0].Message, msg) {
				t.Errorf("%s stash message = %q, want %q", kind, stashes[0].Message, msg)
			}

			// A second stash makes two; staged-only refuses when nothing is staged.
			if err := writeRepoFile(dir, "b.txt", "b again\n"); err != nil {
				t.Fatal(err)
			}
			if err := b.StashCreateWith(ctx, StashOptions{}); err != nil {
				t.Fatalf("second stash: %v", err)
			}
			if err := b.StashCreateWith(ctx, StashOptions{StagedOnly: true}); err == nil {
				t.Error("staged-only stash succeeded with a clean index")
			}
			stashes, err = b.Stashes(ctx)
			if err != nil || len(stashes) < 2 {
				t.Fatalf("stashes before drop-all = %d (%v)", len(stashes), err)
			}
			if err := b.StashDropAll(ctx); err != nil {
				t.Fatalf("drop all: %v", err)
			}
			stashes, err = b.Stashes(ctx)
			if err != nil || len(stashes) != 0 {
				t.Fatalf("stashes after drop-all = %+v (%v)", stashes, err)
			}
			if err := b.StashDropAll(ctx); err != nil {
				t.Errorf("drop-all on empty = %v", err)
			}
		})
	}
}

// TestIgnorePathBothBackends appends single paths idempotently, dirs
// with a trailing slash.
func TestIgnorePathBothBackends(t *testing.T) {
	ctx := context.Background()
	for _, kind := range []string{"git", "zeta"} {
		t.Run(kind, func(t *testing.T) {
			dir, bp := initKindRepo(t, kind)
			b := *bp
			if err := b.IgnorePath(ctx, "nested/deep.log", false); err != nil {
				t.Fatalf("ignore file: %v", err)
			}
			if err := b.IgnorePath(ctx, "build", true); err != nil {
				t.Fatalf("ignore dir: %v", err)
			}
			if err := b.IgnorePath(ctx, "nested/deep.log", false); err != nil {
				t.Fatalf("ignore file twice: %v", err)
			}
			if err := b.IgnorePath(ctx, "build/", true); err != nil {
				t.Fatalf("ignore dir alt spelling: %v", err)
			}
			body, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
			if err != nil {
				t.Fatalf("read .gitignore: %v", err)
			}
			lines := strings.Split(strings.TrimSpace(string(body)), "\n")
			want := []string{"/nested/deep.log", "/build/"}
			if !slices.Equal(lines, want) {
				t.Fatalf(".gitignore = %q, want %q", lines, want)
			}
			if err := b.IgnorePath(ctx, "../escape", false); err == nil {
				t.Error("escaping path accepted")
			}
			if err := b.IgnorePath(ctx, "", false); err == nil {
				t.Error("empty path accepted")
			}
		})
	}
}

// TestIgnorePathEscapesAndDedups pins the literal escaping of gitignore
// metacharacters and the canonical duplicate check.
func TestIgnorePathEscapesAndDedups(t *testing.T) {
	ctx := context.Background()
	for _, kind := range []string{"git", "zeta"} {
		t.Run(kind, func(t *testing.T) {
			dir, bp := initKindRepo(t, kind)
			b := *bp
			cases := []struct {
				path string
				dir  bool
				want string
			}{
				{"!keep.txt", false, `/\!keep.txt`},
				{"#notes.txt", false, `/\#notes.txt`},
				{"a[1].txt", false, `/a\[1\].txt`},
				{"foo*", false, `/foo\*`},
				{"bar ", false, `/bar\ `},
				{`a\b`, false, `/a\\b`},
				{"dir world", true, `/dir world/`},
			}
			for _, c := range cases {
				if err := b.IgnorePath(ctx, c.path, c.dir); err != nil {
					t.Fatalf("ignore %q: %v", c.path, err)
				}
			}
			body, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
			if err != nil {
				t.Fatalf("read .gitignore: %v", err)
			}
			lines := strings.Split(strings.TrimSpace(string(body)), "\n")
			want := make([]string, len(cases))
			for i, c := range cases {
				want[i] = c.want
			}
			if !slices.Equal(lines, want) {
				t.Fatalf(".gitignore = %q, want %q", lines, want)
			}

			// Existing equivalent spellings are not repeated.
			if err := os.WriteFile(filepath.Join(dir, ".gitignore"),
				[]byte("/anchored\n./dotted\nslashed/\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			for _, p := range []struct {
				path string
				dir  bool
			}{{"anchored", false}, {"dotted", true}, {"slashed", false}, {"slashed", true}} {
				if err := b.IgnorePath(ctx, p.path, p.dir); err != nil {
					t.Fatalf("dedup %q: %v", p.path, err)
				}
			}
			body, err = os.ReadFile(filepath.Join(dir, ".gitignore"))
			if err != nil {
				t.Fatalf("read .gitignore: %v", err)
			}
			if got, want := string(body), "/anchored\n./dotted\nslashed/\n"; got != want {
				t.Fatalf(".gitignore after dedup = %q, want %q", got, want)
			}
		})
	}
}
