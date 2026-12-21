//go:build !windows

package command

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// killProcessGroup kills the command and every child in its process
// group, so a hook or shell subprocess cannot outlive a canceled call.
func killProcessGroup(c *exec.Cmd) error {
	if c.Process == nil {
		return os.ErrProcessDone
	}
	if c.SysProcAttr != nil && c.SysProcAttr.Setpgid {
		err := syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
		if err == nil || errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return err
	}
	return c.Process.Kill()
}
