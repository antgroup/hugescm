package serow

// discard_hardening_test.go covers the ADDED discard guarantees:
// untracked files, directory batches, and the stale/conflict/dirty
// guards that keep a confirm from acting on a moved working set.

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/egoist/mygo/ui"
)

func TestDiscardConfirmText(t *testing.T) {
	cases := []struct {
		name    string
		targets []discardTarget
		trash   bool
		want    string
		verb    string
	}{
		{
			name:    "one worktree file",
			targets: []discardTarget{{path: "a.go"}},
			want:    "Discard changes to a.go? The edits leave the worktree for good.",
			verb:    "Discard",
		},
		{
			name:    "one staged file",
			targets: []discardTarget{{path: "a.go", staged: true}},
			want:    "Discard changes to a.go? The edits leave the worktree and the index for good.",
			verb:    "Discard",
		},
		{
			name:    "one untracked file to the trash",
			targets: []discardTarget{{path: "new.txt", untracked: true}},
			trash:   true,
			want:    "Discard new file new.txt? It moves to the Trash.",
			verb:    "Discard",
		},
		{
			name:    "one untracked file, no trash",
			targets: []discardTarget{{path: "new.txt", untracked: true}},
			want:    "Delete new file new.txt permanently? Its content cannot be recovered.",
			verb:    "Delete permanently",
		},
		{
			name:    "one staged new file to the trash",
			targets: []discardTarget{{path: "new.txt", added: true, staged: true}},
			trash:   true,
			want:    "Discard new file new.txt? It moves to the Trash.",
			verb:    "Discard",
		},
		{
			name:    "one staged new file, no trash",
			targets: []discardTarget{{path: "new.txt", added: true, staged: true}},
			want:    "Delete new file new.txt permanently? Its content cannot be recovered.",
			verb:    "Delete permanently",
		},
		{
			name:    "one staged new file already gone",
			targets: []discardTarget{{path: "new.txt", added: true, staged: true, gone: true}},
			want:    "Discard new file new.txt? Only its index entry is left.",
			verb:    "Discard",
		},
		{
			name: "a mixed folder",
			targets: []discardTarget{
				{path: "a.go", staged: true},
				{path: "b.go"},
				{path: "new.txt", untracked: true},
			},
			trash: true,
			want:  "Discard the changes to 3 files? The edits leave the worktree for good. The staged edits leave the index too. 1 new file moves to the Trash.",
			verb:  "Discard",
		},
	}
	for _, tc := range cases {
		msg, verb := discardConfirmText(tc.targets, tc.trash)
		if msg != tc.want || verb != tc.verb {
			t.Errorf("%s:\n got %q / %q\nwant %q / %q", tc.name, msg, verb, tc.want, tc.verb)
		}
	}
}

func TestDiscardConflictMarks(t *testing.T) {
	for _, marks := range []string{"UU", "AA", "DD", "AU", "UA", "DU", "UD"} {
		if !discardConflictMarks(marks) {
			t.Errorf("%q did not read as a conflict", marks)
		}
	}
	for _, marks := range []string{" M", "M ", "MM", "??", "A ", " D"} {
		if discardConflictMarks(marks) {
			t.Errorf("%q read as a conflict", marks)
		}
	}
}

// discardFlow boots the app on a repository and waits for its status.
func discardFlow(t *testing.T, dir string) (*ui.Tester, *workspaceTab) {
	t.Helper()
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1000), float32(720))
	pump(tr, 10)
	tab := app.tab()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && !tab.statusLoadedNow() {
		pump(tr, 2)
	}
	// The loader's landing invalidates the frame; render it so the list
	// the test looks for is the loaded one.
	pump(tr, 2)
	return tr, tab
}

