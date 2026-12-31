//go:build !unix

package transfer

import "syscall"

func errnoName(syscall.Errno) string { return "EFAIL" }
