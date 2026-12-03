package crane

// main_test.go covers app wiring and the shared test harness.

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/lsp"
	"github.com/antgroup/hugescm/pkg/zeta"
)

func newTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	// Naming the unborn branch lets a first commit have a reference.
	if _, err := zeta.Init(context.Background(), &zeta.InitOptions{Worktree: dir, Branch: "main"}); err != nil {
		t.Fatalf("init: %v", err)
	}
	return dir
}

// scratchGitRepo inits a git worktree with the named files committed.
func scratchGitRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tester@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	for name, body := range files {
		if err := writeWorktreeFile(dir+"/"+name, body); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "initial")
	return dir
}

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimRight(string(out), "\n")
}

// pump renders n frames with a pause so loaders and frames settle.
func pump(tr *ui.Tester, n int) {
	for range n {
		tr.Frame()
		time.Sleep(25 * time.Millisecond)
	}
}

// pinTreeRow clicks a Files tree row once to browse its preview seat and
// once more to pin it. The row's rect is captured before any tab shares
// its label, so both clicks land on the tree.
func pinTreeRow(t *testing.T, tr *ui.Tester, label string) {
	t.Helper()
	r, ok := tr.Find(label)
	if !ok {
		t.Fatalf("tree row %q never showed: %v", label, tr.Texts())
	}
	x, y := r.X+r.W/2, r.Y+r.H/2
	tr.ClickAt(x, y)
	pump(tr, 2)
	tr.ClickAt(x, y)
	pump(tr, 2)
}

// clickRevealed hovers to reveal a secondary control, then clicks it.
func clickRevealed(t *testing.T, tr *ui.Tester, label string) {
	t.Helper()
	r, ok := tr.Find(label)
	if !ok {
		t.Fatalf("clickRevealed: %q never showed: %v", label, tr.Texts())
	}
	tr.Move(r.X+r.W/2, r.Y+r.H/2)
	pump(tr, 2)
	if err := tr.Click(label); err != nil {
		// One more render settles a stale reveal after a moving press.
		pump(tr, 2)
		if err := tr.Click(label); err != nil {
			t.Fatalf("clickRevealed %q: %v", label, err)
		}
	}
}

// resetAppState clears global app state so the next test starts clean.
func resetAppState() {
	app.symbolReset() // a stale request must not land in the next test
	app.searchReset() // nor a stale search, plan or landing
	app.searchSrc = nil
	app.searchReplacing = false
	app.mu.Lock()
	app.searchReplaceRes = nil
	app.mu.Unlock()
	app.resetEditorLSP()
	app.diagReset()
	lsp.Close()
	app.symbols = nil
	if app.termView != nil {
		app.termView.Close() // a fresh test never inherits a stale shell
		app.termView = nil
	}
	// Stop the debounced session writer; a stale timer would overwrite the
	// next test.
	if app.sessTimer != nil {
		app.sessTimer.Stop()
		app.sessTimer = nil
	}
	app.mu.Lock()
	tabs := app.tabs
	app.tabs = nil
	app.active = 0
	app.recentRepos = nil
	app.errAcked, app.errVer = 0, 0
	app.openBusy, app.openLanding = false, nil
	// A conflict dialog left open would eat every later test's input.
	app.saveConflict, app.conflictReload = nil, nil
	app.saveConflictOpen = false
	// A pending hot-exit timer must not write one test's drafts into the
	// next test's session.
	if app.draftTimer != nil {
		app.draftTimer.Stop()
	}
	app.draftGen++
	app.draftSig, app.draftDue, app.draftWriting = "", false, false
	app.sealed = false
	app.mu.Unlock()
	testClip.reset() // a copy payload never crosses a test
	for _, t := range tabs {
		if t.cancel != nil {
			t.cancel()
		}
		_ = t.backend.Close()
	}
	app.svcMu.Lock()
	app.svc = uiServices{}
	app.svcMu.Unlock()
	// A queued toast is frame furniture: flushed by the next test's first
	// frame it would repaint the bottom lane and widen pixel diffs.
	app.toastMu.Lock()
	app.pendingToasts = nil
	app.toastMu.Unlock()
	app.termTabs = nil
	// Reset the appearance globals so a font or theme change cannot leak.
	uiFontStack = ""
	diffFont = systemMonoFont
	uiPt, codePt = float32(DefaultUIPt), float32(DefaultCodePt)
	uiZoom = 1
	app.uiFont, app.codeFont = "", ""
	app.uiSize, app.codeSize = DefaultUIPt, DefaultCodePt
	app.zoomPct = DefaultZoomPct
	// Reset the diff layout choice so a Split flip cannot leak.
	app.diffSplit = false
	app.stepPtText, app.stepLhText, app.stepZoomText = stepperEdit{}, stepperEdit{}, stepperEdit{}
	app.stepUISizeText, app.stepCodeSizeText = stepperEdit{}, stepperEdit{}
	app.cfg.Appearance = AppearanceConfig{UISize: DefaultUIPt, CodeSize: DefaultCodePt, Zoom: DefaultZoomPct}
	app.termEverOpen, app.termWelcomed = false, false
	app.termSessionTabs, app.termSessionSel = 0, 0
	// A pending terminal replay or write must not leak into the next test.
	app.mu.Lock()
	if app.termHistTimer != nil {
		app.termHistTimer.Stop()
		app.termHistTimer = nil
	}
	app.pendingTermHistory = nil
	app.termHistRev, app.termHistDue, app.termHistWriting = 0, false, false
	app.termHistSaved = time.Time{}
	app.mu.Unlock()
	// A saved display must not replay into the next test's terminal.
	if p, err := termHistoryFile(); err == nil {
		_ = os.Remove(p)
	}
	app.termOpen = false
	app.termZoom = false
	app.termCollapsed = false // The folds reset with the state.
	app.sidebarCollapsed = false
	app.termCursor, app.termCursorBlink, app.termTheme = "beam", false, "default"
	app.dark = false
	app.termFontPt = int(DefaultFontPt)
	app.termFontFamily, app.termLineHeight, app.termLigatures = "", 1.0, false
	app.termBoldColor = ""
	app.termScrollback, app.termShell, app.termCwd = DefaultScrollback, "", ""
	app.termDefaultProfile = ""
	app.settingsPane = 0
	app.profileEditOpen, app.profileEditIdx = false, -1
	app.profileDraft, app.profileArgsText, app.profileEnvText, app.profileErr = ProfileConfig{}, "", "", ""
	app.confirmRestart, app.confirmProfileDel, app.profileDelIdx = false, false, -1
	app.focusComposer = false
	app.midH = 0
	app.recentsOpen, app.settingsWin = false, nil
	app.mdOptions, app.mdDark = nil, false
	app.readerTheme, app.readerEdDark = nil, false
	app.mu.Lock()
	app.cfg = Config{} // the write-back base resets with the session
	app.mu.Unlock()
	app.confirmUndo, app.confirmUndoSubject, app.confirmUndoHash = false, "", ""
	app.confirmDrop, app.confirmDropName, app.confirmDropIdx = false, "", 0
	app.confirmSwitch, app.confirmSwitchBranch, app.confirmSwitchCount = false, "", 0
	app.confirmDirty, app.confirmDirtyIdx, app.confirmDirtyKey = false, -1, ""
	app.confirmPath, app.confirmOpen, app.discardStaged = "", false, false
	app.fileOpOpen, app.fileOpKind, app.fileOpBase = false, fileOpNone, ""
	app.fileOpText, app.fileOpErr, app.fileOpBusy = "", "", false
	app.confirmDelete, app.confirmDeletePath, app.deleteToTrash = false, "", false
	app.mu.Lock()
	app.fileOpResult = nil
	app.mu.Unlock()
	app.unsavedConfirm, app.unsavedAction, app.unsavedRepo = false, unsavedNone, ""
	app.unsavedBusy, app.unsavedProceed, app.unsavedResult, app.unsavedN = false, false, nil, 0
	app.quitDone = false
	app.confirmDoctor, app.confirmDoctorKind, app.confirmDoctorTgt = false, "", ""
	app.branchCreating, app.bpListSc, app.bpRevealed = false, ui.ScrollState{}, 0
	app.pendingCloseIdx, app.pendingCloseKey = -1, ""
	app.branchPickerOpen, app.branchQuery, app.bpSel = false, "", 0
	app.recentsOpen, app.recentsQuery = false, ""
	app.branchNewName = ""
	app.ccOpen, app.ccQuery, app.ccSel = false, "", 0
	app.termCursor = "beam"
	app.termCursorBlink = false
}

