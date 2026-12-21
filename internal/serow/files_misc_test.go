package serow

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/egoist/mygo/ui"
)

// TestCommitClearsFilesCaches checks a commit drops the Files caches.
func TestCommitClearsFilesCaches(t *testing.T) {
	tr, tab, _, dir := openFilesFlow(t)
	waitTreeListing(t, tr, tab, "")

	// The reader lands on top.go at the old head.
	tab.mu.Lock()
	tab.selPath = "top.go"
	tab.mu.Unlock()
	app.invalidate()
	oldDoc := waitReaderDoc(t, tr, tab, "top.go")
	tab.mu.Lock()
	oldHead := tab.treeHead
	tab.mu.Unlock()
	if oldDoc == nil || oldHead == "" {
		t.Fatalf("the old reader doc / head never landed")
	}
	if got := strings.Join(oldDoc.Lines, ""); !strings.Contains(got, "// root known line") {
		t.Fatalf("the old doc's first read is wrong: %q", got)
	}

	// Edit the same file, stage it, commit from the app: HEAD moves.
	if err := writeWorktreeFile(dir+"/top.go", "package top\n\n// the committed line\n"); err != nil {
		t.Fatalf("write top.go: %v", err)
	}
	var b git.RepoBackend
	tab.mu.Lock()
	b = tab.backend
	tab.mu.Unlock()
	if err := b.Stage(context.Background(), "top.go"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	tab.commitStaged("the cache clear one")

	// The refresh re-aims: the caches clear, the head probe re-lands on
	// the new commit, and the reader's doc re-reads to the new text.
	tab.mu.Lock()
	hadLanded := tab.treeIndex != nil
	tab.mu.Unlock()
	if hadLanded {
		t.Fatal("after commit: the tree index stood — the caches did not clear")
	}
	// The old head stays while the re-probe runs so the editor face does
	// not blink; the probe must land the new commit next.
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for {
		tab.mu.Lock()
		head, ix := tab.treeHead, tab.treeIndex
		tab.mu.Unlock()
		var n int
		if ix != nil {
			if rows, ok := ix.Entries(""); ok {
				n = len(rows)
			}
		}
		if head != "" && head != oldHead && n > 0 {
			break
		}
		pump(tr, 2)
		if time.Now().After(deadline) {
			t.Fatalf("the root listing never re-landed at the new head")
		}
	}
	doc := waitReaderDoc(t, tr, tab, "top.go")
	if got := strings.Join(doc.Lines, ""); strings.Contains(got, "// root known line") {
		t.Errorf("the reader re-served the pre-commit text: %q", got)
	}
	if !strings.Contains(strings.Join(doc.Lines, ""), "// the committed line") {
		t.Errorf("the reader's doc is not the committed content: %q", strings.Join(doc.Lines, ""))
	}
}

// TestMidPathUndo pins the header path's mid-trim: long paths keep
// their first and last segments (acceptance 2), short ones pass whole.
func TestMidPathUndo(t *testing.T) {
	long := "src/日本語 dir/deep/a/b/nihon-file-with-a-very-long-name.go"
	got := midPath(long, 30)
	if !strings.HasPrefix(got, "src/") || !strings.HasSuffix(got, "name.go") ||
		!strings.Contains(got, "…") {
		t.Errorf("midPath = %q, want first+last segments around an ellipsis", got)
	}
	if short := midPath("src/main.go", 200); short != "src/main.go" {
		t.Errorf("midPath of a short path = %q", short)
	}
	// Two-segment paths fold without losing either side.
	if got := midPath("a/b.go", 4); got != "a/…/b.go" {
		t.Errorf("midPath two-seg = %q", got)
	}
}

func TestTerminalFileDropFallbackPastes(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	// A plain shell never registered: the drop lands as the classic
	// paste — quoted paths, one trailing space, at the prompt.
	if !tr.DropFiles(ui.Point{X: 700, Y: 600}, "/tmp/a b.txt", "/tmp/c.txt") {
		t.Fatalf("the terminal never took the drop")
	}
	band := "/tmp/a b.txt" // the shell echoes the typed command back
	deadline := time.Now().Add(slowWait(8 * time.Second))
	shown := false
	for time.Now().Before(deadline) {
		if strings.Contains(tv.GridText(), band) {
			shown = true
			break
		}
		pump(tr, 2)
	}
	if !shown {
		t.Fatalf("the fallback paste never reached the shell grid:\n%s", tv.GridText())
	}
	// Quoting: the spaced path kept its quotes (the raw grid reads the
	// shell's own echo).
	if !strings.Contains(tv.GridText(), "'") {
		t.Errorf("the spaced path lost its quoting")
	}
}

func TestTerminalDnDRegistrationFlipsTheLane(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	// The shell app announces itself: t=a with its mime list spawns the
	// machine (the KittyDndEventAction fans out; handleDrop's registered
	// arm reads it next drop).
	tv.Surf.Inject([]byte("\x1b]72;t=a;text/uri-list text/plain\x1b\\"))
	waitForTerm(t, tv, "$", 2*time.Second)
	pump(tr, 4)
	// The machine takes the drop: the fallback's grid read must NOT
	// show the paths (the client serves them only over t=r reads).
	if !tr.DropFiles(ui.Point{X: 700, Y: 600}, "/tmp/protocol-lane.txt") {
		t.Fatalf("the terminal never took the drop on the registered lane")
	}
	pump(tr, 6)
	time.Sleep(200 * time.Millisecond)
	if strings.Contains(tv.GridText(), "protocol-lane") {
		t.Errorf("the registered lane leaked the fallback paste into the shell")
	}
	// Unregistering returns the classic lane.
	tv.Surf.Inject([]byte("\x1b]72;t=A\x1b\\"))
	pump(tr, 4)
	if !tr.DropFiles(ui.Point{X: 700, Y: 600}, "/tmp/back-to-paste.txt") {
		t.Fatalf("the terminal never took the post-unregister drop")
	}
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if strings.Contains(tv.GridText(), "back-to-paste") {
			return
		}
		pump(tr, 2)
	}
	t.Fatalf("the unregistered shell never got the paste back:\n%s", tv.GridText())
}