func TestDiscardUntrackedMovesToTrash(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"hello.txt": "hello\n"})
	if err := writeWorktreeFile(dir+"/new.txt", "brand new\n"); err != nil {
		t.Fatal(err)
	}
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	tr, tab := discardFlow(t, dir)
	tr.RightClick("new.txt")
	tr.Frame()
	if err := tr.Click("Discard changes…"); err != nil {
		t.Fatalf("discard item: %v", err)
	}
	pump(tr, 3)
	if !tr.HasText("moves to the Trash") {
		t.Fatalf("the untracked confirm does not name the Trash: %v", tr.Texts())
	}
	if err := tr.Click("Discard"); err != nil {
		t.Fatalf("discard answer: %v", err)
	}
	pump(tr, 8)
	if _, err := os.Stat(dir + "/new.txt"); !os.IsNotExist(err) {
		t.Errorf("the untracked file survived the discard: %v", err)
	}
	if _, err := os.Stat(filepath.Join(data, "Trash", "files", "new.txt")); err != nil {
		t.Errorf("the discarded file did not reach the Trash: %v", err)
	}
	if !tr.HasText("No changes") {
		t.Errorf("the list kept the discarded row: %v", tr.Texts())
	}
	if got := tab.unstagedSnapshot(); len(got) != 0 {
		t.Errorf("the status kept %v", got)
	}
}

func TestDiscardUntrackedPermanent(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"hello.txt": "hello\n"})
	if err := writeWorktreeFile(dir+"/new.txt", "brand new\n"); err != nil {
		t.Fatal(err)
	}
	// A file where the XDG root should be makes the trash unavailable.
	blocked := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(blocked, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_DATA_HOME", filepath.Join(blocked, "data"))
	tr, _ := discardFlow(t, dir)
	if !tr.HasText("new.txt") {
		t.Fatalf("the untracked row never showed: %v", tr.Texts())
	}
	tr.RightClick("new.txt")
	tr.Frame()
	if err := tr.Click("Discard changes…"); err != nil {
		t.Fatalf("discard item: %v", err)
	}
	pump(tr, 3)
	if !tr.HasText("permanently") {
		t.Fatalf("the no-trash confirm does not warn: %v", tr.Texts())
	}
	if err := tr.Click("Delete permanently"); err != nil {
		t.Fatalf("delete answer: %v", err)
	}
	pump(tr, 8)
	if _, err := os.Stat(dir + "/new.txt"); !os.IsNotExist(err) {
		t.Errorf("the untracked file survived the permanent delete: %v", err)
	}
}

// TestDiscardStagedAdditionMovesToTrash covers a staged new file: the
// index entry goes and the worktree copy rides the trash, like an
// untracked discard.
func TestDiscardStagedAdditionMovesToTrash(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"hello.txt": "hello\n"})
	if err := writeWorktreeFile(dir+"/new.txt", "brand new\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "new.txt")
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	tr, tab := discardFlow(t, dir)
	waitStatus(t, tr, tab, func() bool { return hasPath(tab.stagedSnapshot(), "new.txt") })
	tr.RightClick("new.txt")
	tr.Frame()
	if err := tr.Click("Discard changes…"); err != nil {
		t.Fatalf("discard item: %v", err)
	}
	pump(tr, 3)
	if !tr.HasText("moves to the Trash") {
		t.Fatalf("the staged addition confirm does not name the Trash: %v", tr.Texts())
	}
	if err := tr.Click("Discard"); err != nil {
		t.Fatalf("discard answer: %v", err)
	}
	pump(tr, 8)
	if _, err := os.Stat(dir + "/new.txt"); !os.IsNotExist(err) {
		t.Errorf("the staged file survived the discard: %v", err)
	}
	if _, err := os.Stat(filepath.Join(data, "Trash", "files", "new.txt")); err != nil {
		t.Errorf("the staged file did not reach the Trash: %v", err)
	}
	if staged := tab.stagedSnapshot(); len(staged) != 0 {
		t.Errorf("the status kept %v staged", staged)
	}
	if !tr.HasText("No changes") {
		t.Errorf("the list kept the discarded row: %v", tr.Texts())
	}
}

