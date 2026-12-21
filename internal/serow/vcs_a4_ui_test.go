package serow

// vcs_a4_ui_test.go covers A4's UI: Changes row/multi-row Add to
// .gitignore and the annotated tag option in the create-tag dialog.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// waitGitignore polls the root .gitignore until every rule is present.
func waitGitignore(t *testing.T, tr *ui.Tester, dir string, rules ...string) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		body, _ := os.ReadFile(filepath.Join(dir, ".gitignore"))
		lines := strings.Split(string(body), "\n")
		ok := true
		for _, rule := range rules {
			if !slices.Contains(lines, rule) {
				ok = false
				break
			}
		}
		if ok {
			return
		}
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	body, _ := os.ReadFile(filepath.Join(dir, ".gitignore"))
	t.Fatalf(".gitignore = %q, want rules %v", body, rules)
}

// waitTag polls until git resolves the named tag ref.
func waitTag(t *testing.T, dir, name string) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	ref := "refs/tags/" + name
	for time.Now().Before(deadline) {
		if strings.TrimSpace(gitOutNoFatal(dir, "rev-parse", "-q", "--verify", ref)) != "" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("tag %s never landed", name)
}

// TestChangesAddToGitignore drives the single-row and multi-row ignore
// verbs and the untracked-only visibility.
func TestChangesAddToGitignore(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"tracked.txt": "tracked\n"})
	for _, name := range []string{"a.log", "b.log", "c.log"} {
		if err := writeWorktreeFile(filepath.Join(dir, name), "x\n"); err != nil {
			t.Fatal(err)
		}
	}
	if err := writeWorktreeFile(filepath.Join(dir, "tracked.txt"), "edited\n"); err != nil {
		t.Fatal(err)
	}
	tr, tab := discardFlow(t, dir)
	waitStatus(t, tr, tab, func() bool {
		return hasPath(tab.unstagedSnapshot(), "a.log") && hasPath(tab.unstagedSnapshot(), "tracked.txt")
	})

	// One untracked row: the rule lands and the row leaves the list.
	if err := tr.RightClick("a.log"); err != nil {
		t.Fatalf("right-click a.log: %v", err)
	}
	pump(tr, 2)
	if !menuShows(tr, "Add to .gitignore") {
		t.Fatalf("untracked row lost Add to .gitignore: %v", tr.Texts())
	}
	if err := chooseMenu(tr, "Add to .gitignore"); err != nil {
		t.Fatalf("ignore a.log: %v", err)
	}
	waitGitignore(t, tr, dir, "/a.log")
	waitStatus(t, tr, tab, func() bool { return !hasPath(tab.unstagedSnapshot(), "a.log") })

	// A tracked row does not offer the verb.
	if err := tr.RightClick("tracked.txt"); err != nil {
		t.Fatalf("right-click tracked.txt: %v", err)
	}
	pump(tr, 2)
	if menuShows(tr, "Add to .gitignore") {
		t.Fatalf("tracked row offered Add to .gitignore: %v", tr.Texts())
	}
	tr.Key(0, ui.KeyEscape)
	pump(tr, 2)

	// A multi-row choice ignores every untracked row in one verb.
	if err := clickWith(tr, ui.Ctrl, "b.log"); err != nil {
		t.Fatalf("ctrl-click b.log: %v", err)
	}
	pump(tr, 2)
	if err := clickWith(tr, ui.Ctrl, "c.log"); err != nil {
		t.Fatalf("ctrl-click c.log: %v", err)
	}
	pump(tr, 2)
	if err := tr.RightClick("c.log"); err != nil {
		t.Fatalf("right-click c.log: %v", err)
	}
	pump(tr, 2)
	if !menuShows(tr, "Add 2 files to .gitignore") {
		t.Fatalf("batch menu lost the gitignore verb: %v", tr.Texts())
	}
	writePNG(t, "vcs-changes-gitignore", tr)
	if err := chooseMenu(tr, "Add 2 files to .gitignore"); err != nil {
		t.Fatalf("batch ignore: %v", err)
	}
	waitGitignore(t, tr, dir, "/b.log", "/c.log")
	waitStatus(t, tr, tab, func() bool {
		return !hasPath(tab.unstagedSnapshot(), "b.log") && !hasPath(tab.unstagedSnapshot(), "c.log")
	})
	if !hasPath(tab.unstagedSnapshot(), "tracked.txt") {
		t.Errorf("batch ignore dropped tracked.txt: %v", tab.unstagedSnapshot())
	}
}

// TestCreateAnnotatedTag drives the create-tag dialog's annotated option:
// lightweight by default, annotated needs a message and writes a tag
// object carrying it.
func TestCreateAnnotatedTag(t *testing.T) {
	dir, base, _ := commitActionsRepo(t)
	tr, _ := openCommitActions(t, dir)
	short := base[:7]
	openTagDialog := func() {
		t.Helper()
		openCommitMenu(t, tr)
		if err := chooseMenu(tr, "Create tag here…"); err != nil {
			t.Fatalf("create tag item: %v", err)
		}
		pump(tr, 3)
		waitFrameText(t, tr, "Create a tag at "+short+".")
	}

	openTagDialog()
	tr.Type("v1")
	pump(tr, 2)
	if err := tr.Click("Create tag"); err != nil {
		t.Fatalf("create lightweight tag: %v", err)
	}
	waitTag(t, dir, "v1")
	if got := gitRun(t, dir, "cat-file", "-t", "v1"); got != "commit" {
		t.Errorf("lightweight tag type = %q, want commit", got)
	}
	pump(tr, 4)

	openTagDialog()
	tr.Type("v2")
	pump(tr, 2)
	if err := tr.Click("Annotated tag"); err != nil {
		t.Fatalf("annotated checkbox: %v", err)
	}
	pump(tr, 3)
	if !app.refCreate.annotated.Peek() {
		t.Fatal("the annotated option did not latch")
	}
	waitFrameText(t, tr, "Tag message…")
	if err := tr.Click("Create tag"); err != nil {
		t.Fatalf("submit empty annotated message: %v", err)
	}
	pump(tr, 3)
	if !tr.HasText("Enter a tag message.") || !app.refCreate.open.Peek() {
		t.Fatalf("empty annotated message not refused inline: open=%v texts=%v", app.refCreate.open.Peek(), tr.Texts())
	}
	if err := tr.Click("Tag message…"); err != nil {
		t.Fatalf("focus tag message: %v", err)
	}
	tr.Type("release note")
	pump(tr, 2)
	writePNG(t, "vcs-create-annotated-tag", tr)
	if err := tr.Click("Create tag"); err != nil {
		t.Fatalf("create annotated tag: %v", err)
	}
	waitTag(t, dir, "v2")
	if got := gitRun(t, dir, "cat-file", "-t", "v2"); got != "tag" {
		t.Errorf("annotated tag type = %q, want tag", got)
	}
	if got := gitRun(t, dir, "tag", "-l", "--format=%(contents:subject)", "v2"); got != "release note" {
		t.Errorf("annotated tag message = %q, want release note", got)
	}
	if got := gitRun(t, dir, "rev-parse", "v2^{commit}"); got != base {
		t.Errorf("annotated tag commit = %s, want %s", got, base)
	}
}