func TestAccessibilityShell(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := dumpGitRepo(t)
	// A staged edit, so the diff header is up with its stateful labels.
	gitRun(t, dir, "add", "code.go")
	resetAppState()
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	pump(tr, 10)
	tr.UseScreenReader() // the bridge's build path joins the frames
	pump(tr, 2)

	must := func(name string) {
		t.Helper()
		if _, ok := tr.Find(name); !ok {
			t.Errorf("a11y: %q missing from the names: %v", name, tr.Texts())
		}
	}
	gone := func(name string) {
		t.Helper()
		if _, ok := tr.Find(name); ok {
			t.Errorf("a11y: %q still in the names: %v", name, tr.Texts())
		}
	}

	// The rail: four named views, one per rail slot.
	for _, name := range []string{"Changes view", "History view", "Stashes view", "Graph view"} {
		must(name)
	}
	// The rail's terminal toggle and the bar's switch control sit in
	// every state of the window (open or closed).
	must("Terminal panel")
	must("Switch repository")
	// The column header's named pair.
	must("Select all")
	must("Refresh")

	// The diff header's switch, with the included side showing. The
	// pick keeps the same shape a row click gives it.
	tab := app.tab()
	tab.selFile, tab.pickedFile = "code.go", "code.go"
	app.invalidate()
	tab.selStaged, tab.pickedStaged = "code.go", "code.go"
	app.invalidate()
	pump(tr, 6)
	must("Unstage file")
	gone("Stage file")

	// The menu unchecks the row; the header follows the side.
	tr.RightClick("code.go")
	tr.Frame()
	if err := chooseMenu(tr, "Unstage"); err != nil {
		t.Fatalf("unstage: %v (menu %v)", err, tr.Menu())
	}
	pump(tr, 8)
	must("Stage file")
	gone("Unstage file")
	// ... and the header's own button drives it back by its name --
	// Click finds labels, the same layer assistive technology names
	// elements from.
	clickRevealed(t, tr, "Stage file")
	pump(tr, 8)
	must("Unstage file")
	gone("Stage file")

	// The terminal panel's title-row pair: the zoom's name is the
	// RESULT it promises, and flips with the panel's fill.
	app.termOpen = true
	app.invalidate()
	pump(tr, 6)
	must("Maximize panel")
	must("Close terminal panel")
	app.termZoom = true
	app.invalidate()
	pump(tr, 2)
	must("Restore panel")
	gone("Maximize panel")
	app.termZoom = false
	app.invalidate()
	pump(tr, 2)
	must("Maximize panel")
}

// TestAccessibilityA11yTreeBuild pins the tree's stabler half: with the
// screen reader on, every frame rebuilds the accessibility tree. The
// dump tests' pixel pins keep running over the same frames, so a real
// regression here shows there too.
func TestAccessibilityA11yTreeBuild(t *testing.T) {
	dir := dumpGitRepo(t)
	resetAppState()
	tr := ui.NewTester(app.view, float32(800), float32(600))
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	pump(tr, 8)
	tr.UseScreenReader()
	for range 6 {
		tr.Frame()
	}
}

// TestUnbornRepoOpensWorktreeFile pins the first-commit repository: the
// Files tree lists the worktree, and those files must open and render.
func TestUnbornRepoOpensWorktreeFile(t *testing.T) {
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "t@example.com")
	if err := writeWorktreeFile(dir+"/first.txt", "unborn line\n"); err != nil {
		t.Fatal(err)
	}
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 8)
	wt := app.tab()
	wt.viewSel = viewFiles
	app.invalidate()
	app.openCodeTab(wt, "first.txt")
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		ft := wt.activeFileTab()
		if ft != nil && ft.ed != nil && strings.Contains(ft.ed.Buffer.String(), "unborn line") {
			if !tr.HasText("Code editor") {
				t.Fatalf("the editor never mounted: %v", tr.Texts())
			}
			return
		}
		pump(tr, 2)
	}
	t.Fatalf("an unborn repo could not open its worktree file: %+v", wt.activeFileTab())
}
