//go:build !windows && !js

package term

// pty_unix.go — PTY plumbing on top of procosta's Unix engine.
//
// procosta (modules/procosta) owns the session: setsid/ctty setup, the
// 80x24 seed winsize, pollable master reads, kernelside resize, a real
// exit status, and a process-tree teardown that also catches setsid
// escapees. This file is the thin serow-side handle: snapshot the
// terminal under a mutex so Close can race in-flight I/O, and keep the
// teardown off the UI thread.

import (
	"os"
	"os/exec"
	"sync"

	"github.com/antgroup/hugescm/modules/procosta"
)

// PTY is the transport between the Surface and the shell.
type PTY struct {
	mu   sync.Mutex
	term *procosta.Terminal
}

// current snapshots the live terminal under the mutex.
func (p *PTY) current() *procosta.Terminal {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.term
}

func (p *PTY) Write(b []byte) {
	t := p.current()
	if t == nil {
		return
	}
	_, _ = t.Write(b)
}

func (p *PTY) Read(buf []byte) (int, error) {
	t := p.current()
	if t == nil {
		return 0, os.ErrClosed
	}
	return t.Read(buf)
}

func (p *PTY) Resize(cols, rows uint16) {
	t := p.current()
	if t == nil {
		return
	}
	_ = t.Resize(procosta.Size{Cols: cols, Rows: rows})
}

// SetPipeless is a no-op: the backend switch is Windows-only.
func (p *PTY) SetPipeless(bool) {}

// Winsize reads the kernel's idea of the shell's grid (TIOCGWINSZ), the
// truth the resize tests assert against.
func (p *PTY) Winsize() (cols, rows uint16) {
	t := p.current()
	if t == nil {
		return 0, 0
	}
	sz, err := t.Size()
	if err != nil {
		return 0, 0
	}
	return sz.Cols, sz.Rows
}

// WaitExit blocks until the child is reaped and returns its exit code,
// or -1 when the terminal is already gone or the wait failed.
func (p *PTY) WaitExit() int {
	t := p.current()
	if t == nil {
		return -1
	}
	st, err := t.Wait()
	if err != nil {
		return -1
	}
	return st.Code
}

// Close ends the shell's session — procosta kills the whole process tree
// and bounds the wait for it to disappear (up to five seconds). It runs
// in the background: callers sit on the UI thread.
func (p *PTY) Close() {
	p.mu.Lock()
	t := p.term
	p.term = nil
	p.mu.Unlock()
	if t == nil {
		return
	}
	go func() { _ = t.Close() }()
}

// Start runs cmd under a controlling pseudoterminal. The spawn seeds a
// conventional 80x24 winsize: the kernel's pty allocates 0x0, and the
// shell's rc files can run BEFORE the panel's first layout resizes it —
// anything reading the size early (prompts, omz's updater, width math)
// would see "0 0" and behave as a headless shell (probe: `stty size`
// answered "0 0" through a bare spawn). Every resize after the first
// paint overwrites the seed.
func (p *PTY) Start(cmd *exec.Cmd) error {
	argv := cmd.Args
	if len(argv) == 0 {
		argv = []string{cmd.Path}
	}
	t, err := procosta.Start(procosta.Command{
		Path: cmd.Path,
		Args: argv,
		Dir:  cmd.Dir,
		Env:  cmd.Env,
		Size: procosta.Size{Cols: 80, Rows: 24},
	})
	if err != nil {
		return err
	}
	p.mu.Lock()
	p.term = t
	p.mu.Unlock()
	return nil
}
