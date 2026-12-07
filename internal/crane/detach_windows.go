//go:build windows

package crane

import (
	"os/exec"
	"syscall"
)

// Windows process creation flags: leave the caller's console, start a
// new process group, and show no console window for a GUI form.
const (
	createNewProcessGroup = 0x00000200
	detachedProcess       = 0x00000008
)

// configureDetached starts the window child detached from the caller's
// console. The executable's subsystem is the caller's concern; this only
// keeps the CLI process free to return.
func configureDetached(cmd *exec.Cmd) {
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNewProcessGroup | detachedProcess,
	}
}
