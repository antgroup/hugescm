package crane

// state.go holds the shared state: data types, App and per-tab snapshots.
// Loaders, actions and the domain lanes live in sibling files.

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/antgroup/hugescm/internal/crane/files"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/sysmon"
	"github.com/antgroup/hugescm/internal/crane/term"
	"github.com/antgroup/hugescm/internal/diff"
	"github.com/antgroup/hugescm/modules/vt"
)

// fileTabKind is a file tab's content kind.
type fileTabKind uint8

const (
	fileCode fileTabKind = iota
	fileDiff
	// filePreview is the markdown source's rendered sibling tab.
	filePreview
)

// fileTab is one open file tab with its own editor state.
type fileTab struct {
	kind     fileTabKind
	path     string // code: file path; diff: prefixed path
	external bool   // path is absolute and outside the repository (stdlib, module cache)
	// simple is an editable file outside any repository: no LSP, diff or
	// blame, but save, dirty tracking and the close dialog still work.
	simple bool
	// untitled names a buffer that has no file yet (--editor with no
	// argument); path stays empty until a Save As adopts one.
	untitled  string
	simpleDoc *files.Doc        // the simple face's disk read
	simpleErr string            // why the simple read failed
	extDoc    *files.Doc        // the read-only external face's parsed doc
	extErr    string            // why the external read failed
	ed        *editor.State     // the code tab's own mygo editor
	edKey     string            // the files.Key this ed was built for
	savedVer  uint64            // the buffer version last written; atomic
	base      string            // the disk stamp the buffer was loaded/saved from; guarded by workspaceTab.mu
	saving    bool              // a write is in flight; guarded by workspaceTab.mu
	focusEd   bool              // one-shot: focus this editor on the next render
	diff      *editor.DiffState // the diff tab's own viewer
	diffFor   *diff.Pair        // the landed pair this diff was built for
	diffMode  diffMode          // auto follows the staged side; the chip pins one
	// followGen is the status landing last consulted for the pinned
	// side: a mode pinned after a landing is the user's scope as is.
	followGen uint64
	// group marks a group review tab: path names the current file's diff
	// key, diffMode fixes the comparison side, groupPrefix limits the
	// set to one directory (empty means the whole side), and groupIndex
	// is where a vanished current file resumes.
	group       bool
	groupPrefix string
	groupIndex  int
	// pendingDraft is crash-recovered text applied when the editor lands.
	pendingDraft *string
	pendingBase  string
	// draftCaret is re-applied after the recovered text replaces the
	// buffer, which would otherwise move the caret to the end.
	draftCaret *editorRestore
	// pendingGoto is the Go to Symbol target, applied after the frame's
	// editor lands so a rebuilt buffer cannot swallow it.
	pendingGoto *editorRestore
	lastUse     uint64 // when the seat was last activated
}

// mainPane renders the main area: the file tab row over the active
// face, or the per-view fallback.
func (a *App) mainPane(c *ui.Context) {
	if t := a.tab(); t != nil {
		if vcsFaceView(t.viewSel) {
			a.vcsPane(c)
			return
		}
		if len(t.openFiles) > 0 {
			// The tab band is the card's first row; the slot hands it to one face.
			a.tabRowSlot = func(c *ui.Context, tk theme, sz metrics) {
				a.mainFileTabRow(c, t, tk, sz)
			}
			a.mainTabContent(c, t)
			a.tabRowSlot = nil
			return
		}
	}
	a.diffPane(c)
}

// vcsFaceView reports whether the view uses the full-width VCS face.
func vcsFaceView(v viewKind) bool {
	return v == viewHistory || v == viewGraph || v == viewStashes
}

// mainTabContent dispatches the active file tab's content.
func (a *App) mainTabContent(c *ui.Context, t *workspaceTab) {
	if ft := t.activeFileTab(); ft != nil {
		tk := tokens(c.Theme().Dark)
		sz := sizes()
		switch ft.kind {
		case fileCode:
			// The file-history lane owns the face while a binding is up; the tab
			// row stays.
			if path, sel, patchOpen := t.fileHistState(); path != "" {
				switch {
				case sel != "" && patchOpen:
					a.fileHistPatchPane(c, t, tk, sz)
				case sel != "":
					a.fileHistCardPane(c, t, tk, sz)
				default:
					a.fileHistListPane(c, t, tk, sz)
				}
				return
			}
			a.codeTabBody(c, t, ft, tk, sz)
			return
		case fileDiff:
			a.diffTabBody(c, t, ft, tk, sz)
			return
		case filePreview:
			a.previewTabBody(c, t, ft, tk, sz)
			return
		}
	}
	a.diffPane(c)
}

