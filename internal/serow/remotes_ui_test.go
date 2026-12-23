package serow

// remotes_ui_test.go covers V4: the sync chip's push-tags verb, the
// remotes dialog (list, add, validation, remove confirmation) and the
// capability-gated menu items.

import (
	"strings"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/egoist/mygo/ui"
)

// noRemoteCapsBackend hides the remote-management and tag-push verbs.
type noRemoteCapsBackend struct{ git.RepoBackend }

func (noRemoteCapsBackend) CanRemoteManage() bool { return false }
func (noRemoteCapsBackend) CanPushTags() bool     { return false }

// openSyncChip opens the sync chip's menu on dir.
func openSyncChip(t *testing.T, dir string) (*ui.Tester, *workspaceTab) {
	t.Helper()
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 12)
	clickSyncChip(t, tr, "origin/main, 1 ahead, 1 behind; fetch, pull or push")
	pump(tr, 4)
	return tr, app.tab()
}

// clickSyncChip waits for the status bar's sync walk to publish the
// upstream label before clicking it. A fixed number of frames is not
// enough when the suite is busy and the backend read lands late.
func clickSyncChip(t *testing.T, tr *ui.Tester, label string) {
	t.Helper()
	waitFrameText(t, tr, label)
	if err := tr.Click(label); err != nil {
		t.Fatalf("sync chip %q: %v", label, err)
	}
}

// TestSyncChipPushTags publishes local tags to the tracking remote.
func TestSyncChipPushTags(t *testing.T) {
	dir := syncGitRepo(t)
	origin := gitRun(t, dir, "remote", "get-url", "origin")
	gitRun(t, dir, "tag", "v1")
	tr, _ := openSyncChip(t, dir)
	if !menuShows(tr, "Push tags") {
		t.Fatalf("sync menu lost Push tags: %v", tr.Texts())
	}
	if err := chooseMenu(tr, "Push tags"); err != nil {
		t.Fatalf("push tags item: %v", err)
	}
	waitFrameText(t, tr, "Tags pushed")
	if tags := gitRun(t, origin, "tag"); !strings.Contains(tags, "v1") {
		t.Fatalf("remote tags = %q, want v1", tags)
	}
}

// TestSyncChipHidesRemoteVerbsWhenUnsupported proves the capability bits:
// a backend without remote management shows neither extra verb.
func TestSyncChipHidesRemoteVerbsWhenUnsupported(t *testing.T) {
	dir := syncGitRepo(t)
	tr, wt := openSyncChip(t, dir)
	// Close the menu, swap the backend and reopen.
	tr.CloseMenu()
	wt.mu.Lock()
	old := wt.backend
	wt.backend = noRemoteCapsBackend{RepoBackend: old}
	wt.mu.Unlock()
	t.Cleanup(func() {
		wt.mu.Lock()
		wt.backend = old
		wt.mu.Unlock()
	})
	app.invalidate()
	pump(tr, 3)
	clickSyncChip(t, tr, "origin/main, 1 ahead, 1 behind; fetch, pull or push")
	pump(tr, 4)
	for _, item := range []string{"Push tags", "Manage remotes…"} {
		if menuShows(tr, item) {
			t.Errorf("unsupported backend still offered %q", item)
		}
	}
}

