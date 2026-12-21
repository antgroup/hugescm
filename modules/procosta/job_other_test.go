//go:build !windows

package procosta

import "testing"

// TestProcessEventsNilWithoutPlatformWatch pins that non-Windows sessions poll only.
func TestProcessEventsNilWithoutPlatformWatch(t *testing.T) {
	var s Session
	if s.ProcessEvents() != nil {
		t.Fatal("ProcessEvents != nil on a platform without job events")
	}
}