// activeFileTab returns the tab holding the surface, or nil.
func (t *workspaceTab) activeFileTab() *fileTab {
	if t == nil || t.activeFile < 0 || t.activeFile >= len(t.openFiles) {
		return nil
	}
	return &t.openFiles[t.activeFile]
}

// uiServices holds frame services captured at first view build.
type uiServices struct {
	invalidate   func()
	clipboard    func() string
	setClipboard func(string)
	openURL      func(string)
}

// workspaceTab is one open repository and all state its views bind.
type workspaceTab struct {
	app     *App
	root    string
	backend git.RepoBackend
	// the views' scalars (UI thread only)
	viewSel       viewKind
	sidebarW      float32 // the list column's split size, in DIPs
	selFile       string
	pickedFile    string
	selStaged     string
	pickedStaged  string
	selCommit     string
	selStash      int
	selStashID    string
	selCommitFile string          // the detail card's opened file
	filter        string          // the Changes tree's live filter row
	openDirs      map[string]bool // the Changes tree's expanded folders
	changesTree   bool            // the Changes list groups as a nested tree
	changesSort   int             // 0 path, 1 name, 2 status
	// changesSel is the Changes list's multi-row choice by path, and
	// changesAnchor is where Shift ranges extend from. UI thread only.
	changesSel    map[string]bool
	changesAnchor string

	// The per-domain seams: each owns one surface's cross-goroutine data.
	// The tab's mu (below) stays shared because the views read several
	// domains in one frame.
	filesState
	repoState
	composerState
	doctorState
	fileHistoryState
	commandCenterState
	blameState

	// Session restore: each list's scroll (DIPs) and the active reader's
	// caret. A negative pending offset is consumed; zero applies as top.
	changesSc, historySc, graphSc, stashSc                           ui.ScrollState
	restoreChangesY, restoreHistoryY, restoreGraphY, restoreStashesY float32
	viewRestore                                                      map[string]editorRestore

	// incFlags owns one heap bool per path for as long as the tab lives.
	incFlags map[string]*bool

	// The file tab set and the active index; -1 means no file tab.
	openFiles  []fileTab
	activeFile int
	fileUse    uint64 // the tab set's use stamp: activateFileTab bumps it (ccRecents' order)
	// untitledSeq names untitled buffers so their idents stay stable.
	untitledSeq int
	nav         navHistory

	// The Changes, History and Graph virtual lists, and the History search
	// field. The field is UI-thread only; the search gen orders its debounce.
	changesList      ui.ListState
	historyList      ui.ListState
	graphList        ui.ListState
	historyFilter    string
	historySearchGen atomic.Uint64

	// The fallback diff viewer and the key it stands for.
	diffListKey string
	diffEd      *editor.DiffState
	// prevStaged/prevUnstaged are the status snapshot before the last
	// landing, so a diff pinned to one side can follow the other when
	// its side vanishes; statusGen counts landings so each one is
	// followed once; guarded by mu.
	prevStaged, prevUnstaged []git.FileEntry
	statusGen                uint64
	diffFollowGen            uint64

	// closed flips when the tab leaves the set; loaders bow out.
	closed atomic.Bool

	// ctx is the tab's lifetime context, canceled when the tab leaves
	// the set: in-flight backend calls stop instead of running against
	// a closed repository. Each call derives its own deadline.
	ctx    context.Context
	cancel context.CancelFunc

	// mu guards every cross-goroutine record on the tab: the repository
	// loaders' landed data, the Files caches, the doctor cache and the
	// walk ledgers. The seams group ownership; the lock stays shared.
	mu sync.Mutex
}

