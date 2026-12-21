//go:build windows

package procosta

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/antgroup/hugescm/modules/conosta"
	"github.com/antgroup/hugescm/modules/vt/console"
)

// resizer is the window-resize capability a Windows PTY backend exposes, defined in the consumer.
type resizer interface {
	Resize(cols, rows uint16) error
}

// startSession selects a ConPTY backend and spawns the shell in it.
func (m *Manager) startSession(_ context.Context, shell, cwd string, args []string, env []string, cols, rows uint16, so startOptions) (startResult, error) {
	// snapshot the backend flags under the lock only, never across conosta.Open
	m.mu.Lock()
	pipeless, verbose := m.usePipeless, m.verbose
	m.mu.Unlock()

	// only the in-process backend can write a shared model; sidecar emits bytes to the caller
	var model console.Model
	if pipeless {
		model = so.model
	}

	if shell == "" {
		shell = findShell()
	}
	cmd, err := exec.LookPath(shell)
	if err != nil {
		return startResult{}, err
	}
	// every spawn lane gets the logo-free banner (pwsh 7.6's banner FailFast's below 137 cols); user switches win
	args = NoVendorBannerArgs(cmd, args)
	wd, err := resolveCWD(cwd)
	if err != nil {
		return startResult{}, err
	}
	slog.Info("starting conosta", "command", cmd, "args", args, "cwd", wd, "cols", cols, "rows", rows)
	envBlock := mergeEnv(env) // inherited + basco defaults + global + profile, deduped

	cfg := &conosta.Options{Command: cmd, Dir: wd, Env: envBlock, Args: args, Cols: cols, Rows: rows, Pipeless: pipeless, Verbose: verbose, Model: model}
	pc, err := conosta.Open(cfg)
	if err != nil {
		return startResult{}, err
	}
	pid := pc.PID()
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-pc.Done()
	}()
	// conosta.Session.ExitCode is meaningful after done closes, same contract as the Unix reap closure
	reap := func() int { return pc.ExitCode() }
	slog.Info("conosta started", "pipeless", pipeless, "trace", verbose, "pid", pid)
	return startResult{pty: pc, done: done, shell: shell, pid: pid, reapExit: reap, modelOwned: model != nil}, nil
}

// setWinsize forwards a resize through the backend's Resize capability; Windows ignores pixel dims.
func (s *Session) setWinsize(cols, rows, cellW, cellH uint16) error {
	// conPTY has no pixel-dimension API; cellW/cellH exist for cross-platform parity
	_ = cellW
	_ = cellH
	r, ok := s.ptmx.(resizer)
	if !ok {
		return errors.New("pty backend does not support resize")
	}
	if err := r.Resize(cols, rows); err != nil {
		return fmt.Errorf("resize pty: %w", err)
	}
	return nil
}

// findShell picks PowerShell 7+ (pwsh), then Windows PowerShell 5.1, then COMSPEC, then "powershell.exe".
func findShell() string {
	if pwsh := findPwsh(); pwsh != "" {
		return pwsh
	}
	if sysroot := os.Getenv("SystemRoot"); sysroot != "" {
		p5 := filepath.Join(sysroot, `System32\WindowsPowerShell\v1.0\powershell.exe`)
		if _, err := os.Stat(p5); err == nil {
			return p5
		}
	}
	if sh, ok := os.LookupEnv("COMSPEC"); ok && sh != "" {
		return sh
	}
	return "powershell.exe"
}

// findPwsh returns the newest PowerShell 7+ executable: the Store alias, then the highest %ProgramFiles%\PowerShell\<N> dir. The alias is an MSIX AppExecLink, so conosta skips its job assign and falls back to polling (AppExecLink detection).
func findPwsh() string {
	if homeDir, ok := os.LookupEnv("USERPROFILE"); ok && homeDir != "" {
		pwshStore := filepath.Join(homeDir, `AppData\Local\Microsoft\WindowsApps\pwsh.exe`)
		if _, err := os.Stat(pwshStore); err == nil {
			// pwsh.exe --> AppLink
			return pwshStore
		}
	}
	programFiles, ok := os.LookupEnv("ProgramFiles")
	if !ok || programFiles == "" {
		return ""
	}
	root := filepath.Join(programFiles, "PowerShell")
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	bestExe := ""
	bestMajor, bestPreview := -1, true
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		exe := filepath.Join(root, name, "pwsh.exe")
		if _, err := os.Stat(exe); err != nil {
			continue
		}
		major, preview := parsePwshVersionDir(name)
		if major < 0 {
			continue
		}
		if major > bestMajor || (major == bestMajor && bestPreview && !preview) {
			bestMajor, bestPreview = major, preview
			bestExe = exe
		}
	}
	return bestExe
}

// parsePwshVersionDir parses a PowerShell\<dir> name into major version + preview flag.
func parsePwshVersionDir(name string) (major int, preview bool) {
	s := name
	if strings.HasSuffix(strings.ToLower(s), "-preview") {
		s = s[:len(s)-len("-preview")]
		preview = true
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return -1, false
	}
	return n, preview
}

// TrustsWin32Input reports that this pty is a Windows console host.
func (s *Session) TrustsWin32Input() bool { return true }
