//go:build windows

package command

import (
	"os"
	"os/exec"
)

// killProcessGroup kills the direct child on Windows; process groups
// need job objects, which the shepherd does not create.
func killProcessGroup(c *exec.Cmd) error {
	if c.Process == nil {
		return os.ErrProcessDone
	}
	return c.Process.Kill()
}