// App holds what is shared across tabs plus the tab set itself.
// terminalState groups the terminal panel's shells and appearance knobs.
type terminalState struct {
	termTabs        []*term.View
	termView        *term.View // the focused pane's shell
	termRoot        *termPane  // the split tree; leaves hold the shells
	termFocus       *termPane  // the leaf that owns the keyboard
	termPaneSeq     uint64
	termEverOpen    bool
	termWelcomed    bool
	termSessionTabs int
	termSessionSel  int
	// The terminal form's sessions: one tab per pane tree. The active
	// tab's tree/focus/view live in termRoot/termFocus/termView; the other
	// tabs keep theirs here. The workbench uses none of this.
	termTabSet    []*termTabState
	termTabActive int
	termTabSeq    int
	termTabSc     ui.ScrollState
	termTabReveal int

	termOpen           bool    // the bottom terminal panel is shown
	termCollapsed      bool    // the terminal panel shows its thin bar
	termZoom           bool    // the terminal fills the window
	termCursor         string  // the shells' cursor glyph
	termTheme          string  // the shells' theme word
	termFontPt         int     // the shells' font size
	termFontFamily     string  // the shells' family; empty means mono stack
	termLineHeight     float64 // the cell-height multiplier (1.0 = natural)
	termLigatures      bool    // the programming-ligature features
	termBoldColor      string  // empty means auto; "bright" or a hex color
	termScrollback     int     // the vt ring cap; 0 means unlimited
	termShell          string  // the shell executable; empty means $SHELL
	termCwd            string  // the startup dir policy
	termDefaultProfile string  // the default profile's name
	// The terminal form's launch overrides: --shell beats the profile's
	// shell, and the launch directory (or --cwd) beats every cwd policy.
	termShellOverride string
	termCwdOverride   string
	termCursorBlink   bool // the shells' cursor blink (renderer-paced)
	focusComposer     bool // one-shot: hand the keyboard to the draft

	// The terminal display's persistence: pendingTermHistories are the
	// records the next shells replay, one per leaf in tree order; the rest
	// debounce their write. The scalars are guarded by App.mu, the write
	// lock serializes writers.
	pendingTermHistories []*term.History
	termHistRev          uint64
	termHistSaved        time.Time
	termHistDue          bool
	termHistTimer        *time.Timer
	termHistWriting      bool
	termHistWriteMu      sync.Mutex

	// The foreground persona beat: one probe-backed snapshot per shell,
	// main-loop owned through personaMu; the ticker (persona_beat.go)
	// writes only changed rows and wakes the frame.
	personaOnce sync.Once
	personaStop chan struct{}
	personaWake chan struct{}
	personaMu   sync.Mutex
	personas    map[*term.View]personaSnapshot
}

// workspaceState groups the tab set and the middle band's layout.
type workspaceState struct {
	tabs   []*workspaceTab // at most one: one window, one repository
	active int

	listW            float32 // the welcome state's list column
	sidebarCollapsed bool    // the list column is folded away
	midH             float32 // the middle band's split size
	recentRepos      []string
	masterState      ui.CheckState
}

// settingsState groups the settings window and appearance-derived caches.
type settingsState struct {
	settingsWin  *mygo.Window
	settingsPane int // the left nav's active section (0 Appearance .. 3 About)

	profileEditOpen bool
	profileEditIdx  int
	profileDraft    ProfileConfig
	profileArgsText string
	profileEnvText  string
	profileErr      string

	confirmRestart    bool
	confirmProfileDel bool
	profileDelIdx     int

	// The keymap chord editor: one action at a time.
	keyEditOpen bool
	keyEditID   string
	keyEditText string
	keyEditErr  string

	dark                                 bool   // the window's appearance
	uiFont, codeFont                     string // the UI and code font families
	uiSize                               UIPt   // the HIG-ladder interface size
	codeSize                             CodePt // the free code size
	zoomPct                              int    // the window content zoom in percent
	language                             string // the interface language word: auto/en/zh-CN
	processReadout                       bool   // the status bar's CPU · memory readout
	stepPtText, stepLhText, stepZoomText stepperEdit
	stepUISizeText, stepCodeSizeText     stepperEdit

	mdOptions    *markdown.Options
	mdDark       bool
	readerTheme  *editor.Theme
	readerEdDark bool
	diffSplit    bool
	hexEdTheme   *editor.Theme
	hexDark      bool

	cfg Config
}

