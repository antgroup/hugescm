package term

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt"
)

// TestOSC52ClipboardWrite pins the host wiring: an OSC 52 store asks, and
// only an allowed ask reaches the system clipboard.
func TestOSC52ClipboardWrite(t *testing.T) {
	oldAsk, oldPty := HookAskClipboard, HookPtyWrite
	t.Cleanup(func() { HookAskClipboard, HookPtyWrite = oldAsk, oldPty })
	allow := true
	HookAskClipboard = func(write bool, _ string) bool { return write && allow }
	var got string
	tv := NewTermView(Spawn{Dir: t.TempDir()}, Look{Shape: vt.CursorShapeBeam, FontPt: 11}, 100,
		func() string { return "read-clip" }, func(s string) { got = s })
	defer tv.Close()
	if tv.Surf == nil {
		t.Skip("no surface on this machine")
	}
	tv.Surf.Inject([]byte("\x1b]52;c;aGk=\x1b\\"))
	if got != "hi" {
		t.Fatalf("OSC 52 write = %q, want hi", got)
	}
	allow = false
	tv.Surf.Inject([]byte("\x1b]52;c;bm8=\x1b\\"))
	if got != "hi" {
		t.Fatalf("denied OSC 52 write reached the clipboard: %q", got)
	}
}
