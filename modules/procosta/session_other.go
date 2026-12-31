//go:build !windows && !unix

package procosta

// session_other.go keeps non-PTY GOOSes compiling: a Session can never start here, and startSession says so.

import (
	"context"
	"errors"
	"os"
)

// cleanupPathEnv is the identity here: no shell spawns, so there is no PATH to clean.
func cleanupPathEnv(p string) string { return p }

// findShell returns $SHELL or sh; no process can spawn on this platform.
func findShell() string {
	if sh, ok := os.LookupEnv("SHELL"); ok && sh != "" {
		return sh
	}
	return "sh"
}

// setWinsize is a no-op: no PTY master exists to size.
func (s *Session) setWinsize(cols, rows, cellW, cellH uint16) error { return nil }

// startSession refuses: no OS process, no PTY.
func (m *Manager) startSession(_ context.Context, shell, cwd string, args []string, env []string, cols, rows uint16, _ startOptions) (startResult, error) {
	return startResult{}, errors.New("pty: unsupported on this platform")
}

// TrustsWin32Input reports that this platform has no Windows console host.
func (s *Session) TrustsWin32Input() bool { return false }
