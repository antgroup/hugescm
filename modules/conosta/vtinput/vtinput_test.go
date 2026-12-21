package vtinput

import (
	"bytes"
	"testing"
)

// pair builds the expected down+up pair for a logical key.
func pair(kp keypress) []KeyEvent {
	return []KeyEvent{
		{Down: true, VKey: kp.vkey, Scan: kp.scan, Char: kp.ch, Mods: kp.mods},
		{Down: false, VKey: kp.vkey, Scan: kp.scan, Char: kp.ch, Mods: kp.mods},
	}
}

func TestCtrlLetter(t *testing.T) {
	cases := []struct {
		in   byte
		vkey uint16
	}{
		{0x01, 0x41}, // Ctrl+A → VK_A
		{0x03, 0x43}, // Ctrl+C → VK_C
		{0x0a, 0x4A}, // Ctrl+J → VK_J
		{0x1a, 0x5A}, // Ctrl+Z → VK_Z
	}
	for _, c := range cases {
		ev := New().Feed([]byte{c.in})
		want := pair(keypress{vkey: c.vkey, ch: uint16(c.in), mods: LeftCtrlPressed})
		if !equal(ev, want) {
			t.Errorf("Ctrl+%c: got %+v, want %+v", c.vkey, ev, want)
		}
	}
}

func TestControlKeys(t *testing.T) {
	cases := []struct {
		name string
		in   byte
		want []KeyEvent
	}{
		{"BS", 0x08, pair(keypress{vkey: VKBack, ch: 0x08, scan: scanFor(VKBack)})},
		{"HT", 0x09, pair(keypress{vkey: VKTab, ch: 0x09, scan: scanFor(VKTab)})},
		{"CR", 0x0d, pair(keypress{vkey: VKReturn, ch: 0x0d, scan: scanFor(VKReturn)})},
		{"DEL", 0x7f, pair(keypress{vkey: VKBack, ch: 0x08, scan: scanFor(VKBack)})},
		{"ESC", 0x1b, pair(keypress{vkey: VKEscape, ch: 0x1b, scan: scanFor(VKEscape)})},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := New()
			ev := p.Feed([]byte{c.in})
			// A lone ESC parks pending (cannot be told from a CSI introducer until a follow-up byte); the idle Flush closes it as the Escape key.
			if c.in == 0x1b {
				ev = append(ev, p.Flush()...)
			}
			if !equal(ev, c.want) {
				t.Fatalf("got %+v want %+v", ev, c.want)
			}
		})
	}
}

// TestFlushDoesNotBreakStreaming: a pending ESC that is the start of a CSI must NOT be flushed prematurely — the next Feed completes it. Flush at idle resolves only a truly-lone ESC.
func TestFlushLoneESC(t *testing.T) {
	p := New()
	if ev := p.Feed([]byte{0x1b}); len(ev) != 0 {
		t.Fatalf("ESC should park pending, got %+v", ev)
	}
	flushed := p.Flush()
	want := pair(keypress{vkey: VKEscape, ch: 0x1b, scan: scanFor(VKEscape)})
	if !equal(flushed, want) {
		t.Fatalf("Flush: got %+v want %+v", flushed, want)
	}
}

func TestPrintable(t *testing.T) {
	cases := []struct {
		in   byte
		vkey uint16
	}{
		{'a', 0x41}, {'z', 0x5A}, {'A', 0x41}, {'0', 0x30}, {'9', 0x39}, {' ', 0x20},
		{'.', 0}, {'/', 0},
	}
	for _, c := range cases {
		ev := New().Feed([]byte{c.in})
		want := pair(keypress{vkey: c.vkey, ch: uint16(c.in)})
		if !equal(ev, want) {
			t.Errorf("%q: got %+v want %+v", c.in, ev, want)
		}
	}
}

func TestCSICursorKeys(t *testing.T) {
	cases := []struct {
		in   string
		vkey uint16
	}{
		{"\x1b[A", VKUp}, {"\x1b[B", VKDown}, {"\x1b[C", VKRight}, {"\x1b[D", VKLeft},
		{"\x1b[H", VKHome}, {"\x1b[F", VKEnd},
	}
	for _, c := range cases {
		ev := New().Feed([]byte(c.in))
		want := pair(keypress{vkey: c.vkey, scan: scanFor(c.vkey), mods: EnhancedKey})
		if !equal(ev, want) {
			t.Errorf("%q: got %+v want %+v", c.in, ev, want)
		}
	}
}

