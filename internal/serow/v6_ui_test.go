package serow

// v6_ui_test.go covers V6's UI surfaces: commit options (allow empty,
// sign, no-verify) with the clean-tree head button, commit.template
// prefill, stash menu (staged-only, message, drop all) with capability
// hiding, Files Add to .gitignore, and picker copy verbs.

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/git"
)

// gitOutNoFatal runs one git command and returns its output regardless
// of the exit status (polling helpers).
func gitOutNoFatal(dir string, args ...string) string {
	out, _ := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	return string(out)
}

// waitFind polls until tr.Find(label) answers.
func waitFind(t *testing.T, tr *ui.Tester, label string) ui.Rect {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if r, ok := tr.Find(label); ok {
			return r
		}
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%q never showed: %v", label, tr.Texts())
	return ui.Rect{}
}

// clickButton hits the center of the named button's rect.
func clickButton(t *testing.T, tr *ui.Tester, label string) {
	t.Helper()
	r := waitFind(t, tr, label)
	tr.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	pump(tr, 2)
}

// TestCommitOptionsAndEmptyCommit drives the clean-tree commit options
// entrance, the composer options row, toggles and the empty commit.
func TestCommitOptionsAndEmptyCommit(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"a.txt": "a\n"})
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 10)
	wt := app.tab()

	// A clean tree hides the composer and keeps Commit options in the head.
	clickButton(t, tr, "Commit options")
	for _, item := range []string{"Allow empty commit", "Sign commit (-S)", "Skip hooks (--no-verify)"} {
		if !menuShows(tr, item) {
			t.Errorf("commit options menu lost %q: %v", item, tr.Texts())
		}
	}
	if err := chooseMenu(tr, "Allow empty commit"); err != nil {
		t.Fatalf("allow empty item: %v", err)
	}
	waitFrameText(t, tr, "Allow empty")
	if !wt.commitOptsNow().AllowEmpty {
		t.Fatal("allow empty did not latch")
	}
	if _, ok := tr.Find("commit-options-head"); ok {
		t.Error("head commit options stayed while the composer shows")
	}

	// The composer menu toggles skip-hooks and signing.
	clickButton(t, tr, "Commit options")
	if err := chooseMenu(tr, "Skip hooks (--no-verify)"); err != nil {
		t.Fatalf("skip hooks item: %v", err)
	}
	pump(tr, 2)
	if !wt.commitOptsNow().NoVerify {
		t.Fatal("skip hooks did not latch")
	}
	clickButton(t, tr, "Commit options")
	if err := chooseMenu(tr, "Sign commit (-S)"); err != nil {
		t.Fatalf("sign item: %v", err)
	}
	pump(tr, 2)
	if !wt.commitOptsNow().Sign {
		t.Fatal("sign did not latch")
	}
	// Signing is a backend switch the test environment has no key for;
	// toggle it back off before the commit.
	clickButton(t, tr, "Commit options")
	if err := chooseMenu(tr, "Sign commit (-S)"); err != nil {
		t.Fatalf("sign off item: %v", err)
	}
	pump(tr, 2)
	if wt.commitOptsNow().Sign {
		t.Fatal("sign did not unlatch")
	}
	if !tr.HasText("Allow empty") || !tr.HasText("No hooks") {
		t.Errorf("active switches did not show in the composer strip: %v", tr.Texts())
	}

	wt.commitMsg.Set("an empty commit")
	app.invalidate()
	pump(tr, 3)
	writePNG(t, "vcs-commit-options", tr)
	clickButton(t, tr, "Commit action")
	deadline := time.Now().Add(slowWait(10 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 2)
		if out := gitOutNoFatal(dir, "log", "-1", "--pretty=%s"); strings.TrimSpace(out) == "an empty commit" {
			break
		}
	}
	if out := gitOutNoFatal(dir, "log", "-1", "--pretty=%s"); strings.TrimSpace(out) != "an empty commit" {
		t.Fatalf("empty commit did not land: %q (err=%q)", out, app.errMsg())
	}
	if wt.commitOptsNow().AllowEmpty {
		t.Error("Allow empty did not reset after the commit")
	}
	if wt.commitOptsNow().NoVerify == false {
		t.Error("Skip hooks did not persist across the commit")
	}
}