// discardTarget is one file a confirmed discard reverts.
type discardTarget struct {
	path      string
	orig      string // a rename's source path
	staged    bool   // the row has an index side: both sides return to HEAD
	untracked bool   // a new file: it leaves rather than restores
	// added is a staged new file (index A): it leaves the index and its
	// worktree copy goes to the trash, like an untracked discard.
	added bool
	// gone is an added file whose worktree copy already vanished (AD);
	// the discard only drops the index entry.
	gone  bool
	marks string // the status marks the confirm was opened on
}

// overlayState groups the confirms, pickers and popovers.
type overlayState struct {
	confirmPath    string // the one-file confirm's path; kept for the caption
	confirmOpen    bool
	discardTargets []discardTarget
	discardRoot    string
	// discardTrash is true while every untracked target can reach the
	// platform trash; false makes the confirm promise a permanent delete.
	discardTrash bool

	confirmUndo        bool
	confirmUndoSubject string
	confirmUndoHash    string

	confirmDrop     bool
	confirmDropName string
	confirmDropIdx  int

	confirmDoctor     bool
	confirmDoctorKind git.DoctorActionKind
	confirmDoctorTgt  string

	confirmDirty    bool
	confirmDirtyIdx int
	confirmDirtyKey string
	pendingCloseIdx int
	pendingCloseKey string

	// The save conflict's state: the pointer is guarded by App.mu; the
	// open flag and the reload landing are UI-thread only.
	saveConflict     *saveConflict
	saveConflictOpen bool
	conflictReload   *conflictReload

	branchPickerOpen    bool
	branchQuery         string
	bpSel               int
	bpListSc            ui.ScrollState
	bpRevealed          int
	branchCreating      bool
	branchNewName       string
	confirmSwitch       bool
	confirmSwitchBranch string
	confirmSwitchCount  int

	ccOpen  bool
	ccQuery string
	ccSel   int

	// The keyboard cheat sheet (Cmd+/).
	helpOpen bool
	helpSc   ui.ScrollState

	symbolOpen     bool
	symbolMode     symbolMode
	symbolQuery    string
	symbolSel      int
	symbolLoading  bool
	symbolNote     string
	symbolHint     string
	symbolRows     []symbolEntry
	symbolPath     string
	symbolSc       ui.ScrollState
	symbolRevealed int
	symbolCancel   context.CancelFunc
	symbolLanding  *symbolLanding
	symbolGen      uint64
	symbols        symbolSource // test seam; nil means the real LSP source

	// Workspace search: the float's query and rows, and the counted
	// replace waiting on its confirmation. The landing pointers and the
	// generations are guarded by App.mu.
	searchOpen        bool
	searchQuery       string
	searchReplaceText string
	searchInclude     string // comma-separated ripgrep globs
	searchExclude     string
	searchMatchCase   bool // force case sensitivity; off keeps smart case
	searchWholeWord   bool
	searchRegex       bool
	// searchChordText asks the query field to drop the character an
	// Option chord types after the key the toggle took (macOS).
	searchChordText bool
	searchHistory   []string // most recent first; persisted in the session
	searchSel       int
	searchLoading   bool
	searchCapped    bool
	searchNote      string
	searchHint      string
	searchRows      []searchHit
	searchSc        ui.ScrollState
	searchRevealed  int
	searchCancel    context.CancelFunc
	searchLanding   *searchLanding
	searchGen       uint64
	searchSrc       searchSource // test seam; nil means ripgrep

	searchPlanOpen    bool
	searchPlanPtr     *searchPlan
	searchPlanLanding *searchPlanLanding
	searchPlanGen     uint64
	searchReplacing   bool
	searchReplaceRes  *searchReplaceResult
	searchReplaceGen  uint64

	// Definition and hover requests: their generation, landing slots and
	// cancellation, drained on the frame like the symbol answer.
	defGen            uint64
	defLanding        *definitionLanding
	defCancel         context.CancelFunc
	hoverGen          uint64
	hoverLanding      *hoverLanding
	hoverCancel       context.CancelFunc
	completionGen     uint64
	completionLanding *completionLanding
	completionCancel  context.CancelFunc
	formatGen         uint64
	formatLanding     *formatLanding
	formatCancel      context.CancelFunc

	recentsOpen     bool
	recentsQuery    string
	recentsSel      int
	recentsRevealed int
	recentsSc       ui.ScrollState
}

