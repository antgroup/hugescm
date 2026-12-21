//go:build windows

package term

// proc_tree_windows.go reads the Windows process tree for foreground
// identity: ConPTY has no TIOCGPGRP, so the newest child of the shell
// (preferring a coding agent) stands in for the foreground program.

import (
	"path/filepath"
	"strings"

	"github.com/antgroup/hugescm/modules/strengthen"
)

// procEntry is one process in a system snapshot.
type procEntry struct {
	pid, parent uint32
	start       int64
	name        string
}

// procLaunchers are interpreters and shells that run another program below them.
var procLaunchers = map[string]bool{
	"cmd": true, "powershell": true, "pwsh": true, "bash": true, "wsl": true,
	"node": true, "bun": true, "deno": true, "python": true, "python3": true,
	"ruby": true, "perl": true, "php": true,
}

// procBaseName returns the executable basename without a trailing .exe.
func procBaseName(name string) string {
	if name == "" {
		return ""
	}
	name = filepath.Base(strings.ReplaceAll(name, `\`, "/"))
	if ext := filepath.Ext(name); strings.EqualFold(ext, ".exe") {
		name = strings.TrimSuffix(name, ext)
	}
	return name
}

// procNameKey lowercases a process name for set lookups.
func procNameKey(name string) string { return strings.ToLower(procBaseName(name)) }

// isConhost reports whether name is the console host, which never counts as foreground.
func isConhost(name string) bool { return procNameKey(name) == "conhost" }

// shouldDescend reports whether the tree walk may continue below a process.
func shouldDescend(name string) bool { return procLaunchers[procNameKey(name)] }

// needArgs reports whether reading a command line can change the process identity.
func needArgs(name string) bool { return name == "" || shouldDescend(name) }

// indexProcs maps pid→entry and parent→newest child once per snapshot.
func indexProcs(procs []procEntry) (map[uint32]procEntry, map[uint32]uint32) {
	byPID := make(map[uint32]procEntry, len(procs))
	for _, e := range procs {
		byPID[e.pid] = e
	}
	newest := make(map[uint32]uint32, len(procs))
	for _, e := range procs {
		if e.pid == e.parent || isConhost(e.name) {
			continue
		}
		parentStart := byPID[e.parent].start // zero when the parent is gone
		if e.start == 0 || e.start < parentStart {
			continue
		}
		if best, ok := newest[e.parent]; !ok || e.start > byPID[best].start {
			newest[e.parent] = e.pid
		}
	}
	return byPID, newest
}

// foregroundPID returns the direct child, or the first agent within four levels.
func foregroundPID(byPID map[uint32]procEntry, newest map[uint32]uint32, shellPID uint32, argsFor func(uint32) []string) uint32 {
	child := newest[shellPID]
	if child == 0 {
		return 0
	}
	for pid, depth := child, 0; pid != 0 && depth < 4; pid, depth = newest[pid], depth+1 {
		e := byPID[pid]
		var args []string
		if needArgs(e.name) && argsFor != nil {
			args = argsFor(pid)
		}
		if strengthen.DetectAgent(e.name, args) != "" {
			return pid
		}
		if !shouldDescend(e.name) {
			break
		}
	}
	return child
}
