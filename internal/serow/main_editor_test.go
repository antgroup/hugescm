package serow

import (
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestCloseWindowAsksForUnsavedEdits holds the window close behind the
// unsaved dialog and saves the buffer before letting it through.
func TestCloseWindowAsksForUnsavedEdits(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"hello.txt": "one\n"})
	tr, _, _ := openDirtyCodeTab(t, dir, "hello.txt")
	if !app.shouldBlockClose() {
		t.Fatal("the close ran past the dirty buffer")
	}
	pump(tr, 3)
	if !tr.HasText("1 file has unsaved edits") {
		t.Fatalf("no unsaved dialog: %v", tr.Texts())
	}
	if err := tr.Click("Save & quit"); err != nil {
		t.Fatalf("save answer: %v", err)
	}
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && !quitGateDone() {
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	if !quitGateDone() {
		t.Fatal("the save never let the close through")
	}
	if body, err := os.ReadFile(dir + "/hello.txt"); err != nil || !strings.Contains(string(body), "X") {
		t.Fatalf("the close did not save the buffer: %v %q", err, body)
	}
}

// TestUnsavedCloseBypass pins the answered gate's one-shot close pass:
// a discard would otherwise re-open the dialog it just closed.
func TestUnsavedCloseBypass(t *testing.T) {
	resetAppState()
	app.mu.Lock()
	app.unsavedProceed = true
	app.mu.Unlock()
	if app.shouldBlockClose() {
		t.Fatal("the answered gate blocked the close again")
	}
	app.mu.Lock()
	proceed := app.unsavedProceed
	app.mu.Unlock()
	if proceed {
		t.Fatal("the close bypass was not one-shot")
	}
}

