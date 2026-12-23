package serow

// state.go holds the shared state: data types, App and per-tab snapshots.
// Loaders, actions and the domain lanes live in sibling files.

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/term"
	"github.com/antgroup/hugescm/internal/serow/views"
	"github.com/antgroup/hugescm/modules/vt"
)

// fileTabKind is a file tab's content kind.
type fileTabKind uint8

const (
	fileCode fileTabKind = iota
	fileDiff
	// filePreview is the markdown source's rendered sibling tab.
	filePreview
	// fileCompare is a reference comparison tab: the changed-file list
	// and its read-only diff face.
	fileCompare
)

// fileTab is one open file tab with its own editor state.
type fileTab struct {
	kind     fileTabKind
	path     string // code: file path; diff: prefixed path
	external bool   // path is absolute and outside the repository (stdlib, module cache)
	// simple is an editable file outside any repository: no LSP, diff or blame, but save, dirty tracking and the close dialog still work.
	simple bool
	// untitled names a buffer that has no file yet (--editor with no argument); path stays empty until a Save As adopts one.
	untitled  string
	simpleDoc *files.Doc    // the simple face's disk read
	simpleErr string        // why the simple read failed
	extDoc    *files.Doc    // the read-only external face's parsed doc
	extErr    string        // why the external read failed
	ed        *editor.State // the code tab's own mygo editor
	edKey     string        // the files.Key this ed was built for
	savedVer  uint64        // the buffer version last written; atomic
	base      string        // the disk stamp the buffer was loaded/saved from; guarded by workspaceTab.mu
	saving    bool          // a write is in flight; guarded by workspaceTab.mu
	focusEd   bool          // one-shot: focus this editor on the next render
	// conflictBlocks are the marker blocks the merge editor last parsed
	// from the result. UI thread only.
	conflictBlocks []git.ConflictBlock
	// mergeView is the merge editor's state while the file is conflicted.
	mergeView *mergeViewState
	diffSeat  views.DiffSeat // the diff tab's own viewer and its landed pair
	diffMode  diffMode       // auto follows the staged side; the chip pins one
	// followGen is the status landing last consulted for the pinned side: a mode pinned after a landing is the user's scope as is.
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
	// previewSc keeps the rendered preview's scroll across page rebuilds;
	// the seat's own state, born with the tab.
	previewSc *ui.ScrollState
	lastUse   uint64 // when the seat was last activated
}

// mainPane renders the main area: the file tab row over the active
// face, or the per-view fallback.
func (a *App) mainPane() {
	if t := a.tab(); t != nil {
		if vcsFaceView(t.viewSel) {
			a.vcsPane()
			return
		}
		if len(t.openFiles) > 0 {
			// The tab band is the card's first row; the slot hands it to one face.
			a.tabRowSlot = func(tk theme, sz metrics) {
				a.mainFileTabRow(t, tk, sz)
			}
			a.mainTabContent(t)
			a.tabRowSlot = nil
			return
		}
	}
	a.diffPane()
}

// vcsFaceView reports whether the view uses the full-width VCS face.
func vcsFaceView(v viewKind) bool {
	return v == viewHistory || v == viewGraph || v == viewStashes
}

// mainTabContent dispatches the active file tab's content.
func (a *App) mainTabContent(t *workspaceTab) {
	c := ui.Current()
	if ft := t.activeFileTab(); ft != nil {
		tk := tokens(bodyDark(c))
		sz := sizes()
		switch ft.kind {
		case fileCode:
			// The file-history lane owns the face while a binding is up; the tab
			// row stays.
			if path, sel, patchOpen := t.fileHistState(); path != "" {
				switch {
				case sel != "" && patchOpen:
					a.fileHistPatchPane(t, tk, sz)
				case sel != "":
					a.fileHistCardPane(t, tk, sz)
				default:
					a.fileHistListPane(t, tk, sz)
				}
				return
			}
			a.codeTabBody(t, ft, tk, sz)
			return
		case fileDiff:
			a.diffTabBody(t, ft, tk, sz)
			return
		case filePreview:
			a.previewTabBody(t, ft, tk, sz)
			return
		case fileCompare:
			a.compareTabBody(t, ft, tk, sz)
			return
		}
	}
	a.diffPane()
}

