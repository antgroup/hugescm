//go:build unix

package procosta

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/antgroup/hugescm/modules/shellint"
)

// setWinsize sets the PTY window size.
func (s *Session) setWinsize(cols, rows, cellW, cellH uint16) error {
	t, ok := s.ptmx.(*Terminal)
	if !ok {
		return errors.New("pty is not a procosta terminal")
	}
	return t.Resize(Size{
		Cols:   cols,
		Rows:   rows,
		XPixel: cols * cellW,
		YPixel: rows * cellH,
	})
}

// startSession spawns the shell in a new PTY, returning the terminal, a receive-only done channel, the resolved shell, pid, and exit-code accessor.
// Adopt wraps an inherited PTY master and live child pid as a Manager session.
func (m *Manager) Adopt(token string, fd, pid int, cols, rows uint16, title string) (*Session, error) {
	if token == "" {
		token = NewToken()
	}
	if fd < 0 || pid <= 0 {
		return nil, errors.New("pty: adopt needs a master fd and pid")
	}
	term, err := adoptTerminal(fd, pid)
	if err != nil {
		return nil, err
	}
	done := make(chan struct{})
	var exitCode atomic.Int32
	exitCode.Store(-1)
	go func() {
		defer close(done)
		st, _ := term.Wait()
		code := int32(st.Code)
		if st.Signal != 0 {
			code = int32(128 + int(st.Signal))
		}
		exitCode.Store(code)
	}()
	session := &Session{
		id:       token,
		cols:     cols,
		rows:     rows,
		title:    title,
		ptmx:     term,
		done:     done,
		pid:      pid,
		reapExit: func() int { return int(exitCode.Load()) },
	}
	session.startProcWatch()
	m.mu.Lock()
	m.sessions[token] = session
	m.mu.Unlock()
	return session, nil
}

// HandoffFD returns the PTY master descriptor for an exec handoff.
func (s *Session) HandoffFD() (int, error) {
	t, ok := s.ptmx.(*Terminal)
	if !ok {
		return -1, errors.ErrUnsupported
	}
	return t.impl.handoffFD()
}

// SetHandoffCloseOnExec toggles FD_CLOEXEC on the PTY master descriptor.
func (s *Session) SetHandoffCloseOnExec(on bool) error {
	t, ok := s.ptmx.(*Terminal)
	if !ok {
		return errors.ErrUnsupported
	}
	return t.impl.setCloseOnExec(on)
}

func (m *Manager) startSession(_ context.Context, shell, cwd string, args []string, env []string, cols, rows uint16, so startOptions) (startResult, error) {
	if shell == "" {
		shell = findShell()
	}
	// pwsh carries the same vendor-banner FailFast here; POSIX shells pass through untouched
	args = NoVendorBannerArgs(shell, args)
	wd, err := resolveCWD(cwd)
	if err != nil {
		return startResult{}, err
	}
	// procosta resolves only "/"-bearing paths itself; a bare "bash" resolves like exec
	if !strings.ContainsRune(shell, '/') {
		if found, lerr := exec.LookPath(shell); lerr == nil {
			shell = found
		}
	}
	slog.Info("starting pty", "shell", shell, "args", args, "cwd", wd, "cols", cols, "rows", rows)

	// supplied args run verbatim; otherwise POSIX shells get -l -i and every other shell runs bare
	argv := args
	if len(argv) == 0 {
		argv = shellArgs(shell)
	}
	fullEnv := mergeEnv(env) // inherited + basco defaults + profile env, deduped
	if so.shellDir != "" {
		if injectedArgs, injectedEnv, ok := shellint.Inject(shell, argv, fullEnv, so.shellDir); ok {
			argv, fullEnv = injectedArgs, injectedEnv
		}
	}

	// no cell-px yet (measured post-spawn); procosta Args is the full argv, so argv0 rides along
	term, err := Start(Command{
		Path: shell,
		Args: append([]string{shell}, argv...),
		Dir:  wd,
		Env:  fullEnv,
		Size: Size{Cols: cols, Rows: rows},
	})
	if err != nil {
		return startResult{}, err
	}
	pid := term.Pid()
	spawnAt := time.Now()
	slog.Info("pty started", "pid", pid)

	// the reaped code is stored before done closes (0 clean, 128+n for a signal) so Done receivers read ExitCode immediately
	done := make(chan struct{})
	var exitCode atomic.Int32
	exitCode.Store(-1)
	go func() {
		defer close(done)
		st, _ := term.Wait()
		code := int32(st.Code)
		if st.Signal != 0 {
			code = int32(128 + int(st.Signal))
		}
		exitCode.Store(code)
		slog.Info("pty process exited", "pid", pid, "code", code, "elapsed", time.Since(spawnAt).Round(time.Millisecond))
	}()
	reap := func() int { return int(exitCode.Load()) }
	return startResult{pty: term, done: done, shell: shell, pid: pid, reapExit: reap}, nil
}

// TrustsWin32Input reports that a Unix pty cannot request Win32 key records.
func (s *Session) TrustsWin32Input() bool { return false }

// findShell returns $SHELL, or /bin/bash.
func findShell() string {
	if sh, ok := os.LookupEnv("SHELL"); ok && sh != "" {
		return sh
	}
	return "/bin/bash"
}

// shellArgs gives POSIX-ish shells login + interactive (-l -i); other shells, including nushell, run bare because they reject those flags.
func shellArgs(shell string) []string {
	switch filepath.Base(shell) {
	case "bash", "zsh", "sh", "dash", "fish", "ksh", "ksh93", "csh", "tcsh":
		return []string{"-l", "-i"}
	default:
		return nil
	}
}
