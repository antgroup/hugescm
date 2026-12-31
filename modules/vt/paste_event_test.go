package vt

import (
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords"
)

func TestSurfacePasteMode5522(t *testing.T) {
	d := &outputTesterDelegate{}
	s := newKeySurface(t, d)
	s.Inject([]byte("\x1b[?5522h"))
	if !s.PasteEvents() {
		t.Fatal("PasteEvents false after ?5522h")
	}
	s.Paste("hello")
	out := string(d.output())
	if !strings.HasPrefix(out, "\x1b]5522;type=read:status=OK:") {
		t.Fatalf("paste output = %q, want OSC 5522 paste event", out)
	}
	if strings.Contains(out, "\x1b[200~") {
		t.Fatalf("mode 5522 paste used bracketed paste: %q", out)
	}
}

func TestSurfaceSendPasteEventOffIsInert(t *testing.T) {
	d := &outputTesterDelegate{}
	s := newKeySurface(t, d)
	ok, err := s.SendPasteEvent(crosswords.KittyClipStandard, []crosswords.KittyClipContent{{Mime: "text/plain", Data: []byte("x")}})
	if err != nil || ok {
		t.Fatalf("SendPasteEvent(off) = %v, %v", ok, err)
	}
	if len(d.output()) != 0 {
		t.Fatalf("SendPasteEvent(off) wrote %q", d.output())
	}
}