// TestShellRendersSmoke renders the shell in both appearances without
// panicking.
func TestShellRendersSmoke(t *testing.T) {
	dir := newTestRepo(t)
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}

	tr := ui.NewTester(app.view, 1000, 700)
	// The first build captures services and starts the loaders.
	for range 6 {
		tr.Frame()
		tr.Frame()
	}
	if !tr.HasText("Changes") {
		t.Errorf("the list column's header is missing: %v", tr.Texts())
	}
	// The terminal toggle: both panel states build.
	app.termOpen = true
	tr.Frame()
	tr.Frame()
	app.termOpen = false
	tr.Frame()
	// Both appearances.
	for _, dark := range []bool{false, true} {
		tr.SetDark(dark)
		tr.Frame()
		tr.Frame()
	}
}

// TestTerminalDefaultsClosed locks the closed default panel state.
func TestTerminalDefaultsClosed(t *testing.T) {
	dir := newTestRepo(t)
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}

	tr := ui.NewTester(app.view, 1000, 700)
	for range 4 {
		tr.Frame()
	}
	// No terminal title or panel exists in the default frame.
	if app.termOpen {
		t.Errorf("termOpen = true on first launch")
	}
	for _, s := range tr.Texts() {
		if strings.Contains(s, "zsh —") {
			t.Errorf("the terminal panel showed on first launch: %q", s)
		}
	}
	// The rail toggle rides beneath the view icons.
	sz := sizes()
	tr.ClickAt(sz.Rail/2, sz.Strip+sz.RailPad+sz.RailBtn/2+float32(len(railViews))*(sz.RailBtn+sz.RailGap))
	tr.Frame()
	if !app.termOpen {
		t.Fatalf("the terminal toggle did not open the panel")
	}
	// The head shows the terminal icon and directory name.
	if _, ok := tr.Find("Terminal dir"); !ok {
		t.Errorf("the terminal panel head is missing: %v", tr.Texts())
	}
}

// TestRailSwitchesViews clicks the four rail slots and watches viewSel.
func TestRailSwitchesViews(t *testing.T) {
	dir := newTestRepo(t)
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}

	sz := sizes()
	tr := ui.NewTester(app.view, 1000, 700)
	for range 4 {
		tr.Frame()
	}
	for i, rv := range railViews {
		// The rail's geometry: chrome above, padded button rows below.
		x := sz.Rail / 2
		y := sz.Strip + sz.RailPad + sz.RailBtn/2 + float32(i)*(sz.RailBtn+sz.RailGap)
		tr.ClickAt(x, y)
		tr.Frame()
		got := viewChanges
		if t := app.tab(); t != nil {
			got = t.viewSel
		}
		if got != rv.kind {
			t.Errorf("clicked slot %d at %.0f,%.0f: viewSel = %v, want %v",
				i, x, y, got, rv.kind)
		}
	}
}

// TestRailActivationAnatomy pins the rail's 2px accent indicator.
func TestRailActivationAnatomy(t *testing.T) {
	dir := newTestRepo(t)
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	sz := sizes()
	tr := ui.NewTester(app.view, 1000, 700)
	tr.SetDark(true)
	for range 4 {
		tr.Frame()
	}
	img := tr.Image()
	tk := tokens(true) // the Tester's appearance above: dark
	i := slices.IndexFunc(railViews[:], func(rv railView) bool { return rv.kind == viewChanges })
	if i < 0 {
		t.Fatalf("viewChanges is not on the rail")
	}
	railRect, ok := tr.Find("rail card")
	if !ok {
		t.Fatalf("the rail card is missing")
	}
	top := railRect.Y + sz.HairlineW + sz.RailPad + float32(i)*(sz.RailBtn+sz.RailGap) // the slot's top edge
	indicatorX := max(int(railRect.X)+int(sz.HairlineW)-1, int(railRect.X))
	mid := top + sz.RailBtn/2
	pixel := func(x, y int) (r, g, b uint8) {
		c := img.RGBAAt(x, y)
		return c.R, c.G, c.B
	}
	// The indicator is exactly 2px on the rail's left edge.
	for _, x := range []int{indicatorX, indicatorX + 1} {
		if r, g, b := pixel(x, int(mid)); r != tk.Accent.R || g != tk.Accent.G || b != tk.Accent.B {
			t.Errorf("indicator pixel (%d,%d) = #%02x%02x%02x, want the accent #%02x%02x%02x",
				x, int(mid), r, g, b, tk.Accent.R, tk.Accent.G, tk.Accent.B)
		}
	}
	if r, g, b := pixel(indicatorX+2, int(mid)); r == tk.Accent.R && g == tk.Accent.G && b == tk.Accent.B {
		t.Errorf("the indicator bleeds past 2px: (%d,%d) is still accent", indicatorX+2, int(mid))
	}
	for _, y := range []int{int(top) + 2, int(top) + int(sz.RailBtn) - 3} {
		if r, g, b := pixel(indicatorX, y); r != tk.Accent.R || g != tk.Accent.G || b != tk.Accent.B {
			t.Errorf("the indicator does not run the slot's height: (0,%d) = #%02x%02x%02x", y, r, g, b)
		}
	}
	// The gap above the slot carries no indicator.
	if r, g, b := pixel(indicatorX, int(top)-2); r == tk.Accent.R && g == tk.Accent.G && b == tk.Accent.B {
		t.Errorf("the indicator bleeds into the slot gap: (0,%d)", int(top)-2)
	}
	// The slot's face stays sunken; no filled block answers the pick.
	pickX := int(railRect.X + sz.HairlineW + 5)
	r, g, b := pixel(pickX, int(mid))
	if r != tk.Surface.R || g != tk.Surface.G || b != tk.Surface.B {
		t.Errorf("a filled block still answers the pick: (%d,%d) = #%02x%02x%02x, want the rail card's surface #%02x%02x%02x",
			pickX, int(mid), r, g, b, tk.Surface.R, tk.Surface.G, tk.Surface.B)
	}
}

// split leaves it alone while it stands.
func TestListSplitClamp(t *testing.T) {
	dir := newTestRepo(t)
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}

	sz := sizes()
	tr := ui.NewTester(app.view, 1000, 700)
	for _, tc := range []struct {
		side, want float32
	}{
		{260, 260},
		{340, 340},
		{sessMinSidebar, sz.ListMin}, // the session's floor equals the runtime's
		{sessMaxSidebar, sz.ListMax}, // ...and its ceiling too
	} {
		app.tab().sidebarW = tc.side
		tr.Frame()
		tr.Frame()
		if got := app.tab().sidebarW; got != tc.want {
			t.Errorf("sidebarW %v settled at %v, want %v", tc.side, got, tc.want)
		}
	}
}