// activeFileTab returns the tab holding the surface, or nil.
// noteEditorPointer remembers where the pointer last was inside one of
// this tab's editors (element-box DIPs, as the editor reports them).
func (t *workspaceTab) noteEditorPointer(st *editor.State, x, y float32) {
	if t == nil || st == nil {
		return
	}
	t.ptrState, t.ptrX, t.ptrY, t.ptrAt = st, x, y, time.Now()
}

// noteEditorInput tracks presses and keys for the context-menu definition
// repair: a secondary press records its position and marks the next
// definition request as pointer-targeted; any other press or key clears
// the mark.
func (t *workspaceTab) noteEditorInput(st *editor.State, ev ui.InputEvent) {
	if t == nil {
		return
	}
	switch ev.Kind {
	case ui.InputPointerDown:
		if st != nil {
			t.noteEditorPointer(st, ev.X, ev.Y)
		}
		t.ptrRight = ev.Button == 1 || ev.Button == 0 && runtime.GOOS == "darwin" && ev.Mods&ui.Ctrl != 0
	case ui.InputKeyDown, ui.InputText:
		t.ptrRight = false
	}
}

func (t *workspaceTab) activeFileTab() *fileTab {
	if t == nil || t.activeFile < 0 || t.activeFile >= len(t.openFiles) {
		return nil
	}
	return &t.openFiles[t.activeFile]
}

// uiServices holds frame services captured at first view build.
type uiServices struct {
	invalidate   func()
	post         func(func())
	clipboard    func() string
	setClipboard func(string)
	openURL      func(string)
}

// scrollLedger keeps each list's scroll and the session's pending
// restore offsets: a negative pending offset is consumed; zero applies
// as top.
type scrollLedger struct {
	changesSc, historySc, graphSc, stashSc                           ui.ScrollState
	commitCardSc, stashCardSc, fileHistListSc, fileHistCardSc        ui.ScrollState
	cmpSc                                                            ui.ScrollState
	readerMdSc                                                       ui.ScrollState
	scrollsReady                                                     bool
	restoreChangesY, restoreHistoryY, restoreGraphY, restoreStashesY float32
	// The UI-thread keys naming what the detail faces' scroll belongs
	// to, so a moved pick opens at the head instead of the old offset.
	commitCardFor, stashCardFor, fileHistListFor, fileHistCardFor, readerMdFor, cmpScFor string
	viewRestore                                                                          map[string]editorRestore
}

// workspaceTab is one open repository and all state its views bind.
type workspaceTab struct {
	app     *App
	root    string
	backend git.RepoBackend
	// the views' scalars (UI thread only)
	viewSel  viewKind
	sidebarW float32 // the list column's split size, in DIPs
	// sideW is the sidebar split's size signal: it is the live width
	// while the frame runs, and sidebarW mirrors it for the session.
	sideW *ui.Signal[float32]

	// ptrState/ptrX/ptrY/ptrAt remember where the pointer last was inside
	// an editor of this tab, and ptrRight whether the latest press there
	// was the secondary button. A secondary press opens the context menu
	// before mygo moves the caret, so Go to Definition from that menu runs
	// at a stale caret; the request uses the pointer's position instead.
	ptrState *editor.State
	ptrX     float32
	ptrY     float32
	ptrAt    time.Time
	ptrRight bool

	// editorBox is the active editor element's window box, as the last
	// frame laid it out; signature help anchors its caret float with it.
	editorBox ui.Rect

	// The per-domain seams: each owns one surface's cross-goroutine data.
	// The tab's mu (below) stays shared because the views read several
	// domains in one frame.
	filesState
	changesState
	repoState
	composerState
	diagnosticsTabState
	fileHistoryState
	compareState
	laneState
	blameState

	// Session restore: each list's scroll (DIPs) and the active reader's
	// caret. A negative pending offset is consumed; zero applies as top.
	scrollLedger

	// The file tab set and the active index; -1 means no file tab.
	openFiles  []fileTab
	activeFile int
	fileUse    uint64 // the tab set's use stamp: activateFileTab bumps it (ccRecents' order)
	// untitledSeq names untitled buffers so their idents stay stable.
	untitledSeq int
	nav         navHistory

	// closed flips when the tab leaves the set; loaders bow out.
	closed atomic.Bool

	// ctx is the tab's lifetime context, canceled when the tab leaves
	// the set: in-flight backend calls stop instead of running against
	// a closed repository. Each call derives its own deadline.
	ctx    context.Context
	cancel context.CancelFunc
	// openDone closes when the opening reads have all returned; test
	// helpers wait on it instead of guessing with fixed sleeps.
	openDone chan struct{}

	// mu guards every cross-goroutine record on the tab: the repository
	// loaders' landed data, the Files caches, the diagnostics cache and the
	// walk ledgers. The seams group ownership; the lock stays shared.
	mu sync.Mutex
}

