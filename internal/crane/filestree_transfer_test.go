package crane

// filestree_transfer_test.go covers the tree's Cut, Copy and Paste.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestPasteFiles runs the batch verb on a scratch worktree.
func TestPasteFiles(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{
		"a.txt":        "one\n",
		"b.txt":        "two\n",
		"sub/keep.txt": "keep\n",
	})
	moves, err := pasteFiles(dir, fileTransfer{Root: dir, Paths: []string{"a.txt"}}, "sub")
	if err != nil {
		t.Fatalf("copy: %v", err)
	}
	if len(moves) != 1 || moves[0] != [2]string{"a.txt", "sub/a.txt"} {
		t.Fatalf("copy moves = %v", moves)
	}
	if body, rerr := os.ReadFile(filepath.Join(dir, "sub/a.txt")); rerr != nil || string(body) != "one\n" {
		t.Fatalf("copied body = %q (%v)", body, rerr)
	}
	if _, err := pasteFiles(dir, fileTransfer{Root: dir, Paths: []string{"a.txt"}}, "sub"); err == nil ||
		!strings.Contains(err.Error(), "already exists") {
		t.Fatalf("collision = %v, want an exists refusal", err)
	}
	moves, err = pasteFiles(dir, fileTransfer{Root: dir, Paths: []string{"b.txt"}, Cut: true}, "sub")
	if err != nil || len(moves) != 1 {
		t.Fatalf("cut: %v %v", moves, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "b.txt")); !os.IsNotExist(err) {
		t.Fatalf("the cut source survived: %v", err)
	}
	if body, rerr := os.ReadFile(filepath.Join(dir, "sub/b.txt")); rerr != nil || string(body) != "two\n" {
		t.Fatalf("moved body = %q (%v)", body, rerr)
	}
}

// TestTreeCutCopyPaste drives the chords: copy a file into a directory,
// then cut another and let the open tab follow the move.
func TestTreeCutCopyPaste(t *testing.T) {
	tr, tab, _, dir := openFilesFlow(t)
	pump(tr, 6)

	// Copy top.go into src.
	if err := tr.Click("top.go"); err != nil {
		t.Fatal(err)
	}
	pump(tr, 4)
	tr.Key(ui.Cmd, ui.KeyC)
	pump(tr, 3)
	// The clipboard carries crane's payload beside the plain paths.
	if payload, ok := app.clipboardFile(); !ok || len(payload.Paths) != 1 || payload.Paths[0] != "top.go" {
		t.Fatalf("Copy kept %+v (ok=%v)", payload, ok)
	}
	if err := tr.Click("src"); err != nil {
		t.Fatal(err)
	}
	pump(tr, 4)
	tr.Key(ui.Cmd, ui.KeyV)
	waitFileBody(t, filepath.Join(dir, "src/top.go"), "package top\n\n// root known line\n")
	// The landing clears the tree caches; wait for the index to rebuild so
	// the next click meets real rows.
	waitTreeListing(t, tr, tab, "src")
	pump(tr, 2)

	// Cut one.go into docs; its open tab follows.
	if err := tr.Click("one.go"); err != nil {
		t.Fatal(err)
	}
	pump(tr, 4)
	if tab.activeFileTab() == nil || tab.activeFileTab().path != "src/one.go" {
		t.Fatalf("one.go did not land in the preview seat: %v", tabPaths(tab))
	}
	tr.Key(ui.Cmd, ui.KeyX)
	pump(tr, 3)
	if err := tr.Click("docs"); err != nil {
		t.Fatal(err)
	}
	pump(tr, 4)
	tr.Key(ui.Cmd, ui.KeyV)
	waitFileBody(t, filepath.Join(dir, "docs/one.go"), "package one\n\n// the flow's known line\n")
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if _, err := os.Stat(filepath.Join(dir, "src/one.go")); os.IsNotExist(err) {
			break
		}
		pump(tr, 2)
	}
	if _, err := os.Stat(filepath.Join(dir, "src/one.go")); !os.IsNotExist(err) {
		t.Fatalf("the cut source survived: %v", err)
	}
	pump(tr, 6) // the landing remaps the open faces on the frame
	ft := tab.activeFileTab()
	if ft == nil || ft.path != "docs/one.go" {
		t.Fatalf("the open tab did not follow the move: %+v", ft)
	}
}

// TestFilesRowMenuActions checks the row menu's new verbs and that Open
// Changes lands a diff tab.
func TestFilesRowMenuActions(t *testing.T) {
	tr, tab, _, dir := openFilesFlow(t)
	pump(tr, 6)
	if err := writeWorktreeFile(dir+"/top.go", "package top\n\n// edited in the worktree\n"); err != nil {
		t.Fatal(err)
	}
	gen := tab.statusGenNow()
	go tab.loadStatus()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 2)
		if tab.statusGenNow() != gen {
			break
		}
	}
	pump(tr, 4)
	has := func(items []string, want string) bool {
		return slices.Contains(items, want)
	}
	// An empty clipboard hides Paste, as the reference explorer does.
	if err := tr.RightClick("top.go"); err != nil {
		t.Fatal(err)
	}
	items := tr.Menu()
	for _, want := range []string{"Cut", "Copy", "Reveal in file manager", "Open in Terminal", "Open Changes"} {
		if !has(items, want) {
			t.Fatalf("the row menu lacks %q: %v", want, items)
		}
	}
	if has(items, "Paste") {
		t.Fatalf("Paste showed for an empty clipboard: %v", items)
	}
	tr.CloseMenu()
	pump(tr, 2)
	// A valid payload brings Paste back.
	app.copyFiles([]string{"top.go"}, false)
	pump(tr, 2)
	if err := tr.RightClick("top.go"); err != nil {
		t.Fatal(err)
	}
	items = tr.Menu()
	if !has(items, "Paste") {
		t.Fatalf("Paste stayed hidden with a payload: %v", items)
	}
	if err := tr.ChooseMenuItem("Open Changes"); err != nil {
		t.Fatal(err)
	}
	pump(tr, 6)
	if ft := tab.activeFileTab(); ft == nil || ft.kind != fileDiff {
		t.Fatalf("Open Changes opened %+v", ft)
	}
}

// TestPasteDir pins the paste target rule.
func TestPasteDir(t *testing.T) {
	for _, c := range []struct {
		path string
		dir  bool
		want string
	}{
		{"", false, ""},
		{"src", true, "src"},
		{"src/one.go", false, "src"},
		{"top.go", false, ""},
	} {
		if got := pasteDir(c.path, c.dir); got != c.want {
			t.Errorf("pasteDir(%q, %v) = %q, want %q", c.path, c.dir, got, c.want)
		}
	}
	if got, want := shellQuote("/a/it's here"), `'/a/it'\''s here'`; got != want {
		t.Errorf("shellQuote = %q, want %q", got, want)
	}
}

// tabPaths names the open tabs for a test's log.
func tabPaths(t *workspaceTab) []string {
	out := make([]string, len(t.openFiles))
	for i := range t.openFiles {
		out[i] = t.openFiles[i].path
	}
	return out
}

// waitFileBody pumps until path holds want.
func waitFileBody(t *testing.T, path, want string) {
	t.Helper()
	deadline := time.Now().Add(slowWait(10 * time.Second))
	for time.Now().Before(deadline) {
		if body, err := os.ReadFile(path); err == nil && string(body) == want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	body, err := os.ReadFile(path)
	t.Fatalf("%s = %q (%v), want %q", path, body, err, want)
}
