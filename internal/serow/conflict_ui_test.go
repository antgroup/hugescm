package serow

// conflict_ui_test.go drives the merge-conflict surface end to end: the
// sidebar banner, the inline block actions, Mark resolved, Continue and
// Abort, over a real git merge conflict.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/pkg/zeta"
)

// conflictedRepo commits a base, diverging side/main edits to one file,
// and leaves git's failed merge in the worktree.
func conflictedRepo(t *testing.T) string {
	t.Helper()
	dir := scratchGitRepo(t, map[string]string{"a.txt": "one\ntwo\nthree\n"})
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
	if err := exec.Command("git", "-C", dir, "merge", "side").Run(); err == nil {
		t.Fatal("merge unexpectedly clean")
	}
	return dir
}

// TestConflictDiffFlagsMarkers pins DiffState.Flagged over a real
// conflicted worktree: a diff showing the marker block flags its lines
// as a conflict instead of ordinary added text.
func TestConflictDiffFlagsMarkers(t *testing.T) {
	dir := conflictedRepo(t)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 10)
	tab := app.tab()
	app.openDiffTab(tab, "a.txt", false)
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for {
		ft := tab.activeFileTab()
		if ft != nil && ft.diffSeat.State != nil && len(ft.diffSeat.State.Flagged) > 0 {
			for _, f := range ft.diffSeat.State.Flagged {
				if f.First > f.Last {
					t.Fatalf("flag range inverted: %+v", f)
				}
			}
			writeShot(t, "../../bin/serow/diff-conflict-flags.png", tr)
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the conflicted diff never flagged its markers (texts %v)", tr.Texts())
		}
		pump(tr, 2)
	}
}