// TestDiscardStagedAdditionPermanent covers the no-trash fallback: the
// staged file is removed outright and the index clears.
func TestDiscardStagedAdditionPermanent(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"hello.txt": "hello\n"})
	if err := writeWorktreeFile(dir+"/new.txt", "brand new\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "new.txt")
	blocked := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(blocked, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_DATA_HOME", filepath.Join(blocked, "data"))
	tr, tab := discardFlow(t, dir)
	waitStatus(t, tr, tab, func() bool { return hasPath(tab.stagedSnapshot(), "new.txt") })
	tr.RightClick("new.txt")
	tr.Frame()
	if err := tr.Click("Discard changes…"); err != nil {
		t.Fatalf("discard item: %v", err)
	}
	pump(tr, 3)
	if err := tr.Click("Delete permanently"); err != nil {
		t.Fatalf("delete answer: %v", err)
	}
	pump(tr, 8)
	if _, err := os.Stat(dir + "/new.txt"); !os.IsNotExist(err) {
		t.Errorf("the staged file survived the permanent delete: %v", err)
	}
	if staged := tab.stagedSnapshot(); len(staged) != 0 {
		t.Errorf("the status kept %v staged", staged)
	}
}

// TestDiscardStagedAdditionPNG writes the staged-new-file confirm that
// promises the Trash.
func TestDiscardStagedAdditionPNG(t *testing.T) {
	if testing.Short() {
		t.Skip("png capture")
	}
	dir := scratchGitRepo(t, map[string]string{"hello.txt": "hello\n"})
	if err := writeWorktreeFile(dir+"/new.txt", "brand new\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "new.txt")
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		tr, tab := discardFlow(t, dir)
		tr.SetDark(dark)
		waitStatus(t, tr, tab, func() bool { return hasPath(tab.stagedSnapshot(), "new.txt") })
		tr.RightClick("new.txt")
		tr.Frame()
		if err := tr.Click("Discard changes…"); err != nil {
			t.Fatalf("discard item: %v", err)
		}
		pump(tr, 3)
		writeShot(t, "../../bin/serow/discard-staged-trash-"+name+".png", tr)
		if err := tr.Click("Cancel"); err != nil {
			t.Fatalf("cancel: %v", err)
		}
		pump(tr, 2)
	}
}

func TestDiscardFolderBatch(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{
		"keep.txt": "keep\n",
		"pkg/a.go": "package pkg\n\nfunc a() {}\n",
		"pkg/b.go": "package pkg\n\nfunc b() {}\n",
		"other.go": "package other\n",
	})
	for name, body := range map[string]string{
		"pkg/a.go": "package pkg\n\n// edit a\nfunc a() {}\n",
		"pkg/b.go": "package pkg\n\n// edit b\nfunc b() {}\n",
		"other.go": "package other\n\n// edit other\n",
	} {
		if err := writeWorktreeFile(dir+"/"+name, body); err != nil {
			t.Fatal(err)
		}
	}
	tr, tab := discardFlow(t, dir)
	// The directory group's label is the upper-cased path.
	tr.RightClick("PKG")
	tr.Frame()
	if err := chooseMenu(tr, "Discard all in folder…"); err != nil {
		t.Fatalf("folder discard item: %v", err)
	}
	pump(tr, 3)
	if !tr.HasText("Discard the changes to 2 files") {
		t.Fatalf("the folder confirm does not count two files: %v", tr.Texts())
	}
	if err := tr.Click("Discard"); err != nil {
		t.Fatalf("discard answer: %v", err)
	}
	pump(tr, 10)
	for _, name := range []string{"pkg/a.go", "pkg/b.go"} {
		body, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(body) != map[string]string{
			"pkg/a.go": "package pkg\n\nfunc a() {}\n",
			"pkg/b.go": "package pkg\n\nfunc b() {}\n",
		}[name] {
			t.Errorf("%s was not restored: %q, %v", name, body, err)
		}
	}
	// The file outside the folder keeps its edit.
	if body, _ := os.ReadFile(dir + "/other.go"); string(body) != "package other\n\n// edit other\n" {
		t.Errorf("the folder batch touched other.go: %q", body)
	}
	if staged := tab.stagedSnapshot(); len(staged) != 0 {
		t.Errorf("the batch left %v staged", staged)
	}
}