// TestCommitOptionsHideZetaUnsupported pins the capability gating: zeta
// offers Allow empty only (no signing, no hooks to skip).
func TestCommitOptionsHideZetaUnsupported(t *testing.T) {
	dir := newTestRepo(t)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 10)
	clickButton(t, tr, "Commit options")
	if !menuShows(tr, "Allow empty commit") {
		t.Errorf("zeta lost Allow empty: %v", tr.Texts())
	}
	for _, hidden := range []string{"Sign commit (-S)", "Skip hooks (--no-verify)"} {
		if menuShows(tr, hidden) {
			t.Errorf("zeta offered unsupported %q", hidden)
		}
	}
}

// TestCommitTemplatePrefillsDraft opens a repo whose commit.template is
// configured and watches the draft seed itself.
func TestCommitTemplatePrefillsDraft(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"a.txt": "a\n"})
	if err := writeWorktreeFile(filepath.Join(dir, "commit-template.txt"), "feat: \n\n# body\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "config", "commit.template", "commit-template.txt")
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 12)
	wt := app.tab()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && wt.commitMsg.Peek() == "" {
		pump(tr, 2)
	}
	if got := wt.commitMsg.Peek(); got != "feat: \n\n# body" {
		t.Fatalf("draft = %q, want the template text", got)
	}
	if !tr.HasText("Commit message") {
		t.Errorf("a templated draft did not earn the composer: %v", tr.Texts())
	}
}