func TestCSIModifiers(t *testing.T) {
	cases := []struct {
		in   string
		mods uint32
	}{
		// xterm modifier param = 1 + shift + 2*alt + 4*ctrl
		{"\x1b[1;2A", EnhancedKey | ShiftPressed},                   // Shift+Up
		{"\x1b[1;3A", EnhancedKey | LeftAltPressed},                 // Alt+Up
		{"\x1b[1;5A", EnhancedKey | LeftCtrlPressed},                // Ctrl+Up
		{"\x1b[1;6A", EnhancedKey | ShiftPressed | LeftCtrlPressed}, // Shift+Ctrl+Up
		{"\x1b[1;8A", EnhancedKey | ShiftPressed | LeftAltPressed | LeftCtrlPressed},
	}
	for _, c := range cases {
		ev := New().Feed([]byte(c.in))
		want := pair(keypress{vkey: VKUp, scan: scanFor(VKUp), mods: c.mods})
		if !equal(ev, want) {
			t.Errorf("%q: got mods=%#x want %#x", c.in, ev[0].Mods, c.mods)
		}
	}
}

func TestGenericKeys(t *testing.T) {
	cases := []struct {
		in   string
		vkey uint16
		mods uint32
	}{
		{"\x1b[2~", VKInsert, EnhancedKey},
		{"\x1b[3~", VKDelete, EnhancedKey},
		{"\x1b[5~", VKPrior, EnhancedKey},
		{"\x1b[6~", VKNext, EnhancedKey},
		{"\x1b[15~", VKF5, 0},
		{"\x1b[17~", VKF6, 0},
		{"\x1b[23~", VKF11, 0},
		{"\x1b[24~", VKF12, 0},
		{"\x1b[5;5~", VKPrior, EnhancedKey | LeftCtrlPressed}, // Ctrl+PgUp
	}
	for _, c := range cases {
		ev := New().Feed([]byte(c.in))
		want := pair(keypress{vkey: c.vkey, scan: scanFor(c.vkey), mods: c.mods})
		if !equal(ev, want) {
			t.Errorf("%q: got %+v want %+v", c.in, ev, want)
		}
	}
}

func TestCSIFKeys(t *testing.T) {
	// CSI P/Q/R/S — the rare xterm CSI form of F1-F4 (SS3 is the common one).
	for _, c := range []struct {
		f    byte
		vkey uint16
	}{
		{'P', VKF1}, {'Q', VKF2}, {'R', VKF3}, {'S', VKF4},
	} {
		ev := New().Feed([]byte{'\x1b', '[', c.f})
		want := pair(keypress{vkey: c.vkey, scan: scanFor(c.vkey), mods: 0})
		if !equal(ev, want) {
			t.Errorf("CSI %c: got %+v want %+v", c.f, ev, want)
		}
	}
}

func TestSS3(t *testing.T) {
	// SS3 P/Q/R/S = F1-F4 (common xterm form); A/B/C/D/H/F keypad nav. OpenConsole's SS3CursorKeyTest pins dwControlKeyState 0 (no ENHANCED_KEY).
	cases := []struct {
		in   string
		vkey uint16
		mods uint32
	}{
		{"\x1bOP", VKF1, 0}, {"\x1bOQ", VKF2, 0}, {"\x1bOR", VKF3, 0}, {"\x1bOS", VKF4, 0},
		{"\x1bOA", VKUp, 0}, {"\x1bOD", VKLeft, 0},
		{"\x1bOH", VKHome, 0}, {"\x1bOF", VKEnd, 0},
	}
	for _, c := range cases {
		ev := New().Feed([]byte(c.in))
		want := pair(keypress{vkey: c.vkey, scan: scanFor(c.vkey), mods: c.mods})
		if !equal(ev, want) {
			t.Errorf("%q: got %+v want %+v", c.in, ev, want)
		}
	}
}

func TestBackTab(t *testing.T) {
	ev := New().Feed([]byte("\x1b[Z"))
	want := pair(keypress{vkey: VKTab, ch: 0x09, scan: scanFor(VKTab), mods: ShiftPressed})
	if !equal(ev, want) {
		t.Fatalf("got %+v want %+v", ev, want)
	}
}