// TestViewSwitchShowsRealLists switches views over a real repository.
func TestViewSwitchShowsRealLists(t *testing.T) {
	dir := dumpGitRepo(t) // skips itself without git
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}

	tr := ui.NewTester(app.view, 1000, 720)
	pump(tr, 10)
	if !tr.HasText("code.go") || !tr.HasText("untracked.txt") {
		t.Fatalf("the changes rows are missing: %v", tr.Texts())
	}

	sz := sizes()
	click := func(v viewKind) {
		t.Helper()
		i := slices.IndexFunc(railViews[:], func(rv railView) bool { return rv.kind == v })
		if i < 0 {
			t.Fatalf("view %v is not on the rail", v)
		}
		y := sz.Strip + sz.RailPad + sz.RailBtn/2 + float32(i)*(sz.RailBtn+sz.RailGap)
		tr.ClickAt(sz.Rail/2, y)
		pump(tr, 4)
	}
	click(viewHistory) // History
	if !tr.HasText("History") {
		t.Errorf("the header did not follow the rail: %v", tr.Texts())
	}
	if !tr.HasText("commit 6: keep the sample history rolling") {
		t.Errorf("history is missing its commits: %v", tr.Texts())
	}
	click(viewStashes) // Stashes
	if !tr.HasText("stash@{0}") {
		t.Errorf("stashes are missing their entry: %v", tr.Texts())
	}
	click(viewGraph) // Graph — real lanes with the rows' own subjects
	if !tr.HasText("merge feature/lane into main") {
		t.Errorf("graph rows missing: %v", tr.Texts())
	}
	click(viewChanges) // back to Changes
	if !tr.HasText("code.go") || tr.HasText("commit 6: keep the sample history rolling") {
		t.Errorf("the switch back left view content behind: %v", tr.Texts())
	}
}

// TestChangesFlow drives stage, unstage, select-all, copy and discard.
func TestChangesFlow(t *testing.T) {
	base := "hello world\nsecond line\n"
	dir := scratchGitRepo(t, map[string]string{"hello.txt": base})
	if err := writeWorktreeFile(dir+"/hello.txt", base+"third\n"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	if err := writeWorktreeFile(dir+"/two.txt", "two\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := writeWorktreeFile(dir+"/three.txt", "three\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}

	tr := ui.NewTester(app.view, 1000, 720)
	pump(tr, 10)
	if !tr.HasText("0 of 3 selected") {
		t.Fatalf("the summary misses the three worktree changes: %v", tr.Texts())
	}

	// The context menu's copies land in the frame's clipboard.
	tr.RightClick("hello.txt")
	tr.Frame()
	tr.Clipboard() // warm the reader
	if err := tr.Click("Copy path"); err != nil {
		t.Fatalf("copy path: %v", err)
	}
	pump(tr, 2)
	if got := tr.Clipboard(); got != dir+"/hello.txt" {
		t.Errorf("clipboard = %q", got)
	}

	// Stage and unstage from the menu; the summary follows Status.
	tr.RightClick("hello.txt")
	tr.Frame()
	if err := tr.Click("Stage"); err != nil {
		t.Fatalf("stage item: %v", err)
	}
	pump(tr, 6)
	if !tr.HasText("1 of 3 selected") {
		t.Errorf("staging did not move the summary: %v", tr.Texts())
	}
	tr.RightClick("hello.txt")
	tr.Frame()
	if err := tr.Click("Unstage"); err != nil {
		t.Fatalf("unstage item: %v", err)
	}
	pump(tr, 6)
	if !tr.HasText("0 of 3 selected") {
		t.Errorf("unstaging did not move the summary back: %v", tr.Texts())
	}

	// The master check sweeps the set through its accessible name.
	for _, tc := range []struct {
		want  string
		count int
	}{
		{"3 of 3 selected", 3},
		{"0 of 3 selected", 0},
	} {
		if err := tr.Click("Select all"); err != nil {
			t.Errorf("master click: %v", err)
			continue
		}
		pump(tr, 6)
		if !tr.HasText(tc.want) {
			t.Errorf("the master check never read %q: %v", tc.want, tr.Texts())
		} else if n := len(app.tab().stagedSnapshot()); n != tc.count {
			t.Errorf("the master check left %d staged, want %d", n, tc.count)
		}
	}

	// The discard confirm restores the file to HEAD.
	tr.RightClick("hello.txt")
	tr.Frame()
	if err := tr.Click("Discard changes…"); err != nil {
		t.Fatalf("discard item: %v", err)
	}
	pump(tr, 3)
	if !tr.HasText("Discard changes to") {
		t.Fatalf("no confirm alert: %v", tr.Texts())
	}
	if err := tr.Click("Discard"); err != nil {
		t.Fatalf("discard answer: %v", err)
	}
	pump(tr, 6)
	if body, err := os.ReadFile(dir + "/hello.txt"); err != nil {
		t.Fatalf("read: %v", err)
	} else if string(body) != base {
		t.Errorf("discard left %q in the worktree", body)
	}
	if !tr.HasText("0 of 2 selected") {
		t.Errorf("the discarded row did not leave the list: %v", tr.Texts())
	}
}

// TestDiscardDialogDefaultsToCancel pins the destructive button's seat:
// Enter on the discard confirm cancels, so a stray Return cannot throw
// the worktree edits away.
func TestDiscardDialogDefaultsToCancel(t *testing.T) {
	base := "hello world\n"
	dir := scratchGitRepo(t, map[string]string{"hello.txt": base})
	if err := writeWorktreeFile(dir+"/hello.txt", base+"keep me\n"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1000, 720)
	pump(tr, 10)
	tr.RightClick("hello.txt")
	tr.Frame()
	if err := tr.Click("Discard changes…"); err != nil {
		t.Fatalf("discard item: %v", err)
	}
	pump(tr, 3)
	if !tr.HasText("Discard changes to") {
		t.Fatalf("no confirm alert: %v", tr.Texts())
	}
	tr.Key(0, ui.KeyEnter)
	pump(tr, 4)
	if body, err := os.ReadFile(dir + "/hello.txt"); err != nil {
		t.Fatalf("read: %v", err)
	} else if string(body) != base+"keep me\n" {
		t.Errorf("Enter on the confirm discarded the edits: %q", body)
	}
	if tr.HasText("Discard changes to") {
		t.Errorf("the alert stayed open after Enter: %v", tr.Texts())
	}
}

// TestLinuxSettingsWindowRounds pins the window's own corner cut on
// Linux: the manager rounds no undecorated window, so the transparent
// content has to cut itself.
func TestLinuxSettingsWindowRounds(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("other platforms round their own windows")
	}
	opts := app.settingsWindowOptions()
	if !opts.Transparent {
		t.Errorf("the settings window is opaque — Linux would leave its corners square")
	}
	if opts.CornerRadius != windowCornerDIP() {
		t.Errorf("corner radius %d, want the plate's %d", opts.CornerRadius, windowCornerDIP())
	}
}

