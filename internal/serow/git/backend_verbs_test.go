package git

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui/shader"

	"github.com/antgroup/hugescm/pkg/zeta"
)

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
			got, err := b.ReadRawAt(context.Background(), "", "blob.bin", 1<<20)
			if err != nil || got.Missing || got.Truncated {
				t.Fatalf("worktree raw: miss=%v cut=%v err=%v", got.Missing, got.Truncated, err)
			}
			if !bytes.Equal(got.Content, binary) || got.Size != int64(len(binary)) {
				t.Errorf("%s: worktree raw = %q size %d, want bytes %q", kind, got.Content, got.Size, binary)
			}
			// HEAD's copy is the same bytes.
			got, err = b.ReadRawAt(context.Background(), "HEAD", "blob.bin", 1<<20)
			if err != nil || got.Missing || got.Truncated || !bytes.Equal(got.Content, binary) {
				t.Errorf("%s: HEAD raw = %q miss=%v cut=%v err=%v", kind, got.Content, got.Missing, got.Truncated, err)
			}
			// Text is not sniffed or dropped.
			got, err = b.ReadRawAt(context.Background(), "", "hello.txt", 1<<20)
			if err != nil || string(got.Content) != "hello world\n" {
				t.Errorf("%s: text raw = %q err=%v", kind, got.Content, err)
			}
			// The worktree keeps a labeled head; HEAD stays all-or-nothing.
			head, err := b.ReadRawAt(context.Background(), "", "hello.txt", 4)
			if err != nil || head.Missing || !head.Truncated || string(head.Content) != "hell" || head.Size != int64(len("hello world\n")) {
				t.Errorf("%s: worktree head = %q miss=%v cut=%v full=%d err=%v", kind, head.Content, head.Missing, head.Truncated, head.Size, err)
			}
			body, err := b.ReadRawAt(context.Background(), "HEAD", "hello.txt", 4)
			if err != nil || body.Missing || !body.Truncated || body.Content != nil || body.Size != int64(len("hello world\n")) {
				t.Errorf("%s: HEAD over-cap = %q miss=%v cut=%v full=%d err=%v", kind, body.Content, body.Missing, body.Truncated, body.Size, err)
			}
			// A missing side is not an error.
			if nope, err := b.ReadRawAt(context.Background(), "HEAD", "nope.bin", 1<<20); err != nil || !nope.Missing {
				t.Errorf("%s: missing side miss=%v err=%v", kind, nope.Missing, err)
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
			idxC, err := b.ReadBlobAt(context.Background(), ":0:", "hello.txt", 1<<20)
			if err != nil || idxC.Missing {
				t.Fatalf("index read: %v", err)
			}
			if got := string(idxC.Content); got != "alpha\nBRAVO\ncharlie\n" {
				t.Errorf("%s: the single-line stage wrote %q, want %q", kind, got, "alpha\nBRAVO\ncharlie\n")
			}

			// Staging the two insertions lands them between BRAVO and charlie.
			if err := b.StageLines(context.Background(), "hello.txt", true, 2, 3); err != nil {
				t.Fatalf("stage insertions: %v", err)
			}
			idxC, err = b.ReadBlobAt(context.Background(), ":0:", "hello.txt", 1<<20)
			if err != nil {
				t.Fatalf("index read: %v", err)
			}
			if got := string(idxC.Content); got != "alpha\nBRAVO\ninsert one\ninsert two\ncharlie\n" {
				t.Errorf("%s: the insertion stage wrote %q", kind, got)
			}

			// An old-side deletion drops exactly the picked index lines.
			if err := b.StageLines(context.Background(), "hello.txt", false, 1, 1); err != nil {
				t.Fatalf("stage old side: %v", err)
			}
			idxC, err = b.ReadBlobAt(context.Background(), ":0:", "hello.txt", 1<<20)
			if err != nil {
				t.Fatalf("index read: %v", err)
			}
			if got := string(idxC.Content); got != "alpha\ninsert one\ninsert two\ncharlie\n" {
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
			for _, tc := range []struct {
				path, text string
			}{
				{"new.txt", "local\n"},
				{"staged.txt", "staged\n"},
			} {
				all, err := b.BlameFile(context.Background(), tc.path, []byte(tc.text))
				if err != nil || len(all) != 1 || !all[0].Uncommitted {
					t.Fatalf("blame file %s = %+v, %v", tc.path, all, err)
				}
			}

			// The full-file form returns one entry per line in buffer order.
			all, err := b.BlameFile(context.Background(), "blame.txt", []byte(text))
			if err != nil {
				t.Fatalf("blame file: %v", err)
			}
			if len(all) != 3 {
				t.Fatalf("blame file lines = %d, want 3: %+v", len(all), all)
			}
			for i, bl := range all {
				if bl.Uncommitted || bl.Hash != committed.Hash || bl.Author != "Tester" {
					t.Fatalf("blame file line %d = %+v", i, bl)
				}
			}
			edited, err := b.BlameFile(context.Background(), "blame.txt", []byte("one\nTWO\nthree\n"))
			if err != nil {
				t.Fatalf("blame file dirty: %v", err)
			}
			if len(edited) != 3 || !edited[1].Uncommitted || edited[0].Uncommitted || edited[2].Uncommitted {
				t.Fatalf("blame file edited = %+v", edited)
			}
			inserted, err := b.BlameFile(context.Background(), "blame.txt", []byte("zero\none\ntwo\nthree\n"))
			if err != nil {
				t.Fatalf("blame file shifted: %v", err)
			}
			if len(inserted) != 4 || !inserted[0].Uncommitted || inserted[1].Hash != committed.Hash || inserted[3].Hash != committed.Hash {
				t.Fatalf("blame file inserted = %+v", inserted)
			}
		})
	}
}