func TestDiscardStaleRefused(t *testing.T) {
	base := "hello\n"
	dir := scratchGitRepo(t, map[string]string{"hello.txt": base})
	if err := writeWorktreeFile(dir+"/hello.txt", base+"edit\n"); err != nil {
		t.Fatal(err)
	}
	tr, tab := discardFlow(t, dir)
	tr.RightClick("hello.txt")
	tr.Frame()
	if err := tr.Click("Discard changes…"); err != nil {
		t.Fatalf("discard item: %v", err)
	}
	pump(tr, 3)
	// The working set moves under the open confirm.
	gitRun(t, dir, "add", "hello.txt")
	waitStatus(t, tr, tab, func() bool { return hasPath(tab.stagedSnapshot(), "hello.txt") })
	if err := tr.Click("Discard"); err != nil {
		t.Fatalf("discard answer: %v", err)
	}
	pump(tr, 6)
	if body, err := os.ReadFile(dir + "/hello.txt"); err != nil || string(body) != base+"edit\n" {
		t.Errorf("the stale discard ran anyway: %q, %v", body, err)
	}
	if !tr.HasText("changed in the working set") {
		t.Errorf("the stale discard stayed silent: %v", tr.Texts())
	}
}

func TestDiscardDirtyBufferRefused(t *testing.T) {
	base := "hello\n"
	dir := scratchGitRepo(t, map[string]string{"hello.txt": base})
	if err := writeWorktreeFile(dir+"/hello.txt", base+"edit\n"); err != nil {
		t.Fatal(err)
	}
	tr, tab := discardFlow(t, dir)
	// Open the code tab and type, so its buffer is dirty.
	app.openCodeTab(tab, "hello.txt")
	pump(tr, 6)
	tr.Type("// unsaved\n")
	pump(tr, 4)
	ft := tab.activeFileTab()
	if ft == nil || ft.kind != fileCode || !ft.dirty() {
		t.Fatalf("the code tab is not dirty: %+v", ft)
	}
	// Ask directly: the row's own menu would sit under the code face.
	rows := files.MergeChanges(tab.stagedSnapshot(), tab.unstagedSnapshot())
	var entry git.FileEntry
	for _, f := range rows {
		if f.Path == "hello.txt" {
			entry = f
		}
	}
	app.askDiscard(tab, entry)
	pump(tr, 2)
	if err := tr.Click("Discard"); err != nil {
		t.Fatalf("discard answer: %v", err)
	}
	pump(tr, 6)
	if body, err := os.ReadFile(dir + "/hello.txt"); err != nil || string(body) != base+"edit\n" {
		t.Errorf("the dirty-buffer discard ran anyway: %q, %v", body, err)
	}
	if !tr.HasText("save or close") {
		t.Errorf("the dirty-buffer guard stayed silent: %v", tr.Texts())
	}
}

func TestDiscardTrackedReplacedByDirRefused(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"hello.txt": "hello\n"})
	if err := os.Remove(filepath.Join(dir, "hello.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "hello.txt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeWorktreeFile(filepath.Join(dir, "hello.txt", "child.txt"), "child\n"); err != nil {
		t.Fatal(err)
	}
	tr, tab := discardFlow(t, dir)
	rows := files.MergeChanges(tab.stagedSnapshot(), tab.unstagedSnapshot())
	var entry git.FileEntry
	for _, f := range rows {
		if f.Path == "hello.txt" {
			entry = f
		}
	}
	if entry.Path == "" {
		t.Fatalf("the tracked deletion never listed: %v", rows)
	}
	app.askDiscard(tab, entry)
	pump(tr, 2)
	if err := tr.Click("Discard"); err != nil {
		t.Fatalf("discard answer: %v", err)
	}
	pump(tr, 6)
	if fi, err := os.Stat(filepath.Join(dir, "hello.txt", "child.txt")); err != nil || fi == nil {
		t.Errorf("the directory guard deleted the child: %v", err)
	}
	if !tr.HasText("is now a directory") {
		t.Errorf("the directory guard stayed silent: %v", tr.Texts())
	}
}
