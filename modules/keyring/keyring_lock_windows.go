// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package keyring

import (
	"golang.org/x/sys/windows"
)

// isLockOwnerAlive reports whether a process with the given pid is alive on
// the current host. On Windows os.FindProcess always succeeds, so we have to
// query the process directly via OpenProcess.
//
// We open with PROCESS_QUERY_LIMITED_INFORMATION which is the least
// privileged way to inspect a process; if the open succeeds and the exit
// code is STILL_ACTIVE the pid is alive. Errors such as ERROR_ACCESS_DENIED
// on protected processes are treated as "alive" to stay on the safe side
// and avoid stealing a lock from a process we just cannot inspect.
func isLockOwnerAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		// ERROR_INVALID_PARAMETER typically means the pid is gone.
		if err == windows.ERROR_INVALID_PARAMETER {
			return false
		}
		return true
	}
	defer windows.CloseHandle(h)

	var exitCode uint32
	if err := windows.GetExitCodeProcess(h, &exitCode); err != nil {
		return true
	}
	// STILL_ACTIVE == 259. Anything else means the process has exited.
	const stillActive = 259
	return exitCode == stillActive
}
