package crane

// testutil_test.go holds shared test fixtures and UI dump helpers.

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/diff"
	"github.com/antgroup/hugescm/internal/icons"
	"github.com/antgroup/hugescm/pkg/zeta"
)

// slowWait stretches an in-test deadline under the race build: the
// detector makes rendering and backend calls several times slower, and
// a fixed 6s budget turns ordinary loads into flakes.
func slowWait(d time.Duration) time.Duration {
	if raceEnabled {
		return 4 * d
	}
	return d
}

// waitTermText polls the shell's grid until text lands.
func waitTermText(t *testing.T, tv *TermView, want string) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if strings.Contains(tv.GridText(), want) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("the shell never showed %q:\n%s", want, tv.GridText())
}

// dumpGitRepo builds a scratch git worktree with history worth viewing.
func dumpGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "--initial-branch=main")
	run("config", "user.name", "Charlie")
	run("config", "user.email", "cha***@example.com")
	run("config", "commit.gpgsign", "false")
	for i := 1; i <= 6; i++ {
		body := fmt.Sprintf("module zeta\n\n// commit %d of the scratch repository\nfunc f%d() {}\n", i, i)
		if err := os.WriteFile(dir+"/code.go", []byte(body+fmt.Sprintf("// line %d\n", i)), 0o644); err != nil {
			t.Fatal(err)
		}
		run("add", ".")
		run("commit", "-q", "-m", fmt.Sprintf("commit %d: keep the sample history rolling", i))
	}
	run("checkout", "-qb", "feature/lane")
	if err := os.WriteFile(dir+"/feature.go", []byte("package zeta\n\nfunc feature() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-q", "-m", "feature: add the feature entry point")
	run("checkout", "-q", "main")
	if err := os.WriteFile(dir+"/main.go", []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-q", "-m", "main: program entry alongside the feature work")
	run("merge", "-q", "--no-ff", "-m", "merge feature/lane into main", "feature/lane")
	if err := os.WriteFile(dir+"/code.go", []byte("module zeta\n\n// worktree edit, unstaged\nfunc dirty() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/untracked.txt", []byte("a brand new file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/staged.go", []byte("package zeta\n\nfunc staged() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "staged.go")
	run("stash", "-q")
	// leave dirty state again after the stash
	if err := os.WriteFile(dir+"/code.go", []byte("module zeta\n\n// worktree edit, unstaged\nfunc dirty() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// filesDumpRepo is the Files view's git fixture with four reader states.
func filesDumpRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Charlie")
	gitRun(t, dir, "config", "user.email", "cha***@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	files := map[string]string{
		"code.go":                  "module files\n\n// the reader's first known line\nfunc f() {}\n\n// the tail line\n",
		"src/main.go":              "package src\n\n// the nested reader's line\nfunc m() {}\n",
		"src/日本語 dir/nihon.md":     "# cjk\n",
		"docs/deep/book.md":        "# the docs tree\nline two\nline three\n",
		"dir with space/spaced.md": "spaced text\n",
		"empty.txt":                "",
		"assets/logo.bin":          "PNG\x00\x01\x02payload",
		"日本語/cjk.md":               "cjk root dir\n",
		// A 40-line filler doc makes the goto shot actually scroll.
		"scroll.log": strings.Join(func() []string {
			lines := make([]string, 40)
			for i := range lines {
				lines[i] = fmt.Sprintf("filler line %d keeps the reader scrolling", i+1)
			}
			return lines
		}(), "\n") + "\n",
		// The highlight fixture fires every syntax voice the theme has.
		"src/highlight.go": "package highlight\n\nimport \"fmt\"\n\n// scoreBallot weighs one ballot per voice over the lines.\nfunc scoreBallot(weights []float64, limit int) string {\n\ttotal := 0.0\n\tlabel := \"the playful drawer\"\n\tfor i := 0; i < limit; i++ {\n\t\ttotal += weights[i] * 3.14\n\t}\n\t// the tail comment, after the loop\n\treturn fmt.Sprintf(\"low %.2f\", total)\n}\n",
	}
	for name, body := range files {
		if err := writeWorktreeFile(dir+"/"+name, body); err != nil {
			t.Fatal(err)
		}
	}
	// A 1200x800 raster exercises the image fit-to-pane scale.
	if err := writeWorktreeFile(dir+"/assets/logo.png", string(testPNG(t, 1200, 800))); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "the files fixture")
	big := strings.Repeat("over the reader's cap line\n", int(maxReaderBytes)/27+2)
	if err := os.WriteFile(dir+"/big.log", []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "the over-cap one")
	// The change-bar fixture adds a dirty worktree line over the committed
	// blob.
	if err := writeWorktreeFile(dir+"/src/highlight.go",
		files["src/highlight.go"]+"// a dirty line, only in the worktree\n"); err != nil {
		t.Fatal(err)
	}
	return dir
}

// filesZetaSparseRepo exercises a zeta repository carrying a sparse
// checkout config. The Files view now walks the worktree, where sparse
// directories are physically absent, so the shot shows the plain tree.
func filesZetaSparseRepo(t *testing.T) string {
	t.Helper()
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	dir := newTestRepo(t)
	commitFilesFixture(t, dir, func(msg string) { commitFilesZeta(t, dir, msg) })
	appendZetaSparse(t, dir, []string{"src", "docs"})
	return dir
}

// unbornGitRepo makes a git repository whose HEAD never lands.
func unbornGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Charlie")
	gitRun(t, dir, "config", "user.email", "cha***@example.com")
	return dir
}

// fileHistZetaEmptyRepo was retired; the empty shot binds a path no
// commit touched.

// fileHistDumpRepo adds 201 tally.log commits to fill the lane's row
// cap.
func fileHistDumpRepo(t *testing.T) string {
	t.Helper()
	dir := filesDumpRepo(t)
	for i := 1; i <= 201; i++ {
		if err := os.WriteFile(dir+"/tally.log", []byte(fmt.Sprintf("tally line %d keeps the lane walking\n", i)), 0o644); err != nil {
			t.Fatal(err)
		}
		gitRun(t, dir, "add", "tally.log")
		gitRun(t, dir, "commit", "-q", "-m", fmt.Sprintf("tally %d", i))
	}
	return dir
}

// lanePickTip clicks the lane's tip row and waits for its changeset.
func lanePickTip(t *testing.T, tr *ui.Tester, tab *workspaceTab, msg string) string {
	t.Helper()
	// The lane's rows land off-thread; wait a frame before finding the tip.
	pump(tr, 2)
	if err := tr.Click(msg); err != nil {
		t.Fatalf("tip row click: %v (texts %v)", err, tr.Texts())
	}
	tab.mu.Lock()
	sel := tab.fileHistSel
	tab.mu.Unlock()
	if sel == "" {
		t.Fatalf("the tip pick never landed in the lane's selection")
	}
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for {
		tab.mu.Lock()
		loaded, filesFor, n := tab.commitFilesLoadedFor, tab.commitFilesFor, len(tab.commitFiles)
		tab.mu.Unlock()
		if loaded == sel && n == 1 {
			return sel
		}
		pump(tr, 2)
		if time.Now().After(deadline) {
			t.Fatalf("the narrowed changeset never landed (filesFor %q)", filesFor)
		}
	}
}

// TestDumpShell drives the shell over a real scratch repository.
func TestDumpShell(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	out := "../../bin/crane"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	resetAppState()
	dir := dumpGitRepo(t)
	run := func(args ...string) {
		t.Helper()
		if o, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, o)
		}
	}
	// Stage the worktree edit and leave a second untracked file.
	run("add", "code.go")
	if err := os.WriteFile(dir+"/notes.md", []byte("# notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The stash fixture is pushed before the tab opens.
	run("stash", "push", "-m", "the sample stash")
	// Fixture writes stay ahead of the app's git processes to avoid index
	// races.
	var sample strings.Builder
	sample.WriteString("module zeta\n\n// the sampled rewrite\n")
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&sample, "// line %d\nfunc f%d() {}\n\n", i, i)
	}
	if err := os.WriteFile(dir+"/code.go", []byte(sample.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "code.go")
	// Two spare scratch repositories stand by for the recents menu shot.
	dirB, dirC := newTestRepo(t), newTestRepo(t)
	// The Files view's fixture and its sparse zeta sibling.
	dirF := filesDumpRepo(t)
	var dirS string
	// The file-history fixtures stand by unbuilt until their shots.
	var dirUnborn, dirLane string
	shots := []struct {
		name  string
		view  viewKind
		dark  bool
		check string
		grid  string // settled in the shell's grid before the shutter
	}{
		// The before-everything shot: zero tabs, the welcome guide.
		{"welcome", viewChanges, true, "no repository", ""},
		{"shell-dark", viewChanges, true, "1 of 3 selected", ""},
		{"shell-light", viewChanges, false, "1 of 3 selected", ""},
		{"view-history", viewHistory, true, "commit 6:", ""},
		{"view-stashes", viewStashes, true, "stash@{0}", ""},
		{"view-graph", viewGraph, true, "merge feature/lane into main", ""},
		// The diff pane shot asserts on the editor state; two layout probes ride
		// the pick.
		{"diff-sample", viewChanges, true, "", ""},
		{"diff-sample-light", viewChanges, false, "", ""},
		{"editor-diff-unified", viewChanges, true, "", ""},
		{"editor-diff-split", viewChanges, true, "", ""},
		// The live shell runs one command before the dump; exit follows.
		{"terminal-live", viewChanges, true, "", "code.go"},
		// The fold and thin-bar shots cover the sidebar and terminal collapse
		// states.
		{"collapsed-side", viewChanges, true, "", ""},
		{"collapsed-term", viewChanges, true, "", ""},
		{"terminal-exited", viewChanges, true, "Restart shell", ""},
		// The zoomed terminal fills the window under the chrome.
		{"terminal-zoomed", viewChanges, true, "", ""},
		// The amend header, stash diff pane and history detail card shots.
		{"amend-mode", viewChanges, true, "Amending", ""},
		{"stash-actions", viewStashes, true, "stash@{0}", ""},
		{"history-detail", viewHistory, true, "merge feature/lane into main", ""},
		// The commit patch shot opens one file from the detail card.
		{"commit-file-diff", viewHistory, true, "", ""},
		// The Files tree and its four reader states.
		{"view-files", viewFiles, true, "", ""},
		// The file tab strip over two code tabs and one diff tab.
		{"file-tabs", viewFiles, true, "", ""},
		// A History row click opens the commit card; its file row opens the
		// patch.
		{"commit-detail", viewHistory, true, "", ""},
		{"files-binary", viewFiles, true, "", ""},
		{"files-binary-light", viewFiles, false, "", ""},
		{"files-image", viewFiles, true, "", ""},
		{"files-image-light", viewFiles, false, "", ""},
		{"files-truncated", viewFiles, true, "too large to display", ""},
		{"files-empty", viewFiles, true, "Code editor", ""}, // The empty file edits; the face is the editor.
		{"files-sparse", viewFiles, true, "main.go", ""},
		// The reader is the editor; the goto shot exercises Ctrl+G.
		{"editor-reader-dark", viewFiles, true, "", ""},
		{"editor-reader-light", viewFiles, false, "", ""},
		{"editor-goto-open", viewFiles, true, "", ""},
		{"editor-goto-jumped", viewFiles, true, "", ""},
		// The file-history lane: unborn, capped walk, empty walk, card and
		// patch.
		{"files-history-unborn", viewFiles, true, "", ""},
		{"files-history-empty", viewFiles, true, "No commits touch this file yet", ""},
		{"files-history-list", viewFiles, true, "Only the 200 most recent commits", ""},
		{"files-history-tail", viewFiles, true, "Only the 200 most recent commits", ""},
		{"files-history-card", viewFiles, true, "1 file changed in this commit", ""},
		{"files-history-patch", viewFiles, true, "", ""},
		// Queue 7's search: the bar up over a real hit.
		{"terminal-search", viewChanges, true, "Search", ""},
		// A kitty a=T plate over the shell's output.
		{"terminal-image", viewChanges, true, "", ""},
		// The settings sheet and recents menu shots.
		{"recents-menu", viewChanges, true, "", ""},
		// The Command Center overlay with a filtered query.
		{"command-center", viewFiles, true, "", ""},
		// The branch picker grows downward off the strip.
		{"branch-picker", viewHistory, true, "", ""},
		// The filtered picker with no matches shows the create row.
		{"branch-picker-filtered", viewHistory, true, "", ""},
		// The session restore shot rebuilds the tab set from session.json.
		{"session-restore", viewFiles, true, "", ""},
	}
	for _, shot := range shots {
		resetAppState()
		// The Files shots use the plain git fixture and the sparse zeta one.
		switch {
		case shot.name == "session-restore":
			// The restore shot loads the session instead of opening a tab.
			if err := writeSessionData(sessionData{
				View: viewNames[viewFiles],
				Tabs: []tabRecord{{
					Path:     dirF,
					View:     viewNames[viewFiles],
					FilesSel: "top.go",
					OpenFiles: []sessOpenFile{
						{Kind: "code", Path: "top.go"},
						{Kind: "code", Path: "src/highlight.go"},
						{Kind: "diff", Path: diffKey("code.go", true)},
					},
					ActiveFile: 1,
				}},
				Active: 0,
			}); err != nil {
				t.Fatalf("write the session: %v", err)
			}
			app.loadSession()
		case shot.name == "files-history-unborn":
			// The unborn reader face is the honest no-commits note.
			if dirUnborn == "" {
				dirUnborn = unbornGitRepo(t)
			}
			if err := app.openTab(dirUnborn); err != nil {
				t.Fatalf("open unborn: %v", err)
			}
		case shot.name == "files-history-list" || shot.name == "files-history-tail" || shot.name == "files-history-card" ||
			shot.name == "files-history-patch" || shot.name == "files-history-empty":
			// The capped-tally fixture feeds the rows, card and patch shots.
			if dirLane == "" {
				dirLane = fileHistDumpRepo(t)
			}
			if err := app.openTab(dirLane); err != nil {
				t.Fatalf("open lane: %v", err)
			}
		case shot.name != "welcome" && shot.name != "files-sparse" &&
			(strings.HasPrefix(shot.name, "view-files") || strings.HasPrefix(shot.name, "files-") ||
				strings.HasPrefix(shot.name, "editor-reader-") || strings.HasPrefix(shot.name, "editor-goto-") ||
				shot.name == "command-center"):
			if err := app.openTab(dirF); err != nil {
				t.Fatalf("open: %v", err)
			}
		case shot.name == "files-sparse":
			dirS = filesZetaSparseRepo(t)
			if err := app.openTab(dirS); err != nil {
				t.Fatalf("open sparse: %v", err)
			}
		case shot.name != "welcome":
			if err := app.openTab(dir); err != nil {
				t.Fatalf("open: %v", err)
			}
		}
		if t := app.tab(); t != nil {
			t.viewSel = shot.view
		}
		if shot.name == "file-tabs" {
			// The strip shot opens the Files tree; code tabs come from clicks.
			if wt := app.tab(); wt != nil {
				wt.viewSel = viewFiles
				wt.treeSetOpen("", true)
			}
		}
		if strings.HasPrefix(shot.name, "diff-sample") || shot.name == "editor-diff-unified" || shot.name == "editor-diff-split" {
			// The pick fields match a real row click; the wide diff was staged
			// earlier.
			if t := app.tab(); t != nil {
				t.selFile, t.pickedFile = "code.go", "code.go"
				t.selStaged, t.pickedStaged = "code.go", "code.go"
			}
		}
		// The open directories and reader file as row clicks would write them.
		for _, opener := range []string{"view-files", "files-binary", "files-binary-light", "files-image", "files-image-light", "files-truncated", "files-empty", "files-sparse",
			"editor-reader-dark", "editor-reader-light", "editor-goto-open", "editor-goto-jumped",
			// The restored active tab lives in src, so the folder opens.
			"session-restore",
			// The file-history picks: unborn ghost, empty walk and capped tally.
			"files-history-unborn", "files-history-empty",
			"files-history-list", "files-history-tail", "files-history-card", "files-history-patch"} {
			if shot.name != opener {
				continue
			}
			if wt := app.tab(); wt != nil {
				// The selPath write rides mu; loaders read it between frames.
				wt.mu.Lock()
				wt.treeOpenDirs = map[string]bool{"": true}
				switch opener {
				case "files-history-unborn":
					// A ghost pick on an unborn head opens no tab or History entrance.
					wt.selPath = "ghost.txt"
				case "view-files":
					wt.selPath = "src/main.go"
				case "files-binary", "files-binary-light":
					wt.selPath = "assets/logo.bin"
				case "files-image", "files-image-light":
					wt.selPath = "assets/logo.png"
				case "files-truncated":
					wt.selPath = "big.log"
				case "files-empty":
					wt.selPath = "empty.txt"
				case "files-sparse":
					wt.selPath = "src/main.go"
				case "editor-reader-dark", "editor-reader-light":
					wt.selPath = "src/highlight.go"
				case "session-restore":
					// The restored pick comes from the session; the src folder still
					// opens.
				case "editor-goto-open", "editor-goto-jumped":
					wt.selPath = "scroll.log"
				case "files-history-empty":
					// A real file lands its reader doc through the real History click.
					wt.selPath = "code.go"
				case "files-history-list", "files-history-tail", "files-history-card", "files-history-patch":
					wt.selPath = "tally.log"
				}
				wt.mu.Unlock()
				wt.treeSetOpen("src", opener == "view-files" || strings.HasPrefix(opener, "editor-reader-") ||
					opener == "session-restore")
				wt.treeSetOpen("docs", opener == "view-files")
			}
		}
		if shot.name == "stash-actions" {
			// The stash was pushed before openTab; pick it for the diff pane.
			if t := app.tab(); t != nil {
				t.viewSel = viewStashes
			}
		}
		if shot.name == "history-detail" {
			// The picked commit rides its card; wait for the changeset loader.
			if t := app.tab(); t != nil {
				if rows := t.commitsSnapshot(); len(rows) > 0 {
					t.selCommit = rows[0].Hash
				}
			}
		}
		app.termOpen = shot.name != "welcome" && shot.name != "amend-mode" // the panel joins where it can
		app.termZoom = shot.name == "terminal-zoomed"                      // the zoom shot: the shell fills the window
		tr := ui.NewTester(app.view, 1100, 720)
		tr.SetDark(shot.dark)
		for range 10 { // past the loaders' first landings
			tr.Frame()
			time.Sleep(30 * time.Millisecond)
		}
		// Wait for every open directory and the reader doc before the shutter.
		if strings.HasPrefix(shot.name, "view-files") ||
			(strings.HasPrefix(shot.name, "files-") && shot.name != "files-history-unborn") ||
			strings.HasPrefix(shot.name, "editor-reader-") || strings.HasPrefix(shot.name, "editor-goto-") ||
			shot.name == "command-center" || shot.name == "session-restore" {
			if wt := app.tab(); wt != nil {
				for _, d := range []string{"", "src", "docs"} {
					if wt.treeIsOpen(d) {
						waitTreeListing(t, tr, wt, d)
					}
				}
				if wt.selPath != "" {
					waitReaderDoc(t, tr, wt, wt.selPath)
				}
				pump(tr, 3)
			}
		}
		if strings.HasPrefix(shot.name, "editor-reader-") {
			// The editor tokenizer voices must paint in both appearances.
			editorReaderVoicesPainted(t, tr.Image(), shot.dark)
		}
		switch shot.name {
		case "view-graph", "history-detail", "stash-actions", "commit-file-diff":
			// The walk and changeset loaders land off-thread; wait for both.
			if wt := app.tab(); wt != nil {
				deadline := time.Now().Add(4 * time.Second)
				for time.Now().Before(deadline) && len(wt.commitsSnapshot()) == 0 {
					pump(tr, 3)
				}
				if rows := wt.commitsSnapshot(); len(rows) > 0 {
					wt.selCommit = rows[0].Hash
					for time.Now().Before(deadline) {
						pump(tr, 3)
						wt.mu.Lock()
						loaded := wt.commitFilesLoadedFor == wt.selCommit
						n := len(wt.commitFiles)
						wt.mu.Unlock()
						if loaded && n > 0 {
							break
						}
					}
				}
			}
			// The stash shot picks the list first, then waits for the patch
			// loader.
			if wt := app.tab(); wt != nil && shot.name == "stash-actions" {
				deadline := time.Now().Add(4 * time.Second)
				wt.mu.Lock()
				wt.selStash = 0
				wt.mu.Unlock()
				for time.Now().Before(deadline) && !wt.stashBusyNow() {
					pump(tr, 3)
					if wt.stashDiffMeta() == "stash@{0}" {
						break
					}
				}
			}
			// The commit patch shot waits for the tip, changeset and patch
			// loaders.
			if wt := app.tab(); wt != nil && shot.name == "commit-file-diff" {
				deadline := time.Now().Add(4 * time.Second)
				for time.Now().Before(deadline) {
					pump(tr, 3)
					wt.mu.Lock()
					loaded := wt.commitFilesLoadedFor == wt.selCommit && len(wt.commitFiles) > 0
					wt.mu.Unlock()
					if loaded {
						break
					}
				}
				wt.mu.Lock()
				wt.selCommitFile = "feature.go"
				wt.mu.Unlock()
				for time.Now().Before(deadline) {
					pump(tr, 3)
					wt.mu.Lock()
					landed := wt.commitPatchKey == wt.selCommit+"\x00feature.go"
					wt.mu.Unlock()
					if landed {
						break
					}
				}
				// The patch paints through the editor state.
				if pd := wt.commitPatchSnapshot(); pd == nil || pd.Binary || pd.New == "" {
					t.Errorf("commit-file-diff: the patch never landed a text pair")
				}
			}
		case "commit-detail":
			// A History row click fills the card; a file row opens the patch in
			// place.
			wt := app.tab()
			if wt == nil {
				t.Fatalf("commit-detail: no tab")
			}
			deadline := time.Now().Add(4 * time.Second)
			for time.Now().Before(deadline) && len(wt.commitsSnapshot()) == 0 {
				pump(tr, 3)
			}
			rows := wt.commitsSnapshot()
			if len(rows) == 0 {
				t.Fatalf("commit-detail: the walk never landed: %v", tr.Texts())
			}
			if err := tr.Click(rows[0].Message); err != nil {
				t.Fatalf("commit-detail: row click: %v (texts %v)", err, tr.Texts())
			}
			pump(tr, 2)
			wt.mu.Lock()
			pick := wt.selCommit
			n := len(wt.openFiles)
			wt.mu.Unlock()
			if pick != rows[0].Hash {
				t.Fatalf("commit-detail: the row click left pick %q", pick)
			}
			if n != 0 {
				t.Fatalf("commit-detail: the scalar 动线 spawned %d tab(s)", n)
			}
			for time.Now().Before(deadline) {
				pump(tr, 3)
				wt.mu.Lock()
				loaded, m := wt.commitFilesLoadedFor, len(wt.commitFiles)
				wt.mu.Unlock()
				if loaded == pick && m > 0 {
					break
				}
			}
			wt.mu.Lock()
			fileRow := ""
			if len(wt.commitFiles) > 0 {
				fileRow = wt.commitFiles[0].Path
			}
			wt.mu.Unlock()
			if fileRow == "" {
				t.Fatalf("commit-detail: the card's changeset never landed")
			}
			if err := tr.Click(fileRow); err != nil {
				t.Fatalf("commit-detail: stat row click: %v (texts %v)", err, tr.Texts())
			}
			pump(tr, 2)
			for time.Now().Before(deadline) {
				pump(tr, 2)
				if wt.commitPatchSnapshot() != nil {
					break
				}
			}
			if wt.commitPatchSnapshot() == nil {
				t.Fatalf("commit-detail: the opened file's patch never landed")
			}
			wt.mu.Lock()
			n = len(wt.openFiles)
			wt.mu.Unlock()
			if n != 0 {
				t.Fatalf("commit-detail: the patch 动线 spawned %d tab(s)", n)
			}
			pump(tr, 3)
		case "collapsed-side":
			// The fold hides the list column; the status chevron restores it.
			app.sidebarCollapsed = true
			pump(tr, 4)
			sz := sizes()
			if tr.HasText("CHANGES") || tr.HasText("Select all") ||
				tr.HasText("Collapse sidebar") {
				t.Errorf("collapsed-side: the list column survived the fold: %v", tr.Texts())
			}
			ex, ok := tr.Find("Expand sidebar")
			if !ok {
				t.Fatalf("collapsed-side: the status bar's restore chevron missing: %v", tr.Texts())
			}
			// The restore chevron is the status card's first left tile.
			statusCard := mustFind(t, tr, "status card")
			if ex.Y < statusCard.Y-0.5 || ex.Y+ex.H > statusCard.Y+statusCard.H+0.5 ||
				ex.X > statusCard.X+2*sz.StatusH {
				t.Errorf("collapsed-side: the restore chevron is not the status card's first left tile (x %.1f y %.1f..%.1f, card %.1f..%.1f)",
					ex.X, ex.Y, ex.Y+ex.H, statusCard.Y, statusCard.Y+statusCard.H)
			}
			// With the sidebar folded the main card owns the width; the element
			// graph proves it.
			if _, ok := tr.Find("list column card"); ok {
				t.Errorf("collapsed-side: the list column card survived the fold")
			}
			// The rail keeps its 40px card position.
			railCard := mustFind(t, tr, "rail card")
			if r, ok := tr.Find("Files view"); ok &&
				(r.X < railCard.X-0.5 || r.X+r.W > railCard.X+railCard.W+0.5) {
				t.Errorf("collapsed-side: the rail icon left its card (icon %.1f..%.1f, card %.1f..%.1f)",
					r.X, r.X+r.W, railCard.X, railCard.X+railCard.W)
			}
			// Any rail press restores the fold and switches view.
			if err := tr.Click("History view"); err != nil {
				t.Fatalf("collapsed-side: rail click: %v (texts %v)", err, tr.Texts())
			}
			pump(tr, 4)
			if app.sidebarCollapsed {
				t.Errorf("collapsed-side: the rail press never restored the fold")
			}
			if wt := app.tab(); wt == nil || wt.viewSel != viewHistory {
				t.Errorf("collapsed-side: the rail press did not switch the view")
			}
			app.sidebarCollapsed = true
			pump(tr, 2)
		case "collapsed-term":
			// The thin bar keeps a 24px head and the same live pty.
			app.termCollapsed = true
			pump(tr, 4)
			sz := sizes()
			// The thin bar's floor is the status card's top minus the gap.
			statusCard := mustFind(t, tr, "status card")
			barBottom := statusCard.Y - sz.Gap
			barTop := barBottom - sz.TermHeadH - sz.HairlineW
			lab, ok := tr.Find("Terminal dir")
			if !ok {
				t.Fatalf("collapsed-term: the bar's head identity missing: %v", tr.Texts())
			}
			if lab.Y < barTop-0.5 || lab.Y+lab.H > barBottom+0.5 {
				t.Errorf("collapsed-term: the label rode outside the thin bar (y %.1f..%.1f, band %.1f..%.1f)",
					lab.Y, lab.Y+lab.H, barTop, barBottom)
			}
			ex, ok := tr.Find("Expand panel")
			if !ok {
				t.Fatalf("collapsed-term: the expand chevron missing: %v", tr.Texts())
			}
			if ex.Y < barTop-0.5 || ex.Y+ex.H > barBottom+0.5 || ex.X+ex.W > float32(tr.Image().Bounds().Dx())-sz.WindowRim-sz.HairlineW-sz.SectionPad+0.5 {
				t.Errorf("collapsed-term: the expand chevron is not the bar's right tile (x %.1f..%.1f y %.1f..%.1f)",
					ex.X, ex.X+ex.W, ex.Y, ex.Y+ex.H)
			}
			// The collapsed body shows no panel actions.
			for _, gone := range []string{"Maximize panel", "Close terminal panel", "Search terminal bar", "Collapse panel"} {
				if tr.HasText(gone) {
					t.Errorf("collapsed-term: %q showed from the thin bar: %v", gone, tr.Texts())
				}
			}
			// Collapsing never re-ensures or closes the pty.
			tv := app.termView
			if tv == nil {
				t.Skipf("collapsed-term: no shell on this machine")
			}
			if tv.Exited.Load() {
				t.Skipf("collapsed-term: no shell on this machine")
			}
			tv.SendText("echo BAR_ALIVE\r")
			waitTermText(t, tv, "BAR_ALIVE")
			if app.termView != tv {
				t.Errorf("collapsed-term: the bar swapped its shell")
			}
		case "terminal-search":
			// Search prints two hits and drives the real grid scan.
			if tv := app.ensureTermView(); tv != nil {
				if tv.Exited.Load() {
					t.Skip("no shell")
				}
				tv.SendText("printf 'needle here\nfiller\nneedle again\n'\r")
				waitTermText(t, tv, "needle here")
				tv.OpenSearch()
				tv.RunsMu.Lock()
				tv.SearchEdit = "needle"
				tv.RunsMu.Unlock()
				tv.SearchRecalculate()
				pump(tr, 6)
				tv.RunsMu.Lock()
				n := len(tv.SearchMatches)
				tv.RunsMu.Unlock()
				if n < 2 {
					t.Fatalf("terminal-search: the scan found %d hits", n)
				}
			}
		case "command-center":
			// The Command Center overlay grows down from the strip's middle.
			tr.TypeKey(ui.Ctrl, ui.KeyP, "")
			pump(tr, 4)
			wt := app.tab()
			if wt == nil || !app.ccOpen {
				t.Fatalf("command-center: Ctrl+P never opened the overlay")
			}
			waitCCDone(t, tr, wt)
			pump(tr, 2)
			tr.Type("main")
			pump(tr, 4)
			if !tr.HasText("src/main.go") {
				t.Errorf("command-center: the query never matched src/main.go: %v", tr.Texts())
			}
			// A query's rows are files, named by the head.
			if _, ok := tr.Find("FILES"); !ok {
				t.Errorf("command-center: the FILES section head missing: %v", tr.Texts())
			}
			if _, ok := tr.Find("RECENTS"); ok {
				t.Errorf("command-center: the query's panel kept a RECENTS head")
			}
			floatShellPins(t, tr, "Command center", shot.dark)
			if tr.HasText("indexing…") {
				t.Errorf("command-center: the settled walk still shows its indexing row")
			}
			if r, ok := tr.Find("src/main.go"); ok {
				if r.Y < sizes().Strip {
					t.Errorf("command-center: the result row rides above the band's floor (y %.1f)", r.Y)
				}
				w, h := tr.Image().Bounds().Dx(), tr.Image().Bounds().Dy()
				if r.X+r.W > float32(w)-1 || r.Y+r.H > float32(h)-1 {
					t.Errorf("command-center: the row overflows the window: %v in %dx%d", r, w, h)
				}
			} else {
				t.Errorf("command-center: no result row: %v", tr.Texts())
			}
		case "branch-picker":
			// The branch pick rides the chip's press; wait for the rows.
			if err := tr.Click("Current branch main; switch branch"); err != nil {
				t.Fatalf("branch-picker: %v", err)
			}
			pump(tr, 6)
			// The geometry pin rides the feature branch's row.
			if r, ok := tr.Find("feature/lane"); !ok {
				t.Fatalf("branch-picker: the picker's rows never landed: %v", tr.Texts())
			} else {
				w, h := tr.Image().Bounds().Dx(), tr.Image().Bounds().Dy()
				if r.X+r.W > float32(w)-1 || r.Y+r.H > float32(h)-1 {
					t.Errorf("branch-picker: the panel's rows overflow the window: %v in %dx%d", r, w, h)
				}
				if wr, ok := tr.Find("Current branch main; switch branch"); ok {
					// The picker grows upward from the status bar item.
					if r.Y+r.H > wr.Y+0.5 {
						t.Errorf("branch-picker: the popover does not grow upward off the bottom item (row bottom %.1f vs item top %.1f)",
							r.Y+r.H, wr.Y)
					}
				}
			}
			// The picker shows LOCAL BRANCHES and fakes no remote section.
			if _, ok := tr.Find("LOCAL BRANCHES"); !ok {
				t.Errorf("branch-picker: the section head missing: %v", tr.Texts())
			}
			if _, ok := tr.Find("Switch or type to create a branch…"); !ok {
				t.Errorf("branch-picker: the filter's placeholder missing: %v", tr.Texts())
			}
			if tr.HasText("REMOTE BRANCHES") {
				t.Errorf("branch-picker: a faked remote section showed")
			}
			// The current branch keeps the shelf and 2px ink mark.
			if cr, ok := tr.Find("✓"); ok {
				if got := tr.Image().RGBAAt(int(cr.X)-4, int(cr.Y+cr.H/2)); !pxIs(got, tokens(true).Sunken) {
					t.Errorf("branch-picker: the current branch's wash reads %v, want the shelf", got)
				}
			} else {
				t.Errorf("branch-picker: the current branch's check missing")
			}
			// The float shell is rounded with one cast shadow.
			floatShellPins(t, tr, "Branch picker", shot.dark)
		case "branch-picker-filtered":
			if err := tr.Click("Current branch main; switch branch"); err != nil {
				t.Fatalf("branch-picker-filtered: %v", err)
			}
			pump(tr, 6)
			if _, ok := tr.Find("feature/lane"); !ok {
				t.Fatalf("branch-picker-filtered: the picker's rows never landed: %v", tr.Texts())
			}
			tr.Type("zz")
			pump(tr, 4)
			// A no-match query leaves the create row as the whole answer.
			if !tr.HasText("Create branch") || !tr.HasText("zz") {
				t.Errorf("branch-picker-filtered: the create row missing: %v", tr.Texts())
			}
			if tr.HasText("No branches match") {
				t.Errorf("branch-picker-filtered: the empty section repeated the create row")
			}
			// With every row filtered out the float shrinks to input plus create
			// row.
			if p := floatShellPins(t, tr, "Branch picker", shot.dark); p.H > 120 {
				t.Errorf("branch-picker-filtered: the panel kept %.0f tall — rows survived the honest empty state", p.H)
			}
		case "editor-goto-open":
			// Clicking the editor and pressing Ctrl+G opens the goto bar.
			focusReaderEditor(t, tr)
			tr.TypeKey(ui.Cmd, ui.KeyG, "")
			pump(tr, 4)
			if !tr.HasText("Go to line") {
				t.Errorf("editor-goto-open: the bar never showed: %v", tr.Texts())
			}
			if wt := app.tab(); wt != nil && wt.readerEditor != nil && wt.readerEditor.ScrollY() != 0 {
				t.Errorf("editor-goto-open: the editor moved to %v on open", wt.readerEditor.ScrollY())
			}
		case "editor-goto-jumped":
			// Typing a line and pressing Enter closes the bar and reveals the
			// line.
			focusReaderEditor(t, tr)
			tr.TypeKey(ui.Cmd, ui.KeyG, "")
			pump(tr, 4)
			wt := app.tab()
			if wt == nil || wt.readerEditor == nil || !tr.HasText("Go to line") {
				t.Fatalf("editor-goto-jumped: the bar never opened: %v", tr.Texts())
			}
			tr.Type("9")
			pump(tr, 2)
			tr.TypeKey(ui.Modifiers(0), ui.KeyEnter, "")
			pump(tr, 4)
			if pos := wt.readerEditor.CursorPos(); pos.Line != 8 {
				t.Errorf("editor-goto-jumped: the caret landed on line %d, want 8 (line 9, from 0)", pos.Line)
			}
			if tr.HasText("Go to line") {
				t.Errorf("editor-goto-jumped: the bar stayed open after Enter")
			}
			pump(tr, 2)
		case "diff-sample", "diff-sample-light", "editor-diff-unified", "editor-diff-split":
			// Wait for the diff loader; assert on the pair, not painted text.
			wt := app.tab()
			if wt == nil {
				t.Fatalf("%s: no tab", shot.name)
			}
			for range 10 {
				time.Sleep(300 * time.Millisecond)
				tr.Frame()
			}
			st, un := wt.stagedSnapshot(), wt.unstagedSnapshot()
			t.Logf("DBG %s: key=%q busy=%v failed=%q have=%v staged=%d unstaged=%d incl=%v loaded=%v", shot.name, func() (k string) { k, _ = wt.diffMeta(); return k }(), wt.diffBusyNow(), wt.diffFailedKey(), wt.diffSnapshot() != nil, len(st), len(un), hasPath(st, "code.go"), wt.statusLoadedNow())
			d := waitDiffKey(t, tr, wt, diffKey("code.go", true))
			if !strings.Contains(d.New, "func f1") {
				t.Errorf("%s: the staged pair's new side lost the sample: %q", shot.name, d.New[:64])
			}
			if shot.name == "editor-diff-split" {
				// The split probe flips the landed viewer.
				if wt.diffEd == nil {
					t.Fatalf("editor-diff-split: the viewer never landed")
				}
				wt.diffEd.Layout = editor.DiffSplit
				pump(tr, 4)
			}
		case "files-history-unborn":
			// The unborn head shows its honest note and mounts no tab row.
			wt := app.tab()
			if wt == nil {
				t.Fatalf("files-history-unborn: the tab never opened")
			}
			if head, _, _ := wt.treeHeadState(); head != "" {
				t.Errorf("files-history-unborn: the head landed (%s), the unborn is gone", head)
			}
			if !tr.HasText("No commits yet") {
				t.Errorf("files-history-unborn: the unborn's honest note never showed: %v", tr.Texts())
			}
			if tr.HasText("Reading ghost.txt") || hasExactText(tr, "History") || hasExactText(tr, "File history") {
				t.Errorf("files-history-unborn: reader-header furniture survived N2: %v", tr.Texts())
			}
			pump(tr, 2)
		case "files-history-empty":
			// The real History entrance binds, then a path no commit touched lands
			// empty.
			enterFileHistory(t, tr, app.tab(), "code.go")
			wt := app.tab()
			wt.mu.Lock()
			wt.fileHistPath, wt.fileHistSel, wt.fileHistPatchOpen = "never/committed.md", "", false
			wt.mu.Unlock()
			app.invalidate()
			rows := waitFileHistory(t, tr, wt, "never/committed.md")
			if len(rows) != 0 {
				t.Errorf("files-history-empty: the never-committed walk answered %d rows: %+v", len(rows), rows)
			}
			// The empty voice is one centered muted line.
			if !tr.HasText("No commits touch this file yet") {
				t.Errorf("files-history-empty: the honest empty line never showed: %v", tr.Texts())
			}
			pump(tr, 2)
		case "files-history-list":
			// The capped walk shows the tip chip, 200 rows and the tail note.
			rows := enterFileHistory(t, tr, app.tab(), "tally.log")
			if len(rows) != 200 {
				t.Errorf("files-history-list: the walk answered %d rows, want the cap 200", len(rows))
			}
			if !hasExactText(tr, "main") {
				t.Errorf("files-history-list: the tip's branch chip missing: %v", tr.Texts())
			}
			pump(tr, 2)
		case "files-history-tail":
			// A real scroll reaches the capped walk's tail note.
			rows := enterFileHistory(t, tr, app.tab(), "tally.log")
			if len(rows) != 200 {
				t.Errorf("files-history-tail: the walk answered %d rows, want the cap 200", len(rows))
			}
			tr.Scroll(700, 300, 0, 6600)
			pump(tr, 4)
			if !tr.HasText("Only the 200 most recent commits touching this file are shown") {
				t.Errorf("files-history-tail: the cap's tail note never scrolled in: %v", tr.Texts())
			}
		case "files-history-card":
			enterFileHistory(t, tr, app.tab(), "tally.log")
			// A real row click picks the card's single stat row.
			if sel := lanePickTip(t, tr, app.tab(), "tally 201"); sel == "" {
				t.Fatalf("files-history-card: the pick never landed")
			}
			pump(tr, 3)
		case "files-history-patch":
			enterFileHistory(t, tr, app.tab(), "tally.log")
			sel := lanePickTip(t, tr, app.tab(), "tally 201")
			// The stat row opens the lane's narrow diff in place.
			wt := app.tab()
			wt.mu.Lock()
			wt.fileHistPatchOpen = true
			wt.mu.Unlock()
			app.invalidate()
			_ = sel
			deadline := time.Now().Add(slowWait(8 * time.Second))
			var pd *diff.Pair
			for time.Now().Before(deadline) {
				pump(tr, 2)
				pd = wt.fileHistPatchSnapshot()
				if pd != nil {
					break
				}
			}
			// The patch paints through the editor state.
			if pd == nil || pd.Binary || pd.New == "" {
				t.Errorf("files-history-patch: the lane's patch never landed a text pair")
			}
		case "view-files":
			// The reader is the editor; assert its state holds the text.
			if wt := app.tab(); wt == nil || wt.readerEditor == nil ||
				!strings.Contains(wt.readerEditor.Buffer.String(), "the nested reader's line") {
				t.Errorf("view-files: the reader's editor never held src/main.go's text")
			}
			pump(tr, 2)
		case "recents-menu":
			app.mu.Lock()
			app.recentRepos = []string{dir, dirB, dirC}
			app.mu.Unlock()
			app.recentsOpen = true
			pump(tr, 8)
			// The recents menu keeps the float shell, cast and radius.
			if _, ok := tr.Find("Filter repositories"); !ok {
				t.Errorf("recents-menu: the filter's placeholder missing: %v", tr.Texts())
			}
			floatShellPins(t, tr, "Recent repositories", shot.dark)
			// One row grammar: every row is floatRowH tall, and the footer's
			// text shares the rows' content line (padding + icon slot + gap).
			sz := sizes()
			if rowEl, okRow := tr.Access("Recent " + dir); okRow {
				if d := rowEl.Bounds.H - sz.FloatRowH; d < -0.5 || d > 0.5 {
					t.Errorf("recents-menu: the row is %.1f tall, want floatRowH %.0f", rowEl.Bounds.H, sz.FloatRowH)
				}
			} else {
				t.Errorf("recents-menu: the first row missing: %v", tr.Texts())
			}
			if inEl, okIn := tr.Find("Filter repositories"); okIn {
				if chooEl, okCho := tr.Find("Choose directory…"); okCho {
					line := inEl.X + sz.Gap + sz.Icon + sz.XS
					if d := chooEl.X - line; d < -1 || d > 1 {
						t.Errorf("recents-menu: the chooser's text %.1f off the rows' content line %.1f", chooEl.X, line)
					}
				} else {
					t.Errorf("recents-menu: the chooser missing: %v", tr.Texts())
				}
			}
		case "file-tabs":
			// Two tree clicks open code tabs; the Changes row opens and activates
			// the diff tab.
			wt := app.tab()
			if wt == nil {
				t.Fatalf("file-tabs: the tab never opened")
			}
			waitTreeListing(t, tr, wt, "")
			featureRow, okRow := tr.Find("feature.go")
			if !okRow {
				t.Fatalf("file-tabs: the feature row never showed: %v", tr.Texts())
			}
			featureX, featureY := featureRow.X+featureRow.W/2, featureRow.Y+featureRow.H/2
			tr.ClickAt(featureX, featureY)
			waitReaderDoc(t, tr, wt, "feature.go")
			// The tree browses in one preview seat: the second click pins it,
			// then main.go opens beside it.
			tr.ClickAt(featureX, featureY)
			pump(tr, 2)
			if wt.openFiles[0].preview {
				t.Fatalf("file-tabs: the double click did not pin feature.go")
			}
			if err := tr.Click("main.go"); err != nil {
				t.Fatalf("file-tabs: tree click: %v (texts %v)", err, tr.Texts())
			}
			waitReaderDoc(t, tr, wt, "main.go")
			if len(wt.openFiles) != 2 || wt.activeFile != 1 {
				t.Fatalf("file-tabs: the tree clicks wrote %d tabs, active %d",
					len(wt.openFiles), wt.activeFile)
			}
			wt.viewSel = viewChanges
			pump(tr, 3)
			if err := tr.Click("code.go"); err != nil {
				t.Fatalf("file-tabs: row click: %v (texts %v)", err, tr.Texts())
			}
			// The set holds three tabs with the diff tab active.
			if len(wt.openFiles) != 3 || wt.activeFile != 2 ||
				wt.openFiles[2].path != diffKey("code.go", true) {
				t.Fatalf("file-tabs: the row click wrote %v, active %d", wt.openFiles, wt.activeFile)
			}
			// The tab row shows three labeled slots, each with a close control.
			for _, label := range []string{"Close feature.go", "Close main.go", "Close M code.go", "M code.go"} {
				if !tr.HasText(label) {
					t.Errorf("file-tabs: the tab row lost %q: %v", label, tr.Texts())
				}
			}
			// The active diff chip is surfaced and ringed; inactive chips stay
			// transparent.
			img := tr.Image()
			sz := sizes()
			tk := tokens(true)
			// The tab row starts at the reader card's top; seats keep the full
			// band.
			card, ok := tr.Find("file diff pane")
			if !ok {
				card = mustFind(t, tr, "reader pane")
			}
			act, found := tr.Find("M code.go")
			if !found || act.Y != card.Y+sz.HairlineW ||
				act.H != sz.TabRowH || act.W < sz.TabMin || act.W > sz.TabMax {
				t.Fatalf("file-tabs: the active chip's face drifted: %v (card %.0f)", act, card.Y)
			}
			ina0, ok0 := tr.Find("feature.go")
			ina1, ok1 := tr.Find("main.go")
			if !ok0 || !ok1 {
				t.Fatalf("file-tabs: the inactive chips never showed: %v", tr.Texts())
			}
			mid := int(act.Y + act.H/2)
			// The label centers on the chip's line.
			faceY := int(act.Y + act.H - 4)
			if got := img.RGBAAt(int(act.X+act.W/2), faceY); !nearStep(got, tk.Surface) {
				t.Errorf("file-tabs: active face = %v, want surface %v (±1)", got, tk.Surface)
			}
			if got := img.RGBAAt(int(act.X), mid); !washedOver(got, tk.Sunken) {
				t.Errorf("file-tabs: the active ring broke: %v", got)
			}
			for _, at := range [][2]int{{int(act.X), int(act.Y)},
				{int(act.X + act.W - 1), int(act.Y)}} {
				// The chip's top corners expose the shelf; bottom corners keep the
				// ring.
				if got := img.RGBAAt(at[0], at[1]); !pxIs(got, tk.TabBand) {
					t.Errorf("file-tabs: active corner not rounded at %v: %v, want the shelf %v", at, got, tk.TabBand)
				}
			}
			if got := img.RGBAAt(int(act.X+act.W/2), int(act.Y+act.H-1)); !pxIs(got, tk.Surface) {
				t.Errorf("file-tabs: the bottom edge is not open at the chip's mid: %v, want surface %v", got, tk.Surface)
			}
			if got := img.RGBAAt(int(act.X+act.W/2), int(act.Y)); pxIs(got, tk.Accent) {
				t.Errorf("file-tabs: the top edge still paints accent — the indicator retired")
			}
			chips := []ui.Rect{ina0, ina1, act}
			for i := 1; i < len(chips); i++ {
				prev, cur := chips[i-1], chips[i]
				if d := cur.X - (prev.X + prev.W + sz.XS); d < -0.5 || d > 0.5 {
					t.Errorf("file-tabs: chip %d rides %.1f px off the 4px gap", i, d)
				}
			}
			for i, ina := range []ui.Rect{ina0, ina1} {
				// A resting chip is transparent over the shelf.
				if got := img.RGBAAt(int(ina.X+ina.W/2), int(ina.Y+ina.H)-4); !pxIs(got, tk.TabBand) {
					t.Errorf("file-tabs: inactive chip %d face = %v, want the shelf %v", i, got, tk.TabBand)
				}
				if n := nearestVoice(img, ina, tk.Muted, tk.Sunken); n < 8 {
					t.Errorf("file-tabs: inactive chip %d's label lost its muted voice (%d px)", i, n)
				}
			}
			if n := nearestVoice(img, act, tk.Ink, tk.Surface); n < 8 {
				t.Errorf("file-tabs: the active chip's label lost its ink (%d px)", n)
			}
			// The tool row's right cluster shows the Command Center entry.
			if r, ok := tr.Find("Search files"); !ok {
				t.Errorf("file-tabs: the search button never showed: %v", tr.Texts())
			} else if r.Y < 0 || r.Y+r.H > sizes().Strip {
				t.Errorf("file-tabs: the search button rode past the tool row (y %.1f..%.1f)", r.Y, r.Y+r.H)
			}
			// The diff face is fed by the row click's included state.
			d := waitDiffKey(t, tr, wt, diffKey("code.go", true))
			if !strings.Contains(d.New, "func f1") {
				t.Errorf("file-tabs: the diff tab never fed the staged sample: %.64q", d.New)
			}
		case "session-restore":
			// Restore brings back the three tabs in order with the active code tab
			// fed.
			wt := app.tab()
			if wt == nil {
				t.Fatalf("session-restore: the session never opened a tab")
			}
			if len(wt.openFiles) != 3 || wt.activeFile != 1 ||
				wt.openFiles[1].path != "src/highlight.go" ||
				wt.openFiles[2].path != diffKey("code.go", true) {
				t.Fatalf("session-restore: the restore wrote %v, active %d", wt.openFiles, wt.activeFile)
			}
			if st := wt.openFiles[1].ed; st == nil || st.Buffer.String() == "" {
				t.Fatalf("session-restore: the active tab's reader never woke")
			}
			pump(tr, 2)
			// The tab row keeps three close controls and the active tab's facts.
			if !tr.HasText("Close top.go") || !tr.HasText("Close highlight.go") ||
				!tr.HasText("Close M code.go") {
				t.Errorf("session-restore: the tab row lost its close controls: %v", tr.Texts())
			}
			sz := sizes()
			// The History entrance moved to the status bar's right cluster.
			statusCard := mustFind(t, tr, "status card")
			if r, ok := tr.Find("File history"); !ok {
				t.Errorf("session-restore: the status bar's History entrance never showed: %v", tr.Texts())
			} else if r.Y < statusCard.Y-0.5 || r.Y+r.H > statusCard.Y+statusCard.H+0.5 {
				t.Errorf("session-restore: the History entrance rode outside the status card (y %.1f..%.1f of %.1f..%.1f)",
					r.Y, r.Y+r.H, statusCard.Y, statusCard.Y+statusCard.H)
			}
			head, _, _ := wt.treeHeadState()
			if doc := wt.readerSnapshot(head, "src/highlight.go"); doc == nil {
				t.Errorf("session-restore: the restored reader never landed its document")
			}
			if tr.HasText("›") {
				t.Errorf("session-restore: the breadcrumb's separator voice survived the retirement")
			}
			// The tab row and list header center lines stay within two pixels.
			wt.viewSel = viewChanges
			pump(tr, 2)
			if cx, okc := tr.Find("Close highlight.go"); okc {
				if ct, okt := tr.Find("CHANGES"); okt {
					// The close hit centers on the visible tongue.
					seat := mustFind(t, tr, "reader pane")
					want := seat.Y + sz.HairlineW + (sz.TabRowH - sz.TabChipH) + (sz.TabChipH-sz.TabCloseHit)/2
					if d := cx.Y - want; d < -2 || d > 2 {
						t.Errorf("session-restore: the tab chip's × hit sits %.1f px off the merged top (× top %.1f, want %.1f)", d, cx.Y, want)
					}
					if d := cx.Y + cx.H/2 - (ct.Y + ct.H/2); d < -4 || d > 4 {
						t.Errorf("session-restore: the tab chip and the list header centers are %.1f px apart", d)
					}
				} else {
					t.Errorf("session-restore: the list header never showed: %v", tr.Texts())
				}
			}
			wt.viewSel = viewFiles
			pump(tr, 2)
			// The status bar's left half has only the repo item's name as ink.
			imgS := tr.Image()
			tkk := tokens(true)
			inkPx := 0
			for y := int(statusCard.Y); y < int(statusCard.Y+statusCard.H); y++ {
				for x := int(statusCard.X); x < int(statusCard.X)+260; x++ {
					c := imgS.RGBAAt(x, y)
					if absII(int(c.R), int(tkk.Ink.R)) <= 40 &&
						absII(int(c.G), int(tkk.Ink.G)) <= 40 &&
						absII(int(c.B), int(tkk.Ink.B)) <= 40 {
						inkPx++
					}
				}
			}
			if inkPx < 3 {
				t.Errorf("session-restore: the left half's item ink never landed (%d px)", inkPx)
			}
			// The session round-trips the restored set losslessly.
			snap := app.sessionSnapshot()
			if len(snap.Tabs) != 1 || len(snap.Tabs[0].OpenFiles) != 3 || snap.Tabs[0].ActiveFile != 1 {
				t.Errorf("session-restore: the snapshot lost the set: %+v", snap.Tabs)
			}
		case "amend-mode":
			// Amend mode pre-fills the draft from the tip's message.
			if t := app.tab(); t != nil {
				t.commitMsg = "the user's draft, JIC"
				t.beginAmend()
			}
			tr.Frame()
		case "terminal-live":
			// One command at the real shell, then wait for its answer.
			tv := app.ensureTermView()
			if tv.Exited.Load() {
				t.Skipf("%s: no shell on this machine", shot.name)
			}
			tv.SendText("ls\r")
			deadline := time.Now().Add(slowWait(8 * time.Second))
			for time.Now().Before(deadline) && !strings.Contains(tv.GridText(), shot.grid) {
				time.Sleep(50 * time.Millisecond)
			}
			if !strings.Contains(tv.GridText(), shot.grid) {
				t.Errorf("%s: the shell's grid never showed %q:\n%s",
					shot.name, shot.grid, tv.GridText())
			}
			pump(tr, 3)
		case "terminal-image":
			tv := app.ensureTermView()
			if tv.Exited.Load() {
				t.Skipf("%s: no shell on this machine", shot.name)
			}
			tv.SendText("echo settled\r")
			deadline0 := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline0) && !strings.Contains(tv.GridText(), "settled") {
				time.Sleep(50 * time.Millisecond)
			}
			// The shell settles its prompt, then a tall kitty plate lands and the
			// shutter samples pixels.
			img := image.NewNRGBA(image.Rect(0, 0, 24, 160))
			for x := range 12 {
				for y := range 160 {
					img.SetNRGBA(x, y, color.NRGBA{R: 210, A: 255})
				}
			}
			for x := 12; x < 24; x++ {
				for y := range 160 {
					img.SetNRGBA(x, y, color.NRGBA{G: 210, A: 255})
				}
			}
			var buf bytes.Buffer
			if err := png.Encode(&buf, img); err != nil {
				t.Fatal(err)
			}
			tv.Surf.Inject([]byte("\x1b_Ga=T,f=100,q=1,i=11;" + base64.StdEncoding.EncodeToString(buf.Bytes()) + "\x1b\\"))
			if !pumpUntilOverlay(tr, tv) {
				t.Errorf("%s: the ledger took no placement", shot.name)
			}
			tv.SendText("echo after\r")
			waitForTerm(t, tv, "after", 8*time.Second)
			pump(tr, 10)
			tv.RS.Update()
			reds, greens := 0, 0
			if cx, okc := tr.Find("Terminal"); okc {
				reds, greens = countTierInk(tr.Image(), image.Rect(int(cx.X), int(cx.Y), int(cx.X)+int(cx.W), int(cx.Y)+int(cx.H)))
			}
			t.Logf("%s: shutter scan red=%d green=%d", shot.name, reds, greens)
			t.Logf("%s: shutter scan red=%d green=%d", shot.name, reds, greens)
			if reds <= 0 || greens <= 0 {
				t.Errorf("%s: the fixture's colors never composited (reds=%d greens=%d)", shot.name, reds, greens)
			}
		case "terminal-exited":
			// Close the shell and wait for the EXITED voice and restart action.
			if _, err := exec.LookPath("bash"); err != nil {
				t.Skip("no shell on this machine")
			}
			tv := app.ensureTermView()
			tv.Pty.Close()
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) && !tv.Exited.Load() {
				time.Sleep(50 * time.Millisecond)
			}
			if !tv.Exited.Load() {
				t.Errorf("%s: the shell's exit never surfaced", shot.name)
			}
			pump(tr, 4)
		}
		if shot.check != "" && !tr.HasText(shot.check) {
			t.Errorf("%s: %q missing: %v", shot.name, shot.check, tr.Texts())
		}
		// No files shot carries the retired reader header label.
		if strings.HasPrefix(shot.name, "files-") && tr.HasText("Reading ") {
			t.Errorf("%s: the retired 44px reader header left residue: %v", shot.name, tr.Texts())
		}
		// Every repository shot shows the branch widget; the zoom is the
		// exemption.
		if shot.name != "welcome" && shot.name != "files-history-unborn" &&
			shot.name != "terminal-zoomed" &&
			!tr.HasText("Current branch main; switch branch") {
			t.Errorf("%s: the tool row never showed the branch: %v", shot.name, tr.Texts())
		}
		if shot.name == "welcome" && (tr.HasText("Commit message") || tr.HasText("Current branch")) {
			t.Errorf("%s: the welcome state leaked workspace furniture: %v", shot.name, tr.Texts())
		}
		if shot.name == "welcome" {
			f, werr := os.Create(out + "/" + shot.name + ".png")
			if werr != nil {
				t.Fatal(werr)
			}
			if err := png.Encode(f, tr.Image()); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			continue
		}
		// The tool row is one quiet drag surface between the widgets and icon
		// cluster.
		if shot.name != "terminal-zoomed" && shot.name != "recents-menu" &&
			shot.name != "branch-picker" && shot.name != "branch-picker-filtered" &&
			shot.name != "command-center" {
			img := tr.Image()
			sz := sizes()
			yMid := int(sz.Strip) / 2
			strip := img.RGBAAt(850, yMid)
			// The quiet band reads one color at its mid, top and bottom.
			for _, at := range [][2]int{{2, yMid}, {6, yMid}, {1, yMid}, {16, yMid}, {850, 4}, {850, int(sz.Strip) - 4}} {
				// Bottom samples may ride the flush seats' ambient halo.
				if got := img.RGBAAt(at[0], at[1]); !nearStep(got, ui.RGBA(strip.R, strip.G, strip.B, 1)) {
					t.Errorf("%s: the tool row's band broke at %v: %v vs %v", shot.name, at, got, strip)
				}
			}
			// The row under the strip never reads the band's own color.
			// The strip paints no bottom hairline; the row below wears no ink.
			row := img.RGBAAt(850, int(sz.Strip))
			tk := tokens(shot.dark)
			for _, bad := range []color.RGBA{
				{tk.HairlineStrong.R, tk.HairlineStrong.G, tk.HairlineStrong.B, 0xff},
				{tk.Hairline.R, tk.Hairline.G, tk.Hairline.B, 0xff},
			} {
				if row == bad {
					t.Errorf("%s: the strip's bottom hairline should be retired, the row under the band still wears its ink", shot.name)
				}
			}
			// The repository item sits inside the status card's inner band.
			if r, ok := tr.Find("Switch repository"); ok {
				szz := sizes()
				card, cardOK := tr.Find("status card")
				if !cardOK {
					t.Fatalf("%s: the status readout card never showed", shot.name)
				}
				// The folded shots lead with the restore chevron.
				_, folded := tr.Find("Expand sidebar")
				leading := card.X + szz.HairlineW + szz.SectionPad
				if folded {
					leading += szz.StatusH + szz.Gap
				}
				if d := int(r.X) - int(leading); d < -1 || d > 1 {
					t.Errorf("%s: the repo item starts at %.1f, want the card's leading inset %.1f (sectionPad %v%s)",
						shot.name, r.X, leading, szz.SectionPad, map[bool]string{true: "+fold", false: ""}[folded])
				}
				if r.Y < card.Y-0.5 || r.Y+r.H > card.Y+card.H+0.5 {
					t.Errorf("%s: the repo item rode past its card (y %.1f..%.1f of %.1f..%.1f)", shot.name, r.Y, r.Y+r.H, card.Y, card.Y+card.H)
				}
			} else {
				t.Errorf("%s: the repo item never showed: %v", shot.name, tr.Texts())
			}
			// The title search is a centered field on the strip band.
			if r, ok := tr.Find("Search files"); ok {
				if d := int(r.X+r.W/2) - img.Bounds().Dx()/2; d < -2 || d > 2 {
					t.Errorf("%s: search field is %d px off the window's mid (mid %.1f of %d)",
						shot.name, d, r.X+r.W/2, img.Bounds().Dx()/2)
				}
				if r.Y < -0.5 || r.Y+r.H > float32(int(sz.Strip))+0.5 {
					t.Errorf("%s: search rode past its band (y %.1f..%.1f)", shot.name, r.Y, r.Y+r.H)
				}
			} else {
				t.Errorf("%s: search never showed: %v", shot.name, tr.Texts())
			}
		}
		// The sidebar chip's branch gate covers every shot.
		f, err := os.Create(out + "/" + shot.name + ".png")
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, tr.Image()); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// TestIconSlotsPin pins every vendored icon slot.
func TestIconSlotsPin(t *testing.T) {
	for _, rv := range railViews {
		if s := chrome.Icon(rv.icon); s == nil {
			t.Errorf("rail icon %s did not parse", rv.icon)
		}
	}
	// The Files view's six type slots plus its fallback must resolve.
	for _, name := range []string{"folder-01", "file-code", "document-code",
		"book-02", "image-01", "file-archive", "file-02"} {
		if s := chrome.Icon(name); s == nil {
			t.Errorf("files icon %s did not parse", name)
		}
	}
	// Every extension-map slot resolves against the vendored set.
	seen := map[string]bool{"file-02": true}
	for _, slot := range icons.Extensions {
		seen[slot] = true
	}
	for slot := range seen {
		if s := chrome.Icon(slot); s == nil {
			t.Errorf("map slot %s did not parse", slot)
		}
	}
	// The fold chevrons come in sidebar and terminal pairs.
	for _, name := range []string{"chevron-left", "chevron-right", "chevron-up", "chevron-down"} {
		if s := chrome.Icon(name); s == nil {
			t.Errorf("R4 chevron %s did not parse", name)
		}
	}
	for _, name := range []string{"command-line", "arrow-reload-horizontal", "folder-01", "git-branch", "arrow-expand-diagonal-01", "search-01",
		"edit-02", "arrow-turn-backward", "clipboard-copy"} {
		if s := chrome.Icon(name); s == nil {
			t.Errorf("shell icon %s did not parse", name)
		}
	}
	// An unknown icon name falls back to a spacer without panicking.
	if s := chrome.Icon("no-such-icon"); s != nil {
		t.Errorf("unknown icon name parsed: %v", s)
	}
	// The extension map routes types, documents, images and archives.
	for path, want := range map[string]string{
		"a.go": "file-code", "b.yaml": "document-code", "c.md": "book-02",
		"d.png": "image-01", "e.zip": "file-archive", "f.mkv": "file-02",
		".gitignore":       "file-02",
		"src/nihon.MD":     "book-02", // the match folds case
		"dir with space/x": "file-02",
	} {
		if got := icons.Slot(path); got != want {
			t.Errorf("icons.Slot(%q) = %q, want %q", path, got, want)
		}
	}
}

// TestRepoWidgetPin pins the repository widget's geometry and glyph.
func TestRepoWidgetPin(t *testing.T) {
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 10)
	sz := sizes()

	// The status bar is a card; the item seats one rim plus sectionPad
	// inside.
	statusRect, _ := tr.Find("status card")
	r, ok := tr.Find("Switch repository")
	if !ok {
		t.Fatalf("the repo item never showed: %v", tr.Texts())
	}
	if d := int(r.X) - int(statusRect.X+sz.HairlineW+sz.SectionPad); d < -1 || d > 1 {
		t.Errorf("the repo item starts at %.1f, want the status card's content line %.1f",
			r.X, statusRect.X+sz.HairlineW+sz.SectionPad)
	}
	// The item is a full-height chip, not a floating pill.
	if r.H != sz.StatusH {
		t.Errorf("the repo widget is %.1f tall, want the %vpx full-height chip", r.H, sz.StatusH)
	}
	// The item ignores the title bar and uses the status band's
	// centerline.
	tr.SetTitleBar(ui.TitleBar{Height: 38, Left: 64})
	pump(tr, 4)
	r, ok = tr.Find("Switch repository")
	if !ok {
		t.Fatalf("the repo item never showed under the mac title bar: %v", tr.Texts())
	}
	if d := int(r.X) - int(statusRect.X+sz.HairlineW+sz.SectionPad); d < -1 || d > 1 {
		t.Errorf("mac: the repo item starts at %.1f, want the status card's content line %.1f",
			r.X, statusRect.X+sz.HairlineW+sz.SectionPad)
	}
	if !within(r.Y+r.H/2, statusRect.Y+statusRect.H/2, 1) {
		t.Errorf("mac: the repo item's mid %.1f off the status card's %.1f",
			r.Y+r.H/2, statusRect.Y+statusRect.H/2)
	}
	if r.Y < statusRect.Y-0.5 || r.Y+r.H > statusRect.Y+statusRect.H+0.5 {
		t.Errorf("mac: the repo item rode past its card (y %.1f..%.1f of %.1f..%.1f)", r.Y, r.Y+r.H, statusRect.Y, statusRect.Y+statusRect.H)
	}

	// The folder glyph paints in the widget — the icon leads its row.
	img := tr.Image()
	iconX0, iconX1 := int(r.X)+2, int(r.X)+int(sz.Icon)
	bestCol, bestRows := 0, 0
	for x := iconX0; x <= iconX1; x++ {
		rows := 0
		for y := int(r.Y); y < int(r.Y+r.H); y++ {
			c := img.RGBAAt(x, y)
			if c.R >= 110 && c.R <= 205 && c.G >= 115 && c.G <= 205 && c.B >= 125 && c.B <= 210 {
				rows++
			}
		}
		if rows > bestRows {
			bestCol, bestRows = x, rows
		}
	}
	if bestCol == 0 || bestRows < 6 {
		t.Fatalf("the folder glyph never painted in the icon zone x=%d..%d", iconX0, iconX1)
	}
	// The glyph's ink midpoint matches the widget's midpoint within 2px.
	top, bottom := -1, -1
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		c := img.RGBAAt(bestCol, y)
		if c.R >= 110 && c.R <= 205 && c.G >= 115 && c.G <= 205 && c.B >= 125 && c.B <= 210 {
			if top < 0 {
				top = y
			}
			bottom = y
		}
	}
	if top < 0 {
		t.Fatalf("the glyph's ink column went dark between frames")
	}
	mid := (top + bottom) / 2
	if d := mid - int(r.Y+r.H/2); d < -2 || d > 2 {
		t.Errorf("the glyph is not centered in the widget band: ink %d..%d (mid %d) of band mid %.1f",
			top, bottom, mid, r.Y+r.H/2)
	}
	// The chevron's ink midline matches the band within 1px.
	tk := tokens(true)
	chevZone := ui.Rect{X: r.X + r.W - sz.Icon - 2, Y: r.Y, W: sz.Icon + 1, H: r.H}
	cTop, cBot, _, _ := inkBox(img, chevZone, voice3(tk.Muted))
	if cTop < 0 {
		t.Fatalf("the chevron never painted in its slot x=%d..%d", int(chevZone.X), int(chevZone.X+chevZone.W))
	}
	if d := midOf(cTop, cBot) - int(r.Y+r.H/2); d < -1 || d > 1 {
		t.Errorf("the chevron is not on the widget band's midline: ink %d..%d (mid %d) of band mid %.1f",
			cTop, cBot, midOf(cTop, cBot), r.Y+r.H/2)
	}
	// The band seats flush and the centerline pin holds it.
	if r.Y < statusRect.Y-0.5 || r.Y+r.H > statusRect.Y+statusRect.H+0.5 {
		t.Errorf("the item rode past its card (y %.1f..%.1f of %.1f..%.1f)", r.Y, r.Y+r.H, statusRect.Y, statusRect.Y+statusRect.H)
	}
}

// floatShellPins asserts the float shell's rounded corner and surface.
func floatShellPins(t *testing.T, tr *ui.Tester, name string, dark bool) ui.Rect {
	t.Helper()
	p, ok := tr.Find(name)
	if !ok {
		t.Fatalf("%s: the float's shell never showed: %v", name, tr.Texts())
	}
	img := tr.Image()
	x0, y0 := int(p.X), int(p.Y)
	if got := img.RGBAAt(x0+10, y0+4); !pxIs(got, tokens(dark).Surface) {
		t.Fatalf("%s: the shell's face at (10,4) = %v, want surface (the probe's ground truth)", name, got)
	}
	if got := img.RGBAAt(x0+3, y0+3); pxIs(got, tokens(dark).Surface) {
		t.Errorf("%s: the corner at (3,3) reads surface — the radiusL cut is not rounding", name)
	}
	if got := img.RGBAAt(x0+3, y0+12); !pxIs(got, tokens(dark).Surface) {
		t.Errorf("%s: (3,12) misses the surface (%v) — radiusL is not the float tier", name, got)
	}
	return p
}

// TestFloatShadowCast pins the two cast shadows on a flat field.
func TestFloatShadowCast(t *testing.T) {
	for _, dark := range []bool{true, false} {
		tr := ui.NewTester(func(c *ui.Context) {
			tk := tokens(dark)
			sz := sizes()
			ui.Column(c).Background(tk.Sunken).Padding(80).Children(func() {
				floatShell(c, tk, sz, "Probe float").Width(200).Height(96).Shrink(0)
			})
		}, 400, 300)
		tr.SetDark(dark)
		pump(tr, 6)
		p, ok := tr.Find("Probe float")
		if !ok {
			t.Fatalf("dark=%v: the probe float never showed", dark)
		}
		img := tr.Image()
		x0 := int(p.X)
		lum := func(x, y int) float64 {
			c := img.RGBAAt(x, y)
			return 0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)
		}
		near, far, light := 0.0, 0.0, 0.0
		rows := 0
		for y := int(p.Y) + 12; y < int(p.Y+p.H)-12; y++ {
			near += lum(x0-8, y)
			far += lum(x0-48, y)
			light += lum(x0+12, y)
			rows++
		}
		near, far, light = near/float64(rows), far/float64(rows), light/float64(rows)
		if near >= far*0.98 {
			t.Errorf("dark=%v: the near edge reads %.2f light, far %.2f — the cast is not there", dark, near, far)
		}
		// The cast's near<far read proves elevation; the face sample only
		// checks its ink.
		if light <= 0 {
			t.Errorf("dark=%v: the panel's face reads %.2f — the plate lost its ink", dark, light)
		}
	}
}