// TestSwitchRepoAsksForUnsavedEdits parks a repository switch behind
// the dialog: Cancel keeps the repo, Discard performs it.
func TestSwitchRepoAsksForUnsavedEdits(t *testing.T) {
	dirA := scratchGitRepo(t, map[string]string{"a.txt": "one\n"})
	dirB := scratchGitRepo(t, map[string]string{"b.txt": "two\n"})
	tr, _, _ := openDirtyCodeTab(t, dirA, "a.txt")
	if err := app.openTab(dirB); err != nil {
		t.Fatalf("parked open returned an error: %v", err)
	}
	pump(tr, 3)
	if !tr.HasText("switching repositories") {
		t.Fatalf("no switch dialog: %v", tr.Texts())
	}
	if !sameRepoPath(app.tab().root, dirA) {
		t.Fatal("the repository switched before the answer")
	}
	if err := tr.Click("Cancel"); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	pump(tr, 3)
	if !sameRepoPath(app.tab().root, dirA) {
		t.Fatal("Cancel switched the repository anyway")
	}
	if err := app.openTab(dirB); err != nil {
		t.Fatalf("second open: %v", err)
	}
	pump(tr, 3)
	if err := tr.Click("Discard"); err != nil {
		t.Fatalf("discard answer: %v", err)
	}
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && !sameRepoPath(app.tab().root, dirB) {
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	if !sameRepoPath(app.tab().root, dirB) {
		t.Fatalf("the discard never switched repositories: %q", app.tab().root)
	}
	if n := len(app.tab().openFiles); n != 0 {
		t.Errorf("the discarded window carried %d file tabs into the next repo", n)
	}
}

// TestWorkspaceTabs covers dedup, replace and close to welcome.
func TestWorkspaceTabs(t *testing.T) {
	dirA, dirB := newTestRepo(t), newTestRepo(t)
	if err := writeWorktreeFile(dirA+"/aye.txt", "aye\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := writeWorktreeFile(dirB+"/bee.txt", "bee\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	resetAppState()
	tr := ui.NewTester(app.view, float32(1000), float32(720))

	if err := app.openTab(dirA); err != nil {
		t.Fatalf("open A: %v", err)
	}
	pump(tr, 10)
	if !tr.HasText("aye.txt") {
		t.Fatalf("A's rows are missing: %v", tr.Texts())
	}
	// A's own selection lives on its tab.
	app.tab().selFile, app.tab().pickedFile = "aye.txt", "aye.txt"
	app.invalidate()

	// Re-opening the same repository keeps one tab and its selection.
	if err := app.openTab(dirA); err != nil {
		t.Fatalf("reopen A: %v", err)
	}
	pump(tr, 6)
	if n := len(app.tabsSnapshot()); n != 1 {
		t.Fatalf("the dedup forked the set: %d tabs", n)
	}
	if wt := app.tab(); wt.root != dirA || wt.selFile != "aye.txt" {
		t.Fatalf("A lost its state: %s/%q", wt.root, wt.selFile)
	}

	// Opening B replaces A and closes A's backend.
	before := runtime.NumGoroutine()
	oldTab := app.tab()
	if err := app.openTab(dirB); err != nil {
		t.Fatalf("open B: %v", err)
	}
	pump(tr, 10)
	tabs := app.tabsSnapshot()
	if len(tabs) != 1 || tabs[0].root != dirB {
		t.Fatalf("opening B did not replace A: %d tabs", len(tabs))
	}
	if !oldTab.closed.Load() {
		t.Errorf("the replaced tab's loaders were never bowed out")
	}
	if !tr.HasText("bee.txt") || tr.HasText("aye.txt") {
		t.Errorf("opening B did not re-dress the column: %v", tr.Texts())
	}
	waitTabQuiesce(t, app.tab())

	// Closing the only tab lands on the welcome state.
	app.closeTab(0)
	pump(tr, 8)
	if !tr.HasText("Open repository") || tr.HasText("bee.txt") {
		t.Errorf("the welcome state did not appear: %v", tr.Texts())
	}
	if tr.HasText("Commit message") {
		t.Errorf("the composer appeared in the welcome state")
	}
	// The replace leaves no tab behind.
	settled := false
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		if runtime.NumGoroutine() <= before+16 {
			settled = true
			break
		}
	}
	if !settled {
		t.Errorf("the goroutines never settled back after the replace + close")
	}
	app.mu.Lock()
	nTabs := len(app.tabs)
	app.mu.Unlock()
	if nTabs != 0 {
		t.Errorf("the welcome state kept tabs: %d", nTabs)
	}
}

// TestTabLifecycle checks the tab set for leaks across open/close
// cycles.
func TestTabLifecycle(t *testing.T) {
	dir := newTestRepo(t)
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(800), float32(600))
	pump(tr, 10) // let the first open's loaders land
	if len(app.tabsSnapshot()) != 1 {
		t.Fatalf("tabs = %d after one open", len(app.tabsSnapshot()))
	}
	for i := range 5 {
		if err := app.openTab(dir); err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
		if n := len(app.tabsSnapshot()); n != 1 {
			t.Fatalf("open %d: tabs = %d, the dedup keeps one", i, n)
		}
		app.closeTab(0)
		if n := len(app.tabsSnapshot()); n != 0 {
			t.Fatalf("close %d: tabs = %d", i, n)
		}
		// The dedup matches only while the tab stands.
	}
	// Grand reopening, so the test leaves the same shape it measured.
	if err := app.openTab(dir); err != nil {
		t.Fatalf("reopen: %v", err)
	}
	pump(tr, 20)
	if len(app.tabsSnapshot()) != 1 || app.tab().root != dir {
		t.Fatalf("the reopened tab lost its root")
	}
	// Settle the ledger after the reopening's loaders land.
	before := runtime.NumGoroutine()
	// Give goroutine tails one generous settle window.
	settled := false
	var after int
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		if after = runtime.NumGoroutine(); after-before <= 15 {
			settled = true
			break
		}
	}
	if !settled {
		buf := make([]byte, 1<<16)
		n := runtime.Stack(buf, true)
		t.Errorf("goroutines grew %d -> %d and never settled\n%s", before, after, buf[:n])
	}
}

