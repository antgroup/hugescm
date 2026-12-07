//go:build !windows

package term

import "testing"

// TestProcessEventsNilWithoutJob pins the poll-only contract on platforms
// without a Job Object watcher.
func TestProcessEventsNilWithoutJob(t *testing.T) {
	p := &PTY{}
	if p.ProcessEvents() != nil {
		t.Fatal("a platform without job events must have no event channel")
	}
	p.startProcWatch(123) // no-op
	p.stopProcWatch()     // no-op
}
