//go:build !windows

package term

// job_other.go: Job Object events are a Windows-only accelerator; other
// platforms let the persona beat poll.

// startProcWatch is a no-op without a job watcher.
func (p *PTY) startProcWatch(int) {}

// stopProcWatch is a no-op without a job watcher.
func (p *PTY) stopProcWatch() {}

// ProcessEvents returns nil: no platform event source, poll only.
func (p *PTY) ProcessEvents() <-chan struct{} { return nil }
