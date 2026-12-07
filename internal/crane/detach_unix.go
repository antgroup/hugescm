//go:build !windows

package crane

import (
	"os/exec"
	"syscall"
)

// configureDetached puts the window child in its own session and off the
// caller's stdio, so a CLI tool's pipes close when it exits. A nil
// Stdout/Stderr makes os/exec attach the child to the null device.
func configureDetached(cmd *exec.Cmd) {
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
