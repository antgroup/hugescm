package serow

// filesops_test.go drives the Files view's working-tree tree and its
// file-operation menus end to end.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// pumpUntil polls cond while rendering frames.
func pumpUntil(t *testing.T, tr *ui.Tester, cond func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if cond() {
			pump(tr, 2)
			return
		}
		pump(tr, 2)
	}
	t.Fatalf("%s never happened", what)
}

// TestFilesWorktreeTree pins the new tree's semantics: worktree files
// (untracked included) show, ignored paths and repository internals do
// not, and an empty directory stays visible.
func TestFilesWorktreeTree(t *testing.T) {
	tr, tab, _, dir := openFilesFlow(t)
	waitTreeListing(t, tr, tab, "")

	if err := writeWorktreeFile(dir+"/untracked.go", "package untracked\n"); err != nil {
		t.Fatal(err)
	}
	if err := writeWorktreeFile(dir+"/ignored.log", "noise\n"); err != nil {
		t.Fatal(err)
	}
	if err := writeWorktreeFile(dir+"/.gitignore", "*.log\n"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "emptydir"), 0o755); err != nil {
		t.Fatal(err)
	}
	tab.refreshAll()
	pumpUntil(t, tr, func() bool {
		rows, loaded, _, _ := tab.treeListing("")
		if !loaded {
			return false
		}
		for _, r := range rows {
			if r.Name == "untracked.go" {
				return true
			}
		}
		return false
	}, "the refreshed index")

	if !tr.HasText("untracked.go") {
		t.Errorf("the untracked file never showed: %v", tr.Texts())
	}
	if !tr.HasText("emptydir") {
		t.Errorf("the empty directory never showed: %v", tr.Texts())
	}
	if tr.HasText("ignored.log") {
		t.Errorf("an ignored file showed in the tree: %v", tr.Texts())
	}
	rows, _, _, _ := tab.treeListing("")
	for _, r := range rows {
		if r.Name == ".git" || r.Name == ".zeta" {
			t.Errorf("the repository internals showed as tree rows: %v", rows)
		}
	}
}

// TestFilesOpsCreateDialog creates a file through the head's + menu and
// the name dialog, and checks the disk, the tab and the tree.
func TestFilesOpsCreateDialog(t *testing.T) {
	tr, tab, _, dir := openFilesFlow(t)
	waitTreeListing(t, tr, tab, "")

	if err := tr.Click("New file or folder"); err != nil {
		t.Fatalf("the + button: %v", err)
	}
	pump(tr, 2)
	if err := chooseMenu(tr, "New File…"); err != nil {
		t.Fatalf("New File menu item: %v", err)
	}
	pump(tr, 2)
	if !app.fileOpOpen.Peek() || app.fileOpKind != fileOpNewFile {
		t.Fatalf("the create dialog never opened (open %v kind %v)", app.fileOpOpen.Peek(), app.fileOpKind)
	}
	tr.Type("hello.go")
	pump(tr, 2)
	tr.Key(0, ui.KeyEnter)
	pumpUntil(t, tr, func() bool { return !app.fileOpOpen.Peek() }, "the create dialog to close")

	if _, err := os.Stat(filepath.Join(dir, "hello.go")); err != nil {
		t.Fatalf("the file never landed on disk: %v", err)
	}
	if len(tab.openFiles) != 1 || tab.openFiles[0].path != "hello.go" {
		t.Errorf("the new file's tab = %v", tab.openFiles)
	}
	pumpUntil(t, tr, func() bool {
		rows, loaded, _, _ := tab.treeListing("")
		if !loaded {
			return false
		}
		for _, r := range rows {
			if r.Name == "hello.go" {
				return true
			}
		}
		return false
	}, "the new file in the tree")
	if !tr.HasText("hello.go") {
		t.Errorf("the tree never showed the new file: %v", tr.Texts())
	}
}

