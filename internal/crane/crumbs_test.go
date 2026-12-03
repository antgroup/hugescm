package crane

// crumbs_test.go covers the status bar's path breadcrumb.

import (
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestStatusCrumbsBrowse opens a nested file, then walks back to its
// directory through the status bar.
func TestStatusCrumbsBrowse(t *testing.T) {
	resetAppState()
	dir := scratchGitRepo(t, map[string]string{
		"src/crane/diff.go": "package crane\nfunc f() {}\n",
	})
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 8)
	wt := app.tab()
	wt.viewSel = viewFiles
	app.openCodeTab(wt, "src/crane/diff.go")
	pump(tr, 8)

	for _, want := range []string{"Browse src", "Browse src/crane"} {
		if _, ok := tr.Find(want); !ok {
			t.Fatalf("missing crumb %q: %v", want, tr.Texts())
		}
	}
	if err := tr.Click("Browse src/crane"); err != nil {
		t.Fatalf("crumb click: %v", err)
	}
	pump(tr, 4)
	if wt.viewSel != viewFiles {
		t.Fatalf("crumb did not switch the rail to Files: %v", wt.viewSel)
	}
	if !wt.treeOpenDirs["src"] || !wt.treeOpenDirs["src/crane"] {
		t.Fatalf("crumb did not expand the path: %v", wt.treeOpenDirs)
	}
}

// TestDumpReviewBatch writes the review batch's shots for the eye.
func TestDumpReviewBatch(t *testing.T) {
	out := "../../bin/crane"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	// Crumbs plus blame on a nested file.
	resetAppState()
	dir := scratchGitRepo(t, map[string]string{
		"src/crane/diff.go": "package crane\nfunc f() {}\n",
	})
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 8)
	wt := app.tab()
	wt.viewSel = viewFiles
	app.openCodeTab(wt, "src/crane/diff.go")
	app.toggleBlame(wt)
	pump(tr, 14)
	writeShot(t, out+"/review-crumbs-dark.png", tr)

	// The All side on a two-hunk diff.
	tr2, wt2 := openTwoHunkDiff(t, true)
	if r, ok := tr2.Find("Comparison side"); ok {
		_ = r
	}
	if err := tr2.Click("Comparison side: Worktree; click to change"); err != nil {
		t.Fatalf("mode chip: %v (texts %v)", err, tr2.Texts())
	}
	pump(tr2, 4)
	if err := tr2.Click("Comparison side: Staged; click to change"); err != nil {
		t.Fatalf("mode chip 2: %v (texts %v)", err, tr2.Texts())
	}
	pump(tr2, 8)
	_ = wt2
	writeShot(t, out+"/review-diff-all-dark.png", tr2)
}