// unsavedState is the app-level gate for window close and repository
// switches; a file tab's own close keeps the three-way dialog.
type unsavedState struct {
	unsavedConfirm bool              // the dialog is up
	unsavedAction  unsavedActionKind // what waits behind it
	unsavedRepo    string            // the repository to open, for unsavedOpen
	unsavedBusy    bool              // the save-all write is in flight
	unsavedProceed bool              // the gate answered: let the action run
	unsavedResult  *unsavedResult    // the writer's landing, drained on the frame
	unsavedN       int               // the dirty buffer count the dialog names
	quitDone       bool              // test probe: the gate let the window close
}

// termTabState is one terminal-form session: its own pane tree, focus and
// shell. The active tab's copy lives in termRoot/termFocus/termView.
type termTabState struct {
	label string
	root  *termPane
	focus *termPane
	view  *term.View
}

// App holds what is shared across tabs plus the tab set itself.
type App struct {
	terminalState
	workspaceState
	settingsState
	overlayState
	unsavedState
	fileOpsState
	keymapState

	diag diagnosticsState

	svcMu sync.Mutex
	mu    sync.Mutex // guards tabs/active/recentRepos and the banner
	svc   uiServices

	err      string
	errAcked int
	errVer   int

	// The async open request: the worker probes and parks the answer,
	// the frame lands it (openLandingTick). Guarded by mu.
	openBusy    bool
	openLanding *openLanding

	lastWinScale float32                                   // the window scale the root paint last saw
	winHidden    bool                                      // the last frame saw nothing of the window on screen
	tabRowSlot   func(c *ui.Context, tk theme, sz metrics) // the frame-local tab row hand-off

	// The process sampler: one goroutine, its readout and baselines.
	perfOnce sync.Once
	perfMu   sync.Mutex
	perfText string
	perfLast sysmon.Stat
	perfAt   time.Time
	perfHave bool

	toastMu       sync.Mutex
	pendingToasts []ui.Toast

	mainWin *mygo.Window

	// The launch's single form. surfaceFull is the zero value. A non-full
	// surface skips session restore, the rail, status bar and session
	// writes; surfaceDir is the terminal's base (P2).
	surface    surfaceForm
	surfaceDir string

	// pendingView is the view a repository open lands on, used when a
	// later launch hands "crane --doctor <repo>" to a running instance.
	// Guarded by mu.
	pendingView    viewKind
	pendingViewSet bool

	lastSess  string
	sessTimer *time.Timer
	// sessWriteMu serializes the actual file writes; sealed stops a
	// late timer write from racing the quit flush.
	sessWriteMu sync.Mutex
	sealed      bool

	// Hot exit: the draft fingerprint, its idle timer and the writer's
	// one-at-a-time gate. Guarded by App.mu.
	draftSig     string
	draftTimer   *time.Timer
	draftGen     uint64
	draftDue     bool
	draftWriting bool
}

// tab returns the active workspace tab, or nil in the welcome state.
func (a *App) tab() *workspaceTab {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active < 0 || a.active >= len(a.tabs) {
		return nil
	}
	return a.tabs[a.active]
}

// tabsSnapshot copies the tab roster for a frame's iteration.
func (a *App) tabsSnapshot() []*workspaceTab {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]*workspaceTab(nil), a.tabs...)
}

// activeIndex reports the active tab's index.
func (a *App) activeIndex() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.active
}

func (a *App) invalidate() {
	// invalidate wakes the frame; before capture it is a no-op.
	a.svcMu.Lock()
	f := a.svc.invalidate
	a.svcMu.Unlock()
	if f != nil {
		f()
	}
}

func (a *App) setErr(format string, args ...any) {
	a.mu.Lock()
	a.err = fmt.Sprintf(format, args...)
	a.errVer++ // a dismissed banner returns as a new error
	a.mu.Unlock()
	a.invalidate()
}

