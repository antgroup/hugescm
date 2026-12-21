package vt

import "testing"

// surface_win32_test.go pins the trust gate between mode 9001 and the key encoder.

func TestSurfaceWin32InputTrust(t *testing.T) {
	d := &outputTesterDelegate{}
	s := newKeySurface(t, d)
	ev := KeyEvent{Key: CharKey('a'), Text: "a"}

	s.Inject([]byte("\x1b[?9001h"))
	if s.Win32Input() {
		t.Fatal("untrusted surface honored ?9001")
	}
	s.Key(&ev)
	if got := string(d.output()); got != "a" {
		t.Fatalf("untrusted ?9001 encoded %q, want legacy text", got)
	}

	s.SetWin32InputTrust(true)
	if !s.Win32Input() {
		t.Fatal("trusted surface ignored ?9001")
	}
	d.buf.Reset()
	s.Key(&ev)
	if got := string(d.output()); got != "\x1b[65;30;97;1;0;1_" {
		t.Fatalf("trusted ?9001 encoded %q", got)
	}

	s.Inject([]byte("\x1b[?9001l"))
	d.buf.Reset()
	s.Key(&ev)
	if got := string(d.output()); got != "a" {
		t.Fatalf("after ?9001l encoded %q, want legacy text", got)
	}
}

func TestSurfaceWin32InputNeedsMode(t *testing.T) {
	d := &outputTesterDelegate{}
	s := newKeySurface(t, d)
	s.SetWin32InputTrust(true)
	if s.Win32Input() {
		t.Fatal("trust alone enabled win32 input")
	}
	ev := KeyEvent{Key: CharKey('a'), Text: "a"}
	s.Key(&ev)
	if got := string(d.output()); got != "a" {
		t.Fatalf("no mode encoded %q, want legacy text", got)
	}
}
