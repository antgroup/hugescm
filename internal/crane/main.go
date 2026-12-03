package crane

// main.go starts the desktop app.

import (
	"log"
	"os"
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

// Main starts the desktop app and runs its window loop.
func Main() {
	// name the app first: PathUserData uses it
	mygo.App.SetName("crane")

	// the repository is the first argument or the working directory
	dir, _ := os.Getwd()
	explicit := len(os.Args) > 1
	if explicit {
		dir = os.Args[1]
	}
	if err := app.openRepo(dir); err != nil {
		log.Fatalf("%v", err)
	}
	// preferences come from the TOML config; a broken file only logs
	if err := app.loadConfig(); err != nil {
		log.Printf("config: %v", err)
	}
	// an explicit CLI repo keeps its own face; otherwise the session's wins
	app.loadSessionFor(explicit)

	mygo.App.WhenReady(func() {
		// the view draws its own top bar; the title bar hides
		opts := mygo.WindowOptions{
			Title:    "Crane (Experimental) — " + app.repoRoot(),
			Width:    1100,
			Height:   720,
			Content:  ui.View(app.view),
			StateKey: "main", // mygo restores/saves position, size, maximized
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
		win := mygo.NewWindow(opts)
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
	})
	// the quit hook is synchronous, so the session file lands first
	mygo.App.OnQuit(func() { app.flushSession() })
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