// TestChangesDiscardStagedRow discards a row the index already holds:
// both the worktree and the index must return to HEAD.
func TestChangesDiscardStagedRow(t *testing.T) {
	base := "hello world\n"
	dir := scratchGitRepo(t, map[string]string{"hello.txt": base})
	if err := writeWorktreeFile(dir+"/hello.txt", base+"staged\n"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1000, 720)
	pump(tr, 10)
	// Stage the edit so the row rides the staged section.
	tr.RightClick("hello.txt")
	tr.Frame()
	if err := tr.Click("Stage"); err != nil {
		t.Fatalf("stage item: %v", err)
	}
	pump(tr, 6)
	if !tr.HasText("1 of 1 selected") {
		t.Fatalf("the row never staged: %v", tr.Texts())
	}
	tr.RightClick("hello.txt")
	tr.Frame()
	if err := tr.Click("Discard changes…"); err != nil {
		t.Fatalf("discard item: %v", err)
	}
	pump(tr, 3)
	if !tr.HasText("worktree and the index") {
		t.Fatalf("the staged confirm does not name the index: %v", tr.Texts())
	}
	if err := tr.Click("Discard"); err != nil {
		t.Fatalf("discard answer: %v", err)
	}
	pump(tr, 8)
	if body, err := os.ReadFile(dir + "/hello.txt"); err != nil || string(body) != base {
		t.Errorf("discard left %q, %v in the worktree", body, err)
	}
	if out := gitRun(t, dir, "status", "--porcelain"); out != "" {
		t.Errorf("discard left the repository dirty:\n%s", out)
	}
	if !tr.HasText("No changes") {
		t.Errorf("the discarded row did not leave the list: %v", tr.Texts())
	}
}

// TestChangesDiscardStagedRename discards a staged rename through the
// row menu: the old path returns and the new one leaves.
func TestChangesDiscardStagedRename(t *testing.T) {
	base := "hello world\n"
	dir := scratchGitRepo(t, map[string]string{"hello.txt": base})
	gitRun(t, dir, "mv", "hello.txt", "renamed.txt")
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1000, 720)
	pump(tr, 10)
	tr.RightClick("renamed.txt")
	tr.Frame()
	if err := tr.Click("Discard changes…"); err != nil {
		t.Fatalf("discard item: %v", err)
	}
	pump(tr, 3)
	if err := tr.Click("Discard"); err != nil {
		t.Fatalf("discard answer: %v", err)
	}
	pump(tr, 8)
	if body, err := os.ReadFile(dir + "/hello.txt"); err != nil || string(body) != base {
		t.Errorf("rename discard left %q, %v; want the old copy", body, err)
	}
	if _, err := os.Stat(dir + "/renamed.txt"); !os.IsNotExist(err) {
		t.Errorf("the rename target survived the discard: %v", err)
	}
	if out := gitRun(t, dir, "status", "--porcelain"); out != "" {
		t.Errorf("rename discard left the repository dirty:\n%s", out)
	}
}

// quitGateDone reads the unsaved gate's quit probe under its lock.
func quitGateDone() bool {
	app.mu.Lock()
	defer app.mu.Unlock()
	return app.quitDone
}