// TestConflictResolveAndContinue drives the whole resolution: Review
// opens the file, Take ours rewrites the marker block, Mark resolved
// stages it, Continue commits the merge.
func TestConflictResolveAndContinue(t *testing.T) {
	dir := conflictedRepo(t)
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 12)
	waitFrameText(t, tr, "MERGE IN PROGRESS")

	if err := tr.Click("Review conflicts"); err != nil {
		t.Fatalf("review: %v", err)
	}
	pump(tr, 4)
	waitFrameText(t, tr, "1 unresolved block")
	// The merge editor's face: three panes, the focused-conflict chip and
	// the toolbar verbs.
	for _, want := range []string{"INCOMING", "CURRENT", "RESULT", "Conflict 1", "Accept current side", "Accept incoming side", "Accept current", "Accept incoming"} {
		if !tr.HasText(want) {
			t.Fatalf("%q missing from the merge editor: %v", want, tr.Texts())
		}
	}

	// The current side's accept rewrites the focused marker block.
	if err := tr.Click("Accept current side"); err != nil {
		t.Fatalf("accept current side: %v", err)
	}
	pump(tr, 3)
	if !tr.HasText("No conflicts") {
		t.Fatalf("the conflict survived the accept: %v", tr.Texts())
	}

	if err := tr.Click("Complete merge"); err != nil {
		t.Fatalf("complete merge: %v", err)
	}
	waitFrameText(t, tr, "Marked resolved")
	waitFrameText(t, tr, "All conflicts resolved")

	if err := tr.Click("Continue Merge"); err != nil {
		t.Fatalf("continue: %v", err)
	}
	pump(tr, 2)
	if err := tr.Click("Yes, continue"); err != nil {
		t.Fatalf("confirm continue: %v", err)
	}
	deadline := 0
	for !strings.Contains(gitRun(t, dir, "log", "-1", "--pretty=%P"), " ") {
		pump(tr, 1)
		deadline++
		if deadline > 200 {
			t.Fatal("the merge was never committed")
		}
	}
	body, err := os.ReadFile(filepath.Join(dir, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "one\nMAIN\nthree\n" {
		t.Errorf("resolved content = %q", body)
	}
	// The state readout clears once the merge commits.
	deadline = 0
	for tr.HasText("MERGE IN PROGRESS") {
		pump(tr, 1)
		deadline++
		if deadline > 200 {
			t.Fatal("the merge banner survived the commit")
		}
	}
}

// TestConflictAbortRestoresWorktree pins Abort: the confirm rolls the
// worktree back to our side.
func TestConflictAbortRestoresWorktree(t *testing.T) {
	dir := conflictedRepo(t)
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 12)
	waitFrameText(t, tr, "MERGE IN PROGRESS")
	if err := tr.Click("Abort Merge"); err != nil {
		t.Fatalf("abort: %v", err)
	}
	pump(tr, 2)
	if err := tr.Click("Yes, abort"); err != nil {
		t.Fatalf("confirm abort: %v", err)
	}
	deadline := 0
	for tr.HasText("MERGE IN PROGRESS") {
		pump(tr, 1)
		deadline++
		if deadline > 200 {
			t.Fatal("the merge banner survived the abort")
		}
	}
	body, err := os.ReadFile(filepath.Join(dir, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "one\nMAIN\nthree\n" {
		t.Errorf("aborted content = %q", body)
	}
}

// TestZetaConflictResolveAndContinue drives the same flow on zeta's
// in-process backend, whose index keeps no unmerged stages: the marker
// scan and the message-supplied merge continue are the seams under test.
func zetaConflictedRepo(t *testing.T) string {
	t.Helper()
	dir := newTestRepo(t)
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tester@example.com")
	b, err := git.OpenZetaBackend(dir)
	if err != nil {
		t.Fatalf("backend: %v", err)
	}
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(writeWorktreeFile(filepath.Join(dir, "a.txt"), "one\ntwo\nthree\n"))
	must(b.Stage(ctx, "a.txt"))
	must(b.CommitStaged(ctx, "base"))
	must(b.CreateBranch(ctx, "side"))
	must(b.CheckoutBranch(ctx, "side"))
	must(writeWorktreeFile(filepath.Join(dir, "a.txt"), "one\nSIDE\nthree\n"))
	must(b.Stage(ctx, "a.txt"))
	must(b.CommitStaged(ctx, "side"))
	must(b.CheckoutBranch(ctx, "main"))
	must(writeWorktreeFile(filepath.Join(dir, "a.txt"), "one\nMAIN\nthree\n"))
	must(b.Stage(ctx, "a.txt"))
	must(b.CommitStaged(ctx, "main"))
	err = b.Repo().Worktree().Merge(ctx, &zeta.MergeOptions{From: "side", Message: []string{"merge side"}})
	if err == nil {
		t.Fatal("merge unexpectedly clean")
	}
	st, err := b.MergeState(ctx)
	must(err)
	if !st.Active() || len(st.Files) != 1 {
		t.Fatalf("fixture merge state = %+v", st)
	}
	_ = b.Close()

	return dir
}

func TestZetaConflictResolveAndContinue(t *testing.T) {
	dir := zetaConflictedRepo(t)
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 12)
	waitFrameText(t, tr, "MERGE IN PROGRESS")
	if err := tr.Click("Review conflicts"); err != nil {
		t.Fatalf("review: %v", err)
	}
	pump(tr, 4)
	waitFrameText(t, tr, "Accept incoming")
	// The toolbar's accept applies the incoming side to the focused block.
	if err := tr.Click("Accept incoming"); err != nil {
		t.Fatalf("accept incoming: %v", err)
	}
	pump(tr, 3)
	if err := tr.Click("Complete merge"); err != nil {
		t.Fatalf("complete merge: %v", err)
	}
	waitFrameText(t, tr, "Marked resolved")
	waitFrameText(t, tr, "All conflicts resolved")
	if err := tr.Click("Continue Merge"); err != nil {
		t.Fatalf("continue: %v", err)
	}
	pump(tr, 2)
	if err := tr.Click("Yes, continue"); err != nil {
		t.Fatalf("confirm continue: %v", err)
	}
	deadline := 0
	for tr.HasText("MERGE IN PROGRESS") {
		pump(tr, 1)
		deadline++
		if deadline > 200 {
			t.Fatal("the merge banner survived the commit")
		}
	}
	body, err := os.ReadFile(filepath.Join(dir, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "one\nSIDE\nthree\n" {
		t.Errorf("resolved content = %q", body)
	}
}

// TestConflictBlocksCommitAndBulkStage pins the safety gates: an
// unresolved conflict refuses a commit and a bulk stage.
func TestConflictBlocksCommitAndBulkStage(t *testing.T) {
	dir := conflictedRepo(t)
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 12)
	waitFrameText(t, tr, "MERGE IN PROGRESS")
	wt := app.tab()
	waitFrameText(t, tr, "1 file unresolved")

	wt.commitStaged("message")
	pump(tr, 2)
	if msg := app.errMsg(); !strings.Contains(msg, "conflicts are not resolved") {
		t.Fatalf("commit banner = %q", msg)
	}

	// A bulk stage skips the conflict row and says why.
	wt.setIncluded(files.MergeChanges(wt.stagedSnapshot(), wt.unstagedSnapshot()), true)
	waitFrameText(t, tr, "Resolve conflicts in their editor first")
	deadline := 0
	for wt.mergeSnapshot().Unresolved() != 1 {
		pump(tr, 1)
		deadline++
		if deadline > 100 {
			t.Fatal("bulk stage changed the conflict state")
		}
	}
}

// twoConflictRepo leaves two content conflicts in one file.
func twoConflictRepo(t *testing.T) string {
	t.Helper()
	base := "a\nx1\nc\nd\ne\nf\ng\nx2\ni\n"
	side := "a\nS1\nc\nd\ne\nf\ng\nS2\ni\n"
	main := "a\nM1\nc\nd\ne\nf\ng\nM2\ni\n"
	dir := scratchGitRepo(t, map[string]string{"a.txt": base})
	gitRun(t, dir, "branch", "side")
	gitRun(t, dir, "switch", "-q", "side")
	if err := writeWorktreeFile(filepath.Join(dir, "a.txt"), side); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "commit", "-q", "-am", "side")
	gitRun(t, dir, "switch", "-q", "main")
	if err := writeWorktreeFile(filepath.Join(dir, "a.txt"), main); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "commit", "-q", "-am", "main")
	if err := exec.Command("git", "-C", dir, "merge", "side").Run(); err == nil {
		t.Fatal("merge unexpectedly clean")
	}
	return dir
}

