package crane

// main.go starts the desktop app.

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// app is the single App instance.
var app = &App{}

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
	viewDoctor
)

var viewNames = [...]string{"Changes", "History", "Stashes", "Graph", "Files", "Doctor"}

// Main parses the command line, prepares the requested form and runs its
// window loop.
func Main() {
	// name the app first: PathUserData uses it
	mygo.App.SetName("crane")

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

	// The doctor's JSON form never needs a display or a window. It is the
	// CLI fallback when the caller cannot own a GUI.
	if plan.form == surfaceDoctor && cli.JSON {
		if err := writeDoctorJSON(plan.path, os.Stdout); err != nil {
			fail(exitUsage, err)
		}
		return
	}
	// A form window needs a graphical session; the doctor's JSON face is the
	// only headless path and returned above.
	if plan.form != surfaceFull && !displayAvailable() {
		if plan.form == surfaceDoctor {
			fail(exitNoDisplay, fmt.Errorf("no graphical display; run with --doctor --json to print the report"))
		}
		fail(exitNoDisplay, fmt.Errorf("no graphical display"))
	}

	// Fire-and-forget: antcode gets its prompt back as soon as the window
	// reports its first frame. --wait opts into the blocking process.
	if plan.form == surfaceDoctor && !cli.Wait && !detachedChild() {
		if err := launchDetached(os.Args[1:]); err != nil {
			fail(exitUsage, err)
		}
		if !cli.Quiet {
			fmt.Fprintf(os.Stderr, "Opened Crane Doctor for %s\n", plan.path)
		}
		return
	}

	// One workbench (or doctor) window per user: a later launch hands its
	// command line over. The editor form is exempt: "crane <file>" behaves
	// like an editor command and opens its own window beside the workbench.
	if plan.form == surfaceFull || plan.form == surfaceDoctor {
		if !mygo.App.RequestSingleInstanceLock() {
			readyReport("ok") // the running instance took the command line
			return
		}
		mygo.App.OnSecondInstance(func(args []string, wd string) { app.secondInstance(args, wd) })
	}

	// Preferences come from the TOML config; a broken file only logs.
	if err := app.loadConfig(); err != nil {
		log.Printf("config: %v", err)
	}
	if err := app.boot(plan); err != nil {
		readyReport("error: " + err.Error())
		fail(exitUsage, err)
	}

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(app.windowOptions())
		app.mainWin = win // the settings window parents to it
		// Dirty editor buffers hold the close behind the unsaved dialog.
		win.OnClose(func(e *mygo.CloseEvent) {
			if app.shouldBlockClose() {
				e.PreventDefault()
			}
		})
		win.OnClosed(func() {
			for _, tr := range app.termTabs {
				tr.Close()
			}
			app.closeRepo()
		})
		// A file changed by another process while the window was away:
		// reload a clean buffer, ask before a dirty one is overwritten.
		win.OnFocus(func() { app.checkActiveDisk() })
		// The foreground persona beat runs behind the live window.
		app.startPersonaBeat()
		// The launch's caller waits for this line, not for a paint.
		readyReport("ok")
	})
	// The quit hook is synchronous, so the session file lands first.
	// Single-face launches skip the session write inside the hook.
	mygo.App.OnQuit(func() {
		app.stopPersonaBeat()
		app.flushSession()
	})
	if err := mygo.App.Run(); err != nil {
		// A window that never reached WhenReady still owes its detached
		// parent an answer.
		readyReport("error: " + err.Error())
		log.Fatal(err)
	}
}

// windowOptions dresses the main window for the launch's form.
func (a *App) windowOptions() mygo.WindowOptions {
	title := "Crane (Experimental) — " + a.repoRoot()
	width, height := 1100, 720
	stateKey := "main"
	switch a.surface {
	case surfaceDoctor:
		title = "Crane Doctor — " + a.repoRoot()
		width, height = 1040, 760
		stateKey = "crane-doctor"
	case surfaceEditor:
		name := filepath.Base(a.surfaceDir)
		if a.surfaceDir == "" || name == "." || name == string(filepath.Separator) {
			name = "Untitled"
		}
		title = name + " — Crane"
		width, height = 1000, 760
		stateKey = "crane-editor"
	case surfaceTerminal:
		title = "Crane Terminal — " + surfaceBase(a.surfaceDir)
		width, height = 960, 640
		stateKey = "crane-terminal"
	}
	opts := mygo.WindowOptions{
		Title:    title,
		Width:    width,
		Height:   height,
		Content:  ui.View(a.view),
		StateKey: stateKey, // mygo restores/saves position, size, maximized
	}
	if runtime.GOOS == "darwin" {
		opts.TitleBarStyle = mygo.TitleBarHiddenInset
		opts.TrafficLightPosition = &mygo.Point{X: 10, Y: 12}
	} else {
		opts.TitleBarStyle = mygo.TitleBarHidden
	}
	if runtime.GOOS == "linux" {
		// Linux rounds no undecorated window: a transparent one with
		// a corner radius cuts its own content, matching the plate.
		opts.Transparent = true
		opts.CornerRadius = windowCornerDIP()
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
	fmt.Fprintf(os.Stderr, "crane: %v\n", err)
	os.Exit(code)
}
