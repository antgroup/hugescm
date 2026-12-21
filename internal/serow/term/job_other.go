//go:build !windows

package term

// job_other.go: process-tree events are a Windows-only accelerator; other
// platforms let the persona beat poll.

// ProcessEvents returns nil: no platform event source, poll only.
func (p *PTY) ProcessEvents() <-chan struct{} { return nil }
