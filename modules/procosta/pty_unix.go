//go:build darwin || linux

package procosta

import (
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// closeTimeout bounds how long close waits for killed processes to disappear.
const closeTimeout = 5 * time.Second

type terminal struct {
	master       *os.File
	proc         *os.Process
	cgroup       *cgroup // nil unless Command.Cgroup was set
	closeHup     time.Duration
	masterClosed bool

	done    chan struct{} // closed once status and waitErr are set
	status  ExitStatus
	waitErr error

	closeOnce sync.Once
	closeErr  error
	reapOnce  sync.Once
}

func start(c Command, o options) (*terminal, error) {
	if err := unix.Access(c.Path, unix.X_OK); err != nil {
		return nil, &StartError{Stage: StageExecutable, Path: c.Path, Err: err}
	}
	cg, err := openCgroup(c.Cgroup)
	if err != nil {
		return nil, &StartError{Stage: StageConfig, Path: c.Cgroup, Err: err}
	}
	t, err := startIn(c, cg)
	if err != nil {
		cg.close()
		return nil, err
	}
	t.closeHup = o.closeHup
	return t, nil
}

func startIn(c Command, cg *cgroup) (*terminal, error) {
	fd, name, err := openMaster()
	if err != nil {
		return nil, &StartError{Stage: StageTerminal, Err: err}
	}
	// non-blocking mode makes os.File use the poller, so Close and deadlines can interrupt I/O
	if err := unix.SetNonblock(fd, true); err != nil {
		_ = unix.Close(fd)
		return nil, &StartError{Stage: StageTerminal, Err: err}
	}
	master := os.NewFile(uintptr(fd), "/dev/ptmx")
	fail := func(stage StartStage, path string, err error) (*terminal, error) {
		_ = master.Close()
		return nil, &StartError{Stage: stage, Path: path, Err: err}
	}
	if err := master.SetDeadline(time.Time{}); err != nil {
		return fail(StageTerminal, "", fmt.Errorf("terminal is not pollable: %w", err))
	}

	sfd, err := openRetry(name, unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC)
	if err != nil {
		return fail(StageTerminal, name, err)
	}
	slave := os.NewFile(uintptr(sfd), name)
	defer slave.Close() // nolint:errcheck // best-effort cleanup
	if err := setWinsize(sfd, c.Size); err != nil {
		return fail(StageTerminal, name, err)
	}

	attr := &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	cg.apply(attr)
	proc, err := os.StartProcess(c.Path, c.Args, &os.ProcAttr{
		Dir:   c.Dir,
		Env:   dedupEnv(c.Env, false),
		Files: []*os.File{slave, slave, slave},
		Sys:   attr,
	})
	if err != nil {
		return fail(StageProcess, c.Path, cause(err))
	}

	t := &terminal{master: master, proc: proc, cgroup: cg, done: make(chan struct{})}
	go t.watch()
	return t, nil
}

// openRetry opens a file, retrying errors that only mean to try again.
func openRetry(name string, flags int) (int, error) {
	for retries := 0; ; {
		fd, err := unix.Open(name, flags, 0)
		if err == unix.EINTR {
			continue
		}
		if retries < 1000 && retryOpen(err) {
			retries++
			runtime.Gosched()
			continue
		}
		return fd, err
	}
}

// watch records how the program ended but leaves it a zombie so its pid (= session id) isn't reused before close uses it.
func (t *terminal) watch() {
	defer close(t.done)
	code, status, err := waitNoReap(t.proc.Pid)
	if err != nil {
		t.waitErr = fmt.Errorf("pty: wait: %w", err)
		return
	}
	const cldExited = 1
	if code == cldExited {
		t.status = ExitStatus{Code: int(status) & 0xff}
	} else {
		t.status = ExitStatus{Code: -1, Signal: syscall.Signal(status)}
	}
}

func (t *terminal) pid() int { return t.proc.Pid }

// handoffFD returns the master descriptor without changing its close-on-exec flag.
func (t *terminal) handoffFD() (int, error) {
	rc, err := t.master.SyscallConn()
	if err != nil {
		return -1, err
	}
	var fd int
	if err := rc.Control(func(f uintptr) { fd = int(f) }); err != nil {
		return -1, err
	}
	return fd, nil
}

// setCloseOnExec toggles FD_CLOEXEC on the master descriptor.
func (t *terminal) setCloseOnExec(on bool) error {
	rc, err := t.master.SyscallConn()
	if err != nil {
		return err
	}
	var ferr error
	if err := rc.Control(func(f uintptr) {
		flags, e := unix.FcntlInt(f, unix.F_GETFD, 0)
		if e != nil {
			ferr = e
			return
		}
		if on {
			flags |= unix.FD_CLOEXEC
		} else {
			flags &^= unix.FD_CLOEXEC
		}
		_, ferr = unix.FcntlInt(f, unix.F_SETFD, flags)
	}); err != nil {
		return err
	}
	return ferr
}

// adoptTerminal wraps an inherited master descriptor and existing child pid.
func adoptTerminal(fd, pid int) (*Terminal, error) {
	if fd < 0 || pid <= 0 {
		return nil, errors.New("pty: adopt needs a master fd and pid")
	}
	if _, err := unix.FcntlInt(uintptr(fd), unix.F_SETFD, unix.FD_CLOEXEC); err != nil {
		return nil, err
	}
	if err := unix.SetNonblock(fd, true); err != nil {
		return nil, err
	}
	master := os.NewFile(uintptr(fd), "/dev/ptmx")
	if master == nil {
		return nil, errors.New("pty: adopt invalid fd")
	}
	if err := master.SetDeadline(time.Time{}); err != nil {
		_ = master.Close()
		return nil, fmt.Errorf("terminal is not pollable: %w", err)
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		_ = master.Close()
		return nil, err
	}
	t := &terminal{master: master, proc: proc, done: make(chan struct{})}
	go t.watch()
	return &Terminal{impl: t}, nil
}

func (t *terminal) read(p []byte) (int, error) {
	n, err := t.master.Read(p)
	return n, readError(err)
}

func (t *terminal) write(p []byte) (int, error) { return t.master.Write(p) }

func (t *terminal) setReadDeadline(d time.Time) error  { return t.master.SetReadDeadline(d) }
func (t *terminal) setWriteDeadline(d time.Time) error { return t.master.SetWriteDeadline(d) }

func (t *terminal) readAvailable(p []byte) (n int, err error) {
	rc, err := t.master.SyscallConn()
	if err != nil {
		return 0, err
	}
	ctrlErr := rc.Control(func(fd uintptr) {
		if len(p) == 0 {
			return
		}
		for {
			n, err = unix.Read(int(fd), p)
			if !errors.Is(err, unix.EINTR) {
				break
			}
		}
		switch {
		case errors.Is(err, unix.EAGAIN):
			n, err = 0, nil
		case err != nil:
			n = 0
			err = readError(&os.PathError{Op: "read", Path: t.master.Name(), Err: err})
		case n == 0:
			err = io.EOF
		}
	})
	if ctrlErr != nil {
		return 0, os.ErrClosed // the only way Control fails
	}
	return n, err
}

// readError maps terminal-over to io.EOF (EIO on last-slave close, os.ErrClosed when Close won the race).
func readError(err error) error {
	if errors.Is(err, unix.EIO) || errors.Is(err, os.ErrClosed) {
		return io.EOF
	}
	return err
}

func (t *terminal) resize(s Size) error {
	return t.control(func(fd int) error { return setWinsize(fd, s) })
}

// Size returns the current terminal size, including pixels.
func (t *terminal) size() (Size, error) {
	var s Size
	err := t.control(func(fd int) error {
		ws, ferr := unix.IoctlGetWinsize(fd, unix.TIOCGWINSZ)
		if ferr != nil {
			return ferr
		}
		s = Size{Cols: ws.Col, Rows: ws.Row, XPixel: ws.Xpixel, YPixel: ws.Ypixel}
		return nil
	})
	return s, err
}

func (t *terminal) processEvents() <-chan ProcEvent { return nil }

// pgid reads the foreground process group of the terminal from the kernel.
func (t *terminal) pgid() (int, error) {
	var g int
	err := t.control(func(fd int) error {
		v, ferr := unix.IoctlGetInt(fd, unix.TIOCGPGRP)
		if ferr != nil {
			return ferr
		}
		g = v
		return nil
	})
	return g, err
}

// control runs f with the master, which stays open for the duration.
func (t *terminal) control(f func(fd int) error) error {
	rc, err := t.master.SyscallConn()
	if err != nil {
		return err
	}
	var ferr error
	if rc.Control(func(fd uintptr) { ferr = f(int(fd)) }) != nil {
		return os.ErrClosed // the only way Control fails
	}
	return ferr
}

func setWinsize(fd int, s Size) error {
	return unix.IoctlSetWinsize(fd, unix.TIOCSWINSZ, &unix.Winsize{
		Row: s.Rows, Col: s.Cols, Xpixel: s.XPixel, Ypixel: s.YPixel,
	})
}

func (t *terminal) close() error {
	t.closeOnce.Do(func() { t.closeErr = t.doClose() })
	return t.closeErr
}

func (t *terminal) doClose() error {
	hupErr := t.hup()
	// kill before completing the hangup path so programs get no chance to react; closing frees macOS exit-held processes
	sid := t.proc.Pid
	remaining, killErr := t.killAll(sid)
	closeErr := t.masterClose()

	deadline := time.Now().Add(closeTimeout)
	for pause := time.Millisecond; ; pause = min(pause*2, 50*time.Millisecond) {
		if remaining == 0 && killErr == nil && t.exited() {
			break
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(pause)
		remaining, killErr = t.killAll(sid)
	}
	if !t.exited() {
		// wait for watch to record the status before reaping the zombie
		go func() {
			<-t.done
			t.reap()
		}()
		t.cgroup.close()
		return errors.Join(hupErr, ErrProcessesRemain, killErr, closeErr)
	}
	t.reap()
	t.cgroup.close()
	if remaining > 0 || killErr != nil {
		return errors.Join(hupErr, ErrProcessesRemain, killErr, closeErr)
	}
	return errors.Join(hupErr, closeErr)
}

// reap collects the leader's zombie exactly once; waitNoReap parked the state with WNOWAIT so tree kills saw fresh state.
func (t *terminal) reap() {
	t.reapOnce.Do(func() { _, _ = t.proc.Wait() })
}

// hup closes the master for the graceful-exit window; leftovers are killed by the caller and the output tail is discarded.
func (t *terminal) hup() error {
	if t.closeHup <= 0 || t.exited() {
		return nil
	}
	hupErr := t.master.Close()
	t.masterClosed = true
	deadline := time.Now().Add(t.closeHup)
	for !t.exited() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	return hupErr
}

// masterClose closes the master fd exactly once.
func (t *terminal) masterClose() error {
	if t.masterClosed {
		return nil
	}
	t.masterClosed = true
	return t.master.Close()
}

func (t *terminal) exited() bool {
	select {
	case <-t.done:
		return true
	default:
		return false
	}
}

// killAll kills session members plus everything still descending from the leader (setsid escapees); callers repeat until none remain.
func (t *terminal) killAll(sid int) (int, error) {
	n, err := killSession(sid)
	m, derr := killDescendants(sid)
	k, cerr := t.cgroup.kill()
	return n + m + k, errors.Join(err, derr, cerr)
}
