// Package procosta starts programs on a pseudo-terminal (engine) and wraps one in front-end policy (Session/Manager).
package procosta

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type Size struct {
	Cols, Rows uint16

	// XPixel and YPixel are pixel dimensions, 0 = unknown; Windows ignores them.
	XPixel, YPixel uint16
}

// DefaultSize is the size used when Command.Size is the zero Size.
var DefaultSize = Size{Cols: 80, Rows: 24}

// maxDim is the largest row/column count ConPTY can represent, applied on every platform.
const maxDim = 32767

func (s Size) validate() error {
	if s.Cols == 0 || s.Rows == 0 || s.Cols > maxDim || s.Rows > maxDim {
		return fmt.Errorf("pty: invalid size %dx%d", s.Cols, s.Rows)
	}
	return nil
}

// Command describes a program to start in a new terminal.
type Command struct {
	// Path is the program; relative paths resolve against cwd (not Dir), and PATH is not searched.
	Path string

	// Args includes args[0]; empty means Path alone.
	Args []string

	// Dir is the working directory; empty means the current directory.
	Dir string

	// Env is key=value; nil means the current process env; last value wins; Windows adds SystemRoot if missing.
	Env []string

	// Size is the initial size; zero means DefaultSize.
	Size Size

	// Cgroup is a cgroup v2 dir; Close kills everything in it, so it must be terminal-private (Linux 5.14+; error elsewhere).
	Cgroup string

	// CommandLine, if non-empty, replaces the Args-built command line on Windows (for cmd.exe-style parsers); ignored elsewhere.
	CommandLine string
}

// StartStage is the step at which starting a program failed.
type StartStage string

const (
	StageConfig     StartStage = "command"
	StageExecutable StartStage = "executable"
	StageDirectory  StartStage = "directory"
	StageTerminal   StartStage = "terminal"
	StageProcess    StartStage = "process"
)

// StartError is the error returned by Start; errors.Is matches fs.ErrNotExist, fs.ErrPermission, or errors.ErrUnsupported.
type StartError struct {
	Stage StartStage
	Path  string // the path involved, if any
	Err   error
}

func (e *StartError) Error() string {
	if e.Path != "" {
		return fmt.Sprintf("pty: start: %s %q: %v", e.Stage, e.Path, e.Err)
	}
	return fmt.Sprintf("pty: start: %s: %v", e.Stage, e.Err)
}

func (e *StartError) Unwrap() error { return e.Err }

// ErrProcessesRemain is returned by Close on Unix when some processes could not be confirmed dead in time.
var ErrProcessesRemain = errors.New("pty: processes remain")

// ProcEventKind is what a process event announces.
type ProcEventKind uint8

const (
	ProcSpawned ProcEventKind = iota + 1
	ProcExited
)

func (k ProcEventKind) String() string {
	switch k {
	case ProcSpawned:
		return "spawned"
	case ProcExited:
		return "exited"
	}
	return "unknown"
}

type ProcEvent struct {
	Pid  int
	Kind ProcEventKind
}

// ExitStatus is how a program ended.
type ExitStatus struct {
	// Code is the exit code, or -1 if the program was ended by a signal.
	Code int

	// Signal is the signal that ended the program, or 0; always 0 on Windows.
	Signal syscall.Signal
}

func (s ExitStatus) String() string {
	if s.Signal != 0 {
		return "signal: " + s.Signal.String()
	}
	return fmt.Sprintf("exit status %d", s.Code)
}

// Terminal is a program running in a pseudo-terminal; all methods may be called concurrently unless noted otherwise.
type Terminal struct {
	impl *terminal
}

var _ io.ReadWriteCloser = (*Terminal)(nil)

// Start starts a program in a new terminal; the caller must call Close even after the program exits.
func Start(cmd Command, opts ...Option) (*Terminal, error) {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	p, err := cmd.prepare()
	if err != nil {
		return nil, err
	}
	t, err := start(p, o)
	if err != nil {
		return nil, err
	}
	return &Terminal{impl: t}, nil
}

// Option customizes a terminal beyond Command.
type Option func(*options)

type options struct {
	closeHup time.Duration
}

// WithCloseHup makes Close try a graceful exit first (SIGHUP on Unix, console disconnect on Windows), killing leftovers a window later.
func WithCloseHup(d time.Duration) Option {
	return func(o *options) { o.closeHup = d }
}

