package git

// backend_ops_test.go covers the shared merge / rebase / cherry-pick /
// revert starts on both backends: the clean paths and the conflict stops
// that leave the shared conflict state resumable.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// opsSideRepo returns a repo on main and a side branch whose tip edits
// b.txt; main has its own commit touching a.txt.
func opsSideRepo(t *testing.T, kind string, conflict bool) (string, RepoBackend, string) {
	t.Helper()
	dir, bp := initKindRepo(t, kind)
	b := *bp
	ctx := context.Background()
	if err := b.CreateBranch(ctx, "side"); err != nil {
		t.Fatalf("create side: %v", err)
	}
	if err := b.CheckoutBranch(ctx, "side"); err != nil {
		t.Fatalf("checkout side: %v", err)
	}
	target := "b.txt"
	sideBody := "b side\n"
	if conflict {
		target, sideBody = "a.txt", "a side\n"
	}
	if err := writeRepoFile(dir, target, sideBody); err != nil {
		t.Fatal(err)
	}
	if err := b.Stage(ctx, target); err != nil {
		t.Fatal(err)
	}
	if err := b.CommitStaged(ctx, "side change"); err != nil {
		t.Fatalf("side commit: %v", err)
	}
	if err := b.CheckoutBranch(ctx, "main"); err != nil {
		t.Fatalf("checkout main: %v", err)
	}
	mainTarget, mainBody := "a.txt", "a main\n"
	if conflict {
		mainTarget, mainBody = "a.txt", "a main\n"
	}
	if err := writeRepoFile(dir, mainTarget, mainBody); err != nil {
		t.Fatal(err)
	}
	if err := b.Stage(ctx, mainTarget); err != nil {
		t.Fatal(err)
	}
	if err := b.CommitStaged(ctx, "main change"); err != nil {
		t.Fatalf("main commit: %v", err)
	}
	return dir, b, ""
}

func TestOperationsCleanMergeRebasePickRevert(t *testing.T) {
	for _, kind := range []string{"git", "zeta"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			// Merge: diverged branches, clean merge commit.
			dir, b, _ := opsSideRepo(t, kind, false)
			if err := b.Merge(ctx, "side"); err != nil {
				t.Fatalf("merge: %v", err)
			}
			rows, err := b.Commits(ctx, CommitQuery{Limit: 1})
			if err != nil || len(rows) != 1 {
				t.Fatalf("tip after merge = %+v (%v)", rows, err)
			}
			if len(rows[0].Parents) != 2 {
				t.Errorf("merge tip parents = %v, want 2", rows[0].Parents)
			}
			if body, _ := os.ReadFile(filepath.Join(dir, "b.txt")); string(body) != "b side\n" {
				t.Errorf("b.txt after merge = %q", body)
			}
			if st, err := b.MergeState(ctx); err != nil || st.Active() {
				t.Errorf("merge state after clean merge = %+v (%v)", st, err)
			}

			// Rebase: a fresh pair, side (edit b) onto main.
			dir, b, _ = opsSideRepo(t, kind, false)
			if err := b.Rebase(ctx, "side"); err != nil {
				t.Fatalf("rebase: %v", err)
			}
			if body, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(body) != "a main\n" {
				t.Errorf("a.txt after rebase = %q", body)
			}
			if body, _ := os.ReadFile(filepath.Join(dir, "b.txt")); string(body) != "b side\n" {
				t.Errorf("b.txt after rebase = %q", body)
			}

			// Cherry-pick: pick the side commit onto main.
			dir, b, _ = opsSideRepo(t, kind, false)
			rows, err = b.Commits(ctx, CommitQuery{Limit: 10})
			if err != nil {
				t.Fatal(err)
			}
			var sideHash string
			for _, r := range rows {
				if r.Message == "side change" {
					sideHash = r.Hash
					break
				}
			}
			if sideHash == "" {
				// The side commit is not on main's first-parent log; read the branch tip.
				all, _ := b.Commits(ctx, CommitQuery{Limit: 10})
				_ = all
			}
			if kind == "git" {
				sideHash = gitRun(t, dir, "rev-parse", "side")
			}
			if sideHash == "" {
				// zeta: branch tip from the ref.
				c, err := b.Commits(ctx, CommitQuery{Limit: 1})
				_ = c
				_ = err
				// cherry-pick "side" resolves through the backend's revision syntax.
				sideHash = "side"
			}
			if err := b.CherryPick(ctx, sideHash); err != nil {
				t.Fatalf("cherry-pick %s: %v", sideHash, err)
			}
			if body, _ := os.ReadFile(filepath.Join(dir, "b.txt")); string(body) != "b side\n" {
				t.Errorf("b.txt after cherry-pick = %q", body)
			}

			// Revert: undo the picked change on main.
			if err := b.Revert(ctx, "HEAD"); err != nil {
				t.Fatalf("revert: %v", err)
			}
			if body, _ := os.ReadFile(filepath.Join(dir, "b.txt")); string(body) != "b\n" {
				t.Errorf("b.txt after revert = %q", body)
			}
		})
	}
}

func TestOperationsConflictStopsBothBackends(t *testing.T) {
	for _, kind := range []string{"git", "zeta"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			for _, op := range []string{"merge", "rebase", "cherry-pick"} {
				dir, b, _ := opsSideRepo(t, kind, true)
				var rev = "side"
				var err error
				switch op {
				case "merge":
					err = b.Merge(ctx, rev)
				case "rebase":
					err = b.Rebase(ctx, rev)
				case "cherry-pick":
					if kind == "git" {
						rev = gitRun(t, dir, "rev-parse", "side")
					}
					err = b.CherryPick(ctx, rev)
				}
				if !errors.Is(err, ErrOperationConflicts) {
					t.Fatalf("%s %s = %v, want ErrOperationConflicts", kind, op, err)
				}
				st, serr := b.MergeState(ctx)
				if serr != nil || !st.Active() || st.Kind != op {
					t.Fatalf("%s %s merge state = %+v (%v)", kind, op, st, serr)
				}
				if len(st.Files) != 1 || st.Files[0].Path != "a.txt" {
					t.Fatalf("%s %s conflicts = %+v", kind, op, st.Files)
				}
				// A second start while one is active is refused.
				if err := b.Merge(ctx, "side"); !errors.Is(err, ErrOperationActive) {
					t.Errorf("%s %s second start = %v, want ErrOperationActive", kind, op, err)
				}
				if err := b.AbortOperation(ctx); err != nil {
					t.Fatalf("%s %s abort: %v", kind, op, err)
				}
				st, serr = b.MergeState(ctx)
				if serr != nil || st.Active() {
					t.Fatalf("%s %s state after abort = %+v (%v)", kind, op, st, serr)
				}
				body, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
				if strings.TrimSpace(string(body)) != "a main" {
					t.Errorf("%s %s a.txt after abort = %q", kind, op, body)
				}
			}
		})
	}
}
