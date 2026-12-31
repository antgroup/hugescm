package conosta

import "testing"

func TestOutputModeScannerReassertsTransportModes(t *testing.T) {
	modes := defaultPrivateModes()
	s := newOutputModeScanner(&modes)
	if got := string(s.transform([]byte("\x1b[?1004l"))); got != "\x1b[?1004l\x1b[?1004h" {
		t.Fatalf("focus reset wire = %q", got)
	}
	if modes.focusEvents {
		t.Fatal("1004 reset left local focus mode set")
	}
	if got := string(s.transform([]byte("\x1b[?90"))); got != "\x1b[?90" {
		t.Fatalf("partial sequence = %q", got)
	}
	if got := string(s.transform([]byte("01l"))); got != "01l\x1b[?9001h" {
		t.Fatalf("win32 reset wire = %q", got)
	}
	if got := string(s.transform([]byte("\x1b[?1004;9001l"))); got != "\x1b[?1004;9001l\x1b[?1004h\x1b[?9001h" {
		t.Fatalf("combined reset wire = %q", got)
	}
	if got := string(s.transform([]byte("\x1b[?1h\x1b[?67h"))); got != "\x1b[?1h\x1b[?67h" {
		t.Fatalf("unrelated modes = %q", got)
	}
	if !modes.cursorKeys || !modes.backarrow {
		t.Fatal("DECCKM/DECBKM not tracked")
	}
	if got := string(s.transform([]byte("\x1bc"))); got != "\x1bc\x1b[?1004h\x1b[?9001h" {
		t.Fatalf("RIS wire = %q", got)
	}
	if !modes.ansi || !modes.autoRepeat || modes.cursorKeys || modes.backarrow || modes.win32Input || modes.focusEvents {
		t.Fatalf("RIS modes = %+v, want defaults", modes)
	}
	if got := string(s.transform([]byte("\x1b[?1004h"))); got != "\x1b[?1004h" {
		t.Fatalf("enabling 1004 should not reassert: %q", got)
	}
	if got := string(s.transform([]byte("\x1b[?1004l\x1b[?"))); got != "\x1b[?1004l\x1b[?1004h\x1b[?" {
		t.Fatalf("reset plus partial wire = %q", got)
	}
}