// TestStashMenuOptionsAndDropAll drives staged-only, message, default
// untracked sweep and drop-all through the UI.
func TestStashMenuOptionsAndDropAll(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"a.txt": "a\n", "b.txt": "b\n"})
	if err := writeWorktreeFile(dir+"/a.txt", "a staged\n"); err != nil {
		t.Fatal(err)
	}
	if err := writeWorktreeFile(dir+"/b.txt", "b unstaged\n"); err != nil {
		t.Fatal(err)
	}
	if err := writeWorktreeFile(dir+"/new.txt", "new\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "a.txt")
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 10)
	wt := app.tab()
	waitStatus(t, tr, wt, func() bool {
		return hasPath(wt.stagedSnapshot(), "a.txt") && hasPath(wt.unstagedSnapshot(), "b.txt")
	})

	clickRevealed(t, tr, "Stash changes")
	pump(tr, 3)
	for _, item := range []string{"Stash all changes (including untracked)", "Stash staged changes only", "Stash with message…", "Drop all stashes…"} {
		if !menuShows(tr, item) {
			t.Errorf("stash menu lost %q: %v", item, tr.Texts())
		}
	}
	if err := chooseMenu(tr, "Stash staged changes only"); err != nil {
		t.Fatalf("staged-only item: %v", err)
	}
	waitStatus(t, tr, wt, func() bool {
		return !hasPath(wt.stagedSnapshot(), "a.txt") &&
			hasPath(wt.unstagedSnapshot(), "b.txt") && hasPath(wt.unstagedSnapshot(), "new.txt")
	})
	if body, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(body) != "a\n" {
		t.Errorf("a.txt after staged-only = %q, want base", body)
	}
	if list := gitRun(t, dir, "stash", "list"); len(strings.Split(strings.TrimSpace(list), "\n")) != 1 {
		t.Fatalf("stash list after staged-only = %q", list)
	}

	// Stash with message: empty stays inline, a message lands.
	clickRevealed(t, tr, "Stash changes")
	pump(tr, 3)
	if err := chooseMenu(tr, "Stash with message…"); err != nil {
		t.Fatalf("stash message item: %v", err)
	}
	waitFrameText(t, tr, "Leave a message for this stash.")
	clickButton(t, tr, "Stash")
	pump(tr, 2)
	if !tr.HasText("Enter a message.") || !app.stashPrompt.open.Peek() {
		t.Fatalf("empty stash message not refused inline: %v", tr.Texts())
	}
	tr.Type("my stash msg")
	pump(tr, 2)
	writePNG(t, "vcs-stash-message", tr)
	clickButton(t, tr, "Stash")
	deadline := time.Now().Add(slowWait(10 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 2)
		if list := gitRun(t, dir, "stash", "list"); strings.Contains(list, "my stash msg") {
			break
		}
	}
	if list := gitRun(t, dir, "stash", "list"); !strings.Contains(list, "my stash msg") {
		t.Fatalf("stash list missing message: %q", list)
	}
	if app.stashPrompt.open.Peek() {
		t.Error("stash dialog stayed open after submit")
	}

	// Default sweep: dirty an untracked file and stash everything incl. untracked.
	if err := writeWorktreeFile(dir+"/extra.txt", "extra\n"); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, tr, wt, func() bool { return hasPath(wt.unstagedSnapshot(), "extra.txt") })
	clickRevealed(t, tr, "Stash changes")
	pump(tr, 3)
	if err := chooseMenu(tr, "Stash all changes (including untracked)"); err != nil {
		t.Fatalf("stash all item: %v", err)
	}
	deadline = time.Now().Add(slowWait(10 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 2)
		if _, err := os.Stat(filepath.Join(dir, "extra.txt")); os.IsNotExist(err) &&
			len(wt.stashesSnapshot()) == 3 {
			break
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "extra.txt")); !os.IsNotExist(err) {
		t.Fatalf("default stash left extra.txt behind (%v)", err)
	}

	// Clean tree: the Changes stash entry hides; the Stashes head carries Drop all.
	wt.viewSel = viewStashes
	app.invalidate()
	pump(tr, 6)
	waitFrameText(t, tr, "STASHES")
	clickRevealed(t, tr, "Drop all stashes")
	waitFrameText(t, tr, "Drop all stashes? This cannot be undone.")
	if err := tr.Click("Cancel"); err != nil {
		t.Fatalf("cancel drop all: %v", err)
	}
	pump(tr, 3)
	if len(wt.stashesSnapshot()) != 3 {
		t.Fatalf("cancel changed the stash list: %d", len(wt.stashesSnapshot()))
	}
	clickRevealed(t, tr, "Drop all stashes")
	waitFrameText(t, tr, "Drop all stashes? This cannot be undone.")
	if err := tr.Click("Drop all"); err != nil {
		t.Fatalf("confirm drop all: %v", err)
	}
	deadline = time.Now().Add(slowWait(10 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 2)
		if list := gitRun(t, dir, "stash", "list"); list == "" {
			break
		}
	}
	if list := gitRun(t, dir, "stash", "list"); list != "" {
		t.Fatalf("stash list after drop-all = %q", list)
	}
	deadline = time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && len(wt.stashesSnapshot()) > 0 {
		pump(tr, 2)
	}
	pump(tr, 2)
	if len(wt.stashesSnapshot()) != 0 || !tr.HasText("No stashes") {
		t.Errorf("stashes view after drop-all = %d texts=%v", len(wt.stashesSnapshot()), tr.Texts())
	}
}

// TestStashMenuOffersZetaSupported checks zeta's stash menu now that
// pkg/zeta supports staged-only and custom-message stashes.
func TestStashMenuOffersZetaSupported(t *testing.T) {
	dir := newTestRepo(t)
	if err := writeWorktreeFile(dir+"/dirty.txt", "dirty\n"); err != nil {
		t.Fatal(err)
	}
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 10)
	wt := app.tab()
	waitStatus(t, tr, wt, func() bool { return hasPath(wt.unstagedSnapshot(), "dirty.txt") })
	clickRevealed(t, tr, "Stash changes")
	pump(tr, 3)
	for _, shown := range []string{"Stash all changes (including untracked)", "Stash staged changes only", "Stash with message…"} {
		if !menuShows(tr, shown) {
			t.Errorf("zeta lost stash verb %q: %v", shown, tr.Texts())
		}
	}
}