func (c Command) prepare() (Command, error) {
	if c.Path == "" {
		return c, &StartError{Stage: StageConfig, Err: errors.New("empty path")}
	}
	for _, group := range [][]string{{c.Path, c.Dir, c.CommandLine, c.Cgroup}, c.Args, c.Env} {
		for _, s := range group {
			if strings.IndexByte(s, 0) >= 0 {
				return c, &StartError{Stage: StageConfig, Err: errors.New("string contains NUL")}
			}
		}
	}
	if c.Size == (Size{}) {
		c.Size = DefaultSize
	}
	if err := c.Size.validate(); err != nil {
		return c, &StartError{Stage: StageConfig, Err: err}
	}
	if len(c.Args) == 0 {
		c.Args = []string{c.Path}
	}
	path, err := filepath.Abs(c.Path)
	if err != nil {
		return c, &StartError{Stage: StageExecutable, Path: c.Path, Err: err}
	}
	c.Path = path
	if c.Env == nil {
		c.Env = os.Environ()
	}
	if c.Dir != "" {
		fi, err := os.Stat(c.Dir)
		if err == nil && !fi.IsDir() {
			err = syscall.ENOTDIR
		}
		if err != nil {
			return c, &StartError{Stage: StageDirectory, Path: c.Dir, Err: cause(err)}
		}
	}
	fi, err := os.Stat(c.Path)
	if err != nil {
		return c, &StartError{Stage: StageExecutable, Path: c.Path, Err: cause(err)}
	}
	if fi.IsDir() {
		return c, &StartError{Stage: StageExecutable, Path: c.Path, Err: fs.ErrPermission}
	}
	return c, nil
}

// cause strips the operation and path that StartError already carries.
func cause(err error) error {
	if pe, ok := errors.AsType[*fs.PathError](err); ok {
		return pe.Err
	}
	return err
}

// Read reads output; it returns io.EOF at hangup, os.ErrDeadlineExceeded after a deadline, and os.ErrClosed after Close.
func (t *Terminal) Read(p []byte) (int, error) { return t.impl.read(p) }

// ReadAvailable reads without waiting (0, nil when none) and ignores the read deadline; do not call it concurrently with Read.
func (t *Terminal) ReadAvailable(p []byte) (int, error) { return t.impl.readAvailable(p) }

// Write writes input, blocking while the program does not read; a failed Write may have written part of its input.
func (t *Terminal) Write(p []byte) (int, error) { return t.impl.write(p) }

// SetReadDeadline sets when Read fails, including a Read in progress; zero means no deadline.
func (t *Terminal) SetReadDeadline(d time.Time) error {
	return deadlineErr(t.impl.setReadDeadline(d))
}

// SetWriteDeadline sets when Write fails, including a Write in progress; zero means no deadline.
func (t *Terminal) SetWriteDeadline(d time.Time) error {
	return deadlineErr(t.impl.setWriteDeadline(d))
}

// deadlineErr maps internal/poll's "use of closed file" to os.ErrClosed so errors.Is matches after Close.
func deadlineErr(err error) error {
	if err != nil && !errors.Is(err, os.ErrClosed) && err.Error() == "use of closed file" {
		return os.ErrClosed
	}
	return err
}

// Resize changes the size and notifies the program.
func (t *Terminal) Resize(s Size) error {
	if err := s.validate(); err != nil {
		return err
	}
	return t.impl.resize(s)
}

// Size returns the current terminal size, including pixels when known; errors.ErrUnsupported on Windows.
func (t *Terminal) Size() (Size, error) { return t.impl.size() }

// Pgid returns the foreground process group id; it may be stale after exit and reports errors.ErrUnsupported on Windows.
func (t *Terminal) Pgid() (int, error) { return t.impl.pgid() }

// ProcessEvents returns a wake-signal channel of process life-cycle events that may coalesce or drop; nil on platforms with no strong mechanism.
func (t *Terminal) ProcessEvents() <-chan ProcEvent { return t.impl.processEvents() }

func (t *Terminal) Pid() int { return t.impl.pid() }

func (t *Terminal) Done() <-chan struct{} { return t.impl.done }

// Wait waits for the program to exit, reaps it (no zombie remains), and returns how it ended; keep reading output meanwhile.
func (t *Terminal) Wait() (ExitStatus, error) {
	<-t.impl.done
	t.impl.reap()
	return t.impl.status, t.impl.waitErr
}

// Close ends the terminal: on Unix it kills the process tree, on Windows it terminates the shell and conhost (detached descendants survive).
func (t *Terminal) Close() error { return t.impl.close() }
