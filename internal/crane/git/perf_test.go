package git

// perf_test.go is the large-repository benchmark harness. It builds a
// deterministic 20k-commit / 2k-file git repository with fast-import and
// measures the read verbs the History and Files faces lean on.
//
//	CRANE_PERF=1 go test ./internal/crane/git/ -run '^$' -bench . -benchmem
//
// The fixture is generated per benchmark function, so the harness is
// opt-in: the ordinary suite never pays for it.

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/antgroup/hugescm/pkg/zeta"
)

// fastImportStream renders commits linear commits touching files paths.
func fastImportStream(commits, files int) []byte {
	var buf bytes.Buffer
	mark := 1
	prev := 0
	// Commit 0 seeds every file from one blob; each later commit rewrites
	// one file, so the tree stays wide while history grows.
	seed := "seed\n"
	fmt.Fprintf(&buf, "blob\nmark :%d\ndata %d\n%s\n", mark, len(seed), seed)
	seedMark := mark
	mark++
	for i := range commits {
		var blob int
		path := fmt.Sprintf("dir%02d/file%04d.txt", i%50, i%files)
		if i > 0 {
			body := fmt.Sprintf("file %d revision %d\n", i%files, i)
			fmt.Fprintf(&buf, "blob\nmark :%d\ndata %d\n%s\n", mark, len(body), body)
			blob = mark
			mark++
		}
		msg := fmt.Sprintf("commit %05d", i)
		if i%100 == 0 {
			msg += " needle"
		}
		fmt.Fprintf(&buf, "commit refs/heads/main\nmark :%d\n", mark)
		fmt.Fprintf(&buf, "author Tester <tester@example.com> %d +0000\n", 1700000000+i)
		fmt.Fprintf(&buf, "committer Tester <tester@example.com> %d +0000\n", 1700000000+i)
		fmt.Fprintf(&buf, "data %d\n%s\n", len(msg), msg)
		if prev != 0 {
			fmt.Fprintf(&buf, "from :%d\n", prev)
		}
		if i == 0 {
			for f := range files {
				fmt.Fprintf(&buf, "M 100644 :%d dir%02d/file%04d.txt\n", seedMark, f%50, f)
			}
		} else {
			fmt.Fprintf(&buf, "M 100644 :%d %s\n", blob, path)
		}
		prev = mark
		mark++
	}
	return buf.Bytes()
}

// perfRepo builds the fixture once per benchmark function.
func perfRepo(b *testing.B, commits, files int) RepoBackend {
	b.Helper()
	if os.Getenv("CRANE_PERF") == "" {
		b.Skip("set CRANE_PERF=1 to run the large-repository benchmarks")
	}
	dir := b.TempDir()
	gitRunB(b, dir, "init", "-q", "--initial-branch=main")
	gitRunB(b, dir, "config", "user.name", "Tester")
	gitRunB(b, dir, "config", "user.email", "tester@example.com")
	cmd := exec.Command("git", "-C", dir, "fast-import", "--quiet")
	cmd.Stdin = bytes.NewReader(fastImportStream(commits, files))
	if out, err := cmd.CombinedOutput(); err != nil {
		b.Fatalf("fast-import: %v\n%s", err, out)
	}
	gitRunB(b, dir, "reset", "--hard", "-q", "HEAD")
	be, err := OpenGitBackend(dir)
	if err != nil {
		b.Fatalf("open: %v", err)
	}
	b.Cleanup(func() { _ = be.Close() })
	return be
}

// gitRunB is gitRun for benchmarks (which take *testing.B).
func gitRunB(b *testing.B, dir string, args ...string) string {
	b.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		b.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func BenchmarkCommitsPage(b *testing.B) {
	be := perfRepo(b, 20000, 2000)
	ctx := context.Background()
	for _, skip := range []int{0, 5000, 15000} {
		b.Run(fmt.Sprintf("skip=%d", skip), func(b *testing.B) {
			b.ResetTimer()
			for range b.N {
				if _, err := be.Commits(ctx, CommitQuery{Limit: 200, Skip: skip}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkCommitsSearch(b *testing.B) {
	be := perfRepo(b, 20000, 2000)
	ctx := context.Background()
	for _, text := range []string{"needle", "no such message"} {
		b.Run(text, func(b *testing.B) {
			b.ResetTimer()
			for range b.N {
				if _, err := be.Commits(ctx, CommitQuery{Limit: 200, Text: text}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkStatusClean(b *testing.B) {
	be := perfRepo(b, 2000, 2000)
	ctx := context.Background()
	b.ResetTimer()
	for range b.N {
		if _, _, err := be.Status(ctx); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkTreeDirRoot(b *testing.B) {
	be := perfRepo(b, 1, 2000)
	ctx := context.Background()
	b.ResetTimer()
	for range b.N {
		if _, err := be.TreeDir(ctx, ""); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRefDecorations(b *testing.B) {
	be := perfRepo(b, 2000, 2000)
	ctx := context.Background()
	b.ResetTimer()
	for range b.N {
		if _, err := be.RefDecorations(ctx); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkZetaStatusClean measures the in-process status walk on a
// 2k-file worktree, the cost every stage/unstage refresh repeats.
func BenchmarkZetaStatusClean(b *testing.B) {
	if os.Getenv("CRANE_PERF") == "" {
		b.Skip("set CRANE_PERF=1 to run the large-repository benchmarks")
	}
	ctx := context.Background()
	os.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	os.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tester@example.com")
	b.Cleanup(func() {
		os.Unsetenv(zeta.ENV_ZETA_AUTHOR_NAME)
		os.Unsetenv(zeta.ENV_ZETA_AUTHOR_EMAIL)
	})
	dir := b.TempDir()
	if _, err := zeta.Init(ctx, &zeta.InitOptions{Worktree: dir, Branch: "main"}); err != nil {
		b.Fatalf("init: %v", err)
	}
	for i := range 2000 {
		path := filepath.Join(dir, fmt.Sprintf("dir%02d", i%50), fmt.Sprintf("file%04d.txt", i))
		if err := writeWorktreeFile(path, fmt.Sprintf("v%d\n", i)); err != nil {
			b.Fatalf("write: %v", err)
		}
	}
	be, err := OpenZetaBackend(dir)
	if err != nil {
		b.Fatalf("open: %v", err)
	}
	b.Cleanup(func() { _ = be.Close() })
	if err := be.Stage(ctx, "."); err != nil {
		b.Fatalf("stage: %v", err)
	}
	if err := be.CommitAll(ctx, "seed"); err != nil {
		b.Fatalf("commit: %v", err)
	}
	b.ResetTimer()
	for range b.N {
		if _, _, err := be.Status(ctx); err != nil {
			b.Fatal(err)
		}
	}
}