// TestFilesOpsRenameKeepsTab checks rename through the row menu: the
// disk moves, the open code tab and the selection follow.
func TestFilesOpsRenameKeepsTab(t *testing.T) {
	tr, tab, _, dir := openFilesFlow(t)
	waitTreeListing(t, tr, tab, "")
	// Capture the tree row before the opened tab shares its label: after
	// that, the label names two elements and a right-click may land on the
	// chip instead of the row.
	row, ok := tr.Find("top.go")
	if !ok {
		t.Fatalf("the top.go row never showed: %v", tr.Texts())
	}
	tr.ClickAt(ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2})
	pumpUntil(t, tr, func() bool {
		ft := tab.activeFileTab()
		return ft != nil && ft.ed != nil
	}, "top.go's editor")

	// Let the tab's off-frame loads land before the menu opens: a page
	// rebuild while a drawn menu is up takes it down.
	waitDiagQuiet(t, tr)
	tr.RightClickAt(ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2})
	pump(tr, 1)
	if err := tr.Click("Rename…"); err != nil {
		t.Fatalf("Rename menu item: %v", err)
	}
	pump(tr, 2)
	if !app.fileOpOpen.Peek() || app.fileOpKind != fileOpRename {
		t.Fatalf("the rename dialog never opened (open %v kind %v)", app.fileOpOpen.Peek(), app.fileOpKind)
	}
	app.fileOpText.Set("main.go")
	app.invalidate()
	tr.Frame()
	tr.Key(0, ui.KeyEnter)
	pumpUntil(t, tr, func() bool { return !app.fileOpOpen.Peek() }, "the rename dialog to close")

	if _, err := os.Stat(filepath.Join(dir, "top.go")); !os.IsNotExist(err) {
		t.Errorf("the old name still stands: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(dir, "main.go"))
	if err != nil || !strings.Contains(string(body), "root known line") {
		t.Fatalf("the renamed file = %q, %v", body, err)
	}
	tab.mu.Lock()
	paths := make([]string, 0, len(tab.openFiles))
	for _, ft := range tab.openFiles {
		paths = append(paths, ft.path)
	}
	sel := tab.selPath
	tab.mu.Unlock()
	if len(paths) != 1 || paths[0] != "main.go" {
		t.Errorf("the open tabs = %v, want the renamed path", paths)
	}
	if sel != "main.go" {
		t.Errorf("the selection = %q, want main.go", sel)
	}
	pumpUntil(t, tr, func() bool {
		rows, loaded, _, _ := tab.treeListing("")
		if !loaded {
			return false
		}
		for _, r := range rows {
			if r.Name == "main.go" {
				return true
			}
			if r.Name == "top.go" {
				return false
			}
		}
		return false
	}, "the tree to show the new name")
}

// TestFilesOpsDirtyBlocks refuses a rename while the file's buffer has
// unsaved text, naming the file.
func TestFilesOpsDirtyBlocks(t *testing.T) {
	tr, tab, _, _ := openFilesFlow(t)
	waitTreeListing(t, tr, tab, "")
	if err := tr.Click("top.go"); err != nil {
		t.Fatalf("open top.go: %v", err)
	}
	pumpUntil(t, tr, func() bool {
		ft := tab.activeFileTab()
		return ft != nil && ft.ed != nil
	}, "top.go's editor")
	tab.mu.Lock()
	ft := tab.activeFileTab()
	ft.ed.Buffer.Set(ft.ed.Buffer.String() + "// edited\n")
	tab.mu.Unlock()

	app.askRename(tab, "top.go")
	if app.fileOpOpen.Peek() {
		t.Fatal("a dirty buffer let the rename dialog open")
	}
	pump(tr, 3)
	if !tr.HasText("Save changes to top.go first") {
		t.Errorf("the dirty refusal toast never showed: %v", tr.Texts())
	}
}

// TestFilesOpsDeleteConfirm deletes through the row menu and the
// destructive alert.
func TestFilesOpsDeleteConfirm(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir()) // keep the trash on the test volume
	tr, tab, _, dir := openFilesFlow(t)
	waitTreeListing(t, tr, tab, "")

	tr.RightClick("notes.blueprint")
	pump(tr, 1)
	if err := tr.Click("Delete…"); err != nil {
		t.Fatalf("Delete menu item: %v", err)
	}
	pumpUntil(t, tr, func() bool { return app.confirmDelete.Peek() }, "the delete confirm to open")
	label := "Delete"
	if app.deleteToTrash {
		label = "Move to Trash"
	}
	if err := tr.Click(label); err != nil {
		t.Fatalf("confirm button %q: %v", label, err)
	}
	pumpUntil(t, tr, func() bool {
		_, err := os.Stat(filepath.Join(dir, "notes.blueprint"))
		return os.IsNotExist(err) && !app.confirmDelete.Peek()
	}, "the delete to land")
	pumpUntil(t, tr, func() bool {
		rows, loaded, _, _ := tab.treeListing("")
		if !loaded {
			return false
		}
		for _, r := range rows {
			if r.Name == "notes.blueprint" {
				return false
			}
		}
		return true
	}, "the tree to drop the deleted row")
}