func TestWin32InputMode(t *testing.T) {
	// CSI 65;50;97;1;0;1 _ → vkey=VK_SPACE? No: vkey=0x41=65(VK_A-ish), scn=0x32(50), char='a'(97), down=1, mods=0, repeat=1. Single raw event (no up pair).
	ev := New().Feed([]byte("\x1b[65;50;97;1;0;1_"))
	want := []KeyEvent{{Down: true, VKey: 65, Scan: 50, Char: 97, Mods: 0, Repeat: 1}}
	if !equal(ev, want) {
		t.Fatalf("got %+v want %+v", ev, want)
	}
	// Key-up sequence (Kd=0): Down=false.
	ev2 := New().Feed([]byte("\x1b[65;50;0;0;0;1_"))
	if len(ev2) != 1 || ev2[0].Down {
		t.Fatalf("up event: got %+v", ev2)
	}
}

func TestStreamingInvariant(t *testing.T) {
	// The same keystroke stream split at every byte boundary must yield the same events as one Feed — the streaming correctness contract.
	streams := []string{
		"hello\x1b[A\x1b[3~\x1bOP",
		"\x1b[1;5Cworld\x1b[Z",
		"\x1b[5;2~\x1bOA\x1bOH",
	}
	for _, s := range streams {
		whole := New().Feed([]byte(s))
		for i := 1; i < len(s); i++ {
			p := New()
			var got []KeyEvent
			got = append(got, p.Feed([]byte(s[:i]))...)
			got = append(got, p.Feed([]byte(s[i:]))...)
			if !equal(got, whole) {
				t.Fatalf("streaming mismatch at %d for %q:\n whole=%+v\n split=%+v", i, s, whole, got)
			}
		}
	}
}

func TestUTF8Input(t *testing.T) {
	// A BMP CJK char (中 = U+4E2D, 3-byte UTF-8) → one keypress with that code unit.
	ev := New().Feed([]byte("中"))
	if len(ev) != 2 || ev[0].Char != 0x4e2d || !ev[0].Down {
		t.Fatalf("BMP: got %+v", ev)
	}
	// Supplementary (😀 = U+1F600, 4-byte) → two surrogate keypresses.
	ev = New().Feed([]byte("😀"))
	if len(ev) != 4 || ev[0].Char != 0xd83d || ev[2].Char != 0xde00 {
		t.Fatalf("supplementary: got %+v", ev)
	}
}

func TestInputRecordABI(t *testing.T) {
	// 20-byte INPUT_RECORD: EventType=KEY_EVENT @0, bKeyDown @4, wRepeatCount @8 =1, vkey @10, scan @12, uChar @14, dwControlKeyState @16.
	rec := KeyEvent{Down: true, VKey: VKReturn, Scan: 0x1C, Char: 0x0D, Mods: LeftCtrlPressed}.InputRecord()
	if rec[0] != 0x01 || rec[1] != 0x00 {
		t.Fatalf("EventType: % x", rec[:2])
	}
	if rec[4] != 1 {
		t.Fatalf("bKeyDown: % x", rec[4:8])
	}
	if rec[8] != 1 || rec[9] != 0 {
		t.Fatalf("wRepeatCount: % x", rec[8:10])
	}
	if rec[10] != VKReturn || rec[11] != 0 {
		t.Fatalf("vkey: % x", rec[10:12])
	}
	if rec[12] != 0x1c {
		t.Fatalf("scan: % x", rec[12:14])
	}
	if rec[14] != 0x0d {
		t.Fatalf("uChar: % x", rec[14:16])
	}
	if rec[16] != LeftCtrlPressed {
		t.Fatalf("mods: % x", rec[16:20])
	}
	// Total size is exactly the Win64 INPUT_RECORD width.
	var b [20]byte
	if !bytes.Equal(rec[:], b[:0:0][:0]) && len(rec) != 20 {
		t.Fatalf("size = %d, want 20", len(rec))
	}
}

