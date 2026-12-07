// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package keyring

import (
	"errors"
	"os"
	"syscall"
)

// isLockOwnerAlive reports whether a process with the given pid is alive on
// the current host. It is intentionally conservative: if we cannot tell
// (e.g. EPERM because the pid belongs to another user) we report true so
// that we do not steal a lock held by a process we just cannot inspect.
func isLockOwnerAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	// Signal 0 performs error checking but does not deliver a signal.
	err = proc.Signal(syscall.Signal(0))
	if err == nil {
		return true
	}
	// ESRCH: no such process. EPERM: process exists but is owned by another
	// user (still alive). Anything else: be conservative and assume alive.
	if errors.Is(err, syscall.ESRCH) {
		return false
	}
	return true
}