// focusReaderEditor clicks the reader body to give its editor focus.
func focusReaderEditor(t *testing.T, tr *ui.Tester) {
	t.Helper()
	tr.ClickAt(700, 300)
	pump(tr, 2)
}

// editorReaderVoicesPainted asserts each syntax voice owns pixels.
func editorReaderVoicesPainted(t *testing.T, img *image.RGBA, dark bool) {
	t.Helper()
	// The five voices: keywords, string, comments, function and numbers.
	voices := map[string][3]int{
		"keyword":  {0x00, 0xa4, 0xff}, // Malibu
		"string":   {0xbf, 0x97, 0x6f}, // Cumin
		"comment":  {0x85, 0x83, 0x92}, // Squid
		"function": {0x12, 0xc7, 0x8f}, // Guac
		"number":   {0x00, 0xff, 0xb2}, // Julep
	}
	if !dark {
		voices = map[string][3]int{
			"keyword":  {0xcf, 0x22, 0x2e},
			"string":   {0x0a, 0x30, 0x69},
			"comment":  {0x6e, 0x77, 0x81},
			"function": {0x82, 0x50, 0xdf},
			"number":   {0x05, 0x50, 0xae},
		}
	}
	counts := map[string]int{}
	// The code face sits right of the list column and above the terminal.
	x0, x1 := 310, 1090
	y0, y1 := 120, 460
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			pr, pg, pb, _ := img.At(x, y).RGBA()
			r, g, b := int(pr>>8), int(pg>>8), int(pb>>8)
			best, bestD := "", 1<<30
			for name, wc := range voices {
				d := absII(r, wc[0]) + absII(g, wc[1]) + absII(b, wc[2])
				if d < bestD {
					best, bestD = name, d
				}
			}
			// The per-channel blend tolerance is ±48.
			if bestD <= 144 && absII(r, voices[best][0]) <= 48 &&
				absII(g, voices[best][1]) <= 48 && absII(b, voices[best][2]) <= 48 {
				counts[best]++
			}
		}
	}
	found := 0
	for _, name := range []string{"keyword", "string", "comment", "function", "number"} {
		t.Logf("editor-reader %s: voice %s painted %d pixels", voiceTheme(dark), name, counts[name])
		if counts[name] > 0 {
			found++
		}
	}
	if found < 4 {
		t.Errorf("%s shot: only %d of the 5 tokenizer voices painted on the editor face (%v)",
			voiceTheme(dark), found, counts)
	}
	// The change bar paints the Added green in the gutter in both
	// appearances.
	sc := tokens(dark).Success
	added := [3]int{int(sc.R), int(sc.G), int(sc.B)}
	bars := 0
	for y := 120; y <= 460; y++ {
		for x := 378; x <= 400; x++ {
			pr, pg, pb, _ := img.At(x, y).RGBA()
			if absII(int(pr>>8), added[0]) <= 48 && absII(int(pg>>8), added[1]) <= 48 && absII(int(pb>>8), added[2]) <= 48 {
				bars++
			}
		}
	}
	t.Logf("editor-reader %s: gutter change bars painted %d pixels", voiceTheme(dark), bars)
	if bars < 8 {
		t.Errorf("%s shot: the DiffBase gutter bar never painted (%d px)", voiceTheme(dark), bars)
	}
}

// voiceTheme names the appearance the shot ran in, for the logs.
func voiceTheme(dark bool) string {
	if dark {
		return "dark"
	}
	return "light"
}

// hasExactText matches one element's whole text exactly.
func hasExactText(tr *ui.Tester, s string) bool {
	return slices.Contains(tr.Texts(), s)
}

// nearStep allows a one-step ambient shadow gradient per channel.
func nearStep(c color.RGBA, ref ui.Color) bool {
	d := func(a uint8, b uint8) int {
		v := int(a) - int(b)
		if v < 0 {
			v = -v
		}
		return v
	}
	return d(c.R, ref.R) <= 1 && d(c.G, ref.G) <= 1 && d(c.B, ref.B) <= 1
}

// testPNG makes a w×h checker/gradient PNG the media loader can really
// decode.
func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			r := uint8(40 + 200*x/max(w-1, 1))
			g := uint8(40 + 200*y/max(h-1, 1))
			b := uint8(80)
			if (x/8+y/8)%2 == 0 {
				r, g, b = 220, 90, 60
			}
			img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode test png: %v", err)
	}
	return buf.Bytes()
}
