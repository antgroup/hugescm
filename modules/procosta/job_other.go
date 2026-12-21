//go:build !windows

package procosta

// startProcWatch is a no-op: job-object events are a Windows-only accelerator.
func (s *Session) startProcWatch() {}
