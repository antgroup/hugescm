package conosta

import (
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/conosta/vtinput"
)

const (
	testKeyUp   = vtinput.VKUp
	testKeyBack = vtinput.VKBack
)

func vtinputKey(vkey, scan, char uint16, mods uint32) vtinput.KeyEvent {
	repeat := uint16(1)
	return vtinput.KeyEvent{Down: true, VKey: vkey, Scan: scan, Char: char, Mods: mods, Repeat: repeat}
}

func unitsString(units []uint16) string {
	out := make([]byte, 0, len(units))
	for _, u := range units {
		out = append(out, byte(u))
	}
	return string(out)
}

func TestKeyInputCodecCorehostRules(t *testing.T) {
	m := defaultPrivateModes()
	up := vtinputKey(testKeyUp, 72, 0, 0)
	if got := unitsString(encodeHostKey(m, up, false)); got != "\x1b[A" {
		t.Fatalf("Up = %q, want \\x1b[A", got)
	}
	m.cursorKeys = true
	if got := unitsString(encodeHostKey(m, up, false)); got != "\x1bOA" {
		t.Fatalf("DECCKM Up = %q, want \\x1bOA", got)
	}
	m.cursorKeys = false
	m.autoRepeat = false
	if got := encodeHostKey(m, up, true); len(got) != 0 {
		t.Fatalf("DECARM repeat = %q, want dropped", unitsString(got))
	}
	if got := unitsString(encodeHostKey(m, up, false)); got != "\x1b[A" {
		t.Fatalf("first press = %q", got)
	}
	m = defaultPrivateModes()
	m.ansi = false
	if got := unitsString(encodeHostKey(m, up, false)); got != "\x1bA" {
		t.Fatalf("VT52 Up = %q, want \\x1bA", got)
	}
	m = defaultPrivateModes()
	m.backarrow = true
	back := vtinputKey(testKeyBack, 14, 0, 0)
	if got := unitsString(encodeHostKey(m, back, false)); got != "\x08" {
		t.Fatalf("DECBKM Backspace = %q, want BS", got)
	}
	m = defaultPrivateModes()
	m.win32Input = true
	if got := unitsString(encodeHostKey(m, up, false)); got != "\x1b[38;72;0;1;0;1_" {
		t.Fatalf("Win32 Up = %q", got)
	}
	m = defaultPrivateModes()
	text := vtinputKey('A', 30, 'a', 0)
	if got := unitsString(encodeHostKey(m, text, false)); got != "a" {
		t.Fatalf("text = %q", got)
	}
	if got := encodeHostKey(m, vtinputKey('A', 30, 'a', 0), false); strings.Contains(unitsString(got), "\x1b") {
		t.Fatalf("plain text unexpected escape: %q", unitsString(got))
	}
}

func TestKeyInputCodecRepeats(t *testing.T) {
	m := defaultPrivateModes()
	text := vtinputKey('A', 30, 'a', 0)
	text.Repeat = 3
	if got := unitsString(encodeHostKey(m, text, false)); got != "aaa" {
		t.Fatalf("repeat text = %q, want aaa", got)
	}
	up := vtinputKey(testKeyUp, 72, 0, 0)
	up.Repeat = 2
	if got := unitsString(encodeHostKey(m, up, false)); got != "\x1b[A\x1b[A" {
		t.Fatalf("repeat Up = %q", got)
	}
	m.win32Input = true
	if got := unitsString(encodeHostKey(m, up, false)); got != "\x1b[38;72;0;1;0;2_" {
		t.Fatalf("Win32 repeat = %q, want one record with Rc=2", got)
	}
}