// TestFilesAddToGitignore drives the Files row menu on a file and a
// directory.
func TestFilesAddToGitignore(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"a.txt": "a\n"})
	if err := writeWorktreeFile(dir+"/ignore.log", "log\n"); err != nil {
		t.Fatal(err)
	}
	if err := writeWorktreeFile(dir+"/build/out.bin", "bin\n"); err != nil {
		t.Fatal(err)
	}
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 8)
	wt := app.tab()
	wt.viewSel = viewFiles
	app.invalidate()
	pump(tr, 8)
	waitFind(t, tr, "ignore.log")

	tr.RightClick("ignore.log")
	pump(tr, 3)
	if err := chooseMenu(tr, "Add to .gitignore"); err != nil {
		t.Fatalf("ignore file item: %v", err)
	}
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 2)
		if body, err := os.ReadFile(filepath.Join(dir, ".gitignore")); err == nil &&
			strings.Contains(string(body), "ignore.log\n") {
			break
		}
	}
	if body, err := os.ReadFile(filepath.Join(dir, ".gitignore")); err != nil ||
		!strings.Contains(string(body), "ignore.log\n") {
		t.Fatalf(".gitignore after file ignore = %q (%v)", body, err)
	}
	waitStatus(t, tr, wt, func() bool { return !hasPath(wt.unstagedSnapshot(), "ignore.log") })

	waitFind(t, tr, "build")
	tr.RightClick("build")
	pump(tr, 3)
	if err := chooseMenu(tr, "Add to .gitignore"); err != nil {
		t.Fatalf("ignore dir item: %v", err)
	}
	deadline = time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 2)
		if body, err := os.ReadFile(filepath.Join(dir, ".gitignore")); err == nil &&
			strings.Contains(string(body), "build/\n") {
			break
		}
	}
	if body, err := os.ReadFile(filepath.Join(dir, ".gitignore")); err != nil ||
		!strings.Contains(string(body), "build/\n") {
		t.Fatalf(".gitignore after dir ignore = %q (%v)", body, err)
	}
	waitStatus(t, tr, wt, func() bool {
		return !hasPath(wt.unstagedSnapshot(), "ignore.log") && !hasPath(wt.unstagedSnapshot(), "build")
	})
}

// TestPickerCopyBranchAndTag drives the new copy verbs on the branch
// picker's rows.
func TestPickerCopyBranchAndTag(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"a.txt": "a\n"})
	gitRun(t, dir, "branch", "feature")
	gitRun(t, dir, "tag", "v1")
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 10)
	wt := app.tab()
	if err := tr.Click("Current branch main; switch branch"); err != nil {
		t.Fatalf("branch chip: %v", err)
	}
	pump(tr, 4)
	waitRefs(t, wt, tr, func(_ []git.RemoteBranch, tags []git.TagInfo) bool {
		return slices.ContainsFunc(tags, func(tag git.TagInfo) bool { return tag.Name == "v1" })
	})
	if err := tr.RightClick("feature"); err != nil {
		t.Fatalf("branch right-click: %v", err)
	}
	pump(tr, 2)
	if err := chooseMenu(tr, "Copy branch name"); err != nil {
		t.Fatalf("copy branch item: %v", err)
	}
	tr.Frame()
	if got := tr.Clipboard(); got != "feature" {
		t.Errorf("copied branch = %q, want feature", got)
	}
	if err := tr.RightClick("v1"); err != nil {
		t.Fatalf("tag right-click: %v", err)
	}
	pump(tr, 2)
	if err := chooseMenu(tr, "Copy tag name"); err != nil {
		t.Fatalf("copy tag item: %v", err)
	}
	tr.Frame()
	if got := tr.Clipboard(); got != "v1" {
		t.Errorf("copied tag = %q, want v1", got)
	}
}
