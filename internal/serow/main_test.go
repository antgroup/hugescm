package serow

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

	"github.com/antgroup/hugescm/internal/config"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/keymap"
	"github.com/antgroup/hugescm/internal/serow/lsp"
	"github.com/antgroup/hugescm/internal/serow/term"
	settingsui "github.com/antgroup/hugescm/internal/serow/ui/settings"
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
	tr.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	pump(tr, 2)
}

// clickRevealed hovers to reveal a secondary control, then clicks it.
func clickRevealed(t *testing.T, tr *ui.Tester, label string) {
	t.Helper()
	r, ok := tr.Find(label)
	if !ok {
		t.Fatalf("clickRevealed: %q never showed: %v", label, tr.Texts())
	}
	tr.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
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
	// Dispose any secondary in-process windows before resetting the primary.
	for _, w := range app.hostWindows() {
		if w == nil || w == app {
			continue
		}
		for _, tv := range w.termTabs {
			if tv != nil {
				tv.Close()
			}
		}
		w.mu.Lock()
		tabs := w.tabs
		w.tabs = nil
		w.mu.Unlock()
		for _, t := range tabs {
			if t.cancel != nil {
				t.cancel()
			}
			if t.backend != nil {
				_ = t.backend.Close()
			}
		}
		w.termTabs = nil
	}
	if app.Host != nil {
		app.Host.mu.Lock()
		app.Host.windows = []*App{app}
		app.Host.primary = app
		app.Host.settingsOwner = nil
		app.Host.taskRuns = nil
		app.Host.taskSeq = 0
		app.Host.mu.Unlock()
	}
	app.taskSpec, app.taskTab, app.taskRunID, app.taskPlans = nil, nil, 0, nil
	app.termProfileOverride = ""
	// Fresh view signals: an earlier Tester's engine may still be
	// subscribed to the old ones.
	app.dropViewSignals()
	app.branchPicker.mode, app.branchPicker.renameFrom = "", ""
	app.branchPicker.compareFor, app.branchPicker.compareLabel = "", ""
	// Package-global preferences a test may have changed: the catalog
	// and the keymap return to their shipped state, so assertions read
	// English and the default chords.
	i18n.SetLanguage("en")
	// Drop the previous window's services: a timer or loader left by the
	// test before must not wake this test's engine. A test that resets and
	// reopens mounts a fresh Tester, which captures its own.
	app.svcMu.Lock()
	app.svc = uiServices{}
	app.svcMu.Unlock()
	app.rebuildDirty.Store(false)
	app.settingsPending.Store(false)
	app.km.Store(keymap.Default())
	app.language = "auto"
	app.processReadout = true
	app.termRememberSessions = false
	app.symbolReset() // a stale request must not land in the next test
	app.searchReset() // nor a stale search, plan or landing
	app.surface = surfaceFull
	app.surfaceDir = ""
	app.newWindow = false
	app.mu.Lock()
	app.pendingView, app.pendingViewSet = viewChanges, false
	app.mu.Unlock()
	app.invalidate()
	app.search.src = nil
	app.search.replacing = false
	app.ensureSearchSignals()
	app.ensureDialogSignals()
	app.ensureSettingsSignals()
	app.search.include.Set("")
	app.search.exclude.Set("")
	app.search.matchCase, app.search.wholeWord, app.search.regex = false, false, false
	app.search.chordText.Set(false)
	app.search.history = nil
	app.mu.Lock()
	app.search.replaceRes = nil
	app.mu.Unlock()
	app.invalidate()
	app.resetEditorLSP()
	app.diagReset()
	lsp.Close()
	app.symbol.src = nil
	for _, tv := range app.termTabs {
		if tv != nil {
			tv.Close() // a fresh test never inherits a stale shell
		}
	}
	app.termTabs = nil
	app.termView = nil
	app.termRoot = nil
	app.termFocus = nil
	app.termFloats = nil
	app.termFloatSeq = 0
	app.termPaneZoom = nil
	app.termWinW, app.termWinH, app.termBandH = 0, 0, 0
	app.termRepos = nil
	app.pendingTermHistories = nil
	app.personaMu.Lock()
	app.personas = nil
	app.personaMu.Unlock()
	app.winHidden = false
	app.help.open.Set(false)
	app.help.scroll = ui.ScrollState{}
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
	app.saveConflict.pending, app.saveConflict.reload = nil, nil
	app.saveConflict.open.Set(false)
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
	// A queued toast is frame furniture: flushed by the next test's first
	// frame it would repaint the bottom lane and widen pixel diffs.
	app.toastMu.Lock()
	app.pendingToasts = nil
	app.toastMu.Unlock()
	app.termTabs = nil
	// Reset the appearance globals so a font or theme change cannot leak.
	uiFontStack = ""
	diffFont = systemMonoFont
	uiPt, codePt = float32(config.DefaultUIPt), float32(config.DefaultCodePt)
	uiZoom = 1
	app.uiFont, app.codeFont = "", ""
	app.uiSize, app.codeSize = config.DefaultUIPt, config.DefaultCodePt
	app.zoomPct = config.DefaultZoomPct
	app.minimap = false
	app.followSystem = true
	app.fixedDark = false
	app.glassOn = false
	app.termClipboardPolicy = config.OSC52Write
	app.termProgramResume = false
	app.termCodepointMap = nil
	app.windowCols, app.windowRows = 0, 0
	app.resume = nil
	app.codeMapOpen = nil
	app.codeMapRows = nil
	app.codeMapErr = ""
	app.stepWindowColsText, app.stepWindowRowsText = settingsui.Stepper{}, settingsui.Stepper{}
	// Reset the diff layout choice so a Split flip cannot leak.
	app.diffSplit = false
	app.diffIgnoreWhitespace = false
	app.stepPtText, app.stepLhText, app.stepZoomText = settingsui.Stepper{}, settingsui.Stepper{}, settingsui.Stepper{}
	app.stepUISizeText, app.stepCodeSizeText = settingsui.Stepper{}, settingsui.Stepper{}
	app.cfg.Appearance = AppearanceConfig{UISize: config.DefaultUIPt, CodeSize: config.DefaultCodePt, Zoom: config.DefaultZoomPct}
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
	app.termFontPt = int(config.DefaultFontPt)
	app.termFontFamily, app.termLineHeight, app.termLigatures = "", 1.0, false
	app.termBoldColor.Set("")
	app.termScrollback, app.termShell, app.termCWD = config.DefaultScrollback, "", ""
	app.termSplitCWD = ""
	app.termShellOverride, app.termCWDOverride = "", ""
	app.termTabSet, app.termTabActive, app.termTabSeq = nil, 0, 0
	app.termTabSc, app.termTabReveal = nil, 0
	app.termDefaultProfile = ""
	app.ensureSettingsSignals()
	app.settingsPane.Set(0)
	app.settingsScroll = ui.NewScrollState()
	app.profilesScroll = ui.NewScrollState()
	app.profileEditOpen.Set(false)
	app.profileEditIdx = -1
	app.profileName.Set("")
	app.profileShell.Set("")
	app.profileCWD.Set("")
	app.profileArgsText.Set("")
	app.profileEnvText.Set("")
	app.profileIcon.Set("")
	app.profileColor.Set("")
	app.profileErr = ""
	app.ensureDialogSignals()
	app.confirmRestart.Set(false)
	app.confirmProfileDel.Set(false)
	app.profileDelIdx = -1
	app.keyEditOpen.Set(false)
	app.keyEditID, app.keyEditErr = "", ""
	app.keyEditText.Set("")
	app.focusComposer = false
	app.ensureWorkspaceSignals()
	app.midH.Set(0)
	app.settingsWin = nil
	app.mdOptions, app.mdDark = nil, false
	app.readerTheme, app.readerEdDark = nil, false
	app.mu.Lock()
	app.cfg = Config{} // the write-back base resets with the session
	app.mu.Unlock()
	app.invalidate()
	app.confirm.undo.Set(false)
	app.confirm.undoSubject, app.confirm.undoHash = "", ""
	app.confirm.drop.Set(false)
	app.confirm.dropName, app.confirm.dropIdx = "", 0
	app.branchPicker.switchOpen.Set(false)
	app.branchPicker.switchBranch, app.branchPicker.switchCount = "", 0
	app.branchPicker.switchRemote, app.branchPicker.switchDetached, app.branchPicker.switchCreateRev = "", "", ""
	app.ensureRefCreateSignals()
	app.refCreate.open.Set(false)
	app.refCreate.kind, app.refCreate.root, app.refCreate.rev, app.refCreate.label = "", "", "", ""
	app.refCreate.err, app.refCreate.busy = "", false
	app.refCreate.text.Set("")
	app.refCreate.switchNew.Set(false)
	app.refCreate.annotated.Set(false)
	app.refCreate.message.Set("")
	app.ensureRemoteSignals()
	app.remotes.open.Set(false)
	app.remotes.name.Set("")
	app.remotes.url.Set("")
	app.remotes.root, app.remotes.err, app.remotes.rows = "", "", nil
	app.confirm.remote.Set(false)
	app.confirm.remoteName = ""
	app.confirm.mergeStart.Set(false)
	app.confirm.mergeStartOp, app.confirm.mergeStartRev, app.confirm.mergeStartLabel = "", "", ""
	app.confirm.mergeStartCount = 0
	app.ensureStashPromptSignals()
	app.stashPrompt.open.Set(false)
	app.stashPrompt.text.Set("")
	app.stashPrompt.err = ""
	app.confirm.dropAll.Set(false)
	app.ensureRepoDialogSignals()
	app.repoDialog.open.Set(false)
	app.repoDialog.mode, app.repoDialog.err, app.repoDialog.busy = "", "", false
	app.repoDialog.kinds = nil
	app.repoDialog.url.Set("")
	app.repoDialog.path.Set("")
	app.repoDialog.kind.Set(0)
	app.confirm.dirty.Set(false)
	app.confirm.dirtyIdx, app.confirm.dirtyKey = -1, ""
	if app.confirm.open.Peek() {
		println("RESET clears confirmOpen")
	}
	app.confirm.path, app.confirm.discardTargets = "", nil
	app.confirm.open.Set(false)
	app.confirm.discardRoot, app.confirm.discardTrash = "", false
	app.confirm.lineDiscard.Set(false)
	app.confirm.lineRoot, app.confirm.linePath = "", ""
	app.confirm.lineNewSide, app.confirm.lineStart, app.confirm.lineEnd = false, 0, 0
	app.mu.Lock()
	app.discardReload = nil
	app.mu.Unlock()
	app.ensureFileOpsSignals()
	app.fileOpOpen.Set(false)
	app.fileOpKind, app.fileOpBase = fileOpNone, ""
	app.fileOpText.Set("")
	app.fileOpErr, app.fileOpBusy = "", false
	app.confirmDelete.Set(false)
	app.confirmDeletePaths, app.deleteToTrash = nil, false
	app.mu.Lock()
	app.fileOpResult = nil
	app.deleteProbeGen++
	app.deleteProbeRes = nil
	app.mu.Unlock()
	app.invalidate()
	app.unsavedConfirm.Set(false)
	app.unsavedAction, app.unsavedRepo = unsavedNone, ""
	app.unsavedBusy, app.unsavedProceed, app.unsavedResult, app.unsavedN = false, false, nil, 0
	app.quitDone = false
	app.confirm.diagnostics.Set(false)
	app.confirm.diagnosticsKind, app.confirm.diagnosticsTgt = "", ""
	app.branchPicker.creating, app.branchPicker.listScroll = false, ui.ScrollState{}
	app.confirm.closeIdx, app.confirm.closeKey = -1, ""
	app.ensurePickerSignals()
	app.branchPicker.open.Set(false)
	app.branchPicker.query.Set("")
	app.branchPicker.sel.Set(0)
	app.branchPicker.revealed.Set(-1)
	app.recents.open.Set(false)
	app.recents.query.Set("")
	app.recents.sel.Set(0)
	app.recents.revealed.Set(-1)
	app.branchPicker.newName = ""
	app.ensureCCSignals()
	app.commandCenter.open.Set(false)
	app.commandCenter.query.Set("")
	app.commandCenter.sel.Set(0)
	app.commandCenter.recent = nil
	app.clearCommands()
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 8)
	tab := app.tab()
	app.openCodeTab(tab, path)
	pump(tr, 8)
	ft := tab.activeFileTab()
	if ft == nil || ft.kind != fileCode || ft.ed == nil {
		t.Fatalf("the code tab never built an editor: %+v", ft)
	}
	tr.Press(ui.Point{X: 550, Y: 200}, 0)
	tr.Release(ui.Point{X: 550, Y: 200})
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