// TestCommitFileDiffFlow drives the file-row commit patch lane.
func TestCommitFileDiffFlow(t *testing.T) {
	dir := dumpGitRepo(t) // skips itself without git
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1000), float32(720))
	pump(tr, 10)
	sz := sizes()
	click := func(v viewKind) {
		t.Helper()
		i := slices.IndexFunc(railViews[:], func(rv railView) bool { return rv.kind == v })
		if i < 0 {
			t.Fatalf("view %v is not on the rail", v)
		}
		y := sz.Strip + sz.RailPad + sz.RailBtn/2 + float32(i)*(sz.RailBtn+sz.RailGap)
		tr.ClickAt(ui.Point{X: sz.Rail / 2, Y: y})
		pump(tr, 4)
	}
	click(viewHistory) // History
	wt := app.tab()
	if wt == nil {
		t.Fatal("no tab")
	}
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) && len(wt.commitsSnapshot()) == 0 {
		pump(tr, 3)
	}
	// The dump picks the merge tip so the card has stat rows.
	if rows := wt.commitsSnapshot(); len(rows) > 0 {
		wt.selCommit = rows[0].Hash
	}
	pump(tr, 8)
	if !tr.HasText("1 file changed") {
		t.Fatalf("the detail card missed its stat header: %v", tr.Texts())
	}
	// The stat row opens the read-only commit diff in place.
	if err := tr.Click("feature.go"); err != nil {
		t.Fatalf("the file row did not take the click: %v", err)
	}
	pump(tr, 2)
	deadline = time.Now().Add(slowWait(8 * time.Second))
	for {
		wt.mu.Lock()
		landed := wt.commitPatchKey == wt.selCommit+"\x00"+wt.selCommitFile && wt.commitPatch != nil
		wt.mu.Unlock()
		if landed {
			break
		}
		pump(tr, 3)
		if time.Now().After(deadline) {
			t.Fatalf("the commit patch never landed")
		}
	}
	pump(tr, 3)
	if tr.HasText("Stage") || tr.HasText("Unstage") {
		t.Errorf("the commit patch grew stage verbs (history has no stage): %v", tr.Texts())
	}
	if !tr.HasText("Back to detail") {
		t.Errorf("the patch face never opened on its panel head back: %v", tr.Texts())
	}
	// The patch head carries the shared change lane.
	if !tr.HasText("1 change") {
		t.Errorf("the patch head missed its change lane: %v", tr.Texts())
	}
	clickRevealed(t, tr, "Next change")
	pump(tr, 4)
	if i, inside := wt.diffSeat.State.CurrentHunk(); !inside || i != 0 {
		t.Errorf("patch head next = %d/%v, want hunk 0", i, inside)
	}
	// The back ghost clears the opened file and returns the card.
	if err := tr.Click("Back to detail"); err != nil {
		t.Fatalf("back: %v", err)
	}
	pump(tr, 6)
	if !tr.HasText("Copy hash") || !tr.HasText("1 file changed") {
		t.Errorf("back did not return the detail card: %v", tr.Texts())
	}
	wt.mu.Lock()
	stale := wt.selCommitFile
	wt.mu.Unlock()
	if stale != "" {
		t.Errorf("the head back left the opened-file scalar behind: %q", stale)
	}
	// The detail back clears the pick and reposes on the landing tip.
	if err := tr.Click("Back to the commit list"); err != nil {
		t.Fatalf("detail back: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 6)
	if tr.HasText("Back to the commit list") {
		t.Errorf("the detail back never folded its ghost: %v", tr.Texts())
	}
	if !tr.HasText("Copy hash") {
		t.Errorf("the repose never showed the graph's own landing card: %v", tr.Texts())
	}
	wt.mu.Lock()
	pick, opened := wt.selCommit, wt.selCommitFile
	wt.mu.Unlock()
	if pick != "" || opened != "" {
		t.Errorf("the detail back left the chain scalars behind: %q/%q", pick, opened)
	}
	// A moved commit pick clears the opened file.
	if rows := wt.commitsSnapshot(); len(rows) > 1 {
		wt.selCommitFile = "feature.go"
		wt.selCommit = rows[1].Hash
		app.invalidate()
		pump(tr, 6)
		if !tr.HasText("Copy hash") {
			t.Errorf("the new pick kept a stale file pane: %v", tr.Texts())
		}
	}
}

// TestBranchSwitchFlow drives the picker, clean switch and dirty gate.
func TestBranchSwitchFlow(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"a.txt": "a\n"})
	// A second branch to switch to: same root, one extra commit.
	gitRun(t, dir, "branch", "feature")
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1000), float32(720))
	pump(tr, 10)
	wt := app.tab()
	if wt == nil || wt.branchName() != "main" {
		t.Fatalf("the tab did not open on main: %q", wt.branchName())
	}
	if err := tr.Click("Current branch main; switch branch"); err != nil {
		t.Fatalf("chip click: %v", err)
	}
	pump(tr, 8)
	// The picker: current pinned, the rest behind it.
	if !tr.HasText("feature") || !tr.HasText("main") {
		t.Fatalf("the picker missed the branches: %v", tr.Texts())
	}
	if err := tr.Click("feature"); err != nil {
		t.Fatalf("pick click: %v", err)
	}
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) && wt.branchName() != "feature" {
		pump(tr, 3)
	}
	if wt.branchName() != "feature" {
		t.Fatalf("the pick did not switch: %v", tr.Texts())
	}
	pump(tr, 4) // the landing's rebuild paints the chip after the field flipped
	if !tr.HasText("Current branch feature; switch branch") {
		t.Errorf("the status bar's chip did not follow: %v", tr.Texts())
	}

	// A dirty pick stashes before switching.
	if err := writeWorktreeFile(dir+"/a.txt", "a\ndirty\n"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	clickRevealed(t, tr, "Refresh")
	pump(tr, 8)
	if err := tr.Click("Current branch feature; switch branch"); err != nil {
		t.Fatalf("chip click 2: %v", err)
	}
	pump(tr, 6)
	if err := tr.Click("main"); err != nil {
		t.Fatalf("pick main: %v", err)
	}
	pump(tr, 4)
	if !tr.HasText("Stash them and switch to main?") {
		t.Fatalf("the dirty pick met no confirm: %v", tr.Texts())
	}
	if err := tr.Click("Stash and switch"); err != nil {
		t.Fatalf("confirm click: %v", err)
	}
	for time.Now().Before(deadline) && wt.branchName() != "main" {
		pump(tr, 3)
	}
	if wt.branchName() != "main" {
		t.Fatalf("the confirm did not switch: %v", tr.Texts())
	}
	// The branch name lands from loadStatus, a beat before refreshAll
	// reloads the stash list; wait for that reload instead of reading
	// between the two.
	stashDeadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(stashDeadline) && len(wt.stashesSnapshot()) == 0 {
		pump(tr, 2)
	}
	if n := len(wt.stashesSnapshot()); n == 0 {
		t.Errorf("the switch left the working set un-stashed")
	}
}

