//go:build windows

package term

// pty_windows.go — the shell transport on Windows: conosta hosts the
// console and hands serow the same byte-stream contract the Unix
// procosta engine does.
//
// The default backend is the sidecar conhost (upstream's stable path).
// SEROW_CONOSTA_PIPELESS=1 selects conosta's in-process engine instead;
// sidecar reports real exit codes, pipeless reports 0.

import (
	"os"
	"os/exec"
	"strings"
	"sync"

	"github.com/antgroup/hugescm/modules/conosta"
)

// PTY is the transport between the Surface and the shell.
type PTY struct {
	mu       sync.Mutex
	sess     conosta.Session
	events   chan struct{} // process-tree hints; nil = the persona beat polls
	pipeless bool          // config-selected backend; the env can also force it
}

// SetPipeless selects conosta's in-process engine over the sidecar; call
// it before Start.
func (p *PTY) SetPipeless(on bool) {
	p.mu.Lock()
	p.pipeless = on
	p.mu.Unlock()
}

// current snapshots the live session under the mutex.
func (p *PTY) current() conosta.Session {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sess
}

func (p *PTY) Write(b []byte) {
	s := p.current()
	if s == nil {
		return
	}
	_, _ = s.Write(b)
}

func (p *PTY) Read(buf []byte) (int, error) {
	s := p.current()
	if s == nil {
		return 0, os.ErrClosed
	}
	return s.Read(buf)
}

func (p *PTY) Resize(cols, rows uint16) {
	s := p.current()
	if s == nil {
		return
	}
	_ = s.Resize(cols, rows)
}

// WaitExit blocks until the shell exits and returns its reaped exit
// code; pipeless conosta leaves it at 0, and a gone session reports -1.
func (p *PTY) WaitExit() int {
	s := p.current()
	if s == nil {
		return -1
	}
	<-s.Done()
	return s.ExitCode()
}

// Close ends the session off the UI thread: conhost rundown and the
// pipeless teardown each wait out a bounded window.
func (p *PTY) Close() {
	p.mu.Lock()
	s := p.sess
	p.sess = nil
	p.mu.Unlock()
	if s == nil {
		return
	}
	go func() { _ = s.Close() }()
}

// ProcessEvents returns hints that the shell's process tree changed;
// nil = poll only.
func (p *PTY) ProcessEvents() <-chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.events
}

// Start spawns cmd under a ConPTY. conosta's Args is the argv tail
// (argv0 is Command), unlike procosta's full argv.
func (p *PTY) Start(cmd *exec.Cmd) error {
	shell := cmd.Path
	if shell == "" {
		shell = os.Getenv("COMSPEC")
	}
	if shell == "" {
		shell = `C:\Windows\System32\cmd.exe`
	}
	var args []string
	if len(cmd.Args) > 1 {
		args = cmd.Args[1:]
	}
	p.mu.Lock()
	pipeless := p.pipeless
	p.mu.Unlock()
	sess, err := conosta.Open(&conosta.Options{
		Command:  shell,
		Dir:      cmd.Dir,
		Env:      cmd.Env,
		Args:     args,
		Cols:     80,
		Rows:     24,
		Pipeless: pipeless || pipelessFromEnv(),
	})
	if err != nil {
		return err
	}
	p.mu.Lock()
	p.sess = sess
	p.mu.Unlock()
	p.watchProcessEvents(sess)
	return nil
}

// watchProcessEvents adapts conosta's process-tree hint into the
// poll-accelerator channel and invalidates the shared foreground
// snapshot on every nudge.
func (p *PTY) watchProcessEvents(sess conosta.Session) {
	pe, ok := sess.(interface{ ProcessEvents() <-chan struct{} })
	if !ok {
		return
	}
	src := pe.ProcessEvents()
	if src == nil {
		return
	}
	events := make(chan struct{}, 1)
	p.mu.Lock()
	p.events = events
	p.mu.Unlock()
	go func() {
		for {
			select {
			case _, ok := <-src:
				if !ok {
					return
				}
				invalidateProcessSnapshot()
				select {
				case events <- struct{}{}:
				default:
				}
			case <-sess.Done():
				return
			}
		}
	}()
}

// pipelessFromEnv is the quick A/B override for the backend switch:
// SEROW_CONOSTA_PIPELESS=1 wins over the [terminal] pipeless key.
func pipelessFromEnv() bool {
	raw, ok := os.LookupEnv("SEROW_CONOSTA_PIPELESS")
	if !ok {
		raw = os.Getenv("CRANE_CONOSTA_PIPELESS")
	}
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// Winsize reads the ConPTY grid back; the resize tests only run where
// the unix pty does, so a zero pair answers everywhere else.
func (p *PTY) Winsize() (cols, rows uint16) { return 0, 0 }