// TestDeleteOpenFileClosesItsTab pins the delete landing: a deleted file's
// tab goes away instead of remaining as a ghost with an empty path.
func TestDeleteOpenFileClosesItsTab(t *testing.T) {
	tr, tab, _, dir := openFilesFlow(t)
	waitTreeListing(t, tr, tab, "")
	app.openCodeTab(tab, "top.go")
	app.openCodeTab(tab, "src/one.go")
	pump(tr, 6)
	app.startFileOp(tab, fileOpDelete, "top.go", "", false)
	pumpUntil(t, tr, func() bool {
		_, err := os.Stat(filepath.Join(dir, "top.go"))
		return os.IsNotExist(err)
	}, "top.go to be deleted")
	pump(tr, 4)
	tab.mu.Lock()
	defer tab.mu.Unlock()
	for i := range tab.openFiles {
		p := tab.openFiles[i].path
		if p == "" || p == "top.go" || strings.HasPrefix(p, "/") {
			t.Fatalf("delete left a ghost tab at %d: %q (files %+v)", i, p, tab.openFiles)
		}
	}
	if tab.activeFile < 0 || tab.activeFile >= len(tab.openFiles) {
		t.Fatalf("delete left activeFile %d with %d tabs", tab.activeFile, len(tab.openFiles))
	}
}

// TestDeleteOpenDirectoryClosesChildTabs is the directory counterpart.
func TestDeleteOpenDirectoryClosesChildTabs(t *testing.T) {
	tr, tab, _, dir := openFilesFlow(t)
	waitTreeListing(t, tr, tab, "")
	app.openCodeTab(tab, "src/one.go")
	app.openCodeTab(tab, "src/inner/two.md")
	pump(tr, 6)
	app.startFileOp(tab, fileOpDelete, "src", "", false)
	pumpUntil(t, tr, func() bool {
		_, err := os.Stat(filepath.Join(dir, "src"))
		return os.IsNotExist(err)
	}, "src/ to be deleted")
	pump(tr, 4)
	tab.mu.Lock()
	defer tab.mu.Unlock()
	for i := range tab.openFiles {
		if p := tab.openFiles[i].path; p == "src" || strings.HasPrefix(p, "src/") || strings.HasPrefix(p, "/") {
			t.Fatalf("directory delete left a ghost tab: %q", p)
		}
	}
}

// TestFileOpResultIgnoresAnotherRepo keeps a late verb from remapping the
// tabs of a repository opened after it started.
func TestFileOpResultIgnoresAnotherRepo(t *testing.T) {
	tr, tab, _, dir := openFilesFlow(t)
	waitTreeListing(t, tr, tab, "")
	app.openCodeTab(tab, "top.go")
	pump(tr, 4)
	app.mu.Lock()
	app.fileOpResult = &fileOpResult{
		kind: fileOpDelete, root: "/some/other/repo", oldPath: "top.go",
	}
	app.mu.Unlock()
	app.fileOpTick()
	tab.mu.Lock()
	defer tab.mu.Unlock()
	if len(tab.openFiles) != 1 || tab.openFiles[0].path != "top.go" {
		t.Fatalf("a foreign file-op result touched this repo's tabs: %+v", tab.openFiles)
	}
	if _, err := os.Stat(filepath.Join(dir, "top.go")); err != nil {
		t.Fatalf("the ignored result touched the disk: %v", err)
	}
}

// waitDiagQuiet pumps until the diagnostics stop landing and the rebuilds
// they ask for are done: a page rebuild remounts the tree, and would take
// a drawn context menu down mid-click.
func waitDiagQuiet(t *testing.T, tr *ui.Tester) {
	t.Helper()
	deadline := time.Now().Add(slowWait(5 * time.Second))
	quiet := 0
	for time.Now().Before(deadline) {
		tr.Frame()
		app.diag.mu.Lock()
		busy := app.diag.landing != nil || len(app.diag.queue) > 0
		app.diag.mu.Unlock()
		if busy || app.rebuildDirty.Load() {
			quiet = 0
		} else if quiet++; quiet >= 12 {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
}
