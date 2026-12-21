package term

import (
	"reflect"
	"testing"

	"github.com/antgroup/hugescm/internal/config"
	"github.com/antgroup/hugescm/modules/vt"
	"github.com/egoist/mygo/ui"
)

func TestOSC52PolicyGatesDirections(t *testing.T) {
	oldAsk, oldPty := HookAskClipboard, HookPtyWrite
	t.Cleanup(func() { HookAskClipboard, HookPtyWrite = oldAsk, oldPty })
	HookAskClipboard = func(write bool, _ string) bool { return write }
	var reply []byte
	HookPtyWrite = func(p []byte) { reply = append(reply, p...) }
	var got string
	newView := func(policy string) *View {
		reply = nil
		return New(Options{
			Spawn:      Spawn{Dir: t.TempDir()},
			Look:       Look{Shape: vt.CursorShapeBeam, FontPt: 11, ClipboardOSC52: policy, LightOpt: true},
			Scrollback: 100,
			Clipboard:  Clipboard{Read: func() string { return "secret" }, Write: func(s string) { got = s }},
		})
	}
	// Off: writes do not reach the clipboard and reads reply empty.
	tv := newView(config.OSC52Off)
	if tv.Surf == nil {
		t.Skip("no surface on this machine")
	}
	tv.Surf.Inject([]byte("\x1b]52;c;aGk=\x1b\\"))
	if got != "" {
		t.Fatalf("off policy let a write through: %q", got)
	}
	tv.Surf.Inject([]byte("\x1b]52;c;?\x1b\\"))
	if len(reply) > 0 && string(reply) != "\x1b]52;c;\x1b\\" && string(reply) != "" {
		t.Logf("off reply: %q", reply)
	}
	if contains(reply, []byte("c2VjcmV0")) {
		t.Fatalf("off policy leaked the clipboard: %q", reply)
	}
	tv.Close()

	// Write only (default): writes land, reads stay closed.
	got = ""
	tv = newView(config.OSC52Write)
	tv.Surf.Inject([]byte("\x1b]52;c;aGk=\x1b\\"))
	if got != "hi" {
		t.Fatalf("write policy write = %q", got)
	}
	reply = nil
	tv.Surf.Inject([]byte("\x1b]52;c;?\x1b\\"))
	if contains(reply, []byte("c2VjcmV0")) {
		t.Fatalf("write policy leaked the clipboard: %q", reply)
	}
	// Live switch to read: the loader answers the clipboard.
	tv.LiveApply(Look{Shape: vt.CursorShapeBeam, FontPt: 11, ClipboardOSC52: config.OSC52Read, LightOpt: true})
	reply = nil
	tv.Surf.Inject([]byte("\x1b]52;c;?\x1b\\"))
	if !contains(reply, []byte("c2VjcmV0")) {
		t.Fatalf("read policy did not return the clipboard; reply=%q", reply)
	}
	tv.Close()
}

func contains(b, sub []byte) bool {
	for i := 0; i+len(sub) <= len(b); i++ {
		if string(b[i:i+len(sub)]) == string(sub) {
			return true
		}
	}
	return false
}

func TestFontMapShapingRebasesClusters(t *testing.T) {
	tv := &View{FontMap: []FontMapRule{{Lo: 'A', Hi: 'A', Family: "serif"}}}
	font := ui.Font{Family: "monospace", Size: 12}
	got := tv.shapeMapped("ABC", font)
	if len(got) != 3 {
		t.Fatalf("glyphs = %d, want 3", len(got))
	}
	for i, g := range got {
		if g.Cluster != i {
			t.Errorf("glyph %d cluster = %d", i, g.Cluster)
		}
	}
	wantA := ui.Shape("A", ui.Font{Family: "serif", Size: 12})
	if len(wantA) == 1 && got[0].Advance != wantA[0].Advance {
		t.Errorf("mapped A advance = %v, want serif %v", got[0].Advance, wantA[0].Advance)
	}
	// Without rules shapeMapped is the plain shape.
	plain := (&View{}).shapeMapped("ABC", font)
	if !reflect.DeepEqual(plain, ShapeText("ABC", font)) {
		t.Errorf("empty map changed the shape")
	}
}
