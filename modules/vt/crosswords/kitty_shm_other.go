//go:build !windows && !unix

// SharedMemory medium (t=s) stays EINVAL on non-windows/non-unix GOOS — no POSIX shm to open; a=q probes refuse the medium and clients fall back to direct transmission.
package crosswords

func kittyShareMemoryBytes(cmd *kittyCommand) ([]byte, string) {
	_ = cmd
	return nil, "EINVAL: unsupported medium"
}