// openDirtyCodeTab boots a repo, opens path as a code tab and types one
// keystroke; it returns the tester and the dirty tab.
func openDirtyCodeTab(t *testing.T, dir, path string) (*ui.Tester, *workspaceTab, *fileTab) {
	t.Helper()
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 8)
	tab := app.tab()
	app.openCodeTab(tab, path)
	pump(tr, 8)
	ft := tab.activeFileTab()
	if ft == nil || ft.kind != fileCode || ft.ed == nil {
		t.Fatalf("the code tab never built an editor: %+v", ft)
	}
	tr.Press(550, 200)
	pump(tr, 2)
	tr.Type("X")
	pump(tr, 3)
	if !ft.dirty() {
		t.Fatal("the keystroke never dirtied the tab")
	}
	return tr, tab, ft
}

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
	if app.tab().root != dirA {
		t.Fatal("the repository switched before the answer")
	}
	if err := tr.Click("Cancel"); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	pump(tr, 3)
	if app.tab().root != dirA {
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
	for time.Now().Before(deadline) && app.tab().root != dirB {
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	if app.tab().root != dirB {
		t.Fatalf("the discard never switched repositories: %q", app.tab().root)
	}
	if n := len(app.tab().openFiles); n != 0 {
		t.Errorf("the discarded window carried %d file tabs into the next repo", n)
	}
}

// TestCommitStagedFlow commits the included set over a real worktree.
func TestCommitStagedFlow(t *testing.T) {
	base := "hello world\n"
	dir := scratchGitRepo(t, map[string]string{
		"hello.txt": base,
		"two.txt":   "two\n",
	})
	if err := writeWorktreeFile(dir+"/hello.txt", base+"handled here\n"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	if err := writeWorktreeFile(dir+"/two.txt", "two\nchanged\n"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}

	tr := ui.NewTester(app.view, 1000, 720)
	pump(tr, 10)
	if !tr.HasText("0 of 2 selected") {
		t.Fatalf("summary before staging: %v", tr.Texts())
	}
	// Stage one of the two from its menu.
	tr.RightClick("hello.txt")
	tr.Frame()
	if err := tr.Click("Stage"); err != nil {
		t.Fatalf("stage item: %v", err)
	}
	pump(tr, 6)
	if !tr.HasText("1 of 2 selected") {
		t.Fatalf("summary after staging: %v", tr.Texts())
	}
	if !tr.HasText("Commit 1 file") {
		t.Errorf("the button did not count the included set: %v", tr.Texts())
	}
	app.tab().commitMsg = "ship it"
	pump(tr, 2)
	if err := tr.Click("Commit 1 file"); err != nil {
		t.Fatalf("commit click: %v", err)
	}
	pump(tr, 10)
	// The commit took hello.txt only — two.txt's edit stayed out of it.
	if subject := gitRun(t, dir, "log", "-1", "--pretty=%s"); subject != "ship it" {
		t.Errorf("HEAD subject = %q", subject)
	}
	if names := gitRun(t, dir, "show", "--name-only", "--pretty=format:"); strings.Contains(names, "two.txt") || !strings.Contains(names, "hello.txt") {
		t.Errorf("HEAD files = %q", names)
	}
	if draft := app.tab().commitMsg; draft != "" {
		t.Errorf("the composer kept its draft after the commit: %q", draft)
	}
	if !tr.HasText("0 of 1 selected") || !tr.HasText("two.txt") {
		t.Errorf("the list did not reload after the commit: %v", tr.Texts())
	}
	if !tr.HasText("ship it") || !tr.HasText("LAST COMMIT") {
		t.Errorf("the last-commit strip did not follow HEAD: %v", tr.Texts())
	}

	// The empty-draft gate refuses the commit.
	tr.RightClick("two.txt")
	tr.Frame()
	if err := tr.Click("Stage"); err != nil {
		t.Fatalf("stage two: %v", err)
	}
	pump(tr, 6)
	if !tr.HasText("Commit 1 file") {
		t.Fatalf("the button missed the second file: %v", tr.Texts())
	}
	app.tab().commitMsg = ""
	pump(tr, 2)
	// The disabled gate swallows the click: no commit, no banner.
	if err := tr.Click("Commit 1 file"); err != nil {
		t.Fatalf("empty-draft click: %v", err)
	}
	pump(tr, 8)
	if n := gitRun(t, dir, "rev-list", "--count", "HEAD"); n != "2" {
		t.Errorf("the empty-draft gate let a commit land: %s commits", n)
	}
	if tr.HasText("commit: ") {
		t.Errorf("the empty-draft click raised a banner: %v", tr.Texts())
	}

	// A verb-level failure lands in the banner and moves nothing.
	app.tab().commitStaged("")
	pump(tr, 8)
	if !tr.HasText("commit: ") {
		t.Errorf("the empty message did not banner: %v", tr.Texts())
	}
	if n := gitRun(t, dir, "rev-list", "--count", "HEAD"); n != "2" {
		t.Errorf("a failed commit still landed: %s commits", n)
	}
	// The retry keeps its draft after a failure.
	if err := os.Chmod(dir+"/.git", 0o500); err != nil {
		t.Fatalf("freeze .git: %v", err)
	}
	defer func() {
		_ = os.Chmod(dir+"/.git", 0o700)
	}()
	app.tab().commitMsg = "draft keeper"
	pump(tr, 2)
	if err := tr.Click("Commit 1 file"); err != nil {
		t.Fatalf("retry click: %v", err)
	}
	pump(tr, 8)
	if draft := app.tab().commitMsg; draft != "draft keeper" {
		t.Errorf("the failed commit ate the draft: %q", draft)
	}
	if !tr.HasText("commit: ") {
		t.Errorf("the frozen .git did not banner: %v", tr.Texts())
	}
	if n := gitRun(t, dir, "rev-list", "--count", "HEAD"); n != "2" {
		t.Errorf("a failed commit still landed: %s commits", n)
	}
}

// TestNoRepositoryDefaults covers the no-repository state.
func TestNoRepositoryDefaults(t *testing.T) {
	resetAppState()

	tr := ui.NewTester(app.view, 1000, 700)
	pump(tr, 4)
	// The main pane owns the no-repo note; the column stays silent.
	if !tr.HasText("no repository") || !tr.HasText("Open repository") {
		t.Errorf("the welcome state did not show: %v", tr.Texts())
	}
	if tr.HasText("Welcome to zeta") {
		t.Errorf("the sidebar's welcome speech returned: %v", tr.Texts())
	}
	if tr.HasText("Commit message") {
		t.Errorf("the composer appeared without a repository: %v", tr.Texts())
	}
	// The composer stays away on a clean unborn tree.
	if err := app.openTab(newTestRepo(t)); err != nil {
		t.Fatalf("open: %v", err)
	}
	pump(tr, 6)
	if tr.HasText("Commit message") {
		t.Errorf("the composer showed on a clean tree: %v", tr.Texts())
	}
	if !tr.HasText("No changes") {
		t.Errorf("the clean tree lost its note: %v", tr.Texts())
	}
	// Staging brings the composer back.
	seed := app.tab().root + "/" + "seed.txt"
	if err := writeWorktreeFile(seed, "seed\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	clickRevealed(t, tr, "Refresh")
	pump(tr, 8)
	if err := tr.RightClick("seed.txt"); err != nil {
		t.Fatalf("row menu: %v", err)
	}
	if err := tr.Click("Stage"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	pump(tr, 6)
	if !tr.HasText("Commit message") {
		t.Errorf("a staged row did not earn the composer: %v", tr.Texts())
	}
}

// waitForTerm polls the grid until the shell answers.
func waitForTerm(t *testing.T, tv *TermView, want string, d time.Duration) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if strings.Contains(tv.GridText(), want) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("the terminal grid never showed %q:\n%s", want, tv.GridText())
}

// TestTerminalEcho drives a real shell through injection and typing.
func TestTerminalEcho(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	dir := newTestRepo(t)
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	app.termOpen = true
	tr := ui.NewTester(app.view, 1000, 720)
	pump(tr, 10)
	tv := app.ensureTermView()
	if tv.Exited.Load() {
		t.Skip("the shell could not start here")
	}

	// The injection path reaches the shell and returns output.
	tv.SendText("echo ZETA_ECHO_42\r")
	waitForTerm(t, tv, "ZETA_ECHO_42", 8*time.Second)

	// The keyboard path types into the focused canvas.
	tr.ClickAt(500, 600)
	tr.Frame()
	tr.Type("ZETA_KEY")
	waitForTerm(t, tv, "ZETA_KEY", 6*time.Second)
	pump(tr, 2)
}

// TestTerminalResizeOnSplit drags the split down to the pty winsize.
func TestTerminalResizeOnSplit(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	dir := newTestRepo(t)
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	app.termOpen = true
	tr := ui.NewTester(app.view, 1000, 720)
	pump(tr, 10)
	tv := app.ensureTermView()
	if tv.Exited.Load() {
		t.Skip("the shell could not start here")
	}

	var cols0, rows0 uint16
	for i := 0; i < 50 && (cols0 == 0 || rows0 == 0); i++ {
		cols0, rows0 = tv.Pty.Winsize()
		pump(tr, 2)
	}
	if cols0 == 0 || rows0 == 0 {
		t.Skip("the kernel winsize never reported")
	}

	// Drag the middle band down: the panel grows, the grid follows.
	app.midH = 200
	pump(tr, 12)
	var cols1, rows1 uint16
	for range 50 {
		cols1, rows1 = tv.Pty.Winsize()
		if rows1 > rows0 {
			break
		}
		pump(tr, 1)
	}
	if rows1 <= rows0 {
		t.Errorf("the split drag did not resize the shell: rows %d -> %d (cols %d -> %d)",
			rows0, rows1, cols0, cols1)
	}
	pump(tr, 2)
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
	tr := ui.NewTester(app.view, 1000, 720)

	if err := app.openTab(dirA); err != nil {
		t.Fatalf("open A: %v", err)
	}
	pump(tr, 10)
	if !tr.HasText("aye.txt") {
		t.Fatalf("A's rows are missing: %v", tr.Texts())
	}
	// A's own selection lives on its tab.
	app.tab().selFile, app.tab().pickedFile = "aye.txt", "aye.txt"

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
	tr := ui.NewTester(app.view, 800, 600)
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

// TestTerminalZoom covers zoom, shell continuity and unzoom.
func TestTerminalZoom(t *testing.T) {
	dirA := newTestRepo(t)
	dirB := newTestRepo(t)
	if err := writeWorktreeFile(dirA+"/aye.txt", "aye\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := writeWorktreeFile(dirB+"/bee.txt", "bee\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	resetAppState()
	tr := ui.NewTester(app.view, 1000, 720)
	if err := app.openTab(dirA); err != nil {
		t.Fatalf("open A: %v", err)
	}
	pump(tr, 10)
	app.termOpen = true
	pump(tr, 8)
	shellBefore := app.termView
	app.midH = 300
	pump(tr, 4)

	// Zoom: the workspace steps aside, the terminal stays.
	app.toggleTermZoom()
	pump(tr, 8)
	if !app.termZoom || !app.termOpen {
		t.Fatalf("zoom state = %v/%v", app.termZoom, app.termOpen)
	}
	if tr.HasText("Changes") || tr.HasText("aye.txt") {
		t.Errorf("the workspace did not step aside: %v", tr.Texts())
	}
	if app.midH != 300 {
		t.Errorf("zoom moved midH: %v", app.midH)
	}
	// The zoomed row clears the traffic lights and shares their band.
	bar := ui.TitleBar{Height: 38, Left: 64, Bottom: 26}
	tr.SetTitleBar(bar)
	pump(tr, 6)
	// The plate's border insets the zoomed row by one hairline.
	for _, name := range []string{"Restore panel", "Close terminal panel"} {
		r, ok := tr.Find(name)
		if !ok {
			t.Fatalf("%s is missing from the zoomed title row", name)
		}
		if got := r.Y + r.H/2; got != bar.Height/2+sizes().HairlineW {
			t.Errorf("%s center Y = %v, want %v (the window controls' band)", name, got, bar.Height/2+sizes().HairlineW)
		}
	}
	// The head's dir text clears the traffic lights.
	sz := sizes()
	if r, ok := tr.Find("Terminal dir"); !ok {
		t.Fatalf("the terminal head label is missing: %v", tr.Texts())
	} else if x0 := tabContentX(bar.Left, sz.Rail); r.X < x0 {
		t.Errorf("the head starts at %v, inside the traffic lights (bar.Left=%v)", r.X, bar.Left)
	}
	// The echo path is untouched by the zoom layout.
	if app.termView.Exited.Load() {
		t.Skip("no shell on this machine")
	}
	app.termView.SendText("echo ZOOM_ECHO\r")
	waitForTerm(t, app.termView, "ZOOM_ECHO", 8*time.Second)

	// The replace keeps the zoom and the same shell.
	app.openTab(dirB)
	pump(tr, 8)
	waitTabQuiesce(t, app.tab())
	if wt := app.tab(); wt.root != dirB {
		t.Errorf("opening the second repo never replaced the first: %s", wt.root)
	}
	if app.termView != shellBefore {
		t.Errorf("the zoomed panel swapped its shell")
	}
	if !app.termZoom {
		t.Errorf("the zoom did not survive the tab switch")
	}

	// Unzoom restores midH over the single tab.
	app.toggleTermZoom()
	pump(tr, 8)
	if app.termZoom || !tr.HasText("bee.txt") || tr.HasText("aye.txt") {
		t.Errorf("the unzoom did not restore the workspace: %v", tr.Texts())
	}
	if app.midH != 300 {
		t.Errorf("midH moved across the zoom: %v", app.midH)
	}

	// The × resets the zoom; reopening returns as the split.
	app.toggleTermZoom()
	pump(tr, 6)
	if !app.termZoom {
		t.Fatalf("the second zoom did not arm")
	}
	if err := tr.Click("Close terminal panel"); err != nil {
		t.Fatalf("close click: %v", err)
	}
	pump(tr, 6)
	if app.termOpen || app.termZoom {
		t.Errorf("the × did not close the zoomed panel: %v/%v", app.termOpen, app.termZoom)
	}
	app.toggleTermPanel()
	pump(tr, 8)
	if app.termZoom || app.midH != 300 {
		t.Errorf("the reopen kept the 1-1 leak: zoom=%v midH=%v", app.termZoom, app.midH)
	}
	if !tr.HasText("bee.txt") {
		t.Errorf("the reopen did not restore the workspace: %v", tr.Texts())
	}
}

// TestR4TerminalFoldMachine drives the terminal fold cycle.
func TestR4TerminalFoldMachine(t *testing.T) {
	dir := newTestRepo(t)
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	waitTabQuiesce(t, app.tab())
	t.Cleanup(func() {
		if app.termView != nil {
			app.termView.Close()
			app.termView = nil
		}
	})
	tr := ui.NewTester(app.view, 1000, 700)
	for range 6 {
		tr.Frame()
	}
	if app.termOpen || app.termCollapsed || app.termZoom {
		t.Fatalf("first launch = open %v / bar %v / zoom %v, want all closed",
			app.termOpen, app.termCollapsed, app.termZoom)
	}

	// The window shortcut opens the panel wherever focus lives.
	tr.TypeKey(ui.Ctrl, ui.KeyBackquote, "")
	pump(tr, 4)
	if !app.termOpen || app.termCollapsed || app.termZoom {
		t.Fatalf("the backquote entry = open %v / bar %v / zoom %v", app.termOpen, app.termCollapsed, app.termZoom)
	}
	if _, ok := tr.Find("Terminal dir"); !ok {
		t.Fatalf("the open panel never drew its head: %v", tr.Texts())
	}

	// open → zoomed (⌃\` again; the cycle's middle rung).
	app.midH = 260
	app.toggleTermPanel()
	pump(tr, 4)
	if !app.termOpen || !app.termZoom || app.termCollapsed || app.midH != 260 {
		t.Fatalf("zoom rung = open %v / bar %v / zoom %v / midH %v",
			app.termOpen, app.termCollapsed, app.termZoom, app.midH)
	}

	// zoomed → collapsed: the bottom rung, the bar over the workspace.
	app.toggleTermPanel()
	pump(tr, 6)
	if !app.termOpen || !app.termCollapsed || app.termZoom || app.midH != 260 {
		t.Fatalf("bar rung = open %v / bar %v / zoom %v / midH %v — the fold must not move the split",
			app.termOpen, app.termCollapsed, app.termZoom, app.midH)
	}
	if _, ok := tr.Find("Expand panel"); !ok {
		t.Fatalf("the bar lost its expand chevron: %v", tr.Texts())
	}
	for _, gone := range []string{"Maximize panel", "Close terminal panel", "Search terminal bar"} {
		if tr.HasText(gone) {
			t.Errorf("the bar carried %q: %v", gone, tr.Texts())
		}
	}
	// The thin bar sits above the status bar with the window rim.
	sz := sizes()
	if lab, ok := tr.Find("Terminal dir"); ok {
		bar, ok := tr.Find("Terminal bar")
		if !ok {
			t.Fatalf("the folded terminal bar card missing")
		}
		barTop := bar.Y + sz.HairlineW
		barBottom := barTop + sz.TermHeadH
		if lab.Y < barTop-0.5 || lab.Y+lab.H > barBottom+0.5 {
			t.Errorf("the bar's label rode outside the %vpx band (y %.1f..%.1f of %.1f..%.1f)",
				sz.TermHeadH, lab.Y, lab.Y+lab.H, barTop, barBottom)
		}
	}
	// The pty keeps running behind the bar.
	if tv := app.termView; tv == nil || tv.Exited.Load() {
		t.Skip("no shell on this machine")
	} else {
		tv.SendText("echo BAR_KEEP\r")
		waitForTerm(t, tv, "BAR_KEEP", 8*time.Second)
		if app.termView != tv {
			t.Errorf("the bar swapped its shell")
		}
	}

	// collapsed → open: the split's own height comes back.
	app.toggleTermPanel()
	pump(tr, 4)
	if !app.termOpen || app.termCollapsed || app.termZoom || app.midH != 260 {
		t.Fatalf("expand = open %v / bar %v / zoom %v / midH %v",
			app.termOpen, app.termCollapsed, app.termZoom, app.midH)
	}

	// The bar's chevron expands the split.
	app.toggleTermPanel()
	app.toggleTermPanel()
	pump(tr, 4)
	if !app.termCollapsed {
		t.Fatalf("the second fold never armed")
	}
	if err := tr.Click("Expand panel"); err != nil {
		t.Fatalf("expand click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 4)
	if app.termCollapsed || app.termZoom || !app.termOpen || app.midH != 260 {
		t.Fatalf("the chevron's expand = open %v / bar %v / zoom %v / midH %v",
			app.termOpen, app.termCollapsed, app.termZoom, app.midH)
	}

	// Collapsing from zoom yields the bar; zooming from the bar maximizes.
	app.toggleTermZoom()
	pump(tr, 2)
	if !app.termZoom {
		t.Fatalf("the zoom never armed")
	}
	app.collapseTermPanel()
	pump(tr, 4)
	if !app.termCollapsed || app.termZoom || !app.termOpen || app.midH != 260 {
		t.Fatalf("fold from zoom = open %v / bar %v / zoom %v / midH %v",
			app.termOpen, app.termCollapsed, app.termZoom, app.midH)
	}
	app.toggleTermZoom()
	pump(tr, 4)
	if app.termCollapsed || !app.termZoom || !app.termOpen {
		t.Fatalf("zoom from bar = open %v / bar %v / zoom %v",
			app.termOpen, app.termCollapsed, app.termZoom)
	}
	// The panel head carries no fold control.
	if _, ok := tr.Find("Collapse panel"); ok {
		t.Errorf("the zoomed head still carries the retired fold control: %v", tr.Texts())
	}

	// The × resets the machine to closed.
	if err := tr.Click("Close terminal panel"); err != nil {
		t.Fatalf("close click: %v", err)
	}
	pump(tr, 4)
	if app.termOpen || app.termZoom || app.termCollapsed || app.midH != 260 {
		t.Fatalf("the × left = open %v / bar %v / zoom %v / midH %v",
			app.termOpen, app.termCollapsed, app.termZoom, app.midH)
	}
}

// TestR4SidebarFold covers the sidebar fold and both restore paths.
func TestR4SidebarFold(t *testing.T) {
	dir := newTestRepo(t)
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	waitTabQuiesce(t, app.tab())
	tr := ui.NewTester(app.view, 1000, 700)
	tr.SetDark(true)
	for range 6 {
		tr.Frame()
	}
	wt := app.tab()
	if wt == nil {
		t.Fatalf("no tab")
	}
	if !tr.HasText("CHANGES") {
		t.Fatalf("the list header never showed: %v", tr.Texts())
	}
	wt.mu.Lock()
	sideW := wt.sidebarW
	wt.mu.Unlock()

	// The head's chevron folds.
	if err := tr.Click("Collapse sidebar"); err != nil {
		t.Fatalf("collapse click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 4)
	if !app.sidebarCollapsed {
		t.Fatalf("the chevron never folded the sidebar")
	}
	if tr.HasText("CHANGES") || tr.HasText("Select all") {
		t.Errorf("the list column survived the fold: %v", tr.Texts())
	}
	if ex, ok := tr.Find("Expand sidebar"); !ok {
		t.Errorf("the status bar's restore chevron missing: %v", tr.Texts())
	} else {
		// v4: the status readout is a card.
		statusRect, _ := tr.Find("status card")
		if ex.Y < statusRect.Y-0.5 || ex.Y+ex.H > statusRect.Y+statusRect.H+0.5 {
			t.Errorf("the restore chevron is not on the status card (y %.1f..%.1f of %.1f..%.1f)",
				ex.Y, ex.Y+ex.H, statusRect.Y, statusRect.Y+statusRect.H)
		}
	}

	// Path 1: the status bar's chevron restores.
	if err := tr.Click("Expand sidebar"); err != nil {
		t.Fatalf("restore click: %v", err)
	}
	pump(tr, 4)
	if app.sidebarCollapsed {
		t.Fatalf("the status bar's chevron never restored")
	}
	if !tr.HasText("CHANGES") {
		t.Errorf("the restored column lost its header: %v", tr.Texts())
	}
	wt.mu.Lock()
	kept := wt.sidebarW
	wt.mu.Unlock()
	if kept != sideW || sideW <= 0 {
		t.Errorf("the fold moved the split: %v → %v", sideW, kept)
	}

	// Any rail press restores the fold and switches view.
	if err := tr.Click("Collapse sidebar"); err != nil {
		t.Fatalf("collapse click: %v", err)
	}
	pump(tr, 4)
	sz := sizes()
	i := slices.IndexFunc(railViews[:], func(rv railView) bool { return rv.kind == viewHistory })
	if i < 0 {
		t.Fatalf("viewHistory is not on the rail")
	}
	tr.ClickAt(sz.Rail/2, sz.Strip+sz.RailPad+sz.RailBtn/2+float32(i)*(sz.RailBtn+sz.RailGap))
	pump(tr, 4)
	if app.sidebarCollapsed {
		t.Errorf("the rail press never restored the fold")
	}
	if wt.viewSel != viewHistory {
		t.Errorf("the rail press never switched: %v", wt.viewSel)
	}

	// The snapshot carries the fold.
	app.sidebarCollapsed = true
	snap := app.sessionSnapshot()
	if !snap.SideCollapsed {
		t.Errorf("the snapshot lost the fold")
	}
	app.sidebarCollapsed = false
}

// TestTermHeadPin pins the terminal head's 24px anatomy.
func TestTermHeadPin(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	dir := newTestRepo(t)
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	sz := sizes()
	app.termOpen = true
	tr := ui.NewTester(app.view, 1000, 720)
	pump(tr, 6)
	img := tr.Image()
	// The head band sits under the chrome split and above the status bar.
	termCard, ok := tr.Find("Terminal card")
	if !ok {
		t.Fatalf("the terminal card missing: %v", tr.Texts())
	}
	headTop := termCard.Y + sz.HairlineW
	headMid := headTop + sz.TermHeadH/2
	lr, ok := tr.Find("Terminal dir")
	if !ok {
		t.Fatalf("the head label never showed: %v", tr.Texts())
	}
	if d := lr.Y + lr.H/2 - headMid; d < -1 || d > 1 {
		t.Errorf("the head label centers at %v, want the 24px band's %v", lr.Y+lr.H/2, headMid)
	}
	for _, name := range []string{"Maximize panel", "Close terminal panel"} {
		r, ok := tr.Find(name)
		if !ok {
			t.Fatalf("%s is missing from the head", name)
		}
		if d := r.Y + r.H/2 - headMid; d < -1 || d > 1 {
			t.Errorf("%s centers at %v, want the head's %v", name, r.Y+r.H/2, headMid)
		}
		if r.H != sz.HeadBtn {
			t.Errorf("%s hit = %v, want the %vpx ghost", name, r.H, sz.HeadBtn)
		}
	}
	// The retired placeholder dot paints no success-voice pixel.
	dots := 0
	for y := int(headTop); y < int(headTop+sz.TermHeadH); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			c := img.RGBAAt(x, y)
			if absII(int(c.R), 0x69) <= 24 && absII(int(c.G), 0xba) <= 24 && absII(int(c.B), 0x86) <= 24 {
				dots++
			}
		}
	}
	if dots > 0 {
		t.Errorf("the head still paints %d session-dot pixels", dots)
	}
}

// TestShortAgo pins the list-row relative time voice.
func TestShortAgo(t *testing.T) {
	cases := []struct {
		off  time.Duration
		want string
	}{
		{30 * time.Second, "now"},
		{5 * time.Minute, "5m"},
		{59 * time.Minute, "59m"},
		{2 * time.Hour, "2h"},
		{23 * time.Hour, "23h"},
		{3 * 24 * time.Hour, "3d"},
		{6 * 24 * time.Hour, "6d"},
	}
	for _, tc := range cases {
		if got := shortAgo(time.Now().Add(-tc.off)); got != tc.want {
			t.Errorf("shortAgo(-%v) = %q, want %q", tc.off, got, tc.want)
		}
	}
	// Calendar dates drop the weekday and year inside 44 DIP.
	now := time.Now()
	if got := shortAgo(now.Add(-30 * 24 * time.Hour)); got != now.Add(-30*24*time.Hour).Format("Jan 2") {
		t.Errorf("a month-old stamp reads a date, got %q", got)
	}
	old := now.AddDate(-1, 0, 0)
	if got := shortAgo(old); got != old.Format("'06") {
		t.Errorf("a year-old stamp drops to '06, got %q", got)
	}
	if relTime(time.Now().Add(-2*time.Hour)) == "2h" {
		t.Errorf("the prose voice lost its words")
	}
}

// TestCommitFileDiffFlow drives the file-row commit patch lane.
func TestCommitFileDiffFlow(t *testing.T) {
	dir := dumpGitRepo(t) // skips itself without git
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1000, 720)
	pump(tr, 10)
	sz := sizes()
	click := func(v viewKind) {
		t.Helper()
		i := slices.IndexFunc(railViews[:], func(rv railView) bool { return rv.kind == v })
		if i < 0 {
			t.Fatalf("view %v is not on the rail", v)
		}
		y := sz.Strip + sz.RailPad + sz.RailBtn/2 + float32(i)*(sz.RailBtn+sz.RailGap)
		tr.ClickAt(sz.Rail/2, y)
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
	if i, inside := wt.diffEd.CurrentHunk(); !inside || i != 0 {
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
		pump(tr, 6)
		if !tr.HasText("Copy hash") {
			t.Errorf("the new pick kept a stale file pane: %v", tr.Texts())
		}
	}
}

// TestEmptyStateActions pins the welcome CTA and gated stash verb.
func TestEmptyStateActions(t *testing.T) {
	resetAppState()
	tr := ui.NewTester(app.view, 1000, 700)
	pump(tr, 4)
	if !tr.HasText("Open repository") || tr.HasText("Commit message") {
		t.Fatalf("the welcome main missed its CTA: %v", tr.Texts())
	}
	// A recent shows under the button once a session has one.
	dir := scratchGitRepo(t, map[string]string{"seed.txt": "seed\n"})
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	pump(tr, 8)
	app.closeTab(app.activeIndex())
	pump(tr, 8)
	if !tr.HasText("Open repository") {
		t.Fatal("closing the last tab lost the welcome")
	}
	if !tr.HasText(dir) {
		t.Errorf("the welcome recents did not list the closed repo: %v", tr.Texts())
	}

	// A clean tree hides the stash verb behind the reason line.
	dirtyRepo := scratchGitRepo(t, map[string]string{"a.txt": "a\n"})
	if err := app.openTab(dirtyRepo); err != nil {
		t.Fatalf("open dirty: %v", err)
	}
	pump(tr, 8)
	wt := app.tab()
	wt.viewSel = viewStashes
	pump(tr, 6)
	if !tr.HasText("Working tree clean") {
		t.Errorf("the clean tree lost its reason line: %v", tr.Texts())
	}
	if tr.HasText("Stash changes") {
		t.Errorf("the clean tree still offered the stash verb: %v", tr.Texts())
	}
	// An edit arms the stash verb through the status refresh.
	if err := writeWorktreeFile(dirtyRepo+"/a.txt", "a\npost\n"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	clickRevealed(t, tr, "Refresh")
	pump(tr, 10)
	if !tr.HasText("Stash changes") {
		t.Fatalf("the armed verb went missing: %v", tr.Texts())
	}
	if err := tr.Click("Stash changes"); err != nil {
		t.Fatalf("stash click: %v", err)
	}
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) && len(wt.stashesSnapshot()) == 0 {
		pump(tr, 3)
	}
	if len(wt.stashesSnapshot()) == 0 {
		t.Errorf("the empty state's verb did not stash: %v", tr.Texts())
	}
}

// TestMidEllipsize keeps both ends of a host@path label.
func TestMidEllipsize(t *testing.T) {
	long := "admin@egumomng-0-006000070141:/tmp/TestDumpShell3887777286/001"
	got := midEllipsize(long, 30)
	r := []rune(got)
	if len(r) != 30 || !strings.HasPrefix(got, "admin@e") || !strings.HasSuffix(got, "/001") || !strings.Contains(got, "…") {
		t.Errorf("midEllipsize kept the wrong halves: %q", got)
	}
	if s := midEllipsize("short title", 30); s != "short title" {
		t.Errorf("a fitting label was touched: %q", s)
	}
	if s := midEllipsize(long, 2); s == "" {
		t.Errorf("the degenerate budget produced nothing")
	}
}

// TestFileFilter narrows the tree without touching checkbox semantics.
func TestFileFilter(t *testing.T) {
	dir := dumpGitRepo(t)
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1000, 720)
	pump(tr, 10)
	if !tr.HasText("code.go") || !tr.HasText("untracked.txt") {
		t.Fatalf("the tree missed its rows: %v", tr.Texts())
	}
	wt := app.tab()
	// The live query narrows the tree and shows its tally.
	wt.filter = "code"
	pump(tr, 4)
	if !tr.HasText("code.go") || tr.HasText("untracked.txt") {
		t.Errorf("the filter did not narrow the tree: %v", tr.Texts())
	}
	if !tr.HasText("1 of ") {
		t.Errorf("the tally row went missing: %v", tr.Texts())
	}
	if err := tr.Click("Clear file filter"); err != nil {
		t.Fatalf("clear: %v", err)
	}
	pump(tr, 4)
	if !tr.HasText("code.go") || tr.HasText("1 of 3 files") {
		t.Errorf("clear did not restore the tree: %v", tr.Texts())
	}
	// The empty match speaks.
	wt.filter = "zzz-no-such-file-xyz"
	pump(tr, 4)
	if !tr.HasText(`No file matches "zzz-no-such-file-xyz".`) {
		t.Errorf("the empty match kept quiet: %v", tr.Texts())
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
	tr := ui.NewTester(app.view, 1000, 720)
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
	tr := ui.NewTester(app.view, 1100, 720)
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
	if app.bpSel != 0 {
		t.Errorf("the pick starts on row %d, want 0 (the current branch's row)", app.bpSel)
	}
	// The query narrows to the feature branch and resets the pick.
	tr.Type("feat")
	pump(tr, 4)
	if _, ok := tr.Find("feature/lane"); !ok {
		t.Fatalf("the filter never kept feature/lane: %v", tr.Texts())
	}
	if app.bpSel != 0 {
		t.Errorf("typing left the pick on row %d, want the top", app.bpSel)
	}
	// Enter on the dirty tree parks the switch behind the confirm.
	tr.TypeKey(ui.Modifiers(0), ui.KeyEnter, "")
	pump(tr, 2)
	if app.branchPickerOpen {
		t.Errorf("entering the pick never closed the picker")
	}
	if !app.confirmSwitch || app.confirmSwitchBranch != "feature/lane" || app.confirmSwitchCount == 0 {
		t.Errorf("entering the pick wrote confirm=%v branch=%q count=%d, want the gate",
			app.confirmSwitch, app.confirmSwitchBranch, app.confirmSwitchCount)
	}
	if name := app.tab().branchName(); name != "main" {
		t.Errorf("the gate let the tree move to %q", name)
	}
	// Reopening with the confirm parked keeps the arrow pick moving.
	app.mu.Lock()
	app.confirmSwitch, app.confirmSwitchBranch, app.confirmSwitchCount = false, "", 0
	app.mu.Unlock()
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
	tr.TypeKey(ui.Modifiers(0), ui.KeyDown, "")
	pump(tr, 2)
	if app.bpSel != 1 {
		t.Errorf("the down key left the pick on row %d, want 1", app.bpSel)
	}
	tr.TypeKey(ui.Modifiers(0), ui.KeyUp, "")
	pump(tr, 2)
	if app.bpSel != 0 {
		t.Errorf("the up key left the pick on row %d, want 0", app.bpSel)
	}
	// A no-match query creates the typed branch at HEAD.
	tr.Type("zz")
	pump(tr, 4)
	if !tr.HasText("Create branch") || !tr.HasText("zz") {
		t.Errorf("the no-match query never showed the create row: %v", tr.Texts())
	}
	tr.TypeKey(ui.Modifiers(0), ui.KeyEnter, "")
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && wt.branchName() != "zz" {
		pump(tr, 2)
	}
	if app.branchPickerOpen {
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