// setSidebarWidth sizes the list column from outside the split: session
// restore and tests move the field and the split's signal together.
func (t *workspaceTab) setSidebarWidth(w float32) {
	t.sidebarW = w
	if t.sideW != nil {
		t.sideW.Set(w)
	}
}

// sidebarSplit returns the sidebar split's size signal, seeded from
// sidebarW when the tab has not built one and clamped to the sheet's
// range. The signal is the live width once the split drags it; sidebarW
// mirrors it for the session and the views that read the field.
func (t *workspaceTab) sidebarSplit(lo, hi, def float32) *ui.Signal[float32] {
	if t.sideW == nil {
		w := t.sidebarW
		if w == 0 {
			w = def
		}
		t.sideW = ui.NewSignal(w)
	}
	w := max(lo, min(hi, t.sideW.Peek()))
	if w != t.sideW.Peek() {
		t.sideW.Set(w)
	}
	t.sidebarW = w
	return t.sideW
}

// App holds what is shared across tabs plus the tab set itself.
// terminalState groups the terminal panel's shells and appearance knobs.
type terminalState struct {
	termTabs  []*term.View
	termView  *term.View // the focused pane's shell
	termRoot  *termPane  // the split tree; leaves hold the shells
	termFocus *termPane  // the leaf that owns the keyboard
	// termFloats is the active terminal tab's floating cards, bottom to
	// top. Each card owns an independent pane group.
	termFloats []*termFloat
	// termPaneZoom is the active tab's zoomed docked pane; nil when the
	// tiled split shows every pane.
	termPaneZoom *termPane
	// Last layout facts of the terminal form, read when a float is made.
	termWinW, termWinH, termBandH float32
	// The workbench's terminals are scoped to the repository: switching
	// repositories parks the live tree here and installs the new root's,
	// if it has one. Parked shells keep running.
	termRepos       map[string]*termRepoState
	termPaneSeq     uint64
	termFloatSeq    uint64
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
	termTabSc     *ui.ScrollState
	termTabReveal int
	// The session strip's inline rename: the tab being named (1-based,
	// 0 when none), the text the edit started with, the field's binding
	// and the one-shot focus-and-select request for the mounting frame.
	termTabEdit      int
	termTabEditOrig  string
	termTabEditText  *ui.Signal[string]
	termTabEditFocus bool
	clip             clipboardAskState // the pty delegate's ask, shown outside the page
	termMouseRep     bool              // a shell reported mouse mode at the last build

	termOpen      bool // the bottom terminal panel is shown
	termCollapsed bool // the terminal panel shows its thin bar
	termZoom      bool // the terminal fills the window
	// The terminal form's launch overrides: --shell beats the profile's
	// shell, the launch directory (or --cwd) beats every cwd policy, and
	// --profile pins this window's profile without changing the shared
	// default profile.
	termShellOverride   string
	termCWDOverride     string
	termProfileOverride string
	focusComposer       bool // one-shot: hand the keyboard to the draft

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

	listW            float32             // the welcome state's list column
	sidebarCollapsed bool                // the list column is folded away
	midH             *ui.Signal[float32] // the middle band's split size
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

// termTabState is one terminal-form session: its own pane tree, focus and
// shell. The active tab's copy lives in termRoot/termFocus/termView.
type termTabState struct {
	label  string // the seat's default name ("Terminal N")
	name   string // the user's custom tab name; empty keeps the automatic one
	root   *termPane
	focus  *termPane
	view   *term.View
	floats []*termFloat
	zoom   *termPane
}

// termRepoState is one repository's workbench terminal tree, parked while
// another repository is active.
type termRepoState struct {
	root   *termPane
	focus  *termPane
	floats []*termFloat
}

// App holds what is shared across tabs plus the tab set itself.
type App struct {
	*Host
	// dark is this window's current light/dark appearance (the view's own
	// bodyDark); shared preferences live on Host.
	dark bool

	terminalState
	workspaceState
	taskState
	overlayState
	unsavedState
	fileOpsState
	commands commandState

	diag diagnosticsState
	lsp  lspState

	// The signature-help panel and its deferred trigger (UI thread only).
	signature        signatureView
	signaturePending *signaturePending
	signatureOpen    *ui.Signal[bool]              // mounted by the window; set with the view
	signatureHelp    *ui.Signal[signatureBodyData] // the answer the panel paints

	// The code-action menu at the caret (UI thread only).
	codeActions codeActionsState

	// The symbol rename in flight (UI thread only).
	symbolRename renameState

	svcMu sync.Mutex
	svc   uiServices

	err      string
	errAcked int
	errVer   int

	// The async open request: the worker probes and parks the answer,
	// the frame lands it (openLandingTick). Guarded by mu.
	openBusy    bool
	openLanding *openLanding

	// discardReload parks the clean-buffer refresh after a line discard;
	// the frame lands it (discardReloadTick). Guarded by mu.
	discardReload *discardReloadLanding

	lastWinScale float32                    // the window scale the root paint last saw
	winHidden    bool                       // the last frame saw nothing of the window on screen
	tabRowSlot   func(tk theme, sz metrics) // the frame-local tab row hand-off
	// pointerDown waits a page rebuild for the release: a remount takes
	// the element hearing it (a sticky selection, a menu losing its click).
	pointerDown bool

	perfOut *ui.Signal[string] // the status readout, signal-bound

	toastMu       sync.Mutex
	pendingToasts []ui.Toast

	mainWin *mygo.Window
	ver     *ui.Signal[int] // bumpVersion asks the frame to rebuild
	// rebuildDirty coalesces invalidations: a frame bumps the version once
	// however many writes asked, so the parity-keyed rebuild always flips.
	rebuildDirty atomic.Bool

	// The launch's single form. surfaceFull is the zero value. A non-full
	// surface skips session restore, the rail, status bar and session
	// writes; surfaceDir is the terminal's base (P2).
	surface    surfaceForm
	surfaceDir string
	// newWindow marks a secondary in-process window (opened from another
	// window or handed off with --new-window): it never restores or writes
	// the primary window's session state.
	newWindow bool

	// pendingView is the view a repository open lands on, used when a
	// later launch hands "serow --diagnostics <repo>" to a running instance.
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
func (a *App) flushToasts() {
	c := ui.Current()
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

// faceScroll returns sc, sending it to the head when key names a
// different pick than the one the scroll last belonged to.
func faceScroll(sc *ui.ScrollState, seen *string, key string) *ui.ScrollState {
	if *seen != key {
		if *seen != "" {
			sc.ScrollTo(0, 0)
		}
		*seen = key
	}
	return sc
}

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
		sc.ScrollTo(ui.Untrack(sc.X), y)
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
