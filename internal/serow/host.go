package serow

// host.go is the process-wide owner shared by every Serow window: config
// and appearance preferences, the settings sheet, keymap, recent repos,
// program-resume store and the live window registry. Each window is an
// App that embeds this Host and owns only its own repo/tab/terminal/UI
// state, so one process can show several independent windows.

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/lsp"
	"github.com/antgroup/hugescm/internal/serow/sysmon"
)

// Host owns the state shared by all windows of one Serow process.
type Host struct {
	// mu is the shared state lock (formerly App.mu). It guards the
	// window registry and shared settings alongside each window's seams.
	mu sync.Mutex

	settingsState
	keymapState
	settingsVer     *ui.Signal[int]
	settingsPending atomic.Bool
	diagHandlerOnce sync.Once
	recentRepos     []string

	// Shared terminal appearance and spawn preferences.
	termCursor           string
	termTheme            string
	termFontPt           int
	termFontFamily       string
	termLineHeight       float64
	termLigatures        bool
	termBoldColor        *ui.Signal[string]
	termScrollback       int
	termRememberSessions bool
	termShell            string
	termCWD              string
	termSplitCWD         string
	termDefaultProfile   string
	termCursorBlink      bool

	// Live window contexts in creation order, the primary first.
	windows []*App
	primary *App
	// taskSeq/taskRuns track task terminal windows across the process.
	taskSeq  uint64
	taskRuns []*taskRun
	// settingsOwner is the window whose view currently hosts the singleton
	// settings window; closing it closes the settings window too.
	settingsOwner *App

	// Process-performance sampler: one goroutine per process; each
	// window's status bar publishes from the shared reading.
	perfOnce sync.Once
	perfMu   sync.Mutex
	perfText string
	perfLast sysmon.Stat
	perfAt   time.Time
	perfHave bool
}

// errNoHost reports a window context built without a shared Host.
var errNoHost = errNoHostError{}

type errNoHostError struct{}

func (errNoHostError) Error() string { return "serow: window has no host" }

// newHost builds an empty host.
func newHost() *Host { return &Host{} }

// newPrimaryApp builds the process's first window context and registers it.
func newPrimaryApp() *App {
	h := newHost()
	a := &App{Host: h}
	h.primary = a
	h.windows = []*App{a}
	return a
}

// newWindowApp allocates and registers another window context on h.
func (h *Host) newWindowApp() *App {
	a := &App{Host: h}
	h.mu.Lock()
	h.windows = append(h.windows, a)
	h.mu.Unlock()
	return a
}

// windowSnapshot returns the live windows in creation order.
func (h *Host) windowSnapshot() []*App {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]*App(nil), h.windows...)
}

// removeWindow unregisters a closed window; the primary pointer stays
// historical so session ownership never silently transfers.
func (h *Host) removeWindow(a *App) {
	h.mu.Lock()
	out := h.windows[:0]
	for _, w := range h.windows {
		if w != a {
			out = append(out, w)
		}
	}
	h.windows = out
	if h.settingsOwner == a {
		h.settingsOwner = nil
	}
	h.mu.Unlock()
}

// ensureDiagnosticsHandler installs one process-wide LSP publish fanout
// that wakes the matching document in every window.
func (h *Host) ensureDiagnosticsHandler() {
	h.diagHandlerOnce.Do(func() {
		lsp.SetDiagnosticsHandler(func(p lsp.PublishDiagnostics) {
			for _, w := range h.windowSnapshot() {
				w.enqueueDiagnostics(p)
			}
		})
	})
}

// liveWorkbench returns the preferred full-workbench context for a
// second-instance handoff: the primary if it is still live, else the
// first live workbench, else the first live window.
func (h *Host) liveWorkbench() *App {
	ws := h.windowSnapshot()
	for _, w := range ws {
		if w == h.primary && w.surface == surfaceFull {
			return w
		}
	}
	for _, w := range ws {
		if w.surface == surfaceFull {
			return w
		}
	}
	if len(ws) > 0 {
		return ws[0]
	}
	return nil
}

// hostWindows returns this window's visible sibling contexts.
func (a *App) hostWindows() []*App {
	if a == nil || a.Host == nil {
		return []*App{a}
	}
	return a.Host.windowSnapshot()
}

// invalidateWindows wakes every window frame after a shared preference
// change; the settings sheet follows through invalidateSettings.
func (a *App) invalidateWindows() {
	for _, w := range a.hostWindows() {
		if w != nil {
			w.invalidate()
		}
	}
}

// attachWindow wires one native window's lifecycle to its App context.
func (a *App) attachWindow(win *mygo.Window) {
	if win == nil {
		return
	}
	a.mainWin = win
	win.OnClose(func(e *mygo.CloseEvent) {
		if a.shouldBlockClose() {
			e.PreventDefault()
		}
	})
	win.OnClosed(func() {
		a.stopPersonaBeat()
		a.closeOwnedSettingsWindow()
		if !a.newWindow {
			a.flushSession()
		}
		for _, tr := range a.termTabs {
			tr.Close()
		}
		a.termTabs = nil
		a.closeRepo()
		if a.Host != nil {
			a.Host.removeTaskRun(a, nil)
			a.Host.removeWindow(a)
		}
	})
	win.OnFocus(func() {
		a.checkActiveDisk()
	})
	a.startPersonaBeat()
}

// closeOwnedSettingsWindow closes the singleton settings sheet when the
// window that opened it goes away.
func (a *App) closeOwnedSettingsWindow() {
	if a.Host == nil {
		return
	}
	if a.Host.settingsOwner == a && a.Host.settingsWin != nil {
		win := a.Host.settingsWin
		a.Host.settingsOwner = nil
		win.Close()
	}
}

// newWindowState creates and boots a secondary window context without
// creating its native window yet (the testable half of openWindow).
func (h *Host) newWindowState(plan bootPlan) (*App, error) {
	a := h.newWindowApp()
	if err := a.boot(plan); err != nil {
		for _, tv := range a.termTabs {
			tv.Close()
		}
		a.closeRepo()
		h.removeWindow(a)
		return nil, err
	}
	return a, nil
}

// presentWindow creates the native window for a booted App context; tests
// replace it to avoid opening real windows.
var presentWindow func(a *App)

func init() { presentWindow = presentNativeWindow }

func presentNativeWindow(a *App) {
	win := mygo.NewWindow(a.windowOptions())
	a.attachWindow(win)
}

// openWindow creates a secondary in-process window for plan, shares the
// host, and returns its App context.
func (a *App) openWindow(plan bootPlan) (*App, error) {
	h := a.Host
	if h == nil {
		return nil, errNoHost
	}
	b, err := h.newWindowState(plan)
	if err != nil {
		return nil, err
	}
	presentWindow(b)
	return b, nil
}
