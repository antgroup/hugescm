package serow

// launch.go holds the launch-time environment checks shared by the CLI
// forms: the exit codes promised to callers and the display probe. Every
// form owns its window in this process and blocks until it closes.

import (
	"hash/fnv"
	"os"
	"runtime"
	"strconv"

	"github.com/antgroup/hugescm/internal/serow/i18n"
)

// Exit codes promised to CLI callers.
const (
	exitOK        = 0
	exitUsage     = 2 // bad arguments or repository
	exitNoDisplay = 3 // no graphical session and JSON was not requested
)

// displayAvailable reports whether a window can open here. Linux SSH and
// CI sessions have neither DISPLAY nor WAYLAND_DISPLAY; the caller can
// still fall back to the diagnostics JSON form.
func displayAvailable() bool {
	if envCompat("SEROW_NO_GRAPHICS", "CRANE_NO_GRAPHICS") != "" {
		return false
	}
	switch runtime.GOOS {
	case "linux", "freebsd", "openbsd", "netbsd":
		return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
	}
	return true
}

// openDiagnosticsWindow opens the repository diagnostics form in its own
// in-process window.
func (a *App) openDiagnosticsWindow() {
	root := a.repoRoot()
	if root == "" {
		return
	}
	if _, err := a.openWindow(bootPlan{form: surfaceDiagnostics, path: root, newWindow: true}); err != nil {
		a.toastDesc("error", i18n.T("Could not open diagnostics window"), err.Error())
	}
}

// openFileInNewWindow opens abs in a standalone in-process editor window.
func (a *App) openFileInNewWindow(abs string) {
	if abs == "" {
		return
	}
	if _, err := a.openWindow(bootPlan{form: surfaceEditor, path: abs, newWindow: true}); err != nil {
		a.toastDesc("error", i18n.T("Could not open editor window"), err.Error())
	}
}

// openVCSWindow opens another workbench window for the active repo in the
// same process.
func (a *App) openVCSWindow() {
	root := a.repoRoot()
	if root == "" {
		return
	}
	if _, err := a.openWindow(bootPlan{form: surfaceFull, path: root, explicit: true, newWindow: true}); err != nil {
		a.toastDesc("error", i18n.T("Could not open window"), err.Error())
	}
}

// repoTag is a short stable key for a repository's secondary window state.
func repoTag(root string) string {
	if root == "" {
		return "new"
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(root))
	return strconv.FormatUint(uint64(h.Sum32()), 16)
}