// TestManageRemotesDialog drives the full remotes flow: empty-form
// validation, add, duplicate error, remove confirm and cancel.
func TestManageRemotesDialog(t *testing.T) {
	dir := syncGitRepo(t)
	origin := gitRun(t, dir, "remote", "get-url", "origin")
	tr, _ := openSyncChip(t, dir)
	if !menuShows(tr, "Manage remotes…") {
		t.Fatalf("sync menu lost Manage remotes: %v", tr.Texts())
	}
	if err := chooseMenu(tr, "Manage remotes…"); err != nil {
		t.Fatalf("manage remotes item: %v", err)
	}
	waitFrameText(t, tr, "Remotes configured for this repository.")
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && !tr.HasText(origin) {
		pump(tr, 2)
	}
	if !tr.HasText(origin) {
		t.Fatalf("origin URL never listed: %v", tr.Texts())
	}

	// Empty form stays inline.
	if err := tr.Click("Add remote"); err != nil {
		t.Fatalf("add remote: %v", err)
	}
	pump(tr, 3)
	if !tr.HasText("Remote name and URL are required.") {
		t.Fatalf("empty add was not refused inline: %v", tr.Texts())
	}

	// Add mirror through the two fields.
	mirrorURL := "https://example.invalid/mirror.git"
	clickText(t, tr, "Remote name…")
	tr.Type("mirror")
	pump(tr, 2)
	clickText(t, tr, "Remote URL…")
	tr.Type(mirrorURL)
	pump(tr, 2)
	if err := tr.Click("Add remote"); err != nil {
		t.Fatalf("add remote 2: %v", err)
	}
	// A text field's own content shows in Tester.Texts since mygo beta15,
	// so wait on the backend and the landed row rather than the form text.
	deadline = time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if out := gitRun(t, dir, "remote"); strings.Contains(out, "mirror") &&
			tr.HasText(mirrorURL) {
			landed := false
			for _, r := range app.remotes.rows {
				if r.Name == "mirror" && r.URL == mirrorURL {
					landed = true
					break
				}
			}
			if landed {
				break
			}
		}
		pump(tr, 2)
	}
	if out := gitRun(t, dir, "remote"); !strings.Contains(out, "mirror") {
		t.Fatalf("git remote = %q, want mirror", out)
	}
	if !tr.HasText(mirrorURL) {
		t.Fatalf("mirror row never landed: %v", tr.Texts())
	}
	writePNG(t, "vcs-remotes", tr)

	// A duplicate refuses inline and keeps the dialog open.
	clickText(t, tr, "Remote name…")
	tr.Type("origin")
	pump(tr, 2)
	clickText(t, tr, "Remote URL…")
	tr.Type("https://example.invalid/dup.git")
	pump(tr, 2)
	if err := tr.Click("Add remote"); err != nil {
		t.Fatalf("add remote duplicate: %v", err)
	}
	deadline = time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && !tr.HasText(`remote "origin" already exists`) {
		pump(tr, 2)
	}
	if !tr.HasText(`remote "origin" already exists`) || !app.remotes.open.Peek() {
		t.Fatalf("duplicate error = %v open=%v", tr.Texts(), app.remotes.open.Peek())
	}

	// Remove mirror: Cancel keeps it, Remove drops it.
	if err := tr.Click("Remove remote mirror"); err != nil {
		t.Fatalf("remove remote row: %v", err)
	}
	waitFrameText(t, tr, "Remove remote mirror? Its remote-tracking branches and tracking configuration will be removed.")
	if err := tr.Click("Cancel"); err != nil {
		t.Fatalf("cancel remove: %v", err)
	}
	pump(tr, 3)
	if out := gitRun(t, dir, "remote"); !strings.Contains(out, "mirror") {
		t.Fatalf("cancel removed the remote: %q", out)
	}
	if err := tr.Click("Remove remote mirror"); err != nil {
		t.Fatalf("remove remote row 2: %v", err)
	}
	waitFrameText(t, tr, "Remove remote mirror? Its remote-tracking branches and tracking configuration will be removed.")
	if err := tr.Click("Remove"); err != nil {
		t.Fatalf("confirm remove: %v", err)
	}
	deadline = time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if out := gitRun(t, dir, "remote"); !strings.Contains(out, "mirror") {
			break
		}
		pump(tr, 2)
	}
	if out := gitRun(t, dir, "remote"); strings.Contains(out, "mirror") {
		t.Fatalf("mirror still configured: %q", out)
	}
	deadline = time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && tr.HasText(mirrorURL) {
		pump(tr, 2)
	}
	if tr.HasText(mirrorURL) {
		t.Fatalf("mirror row stayed after removal: %v", tr.Texts())
	}

	if err := tr.Click("Close"); err != nil {
		t.Fatalf("close dialog: %v", err)
	}
	pump(tr, 3)
	if app.remotes.open.Peek() {
		t.Fatal("the remotes dialog stayed open after Close")
	}
}