// TestConflictNavigationAndFocusAccepts pins that Next moves the focus
// and each accept lands on that block, not the first one.
func TestConflictNavigationAndFocusAccepts(t *testing.T) {
	dir := twoConflictRepo(t)
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 12)
	waitFrameText(t, tr, "MERGE IN PROGRESS")
	if err := tr.Click("Review conflicts"); err != nil {
		t.Fatalf("review: %v", err)
	}
	waitFrameText(t, tr, "2 unresolved blocks")
	if shotsEnabled() {
		_ = os.MkdirAll("../../bin/serow", 0o755)
		writeShot(t, "../../bin/serow/merge-editor-two.png", tr)
	}
	for _, want := range []string{"Conflict 1", "Conflict 2"} {
		if !tr.HasText(want) {
			t.Fatalf("%q missing: %v", want, tr.Texts())
		}
	}
	if err := tr.Click("Next conflict"); err != nil {
		t.Fatalf("next: %v", err)
	}
	pump(tr, 2)
	waitFrameText(t, tr, "2 / 2")
	// Incoming for the second conflict.
	if err := tr.Click("Accept incoming"); err != nil {
		t.Fatalf("accept incoming: %v", err)
	}
	pump(tr, 2)
	waitFrameText(t, tr, "1 / 1")
	// Current for the first.
	if err := tr.Click("Accept current"); err != nil {
		t.Fatalf("accept current: %v", err)
	}
	pump(tr, 2)
	waitFrameText(t, tr, "No conflicts")
	if err := tr.Click("Complete merge"); err != nil {
		t.Fatalf("complete: %v", err)
	}
	waitFrameText(t, tr, "Marked resolved")
	body, err := os.ReadFile(filepath.Join(dir, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	want := "a\nM1\nc\nd\ne\nf\ng\nS2\ni\n"
	if string(body) != want {
		t.Errorf("resolved = %q, want %q", body, want)
	}
}

// TestZetaMergeEditorPNGCapture writes the zeta merge editor for a
// pixel read; opt-in with SEROW_SHOTS=1.
func TestZetaMergeEditorPNGCapture(t *testing.T) {
	if !shotsEnabled() {
		t.Skip("png capture")
	}
	dir := zetaConflictedRepo(t)
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 12)
	waitFrameText(t, tr, "MERGE IN PROGRESS")
	if err := tr.Click("Review conflicts"); err != nil {
		t.Fatalf("review: %v", err)
	}
	pump(tr, 6)
	if err := os.MkdirAll("../../bin/serow", 0o755); err != nil {
		t.Fatal(err)
	}
	writeShot(t, "../../bin/serow/merge-editor-zeta.png", tr)
}

// TestConflictResolverPNGCapture writes the resolver for a pixel read;
// opt-in with SEROW_SHOTS=1.
func TestConflictResolverPNGCapture(t *testing.T) {
	if !shotsEnabled() {
		t.Skip("png capture")
	}
	dir := conflictedRepo(t)
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 12)
	waitFrameText(t, tr, "MERGE IN PROGRESS")
	if err := tr.Click("Review conflicts"); err != nil {
		t.Fatalf("review: %v", err)
	}
	pump(tr, 6)
	if err := os.MkdirAll("../../bin/serow", 0o755); err != nil {
		t.Fatal(err)
	}
	writeShot(t, "../../bin/serow/conflict-resolver.png", tr)
}
