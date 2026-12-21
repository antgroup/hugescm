//go:build !windows

package term

import "testing"

// TestProcessEventsNilWithoutJob pins the poll-only contract on platforms
// without a platform process-event source.
func TestProcessEventsNilWithoutJob(t *testing.T) {
	p := &PTY{}
	if p.ProcessEvents() != nil {
		t.Fatal("a platform without process events must have no event channel")
	}
}