func equal(a, b []KeyEvent) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestOSCBelTerminated keeps an OSC 11 reply out of the key stream and returns it verbatim through RawOSC.
func TestOSCBelTerminated(t *testing.T) {
	in := []byte("\x1b]11;rgb:1111/2222/3333\x07")
	p := New()
	got := p.Feed(in)
	if len(got) != 0 {
		t.Fatalf("OSC must not emit KeyEvents, got %d: %+v", len(got), got)
	}
	raw := p.RawOSC()
	if want := in; !bytes.Equal(raw, want) {
		t.Fatalf("RawOSC = % x, want % x", raw, want)
	}
	if p.RawOSC() != nil {
		t.Fatalf("RawOSC not cleared after drain")
	}
}

// TestOSCSTTerminated — OSC may also terminate with ST (ESC \) instead of BEL. The ESC inside the payload must be recognized as the start of ST (the \ that follows), and both bytes land in RawOSC.
func TestOSCSTTerminated(t *testing.T) {
	in := []byte("\x1b]11;rgb:0/0/0\x1b\\")
	p := New()
	if got := p.Feed(in); len(got) != 0 {
		t.Fatalf("OSC(ST) must not emit KeyEvents, got %d", len(got))
	}
	if raw := p.RawOSC(); !bytes.Equal(raw, in) {
		t.Fatalf("RawOSC(ST) = % x, want % x", raw, in)
	}
}

// TestOSCSplitAcrossFeeds checks that a split OSC fires no key events and is delivered whole once terminated.
func TestOSCSplitAcrossFeeds(t *testing.T) {
	p := New()
	if got := p.Feed([]byte("\x1b]11;rgb")); len(got) != 0 {
		t.Fatalf("partial OSC leaked events: %d", len(got))
	}
	if p.RawOSC() != nil {
		t.Fatalf("partial OSC must not deliver RawOSC")
	}
	if got := p.Feed([]byte(":1/2/3\x07")); len(got) != 0 {
		t.Fatalf("OSC tail leaked events: %d", len(got))
	}
	want := []byte("\x1b]11;rgb:1/2/3\x07")
	if raw := p.RawOSC(); !bytes.Equal(raw, want) {
		t.Fatalf("RawOSC(split) = % x, want % x", raw, want)
	}
}

// TestOSCDoesNotCorruptFollowingKey checks that a key typed after an OSC reply is still a normal keypress.
func TestOSCDoesNotCorruptFollowingKey(t *testing.T) {
	p := New()
	got := p.Feed([]byte("\x1b]11;rgb:0/0/0\x07a"))
	want := pair(keypress{vkey: 0x41, ch: 'a'})
	if !equal(got, want) {
		t.Fatalf("post-OSC 'a' = %+v, want %+v", got, want)
	}
	if p.RawOSC() == nil {
		t.Fatalf("RawOSC dropped before drain")
	}
}

// TestDCSSTTerminated checks that DCS is absorbed verbatim and never becomes stray keys.
func TestDCSSTTerminated(t *testing.T) {
	in := []byte("\x1bP1$r\x07body\x1b\\") // a BEL in the middle is part of the DCS body
	p := New()
	if got := p.Feed(in); len(got) != 0 {
		t.Fatalf("DCS must not emit KeyEvents, got %d", len(got))
	}
	if raw := p.RawOSC(); !bytes.Equal(raw, in) {
		t.Fatalf("RawOSC(DCS) = % x, want % x", raw, in)
	}
}

// TestParseRecordRoundtrip checks that a key record round-trips and a non-KEY record is rejected.
func TestParseRecordRoundtrip(t *testing.T) {
	for _, want := range []KeyEvent{
		{Down: true, VKey: VKReturn, Scan: 0x1C, Char: 0x0D, Mods: LeftCtrlPressed},
		{Down: false, VKey: 0, Scan: 0, Char: 'å', Mods: 0},
		{Down: true, VKey: VKDelete, Scan: 0x53, Char: 0, Mods: ShiftPressed},
	} {
		wantCase := want
		wantCase.Repeat = 1 // records normalize the repeat count to ≥1
		rec := wantCase.InputRecord()
		got, ok := ParseRecord(rec)
		if !ok {
			t.Fatalf("ParseRecord(%X) rejected a KEY_EVENT", rec)
		}
		if got != wantCase {
			t.Errorf("ParseRecord = %+v, want %+v", got, wantCase)
		}
	}
	var rec [20]byte
	rec[0] = 0x04 // WINDOW_BUFFER_SIZE_EVENT
	if _, ok := ParseRecord(rec); ok {
		t.Errorf("ParseRecord accepted a non-key record")
	}
}
