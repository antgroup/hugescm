package crane

// launch.go implements the CLI hand-off: a form window is started as a
// detached child, and the calling process returns as soon as the window
// reports its first frame. antcode and other CLI tools can therefore
// fire-and-forget without owning a GUI loop.

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Exit codes promised to CLI callers.
const (
	exitOK        = 0
	exitUsage     = 2 // bad arguments or repository
	exitNoDisplay = 3 // no graphical session and JSON was not requested
)

// The child marker and its readiness channel. The child writes "ok" once
// the window exists, or "error: ..." when boot failed before that.
const (
	envDetached  = "CRANE_DETACHED"
	envReadyFile = "CRANE_READY_FILE"

	readyTimeout = 15 * time.Second
)

// Seams for the handshake's tests; production uses the process's own
// executable and os/exec directly.
var (
	launchExecutable = os.Executable
	launchCommand    = exec.Command
)

// detachedChild reports whether this process is the window child of a
// fire-and-forget launch, which must not fork again.
func detachedChild() bool { return os.Getenv(envDetached) == "1" }

// readyReport hands the launch result to the waiting parent. Without the
// env marker (an ordinary foreground launch) it does nothing.
func readyReport(status string) {
	path := os.Getenv(envReadyFile)
	if path == "" {
		return
	}
	_ = os.WriteFile(path, []byte(status), 0o600)
}

// displayAvailable reports whether a window can open here. Linux SSH and
// CI sessions have neither DISPLAY nor WAYLAND_DISPLAY; the caller can
// still fall back to the doctor's JSON form.
func displayAvailable() bool {
	if os.Getenv("CRANE_NO_GRAPHICS") != "" {
		return false
	}
	switch runtime.GOOS {
	case "linux", "freebsd", "openbsd", "netbsd":
		return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
	}
	return true
}

// launchDetached starts this executable again as a detached window
// process and waits for its readiness report. args are the original
// command-line arguments, so the child resolves the same form and path.
func launchDetached(args []string) error {
	exe, err := launchExecutable()
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "crane-launch-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	ready := filepath.Join(dir, "ready")

	cmd := launchCommand(exe, args...)
	cmd.Env = append(os.Environ(), envDetached+"=1", envReadyFile+"="+ready)
	configureDetached(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	// Watch for an early exit so a crash reports now, not as a timeout.
	// On success this process returns while the child keeps the window.
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	poll := time.NewTicker(50 * time.Millisecond)
	defer poll.Stop()
	deadline := time.Now().Add(readyTimeout)
	for {
		status, ok := readReady(ready)
		switch {
		case ok && status == "ok":
			return nil
		case ok && strings.HasPrefix(status, "error:"):
			return errors.New(strings.TrimSpace(strings.TrimPrefix(status, "error:")))
		}
		select {
		case err := <-exited:
			// The child may have written its last word just before exiting.
			if status, ok := readReady(ready); ok {
				switch {
				case status == "ok":
					return nil
				case strings.HasPrefix(status, "error:"):
					return errors.New(strings.TrimSpace(strings.TrimPrefix(status, "error:")))
				}
			}
			if err != nil {
				return fmt.Errorf("the window process exited: %w", err)
			}
			return errors.New("the window process exited before the window opened")
		case <-poll.C:
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the window did not start within %s", readyTimeout)
		}
	}
}

// readReady reads one readiness report; ok is false until the child has
// written it.
func readReady(path string) (status string, ok bool) {
	body, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(body)), true
}
