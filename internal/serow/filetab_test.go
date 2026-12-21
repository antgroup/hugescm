package serow

import (
	"strings"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/session"
	"github.com/egoist/mygo/ui"
)

// TestFileTabOpenActivateIsolate checks open, activation and isolation.
func TestFileTabOpenActivateIsolate(t *testing.T) {
	tr, tab, _ := openTabFlow(t)

	// First file: a real tree row click opens a code tab on it.
	if !tr.HasText("top.go") {
		t.Fatalf("the tree never listed the root: %v", tr.Texts())
	}
	// The label repeats in the tab strip once opened; keep the row's seat.
	topRow, ok := tr.Find("top.go")
	if !ok {
		t.Fatalf("top.go row never showed: %v", tr.Texts())
	}
	rowX, rowY := topRow.X+topRow.W/2, topRow.Y+topRow.H/2
	// First file: a real tree row click opens a code tab on it.
	tr.ClickAt(ui.Point{X: rowX, Y: rowY})
	waitReaderDoc(t, tr, tab, "top.go")
	pump(tr, 2)
	if tab.activeFile != 0 || len(tab.openFiles) != 1 || tab.openFiles[0].path != "top.go" {
		t.Fatalf("the first open wrote %d tabs, active %d, path %q",
			len(tab.openFiles), tab.activeFile, tab.openFiles[0].path)
	}

	// Second file: another click opens a second tab and activates it.
	if err := tr.Click("src"); err != nil {
		t.Fatalf("src row click: %v", err)
	}
	waitTreeListing(t, tr, tab, "src")
	if err := tr.Click("one.go"); err != nil {
		t.Fatalf("one.go row click: %v (texts %v)", err, tr.Texts())
	}
	waitReaderDoc(t, tr, tab, "src/one.go")
	pump(tr, 2)
	if len(tab.openFiles) != 2 || tab.activeFile != 1 {
		t.Fatalf("the second open left %d tabs, active %d", len(tab.openFiles), tab.activeFile)
	}

	// The isolation: state per tab, key per tab, texts where they
	// belong — and the tab-level single instance untouched.
	ft0, ft1 := &tab.openFiles[0], &tab.openFiles[1]
	if ft0.ed == nil || ft1.ed == nil || ft0.ed == ft1.ed {
		t.Fatalf("the two tabs did not own their editor states: %v/%v", ft0.ed, ft1.ed)
	}
	if !strings.Contains(ft0.ed.Buffer.String(), "root known line") {
		t.Errorf("the first tab's editor lost top.go's text: %q", ft0.ed.Buffer.String())
	}
	if !strings.Contains(ft1.ed.Buffer.String(), "the flow's known line") {
		t.Errorf("the second tab's editor lost one.go's text: %q", ft1.ed.Buffer.String())
	}
	for i, ft := range []*fileTab{ft0, ft1} {
		if ft.edKey != tab.treeHead+"\x00"+ft.path {
			t.Errorf("tab %d's key %q does not pin its doc", i, ft.edKey)
		}
	}
	if tab.readerEditor != nil {
		t.Errorf("the tab-level editor state woke up: %v", tab.readerEditor)
	}

	// Re-click the first file: 开已开 = 激活，不重复.
	if err := tr.Click("top.go"); err != nil {
		t.Fatalf("repeat click: %v", err)
	}
	pump(tr, 2)
	if len(tab.openFiles) != 2 || tab.activeFile != 0 {
		t.Fatalf("the repeat click re-opened instead of activating: %d tabs, active %d",
			len(tab.openFiles), tab.activeFile)
	}
	// The switch back rebuilt nothing: the same state, the same buffer.
	if tab.openFiles[0].ed != ft0.ed {
		t.Errorf("the switch back rebuilt the first tab's editor")
	}

	// The main area is the tab's, the panel switch does not touch it:
	// over to Changes and the reader face stands (no diff placeholder).
	tab.viewSel = viewChanges
	app.invalidate()
	pump(tr, 3)
	if !tr.HasText("History") {
		t.Errorf("the reader face left with the panel switch: %v", tr.Texts())
	}
	if tr.HasText("Select a file on the left") {
		t.Errorf("the fallback placeholder bled through an active tab")
	}
}

