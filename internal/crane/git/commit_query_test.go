package git

// commit_query_test.go pins the paged history: Skip walks one page at a
// time, Text filters message, author and hash prefix, and both backends
// answer the same rows in the same order.

import (
	"context"
	"fmt"
	"testing"

	"github.com/antgroup/hugescm/pkg/zeta"
)

// seededRepo builds n linear commits "commit 00" .. "commit NN" (newest
// last) and returns the opened backend.
func seededRepo(t *testing.T, kind string, n int) RepoBackend {
	t.Helper()
	ctx := context.Background()
	var dir string
	if kind == "zeta" {
		dir = newTestRepo(t)
		t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
		t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tester@example.com")
	} else {
		dir = t.TempDir()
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
		t.Fatalf("open %s: %v", kind, err)
	}
	t.Cleanup(func() { _ = b.Close() })
	for i := range n {
		msg := fmt.Sprintf("commit %02d\n\nbody %02d", i, i)
		if kind == "zeta" {
			if err := writeWorktreeFile(dir+"/f.txt", fmt.Sprintf("v%d\n", i)); err != nil {
				t.Fatalf("write: %v", err)
			}
			if err := b.Stage(ctx, "f.txt"); err != nil {
				t.Fatalf("stage: %v", err)
			}
			if err := b.CommitAll(ctx, msg); err != nil {
				t.Fatalf("commit: %v", err)
			}
			continue
		}
		if err := writeWorktreeFile(dir+"/f.txt", fmt.Sprintf("v%d\n", i)); err != nil {
			t.Fatalf("write: %v", err)
		}
		gitRun(t, dir, "add", "-A")
		gitRun(t, dir, "commit", "-q", "-m", fmt.Sprintf("commit %02d", i), "-m", fmt.Sprintf("body %02d", i))
	}
	return b
}

func TestCommitQueryPagesAndSearches(t *testing.T) {
	for _, kind := range []string{"zeta", "git"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			b := seededRepo(t, kind, 12)

			all, err := b.Commits(ctx, CommitQuery{Limit: 100})
			if err != nil || len(all) != 12 {
				t.Fatalf("all = %d, %v", len(all), err)
			}
			if all[0].Message != "commit 11" || all[11].Message != "commit 00" {
				t.Fatalf("order = %q .. %q", all[0].Message, all[11].Message)
			}

			page, err := b.Commits(ctx, CommitQuery{Limit: 5, Skip: 5})
			if err != nil || len(page) != 5 || page[0].Message != "commit 06" {
				t.Fatalf("page = %+v, %v", messages(page), err)
			}

			// Skip counts the rows matching Text, not the whole walk.
			matches, err := b.Commits(ctx, CommitQuery{Limit: 10, Text: "COMMIT 0"})
			if err != nil || len(matches) != 10 {
				t.Fatalf("search = %+v, %v", messages(matches), err)
			}
			skipped, err := b.Commits(ctx, CommitQuery{Limit: 3, Skip: 4, Text: "commit"})
			if err != nil || len(skipped) != 3 || skipped[0].Message != "commit 07" {
				t.Fatalf("search skip = %+v, %v", messages(skipped), err)
			}

			// The body and the author answer too.
			if body, err := b.Commits(ctx, CommitQuery{Limit: 10, Text: "body 03"}); err != nil ||
				len(body) != 1 || body[0].Message != "commit 03" {
				t.Fatalf("body search = %+v, %v", messages(body), err)
			}
			if author, err := b.Commits(ctx, CommitQuery{Limit: 100, Text: "tester"}); err != nil || len(author) != 12 {
				t.Fatalf("author search = %d, %v", len(author), err)
			}

			// A hash prefix answers the commit it names.
			byHash, err := b.Commits(ctx, CommitQuery{Limit: 5, Text: all[3].Hash[:7]})
			if err != nil || len(byHash) != 1 || byHash[0].Hash != all[3].Hash {
				t.Fatalf("hash search = %+v, %v", messages(byHash), err)
			}

			if none, err := b.Commits(ctx, CommitQuery{Limit: 10, Text: "no such message"}); err != nil || len(none) != 0 {
				t.Fatalf("no match = %+v, %v", messages(none), err)
			}
			if none, err := b.Commits(ctx, CommitQuery{Limit: 5, Skip: 99}); err != nil || len(none) != 0 {
				t.Fatalf("skip past end = %+v, %v", messages(none), err)
			}
			if none, err := b.Commits(ctx, CommitQuery{}); err != nil || len(none) != 0 {
				t.Fatalf("zero limit = %+v, %v", messages(none), err)
			}
		})
	}
}

func messages(rows []CommitRow) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Message
	}
	return out
}
