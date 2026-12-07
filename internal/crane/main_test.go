package crane

// main_test.go covers app wiring and the shared test harness.

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/keymap"
	"github.com/antgroup/hugescm/internal/crane/lsp"
	"github.com/antgroup/hugescm/internal/crane/term"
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

// pinTreeRow opens a Files tree row's tab. The row's rect is captured
// before any tab shares its label, so the click lands on the tree.
func pinTreeRow(t *testing.T, tr *ui.Tester, label string) {
	t.Helper()
	r, ok := tr.Find(label)
	if !ok {
		t.Fatalf("tree row %q never showed: %v", label, tr.Texts())
	}
	tr.ClickAt(r.X+r.W/2, r.Y+r.H/2)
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
	// Package-global preferences a test may have changed: the catalog
	// and the keymap return to their shipped state, so assertions read
	// English and the default chords.
	i18n.SetLanguage("en")
	app.km.Store(keymap.Default())
	app.language = "auto"
	app.processReadout = true
	app.symbolReset() // a stale request must not land in the next test
	app.searchReset() // nor a stale search, plan or landing
	app.surface = surfaceFull
	app.surfaceDir = ""
	app.mu.Lock()
	app.pendingView, app.pendingViewSet = viewChanges, false
	app.mu.Unlock()
	app.searchSrc = nil
	app.searchReplacing = false
	app.searchInclude, app.searchExclude = "", ""
	app.searchMatchCase, app.searchWholeWord, app.searchRegex = false, false, false
	app.searchChordText = false
	app.searchHistory = nil
	app.mu.Lock()
	app.searchReplaceRes = nil
	app.mu.Unlock()
	app.resetEditorLSP()
	app.diagReset()
	lsp.Close()
	app.symbols = nil
	for _, tv := range app.termTabs {
		if tv != nil {
			tv.Close() // a fresh test never inherits a stale shell
		}
	}
	app.termTabs = nil
	app.termView = nil
	app.termRoot = nil
	app.termFocus = nil
	app.pendingTermHistories = nil
	app.personaMu.Lock()
	app.personas = nil
	app.personaMu.Unlock()
	app.winHidden = false
	app.helpOpen = false
	app.helpSc = ui.ScrollState{}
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
		if t.backend != nil {
			_ = t.backend.Close()
		}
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
	app.pendingTermHistories = nil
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
	app.termShellOverride, app.termCwdOverride = "", ""
	app.termTabSet, app.termTabActive, app.termTabSeq = nil, 0, 0
	app.termTabSc, app.termTabReveal = ui.ScrollState{}, 0
	app.termDefaultProfile = ""
	app.settingsPane = 0
	app.profileEditOpen, app.profileEditIdx = false, -1
	app.profileDraft, app.profileArgsText, app.profileEnvText, app.profileErr = ProfileConfig{}, "", "", ""
	app.confirmRestart, app.confirmProfileDel, app.profileDelIdx = false, false, -1
	app.keyEditOpen, app.keyEditID, app.keyEditText, app.keyEditErr = false, "", "", ""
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
	app.confirmPath, app.confirmOpen, app.discardTargets = "", false, nil
	app.discardRoot, app.discardTrash = "", false
	app.fileOpOpen, app.fileOpKind, app.fileOpBase = false, fileOpNone, ""
	app.fileOpText, app.fileOpErr, app.fileOpBusy = "", "", false
	app.confirmDelete, app.confirmDeletePaths, app.deleteToTrash = false, nil, false
	app.mu.Lock()
	app.fileOpResult = nil
	app.deleteProbeGen++
	app.deleteProbeRes = nil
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

// waitForTerm polls the grid until the shell answers.
func waitForTerm(t *testing.T, tv *term.View, want string, d time.Duration) {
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
