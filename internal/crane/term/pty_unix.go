//go:build !windows && !js

package term

// pty_unix.go — PTY plumbing on the platforms creack/pty supports.

import (
	"os"
	"os/exec"
	"sync"
	"syscall"

	"github.com/creack/pty"
)

// PTY is the transport between the Surface and the shell. Its
// file rides a mutex: Close may race an in-flight read/write (a loader
// reset while the shell is still streaming).
type PTY struct {
	mu   sync.Mutex
	file *os.File
	cmd  *exec.Cmd
}

func (p *PTY) Write(b []byte) {
	p.mu.Lock()
	f := p.file
	p.mu.Unlock()
	if f == nil {
		return
	}
	_, _ = f.Write(b)
}

func (p *PTY) Read(buf []byte) (int, error) {
	p.mu.Lock()
	f := p.file
	p.mu.Unlock()
	if f == nil {
		return 0, os.ErrClosed
	}
	return f.Read(buf)
}

func (p *PTY) Resize(cols, rows uint16) {
	p.mu.Lock()
	f := p.file
	p.mu.Unlock()
	if f == nil {
		return
	}
	_ = pty.Setsize(f, &pty.Winsize{Rows: rows, Cols: cols})
}

// winsize reads the kernel's idea of the shell's grid (TIOCGWINSZ), the
// truth the resize tests assert against.
func (p *PTY) Winsize() (cols, rows uint16) {
	p.mu.Lock()
	f := p.file
	p.mu.Unlock()
	if f == nil {
		return 0, 0
	}
	ws, err := pty.GetsizeFull(f)
	if err != nil || ws == nil {
		return 0, 0
	}
	return ws.Cols, ws.Rows
}

// close shuts the shell down in order — kill first, then close the
// master (so output can drain until the reader loop exits), and reap
// the child in the background so no zombie stays. It returns at once:
// callers sit on the UI thread.
func (p *PTY) Close() {
	p.mu.Lock()
	if p.file != nil {
		_ = p.file.Close()
		p.file = nil
	}
	cmd := p.cmd
	p.cmd = nil
	p.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	if cmd != nil {
		go func() { _ = cmd.Wait() }()
	}
}

// start runs cmd under a controlling pseudoterminal, keeping the master
// end in the handle. The spawn seeds a conventional 80x24 winsize: the
// kernel's pty allocates 0x0, and the shell's rc files can run BEFORE
// the panel's first layout resizes it — anything reading the size early
// (prompts, omz's updater, width math) would see "0 0" and behave as a
// headless shell (probe: `stty size` answered "0 0" through the plain
// spawn). Every resize after the first paint overwrites the seed.
func (p *PTY) Start(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	file, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 24, Cols: 80})
	if err != nil {
		return err
	}
	p.file, p.cmd = file, cmd
	return nil
}
