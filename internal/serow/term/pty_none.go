//go:build js

package term

// pty_none.go — no PTY on platforms without one yet; the terminal view
// reports that instead of spawning a shell.

import (
	"errors"
	"os/exec"
)

// PTY is the no-op pty stub for platforms without one.
type PTY struct{}

func (p *PTY) Write(b []byte) {}
func (p *PTY) Read(buf []byte) (int, error) {
	return 0, errors.New("terminal: no pty on this platform")
}
func (p *PTY) Resize(cols, rows uint16) {}

// SetPipeless is a no-op: the backend switch is Windows-only.
func (p *PTY) SetPipeless(bool) {}

// winsize reads nothing back where no shell runs.
func (p *PTY) Winsize() (cols, rows uint16) { return 0, 0 }
func (p *PTY) Close()                       {}
func (p *PTY) WaitExit() int                { return -1 }

func (p *PTY) Start(cmd *exec.Cmd) error {
	return errors.New("terminal: no pty on this platform")
}
