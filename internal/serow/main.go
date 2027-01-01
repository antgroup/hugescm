package serow

// main.go starts the desktop app.

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/config"
	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/lsp"
)

// app is the primary window context; secondary windows get their own App
// sharing the same Host.
var app = newPrimaryApp()

// viewKind names the views the rail switches between.
type viewKind int

const (
	viewChanges viewKind = iota
	viewHistory
	viewStashes
	viewGraph
	// append new views last so old session ordinals keep their meaning
	viewFiles
	// append, never insert: old session numbers must not drift
	viewDiagnostics
)

var viewNames = [...]string{"Changes", "History", "Stashes", "Graph", "Files", "Diagnostics"}

// Main parses the command line, prepares the requested form and runs its
// window loop.
func Main() {
	// name the app first: PathUserData uses it
	mygo.App.SetName("serow")
	// Keep the app's runtime state under ~/.config/zeta/serow beside the
	// config, even on macOS where mygo defaults to Application Support.
	if dir, dirErr := userDataDir(); dirErr == nil {
		mygo.App.SetPath(mygo.PathUserData, dir)
		logs := filepath.Join(dir, "logs")
		mygo.App.SetPath(mygo.PathLogs, logs)
		// SetPath bypasses mygo's path creation, so make the runtime and
		// crash-log directories here: the crash hook and session files
		// need them before any settings page is opened.
		if mkErr := os.MkdirAll(logs, 0o755); mkErr != nil {
			log.Printf("logs dir: %v", mkErr)
		}
	}
	// Move the old macOS Application Support files and the previous
	// UserConfigDir/serow state into the new namespace, dropping the
	// stale copies.
	migrateLegacyPaths()

	cli, err := parseCLI(os.Args[1:])
	if err != nil {
		fail(exitUsage, err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		fail(exitUsage, err)
	}
	plan, err := resolveBoot(cli, cwd)
	if err != nil {
		fail(exitUsage, err)
	}

	// The diagnostics JSON form never needs a display or a window. It is the
	// CLI fallback when the caller cannot own a GUI.
	if plan.form == surfaceDiagnostics && cli.JSON {
		if err := writeDiagnosticsJSON(plan.path, os.Stdout); err != nil {
			fail(exitUsage, err)
		}
		return
	}
	// A form window needs a graphical session; the diagnostics JSON face is the
	// only headless path and returned above.
	if plan.form != surfaceFull && !displayAvailable() {
		if plan.form == surfaceDiagnostics {
			fail(exitNoDisplay, errors.New("no graphical display; run with --diagnostics --json to print the report"))
		}
		fail(exitNoDisplay, errors.New("no graphical display"))
	}

	// One Serow process per user: later launches hand their command line
	// over so another in-process window opens on the shared Host.
	if !mygo.App.RequestSingleInstanceLock() {
		return // the running instance took the command line
	}
	mygo.App.OnSecondInstance(func(args []string, wd string) { app.secondInstance(args, wd) })
	// macOS: a folder dropped on the Dock icon or opened from Finder, and
	// the Dock click that re-activates the app with no window left.
	mygo.App.OnOpenFile(func(path string) {
		mygo.App.WhenReady(func() { app.openExternalPath(path) })
	})
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if hasVisibleWindows {
			return
		}
		mygo.App.WhenReady(func() { app.activateWindow() })
	})
	// Closing the last window quits the process on every platform: no
	// OnWindowAllClosed listener keeps the app alive without a window.
	// As the first window this process owns the session, even when launched
	// with --new-window (there is nothing to sit beside yet).
	plan.newWindow = false

	// A GUI launch inherits the launcher's minimal environment; adopt the
	// login shell's PATH and exported variables (VS Code does the same).
	applyShellEnv()

	// Preferences come from the TOML config; a broken file only logs.
	if err := app.loadConfig(); err != nil {
		log.Printf("config: %v", err)
	}
	if err := app.boot(plan); err != nil {
		fail(exitUsage, err)
	}

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(app.windowOptions())
		app.attachWindow(win)
	})
	// The quit hook is synchronous, so the session file lands first.
	// Single-face launches skip the session write inside the hook.
	mygo.App.OnQuit(func() {
		for _, w := range app.hostWindows() {
			w.stopPersonaBeat()
			w.flushSession()
		}
		app.resumeFlush()
		lsp.Close()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// windowOptions dresses the main window for the launch's form.
func (a *App) windowOptions() mygo.WindowOptions {
	title := "Serow (Experimental) — " + a.repoRoot()
	width, height := 1100, 720
	stateKey := "main"
	switch a.surface {
	case surfaceDiagnostics:
		title = i18n.T("Repository Diagnostics") + " — " + a.repoRoot() + " — Serow"
		width, height = 1040, 760
		stateKey = "serow-diagnostics"
		if a.newWindow {
			stateKey += "-" + repoTag(a.repoRoot())
		}
	case surfaceEditor:
		name := filepath.Base(a.surfaceDir)
		if a.surfaceDir == "" || name == "." || name == string(filepath.Separator) {
			name = "Untitled"
		}
		title = name + " — Serow"
		width, height = 1000, 760
		stateKey = "serow-editor"
		if a.newWindow {
			stateKey += "-" + repoTag(a.surfaceDir)
		}
	case surfaceTerminal:
		if a.taskSpec != nil {
			title = "Task: " + a.taskSpec.Label + " — Serow"
			width, height = 960, 640
			stateKey = "serow-task-" + repoTag(a.taskSpec.Label+"\x00"+a.taskSpec.Dir)
			break
		}
		title = "Serow Terminal — " + surfaceBase(a.surfaceDir)
		width, height = 960, 640
		a.mu.Lock()
		cfg := a.cfg
		a.mu.Unlock()
		cols, rows := cfg.WindowGrid()
		scale := config.ClampZoom(cfg.Appearance.Zoom)
		if cfg.Window.Cols > 0 || cfg.Window.Rows > 0 {
			// The configured startup grid sizes the window with the
			// terminal's nominal cell (8x18 at 11pt, scaled).
			width = cols*8*scale/100 + 24
			height = rows*18*scale/100 + 56
		}
		stateKey = "serow-terminal"
		if a.newWindow {
			stateKey += "-" + repoTag(a.surfaceDir)
		}
	}
	if a.surface == surfaceFull && a.newWindow {
		stateKey = "main-" + repoTag(a.repoRoot())
	}
	opts := mygo.WindowOptions{
		Title:    title,
		Width:    width,
		Height:   height,
		Content:  ui.View(a.view),
		StateKey: stateKey, // mygo restores/saves position, size, maximized
	}
	// The terminal form's collection strip has a 40px floor, taller than
	// the desktop's own title bar: size the native window controls to it
	// so their glyphs center on the strip's line instead of riding above
	// it. The workbench and settings bands follow the reported bar height
	// and need no fixed height.
	terminalForm := a.surface == surfaceTerminal
	if terminalForm {
		opts.TitleBarHeight = int(chrome.TabBandMinH)
	}
	if runtime.GOOS == "darwin" {
		opts.TitleBarStyle = mygo.TitleBarHiddenInset
		lightY := float32(12)
		if terminalForm {
			// Center the 12px traffic lights in the 40px terminal band.
			lightY = (chrome.TabBandMinH - 12) / 2
		}
		opts.TrafficLightPosition = &mygo.Point{X: 10, Y: int(lightY)}
	} else {
		opts.TitleBarStyle = mygo.TitleBarHidden
	}
	if runtime.GOOS == "linux" {
		// Linux rounds no undecorated window: a transparent one with
		// a corner radius cuts its own content, matching the plate.
		opts.Transparent = true
		opts.CornerRadius = windowCornerDIP()
	}
	a.mu.Lock()
	glass := a.glassOn
	a.mu.Unlock()
	if glass {
		opts.Transparent = true
		opts.Vibrancy = mygo.VibrancyGlass
	}
	return opts
}

// surfaceBase names a form's directory in the window title.
func surfaceBase(dir string) string {
	if dir == "" {
		return "Terminal"
	}
	return filepath.Base(dir)
}

// fail reports a launch error in the CLI's one-line voice and exits.
func fail(code int, err error) {
	fmt.Fprintf(os.Stderr, "serow: %v\n", err)
	os.Exit(code)
}