// TestFileTabCloseSemantics checks neighbor activation on close.
func TestFileTabCloseSemantics(t *testing.T) {
	tr, tab, _ := openTabFlow(t)

	for _, path := range []string{"top.go", "src/one.go", "notes.blueprint"} {
		app.openCodeTab(tab, path)
	}
	if len(tab.openFiles) != 3 || tab.activeFile != 2 {
		t.Fatalf("the set never filled: %d tabs, active %d", len(tab.openFiles), tab.activeFile)
	}

	// Close the active (last): no right neighbor — the strip's new
	// last seat (the left neighbor) takes the face, the repository
	// stands.
	app.closeFileTab(tab, 2)
	if tab.activeFile != 1 || tab.openFiles[1].path != "src/one.go" || len(tab.openFiles) != 2 {
		t.Fatalf("the last close left active %d over %d tabs (rest %v)", tab.activeFile, len(tab.openFiles), tab.openFiles)
	}
	if tab.backend == nil {
		t.Errorf("closing a file tab closed the repository")
	}

	// Close the active first of two: the right neighbor slides into
	// the slot and holds the face.
	app.activateFileTab(tab, 0)
	app.closeFileTab(tab, 0)
	if tab.activeFile != 0 || tab.openFiles[0].path != "src/one.go" {
		t.Fatalf("closing the active skipped the right neighbor: active %d, rest %v",
			tab.activeFile, tab.openFiles)
	}

	// Close a tab LEFT of the active: the active index follows the
	// move (it is the same tab, one slot down).
	app.openCodeTab(tab, "top.go")
	app.activateFileTab(tab, 1) // top.go second of two (one.go, top.go)
	app.closeFileTab(tab, 0)
	if tab.activeFile != 0 || tab.openFiles[0].path != "top.go" {
		t.Fatalf("a left-of-active close moved the selection: active %d, rest %v",
			tab.activeFile, tab.openFiles)
	}

	// The × control's 20px hit: a real click on the tab row's close
	// control closes — a NON-active tab here, the active's face staying
	// put.
	app.openCodeTab(tab, "notes.blueprint")
	app.activateFileTab(tab, 1)
	pump(tr, 3)
	if err := tr.Click("Close top.go"); err != nil {
		t.Fatalf("× click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 2)
	if len(tab.openFiles) != 1 || tab.openFiles[0].path != "notes.blueprint" || tab.activeFile != 0 {
		t.Fatalf("the × click left %v, active %d", tab.openFiles, tab.activeFile)
	}
}

// TestChangesRowOpensDiffTab checks the diff tab's landing side.
func TestChangesRowOpensDiffTab(t *testing.T) {
	tr, tab, dir := openDiffFlow(t)

	// The included click's tab: the key pins the staged side, the
	// landed pair is that side's.
	if len(tab.openFiles) != 1 || tab.openFiles[0].path != diffKey("code.go", true) {
		t.Fatalf("the included click opened %v", tab.openFiles)
	}
	if tab.selFile != "code.go" || tab.selStaged != "code.go" {
		t.Fatalf("the click dropped the selection semantics: %q/%q", tab.selFile, tab.selStaged)
	}
	d := waitDiffKey(t, tr, tab, diffKey("code.go", true))
	if d.Old != codeGoHead {
		t.Errorf("the staged tab's old side is not HEAD's blob: %q", d.Old[:32])
	}

	// A worktree-only row: the untracked file's click opens and
	// activates its own diff tab on the W: side.
	if !tr.HasText("untracked.txt") {
		t.Fatalf("the untracked row never showed: %v", tr.Texts())
	}
	if err := tr.Click("untracked.txt"); err != nil {
		t.Fatalf("untracked row click: %v (texts %v)", err, tr.Texts())
	}
	if len(tab.openFiles) != 2 || tab.activeFile != 1 || tab.openFiles[1].path != diffKey("untracked.txt", false) {
		t.Fatalf("the untracked click wrote %v, active %d", tab.openFiles, tab.activeFile)
	}
	waitDiffKey(t, tr, tab, diffKey("untracked.txt", false))

	// Re-clicking the staged row re-activates its tab (开已开 = 激活).
	if err := tr.Click("code.go"); err != nil {
		t.Fatalf("repeat row click: %v", err)
	}
	pump(tr, 2)
	if tab.activeFile != 0 || len(tab.openFiles) != 2 {
		t.Fatalf("the repeat click re-opened instead of activating: %v, active %d",
			tab.openFiles, tab.activeFile)
	}
	_ = dir
}

// TestNoTabFallbackPanes pins the fallback half of the 主区解耦: with
// the file tab set empty, every view's main face is the dispatch as it
// stood — the Changes empty note, the Files reader over the pick —
// and no strip furniture pretends otherwise ("activeFile 时条不空"
// counts the tabs, the panes do not leak into the strip).
func TestNoTabFallbackPanes(t *testing.T) {
	tr, tab, _ := openTabFlow(t)

	if len(tab.openFiles) != 0 || tab.activeFile != -1 {
		t.Fatalf("a fresh workspace carried tabs: %v", tab.openFiles)
	}
	// Changes' face is the dispatch's own empty voice.
	tab.viewSel = viewChanges
	app.invalidate()
	pump(tr, 3)
	if !tr.HasText("No file selected") &&
		!tr.HasText("No changes") {
		t.Errorf("the Changes fallback never showed: %v", tr.Texts())
	}
	// Files' face: the direct pick's reader, the fallback's cache.
	tab.mu.Lock()
	tab.selPath = "top.go"
	tab.mu.Unlock()
	tab.viewSel = viewFiles
	app.invalidate()
	waitReaderDoc(t, tr, tab, "top.go")
	pump(tr, 2)
	if st := tab.readerEditor; st == nil || !strings.Contains(st.Buffer.String(), "root known line") {
		t.Errorf("the fallback reader lost its editor face: %v", st != nil)
	}
}

// TestLastTabCloseClearsThePick pins the close: the last file tab takes
// the Files pick with it, so the face returns to its empty state rather
// than the closed file's reader.
func TestLastTabCloseClearsThePick(t *testing.T) {
	tr, tab, _ := openTabFlow(t)
	tab.viewSel = viewFiles
	app.invalidate()
	app.openCodeTab(tab, "top.go")
	pump(tr, 8)
	if len(tab.openFiles) != 1 || tab.selPath != "top.go" {
		t.Fatalf("the open never landed: %v, pick %q", tab.openFiles, tab.selPath)
	}
	app.closeFileTab(tab, 0)
	pump(tr, 4)
	if len(tab.openFiles) != 0 {
		t.Fatalf("the last close left %v", tab.openFiles)
	}
	if tab.selPath != "" {
		t.Errorf("the closed tab left its pick behind: %q", tab.selPath)
	}
	if !tr.HasText("No file selected") {
		t.Errorf("the empty face never showed after the last close: %v", tr.Texts())
	}
}

// TestStashGraphPickUnderTab checks stash and graph scalar picks.
func TestStashGraphPickUnderTab(t *testing.T) {
	dir := dumpGitRepo(t)
	resetAppState()
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	t.Cleanup(resetAppState)
	pump(tr, 12)

	// The stashes panel: its rows are the sidebar's, landed by the
	// loaders the open spawned.
	tab.viewSel = viewStashes
	app.invalidate()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && len(tab.stashesSnapshot()) == 0 {
		pump(tr, 2)
	}
	if len(tab.stashesSnapshot()) == 0 {
		t.Fatalf("the stash rows never landed: %v", tr.Texts())
	}
	pump(tr, 2)
	if !tr.HasText("STASHES") {
		t.Errorf("the stash face never opened on its panel head: %v", tr.Texts())
	}

	// The pick's diff answers in the main area — the full-width VCS
	// face's stashPane, whose header carries the stash's author (the
	// 300px row cannot afford it; pane-only text). No tab exists; the
	// face is the scalars' own.
	if err := tr.Click("stash@{0}"); err != nil {
		t.Fatalf("stash row click: %v (texts %v)", err, tr.Texts())
	}
	waitStashKey(t, tr, "stash@{0}")
	pump(tr, 4)
	if !tr.HasText("Charlie") {
		t.Errorf("the stash pane never rose: %v", tr.Texts())
	}
	msg := tab.stashesSnapshot()[0].Message

	// An editor tab opens beneath the VCS view. The fold keeps it
	// hidden: the tab row stays away (no strip furniture in the VCS
	// domain), the stash face keeps answering the pick, and the set
	// itself is untouched.
	app.openCodeTab(tab, "code.go")
	pump(tr, 2)
	if tab.activeFile != 0 || len(tab.openFiles) != 1 || tab.openFiles[0].kind != fileCode {
		t.Fatalf("the code tab never landed in the set: %v, active %d", tab.openFiles, tab.activeFile)
	}
	if tr.HasText("Close code.go") {
		t.Errorf("the VCS domain grew tab-row furniture: %v", tr.Texts())
	}
	if !tr.HasText("Charlie") {
		t.Errorf("the stash pane lost the face to a hidden tab: %v", tr.Texts())
	}
	if err := tr.Click(msg); err != nil {
		t.Fatalf("stash row click under the hidden tab: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 4)
	if tab.pickedStash() != 0 {
		t.Errorf("the row click stopped writing the pick: %d", tab.pickedStash())
	}

	// The tab row returns with the tab still active, hidden not closed.
	tab.viewSel = viewChanges
	app.invalidate()
	waitReaderDoc(t, tr, tab, "code.go")
	pump(tr, 2)
	if !tr.HasText("Close code.go") {
		t.Errorf("the hidden tab did not come back mounted: %v", tr.Texts())
	}

	// The graph rows, the same pure scalar History's rows are now (W3):
	// the click writes the pick and the commit card rises in place on
	// the full-width face — not one tab opened or moved. This is the
	// pick semantics (TestHistoryDetail's hash); the card rides the
	// scalars.
	tab.viewSel = viewGraph
	app.invalidate()
	deadline = time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && len(tab.commitsSnapshot()) == 0 {
		pump(tr, 2)
	}
	pump(tr, 3) // a frame over the panel switch: the walk may have landed earlier
	if len(tab.commitsSnapshot()) == 0 {
		t.Fatalf("the walk never landed: %v", tr.Texts())
	}
	if err := tr.Click("merge feature/lane into main"); err != nil {
		t.Fatalf("graph row click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 4)
	want := gitRun(t, dir, "rev-parse", "HEAD")
	if tab.selCommit != want {
		t.Errorf("the graph pick = %q, want the tip %q", tab.selCommit, want)
	}
	tab.mu.Lock()
	n, active := len(tab.openFiles), tab.activeFile
	tab.mu.Unlock()
	if n != 1 || active != 0 || tab.openFiles[0].path != "code.go" {
		t.Errorf("the row click touched the tab set: %d tabs, active %d (%v)", n, active, tab.openFiles)
	}
	if !tr.HasText("Charlie") || !tr.HasText("Copy hash") {
		t.Errorf("the commit card never rose on the VCS face: %v", tr.Texts())
	}
	if tr.HasText("Close code.go") {
		t.Errorf("the graph domain grew tab-row furniture: %v", tr.Texts())
	}

	// A second row's click moves the pick: the card answers the new
	// commit in place — 开已开 is no more, there is nothing to
	// reactivate; the set stands untouched.
	other := tab.commitsSnapshot()
	subj, hash := "", ""
	for _, cm := range other {
		if cm.Hash != want {
			subj, hash = cm.Message, cm.Hash
			break
		}
	}
	if subj == "" {
		t.Fatalf("the walk carried only the tip")
	}
	if err := tr.Click(subj); err != nil {
		t.Fatalf("second graph row click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 4)
	if tab.selCommit != hash {
		t.Errorf("the second row click wrote pick %q, want %q", tab.selCommit, hash)
	}
	if !tr.HasText("Copy hash") || !tr.HasText(subj) {
		t.Errorf("the card never followed the moved pick: %v", tr.Texts())
	}
}

func TestFileTabSessionRestore(t *testing.T) {
	dir := filesFixtureRepo(t)

	// The set: two code tabs and the diff tab, the second code tab
	// holding the face.
	if err := writeSessionData(session.Data{
		View: viewNames[viewFiles],
		Tabs: []session.TabRecord{{
			Path: dir, View: viewNames[viewFiles], FilesSel: "top.go",
			OpenFiles: []session.OpenFile{
				{Kind: "code", Path: "top.go"},
				{Kind: "code", Path: "src/one.go"},
				{Kind: "diff", Path: diffKey("code.go", true)},
			},
			ActiveFile: 1,
		}},
		Active: 0,
	}); err != nil {
		t.Fatalf("write session: %v", err)
	}
	resetAppState()
	app.loadSession()
	tab := app.tab()
	if tab == nil {
		t.Fatalf("the session never opened a tab")
	}
	t.Cleanup(resetAppState)
	if len(tab.openFiles) != 3 || tab.activeFile != 1 {
		t.Fatalf("the restore wrote %v, active %d", tab.openFiles, tab.activeFile)
	}
	if tab.openFiles[0].path != "top.go" || tab.openFiles[1].path != "src/one.go" ||
		tab.openFiles[2].kind != fileDiff || tab.openFiles[2].path != diffKey("code.go", true) {
		t.Errorf("the restore lost the set's identity: %v", tab.openFiles)
	}
	for i, ft := range tab.openFiles {
		if ft.ed != nil || ft.diffSeat.State != nil {
			t.Errorf("tab %d carried an editor state out of the session", i)
		}
	}

	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 6)
	waitReaderDoc(t, tr, tab, "src/one.go")
	pump(tr, 2)
	// The tab row is the restored set's (N2 re-earned the slots the
	// strip carried): every slot carries its close control.
	if !tr.HasText("Close top.go") || !tr.HasText("Close one.go") || !tr.HasText("Close M code.go") {
		t.Errorf("the tab row lost its slots: %v", tr.Texts())
	}
	if st := tab.openFiles[1].ed; st == nil || !strings.Contains(st.Buffer.String(), "the flow's known line") {
		t.Errorf("the active tab's reader never woke: %v", st != nil)
	}

	// 开已开 = 激活 after the restore: the first tab comes back by its
	// tree click, no fourth slot appears.
	if err := tr.Click("top.go"); err != nil {
		t.Fatalf("top.go row click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 2)
	if len(tab.openFiles) != 3 || tab.activeFile != 0 {
		t.Errorf("the repeat click re-opened instead of activating: %v, active %d", tab.openFiles, tab.activeFile)
	}

	// A new file still opens its own tab: the root's own blueprint file —
	// the set grows to four, the new tab takes the face.
	if err := tr.Click("notes.blueprint"); err != nil {
		t.Fatalf("notes.blueprint row click: %v (texts %v)", err, tr.Texts())
	}
	waitReaderDoc(t, tr, tab, "notes.blueprint")
	pump(tr, 2)
	if len(tab.openFiles) != 4 || tab.activeFile != 3 {
		t.Fatalf("the new open wrote %v, active %d", tab.openFiles, tab.activeFile)
	}

	// Closing still works, the repository stays: the rightmost close
	// hands the face to the strip's new last seat (the left neighbor —
	// the README.md ruling) — the × click on the tab row's own control
	// carries the last tab away.
	if err := tr.Click("Close notes.blueprint"); err != nil {
		t.Fatalf("× click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 2)
	if len(tab.openFiles) != 3 || tab.activeFile != 2 || tab.backend == nil {
		t.Fatalf("the × click left %v, active %d, backend %v", tab.openFiles, tab.activeFile, tab.backend)
	}
	waitTabQuiesce(t, tab)

	// A fresh session (no openFiles key): the tab row stays away, the
	// fallback face holds the main area — and the first open works
	// from that clean state.
	if err := writeSessionData(session.Data{
		View:   viewNames[viewFiles],
		Tabs:   []session.TabRecord{{Path: dir, View: viewNames[viewFiles], FilesSel: "top.go"}},
		Active: 0,
	}); err != nil {
		t.Fatalf("write fresh session: %v", err)
	}
	resetAppState()
	app.loadSession()
	tab = app.tab()
	waitTabQuiesce(t, tab)
	if len(tab.openFiles) != 0 || tab.activeFile != -1 {
		t.Fatalf("the fresh session wrote %v, active %d", tab.openFiles, tab.activeFile)
	}
	tr = ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 6)
	waitReaderDoc(t, tr, tab, "top.go") // the fallback reader over the pick
	pump(tr, 2)
	if len(tab.openFiles) != 0 || tab.activeFile != -1 {
		t.Errorf("the fresh session grew a tab: %v active %d", tab.openFiles, tab.activeFile)
	}
	if err := tr.Click("top.go"); err != nil {
		t.Fatalf("the clean state's first open: %v (texts %v)", err, tr.Texts())
	}
	waitReaderDoc(t, tr, tab, "top.go")
	pump(tr, 2)
	if len(tab.openFiles) != 1 || tab.activeFile != 0 {
		t.Errorf("the clean state's first open wrote %v, active %d", tab.openFiles, tab.activeFile)
	}
}

// TestCommitTabSessionRestore checks retired commit tabs drop on restore.
func TestCommitTabSessionRestore(t *testing.T) {
	dir := filesFixtureRepo(t)
	if err := writeSessionData(session.Data{
		View: viewNames[viewFiles],
		Tabs: []session.TabRecord{{
			Path: dir, View: viewNames[viewFiles],
			OpenFiles: []session.OpenFile{
				{Kind: "commit", Path: "deadhash01"},
				{Kind: "diff", Path: "top.go", Rev: "deadhash02"},
				{Kind: "code", Path: "top.go"},
			},
			ActiveFile: 1,
		}},
		Active: 0,
	}); err != nil {
		t.Fatalf("write session: %v", err)
	}
	resetAppState()
	app.loadSession()
	tab := app.tab()
	if tab == nil {
		t.Fatalf("the session never opened a tab")
	}
	t.Cleanup(resetAppState)
	tab.mu.Lock()
	n, active := len(tab.openFiles), tab.activeFile
	var paths []string
	for _, ft := range tab.openFiles {
		paths = append(paths, ft.path)
	}
	tab.mu.Unlock()
	// The drop re-aims the active index honestly: the dropped row held
	// it, so no tab holds the face after the restore (the clamp's -1).
	if n != 1 || active != -1 || len(paths) != 1 || paths[0] != "top.go" {
		t.Fatalf("the restore kept %v (active %d), want only the surviving code tab", paths, active)
	}
	if tab.selCommit != "" {
		t.Errorf("the dropped commit tab leaked its pick: %q", tab.selCommit)
	}
	// The restore never touches the view: a full frame cycle over the
	// restored face runs clean (tr.Fatal on panic would fail the test).
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 8)
	// The surviving editor tab still works: 开已开 = 激活 after the
	// restore, and the new open still lands its tab.
	if err := tr.Click("top.go"); err != nil {
		t.Fatalf("top.go row click: %v (texts %v)", err, tr.Texts())
	}
	waitReaderDoc(t, tr, tab, "top.go")
	pump(tr, 2)
	tab.mu.Lock()
	n, active = len(tab.openFiles), tab.activeFile
	tab.mu.Unlock()
	if n != 1 || active != 0 {
		t.Errorf("the repeat click re-opened instead of activating: %v, active %d", tab.openFiles, tab.activeFile)
	}
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for {
		tab.mu.Lock()
		wake := tab.openFiles[0].ed != nil &&
			strings.Contains(tab.openFiles[0].ed.Buffer.String(), "root known line")
		tab.mu.Unlock()
		if wake {
			break
		}
		pump(tr, 2)
		if time.Now().After(deadline) {
			t.Fatalf("the surviving tab's reader never woke: %v", tr.Texts())
		}
	}
}

// TestTabKeyboardLane drives the tab row's keyboard floor (Ctrl+W close,
// Ctrl+Tab and Ctrl+Shift+Tab walk the ring) and the middle-click close:
// the editor conventions the window shortcuts owe the code editor's
// front door. The TestNoRepositoryDefaults lesson holds — the chords
// are window-scope, so each press lands wherever the keyboard is.
func TestTabKeyboardLane(t *testing.T) {
	tr, tab, _ := openTabFlow(t)
	// Open top.go so the second file lands beside it.
	pinTreeRow(t, tr, "top.go")
	waitReaderDoc(t, tr, tab, "top.go")
	if err := tr.Click("src"); err != nil {
		t.Fatalf("src row click: %v", err)
	}
	waitTreeListing(t, tr, tab, "src")
	if err := tr.Click("one.go"); err != nil {
		t.Fatalf("one.go row click: %v", err)
	}
	waitReaderDoc(t, tr, tab, "src/one.go")
	pump(tr, 2)
	if len(tab.openFiles) != 2 || tab.activeFile != 1 {
		t.Fatalf("the set before the keys: %d tabs, active %d", len(tab.openFiles), tab.activeFile)
	}

	// Ctrl+W closes the active tab — src/one.go, just opened.
	tr.Key(ui.Ctrl, ui.KeyW)
	pump(tr, 4)
	if len(tab.openFiles) != 1 || tab.openFiles[0].path != "top.go" {
		t.Fatalf("Ctrl+W left %v, active %d", tab.openFiles, tab.activeFile)

	}
	// Ctrl+Tab walks the ring: forward from the lone tab returns to it.
	tr.Key(ui.Ctrl, ui.KeyTab)
	pump(tr, 2)
	if len(tab.openFiles) != 1 || tab.activeFile != 0 {
		t.Fatalf("Ctrl+W's neighbor rule broke: %d tabs, active %d", len(tab.openFiles), tab.activeFile)
	}

	// Two tabs again; forward walks top.go→one.go, backward walks back.
	if err := tr.Click("one.go"); err != nil {
		t.Fatalf("one.go row click: %v", err)
	}
	waitReaderDoc(t, tr, tab, "src/one.go")
	pump(tr, 2)
	if len(tab.openFiles) != 2 || tab.activeFile != 1 {
		t.Fatalf("the reopened set: %d tabs, active %d", len(tab.openFiles), tab.activeFile)
	}
	tr.Key(ui.Ctrl, ui.KeyTab)
	pump(tr, 2)
	if tab.activeFile != 0 {
		t.Fatalf("Ctrl+Tab did not walk forward: active %d", tab.activeFile)
	}
	tr.Key(ui.Ctrl|ui.Shift, ui.KeyTab)
	pump(tr, 2)
	if tab.activeFile != 1 {
		t.Fatalf("Ctrl+Shift+Tab did not walk back: active %d", tab.activeFile)
	}

	// The middle click closes: the raw pointer (button 2) on the chip —
	// probed at the ×'s left (the hit is the chip's trailing 22px, so
	// 24px left of its button lands inside the chip clear of the ×).
	// The chip's rect comes off its close control (the tree row shares
	// the file's name, the × label does not).
	// A page rebuild between the press and the release (a diagnostics
	// landing) remounts the chip and eats the middle click.
	waitDiagQuiet(t, tr)
	xr, ok := tr.Find("Close one.go")
	if !ok {
		t.Fatalf("the chip's close control never showed: %v", tr.Texts())
	}
	tr.PressButton(ui.Point{X: xr.X - 24, Y: xr.Y + xr.H/2}, 2, 1)
	tr.ReleaseButton(ui.Point{X: xr.X - 24, Y: xr.Y + xr.H/2}, 2)
	pump(tr, 4)
	if len(tab.openFiles) != 1 || tab.openFiles[0].path != "top.go" {
		t.Fatalf("the middle click left %v", tab.openFiles)
	}
}