func (a *App) errMsg() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.errAcked == a.errVer {
		return ""
	}
	return a.err
}

// toast queues a success or error toast, safe from any goroutine.
func (a *App) toast(kind, title string) {
	a.toastDesc(kind, title, "")
}

// toastDesc queues a toast with a description line.
func (a *App) toastDesc(kind, title, desc string) {
	a.toastMu.Lock()
	a.pendingToasts = append(a.pendingToasts, ui.Toast{Title: i18n.T(title), Description: i18n.T(desc), Type: kind})
	a.toastMu.Unlock()
	a.invalidate()
}

// termNotify routes OSC 9 to the toast lane.
func (a *App) termNotify(title, body string) {
	if title == "" {
		title, body = body, ""
	}
	a.toastDesc("info", title, body)
}

// toastUI queues a fully-dressed toast.
func (a *App) toastUI(t ui.Toast) {
	a.toastMu.Lock()
	a.pendingToasts = append(a.pendingToasts, t)
	a.toastMu.Unlock()
	a.invalidate()
}

// termNotify99 maps kitty OSC 99 notifications onto toasts.
func (a *App) termNotify99(act vt.OSC99NotificationAction) {
	n := act.Notification
	title := n.Title
	if title == "" {
		title = n.Body
	}
	body := ""
	if n.Title != "" {
		body = n.Body
	}
	kind := "info"
	if n.Urgency == 2 {
		kind = "error"
	}
	t := ui.Toast{Title: title, Description: body, Type: kind}
	if n.ID != "" {
		t.ID = "term-osc99-" + n.ID
	}
	if n.Timeout > 0 {
		t.Timeout = time.Duration(n.Timeout) * time.Second
	}
	if n.Report {
		reported := n.ID
		if reported == "" {
			reported = "0" // kitty replies to id-less notifications as i=0 (notifications.py:1009)
		}
		t.OnClose = func() { a.termViewReportClosed(reported) }
	}
	a.toastUI(t)
}

// termViewReportClosed hands a toast-close report to the terminal.
func (a *App) termViewReportClosed(id string) {
	for _, tv := range a.termTabs {
		tv.ReportNotificationClosed(id)
	}
}

// flushToasts hands queued toasts to the frame.
func (a *App) flushToasts(c *ui.Context) {
	a.toastMu.Lock()
	queued := a.pendingToasts
	a.pendingToasts = nil
	a.toastMu.Unlock()
	for _, t := range queued {
		c.AddToast(t)
	}
}

// dismissErr acknowledges the banner until the next error arrives.
func (a *App) dismissErr() {
	a.mu.Lock()
	a.errAcked = a.errVer
	a.mu.Unlock()
	a.invalidate()
}

func (a *App) clipboardFn() string {
	a.svcMu.Lock()
	f := a.svc.clipboard
	a.svcMu.Unlock()
	if f != nil {
		return f()
	}
	return ""
}

func (a *App) setClipboardFn(text string) {
	a.svcMu.Lock()
	f := a.svc.setClipboard
	a.svcMu.Unlock()
	if f != nil {
		f(text)
	}
}

// ---- tab helpers for the UI thread (nil-safe: the welcome state
// answers empties) ----

// restoreListScroll applies one saved list offset once, after its data
// has landed: a zero-height first frame must not clamp it away. A zero
// offset is the default, so it only consumes the pending value.
func (t *workspaceTab) restoreListScroll(pending *float32, sc *ui.ScrollState, ready bool) {
	if t == nil || !ready || *pending < 0 {
		return
	}
	y := *pending
	*pending = -1
	if y > 0 {
		sc.Y = y
	}
}

// takeEditorRestore hands one file's saved caret and scroll out once.
func (t *workspaceTab) takeEditorRestore(path string) (editorRestore, bool) {
	if t == nil || t.viewRestore == nil {
		return editorRestore{}, false
	}
	v, ok := t.viewRestore[path]
	if ok {
		delete(t.viewRestore, path)
	}
	return v, ok
}

func (t *workspaceTab) invalidate() { t.app.invalidate() }

func (t *workspaceTab) setErr(format string, args ...any) {
	t.app.setErr(format, args...)
}
