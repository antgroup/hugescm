package crane

// filesactions.go — the Files tree's shell-side verbs: show a path in the
// OS file manager, and put the terminal at a directory.

import (
	"path/filepath"
	"strings"
)

// openInTerminal opens the bottom panel and moves its shell to path's
// directory.
func (a *App) openInTerminal(p string, dir bool) {
	target := p
	if !dir {
		target = parentDir(p)
	}
	abs := filepath.Join(a.repoRoot(), target)
	a.termOpen, a.termCollapsed, a.termZoom = true, false, false
	tv := a.ensureTermView()
	// The shell is already running (NewTermView opens its PTY), so the
	// command queues as ordinary input even before the prompt draws.
	tv.SendText("cd " + shellQuote(abs) + "\n")
	a.invalidate()
}

// shellQuote quotes one word for a POSIX shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
