//go:build windows

// SharedMemory medium (t=s) stays EINVAL on windows: a=q probes refuse the medium and clients fall back to direct transmission (a real leg would ride OpenFileMappingW/MapViewOfFile).
package crosswords

func kittyShareMemoryBytes(cmd *kittyCommand) ([]byte, string) {
	_ = cmd
	return nil, "EINVAL: unsupported medium"
}
