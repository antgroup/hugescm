package serow

// crumbs_test.go covers the status bar's path breadcrumb.

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestStatusCrumbsBrowse opens a nested file, then walks back to its
// directory through the status bar.
func TestStatusCrumbsBrowse(t *testing.T) {
	resetAppState()
	dir := scratchGitRepo(t, map[string]string{
		"src/serow/diff.go": "package serow\nfunc f() {}\n",
	})
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 8)
	wt := app.tab()
	wt.viewSel = viewFiles
	app.invalidate()
	app.openCodeTab(wt, "src/serow/diff.go")
	pump(tr, 8)

	for _, want := range []string{"Browse src", "Browse src/serow"} {
		if _, ok := tr.Find(want); !ok {
			t.Fatalf("missing crumb %q: %v", want, tr.Texts())
		}
	}
	if err := tr.Click("Browse src/serow"); err != nil {
		t.Fatalf("crumb click: %v", err)
	}
	pump(tr, 4)
	if wt.viewSel != viewFiles {
		t.Fatalf("crumb did not switch the rail to Files: %v", wt.viewSel)
	}
	if !wt.treeOpenDirs["src"] || !wt.treeOpenDirs["src/serow"] {
		t.Fatalf("crumb did not expand the path: %v", wt.treeOpenDirs)
	}
}