// TestBranchPickerKeyboardLine walks the picker's keyboard lane.
func TestBranchPickerKeyboardLine(t *testing.T) {
	dir := dumpGitRepo(t)
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 4) // the strip's widgets register on the first frame
	wt := app.tab()
	if err := tr.Click("Current branch main; switch branch"); err != nil {
		t.Fatalf("the branch widget never showed: %v", err)
	}
	// The rows land on a background loader; wait for them.
	landed := false
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !landed {
		pump(tr, 2)
		_, landed = tr.Find("feature/lane")
	}
	if !landed {
		t.Fatalf("the picker's rows never landed: %v", tr.Texts())
	}
	if app.branchPicker.sel.Peek() != 0 {
		t.Errorf("the pick starts on row %d, want 0 (the current branch's row)", app.branchPicker.sel.Peek())
	}
	// The query narrows to the feature branch and resets the pick.
	tr.Type("feat")
	pump(tr, 4)
	if _, ok := tr.Find("feature/lane"); !ok {
		t.Fatalf("the filter never kept feature/lane: %v", tr.Texts())
	}
	if app.branchPicker.sel.Peek() != 0 {
		t.Errorf("typing left the pick on row %d, want the top", app.branchPicker.sel.Peek())
	}
	// Enter on the dirty tree parks the switch behind the confirm.
	tr.Key(ui.Modifiers(0), ui.KeyEnter)
	pump(tr, 2)
	if app.branchPicker.open.Peek() {
		t.Errorf("entering the pick never closed the picker")
	}
	if !app.branchPicker.switchOpen.Peek() || app.branchPicker.switchBranch != "feature/lane" || app.branchPicker.switchCount == 0 {
		t.Errorf("entering the pick wrote confirm=%v branch=%q count=%d, want the gate",
			app.branchPicker.switchOpen.Peek(), app.branchPicker.switchBranch, app.branchPicker.switchCount)
	}
	if name := app.tab().branchName(); name != "main" {
		t.Errorf("the gate let the tree move to %q", name)
	}
	// Reopening with the confirm parked keeps the arrow pick moving.
	app.mu.Lock()
	app.branchPicker.switchOpen.Set(false)
	app.branchPicker.switchBranch, app.branchPicker.switchCount = "", 0
	app.mu.Unlock()
	app.invalidate()
	pump(tr, 4)
	if err := tr.Click("Current branch main; switch branch"); err != nil {
		t.Fatalf("the reopen never showed the widget: %v", err)
	}
	landed = false
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !landed {
		pump(tr, 2)
		_, landed = tr.Find("feature/lane")
	}
	if !landed {
		t.Fatalf("the reopened picker's rows never landed: %v", tr.Texts())
	}
	tr.Key(ui.Modifiers(0), ui.KeyDown)
	pump(tr, 2)
	if app.branchPicker.sel.Peek() != 1 {
		t.Errorf("the down key left the pick on row %d, want 1", app.branchPicker.sel.Peek())
	}
	tr.Key(ui.Modifiers(0), ui.KeyUp)
	pump(tr, 2)
	if app.branchPicker.sel.Peek() != 0 {
		t.Errorf("the up key left the pick on row %d, want 0", app.branchPicker.sel.Peek())
	}
	// A no-match query creates the typed branch at HEAD.
	tr.Type("zz")
	pump(tr, 4)
	if !tr.HasText("Create branch") || !tr.HasText("zz") {
		t.Errorf("the no-match query never showed the create row: %v", tr.Texts())
	}
	tr.Key(ui.Modifiers(0), ui.KeyEnter)
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && wt.branchName() != "zz" {
		pump(tr, 2)
	}
	if app.branchPicker.open.Peek() {
		t.Errorf("the create Enter left the picker open")
	}
	if got := wt.branchName(); got != "zz" {
		t.Errorf("the create Enter left HEAD on %q, want zz", got)
	}
	for time.Now().Before(deadline) && len(wt.unstagedSnapshot()) == 0 {
		pump(tr, 2)
	}
	if n := len(wt.unstagedSnapshot()); n == 0 {
		t.Errorf("the create swallowed the dirty set")
	}

	// A partial match creates that name instead of switching.
	pump(tr, 4) // the new chip lands on the frame after the rename
	if err := tr.Click("Current branch zz; switch branch"); err != nil {
		t.Fatalf("the chip after create never showed: %v", err)
	}
	landed = false
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !landed {
		pump(tr, 2)
		_, landed = tr.Find("feature/lane")
	}
	if !landed {
		t.Fatalf("the picker's rows never landed after create: %v", tr.Texts())
	}
	tr.Type("fe")
	pump(tr, 4)
	if err := tr.Click("Create branch fe"); err != nil {
		t.Fatalf("the create row with matches never took the click: %v", err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && wt.branchName() != "fe" {
		pump(tr, 2)
	}
	if got := wt.branchName(); got != "fe" {
		t.Errorf("the clicked create left HEAD on %q, want fe", got)
	}
}
