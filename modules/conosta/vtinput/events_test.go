package vtinput

import (
	"testing"
)

// onlyKind filters typed events by kind, preserving order.
func onlyKind(events []Event, kind EventKind) []Event {
	out := make([]Event, 0, len(events))
	for _, ev := range events {
		if ev.Kind == kind {
			out = append(out, ev)
		}
	}
	return out
}

// textUnits flattens the down-half characters of the key events an unknown sequence expands into, i.e. the bytes a raw reader would recover.
func textUnits(events []Event) string {
	out := make([]byte, 0, len(events)/2)
	for _, ev := range events {
		if ev.Kind == EventKey && ev.Down {
			out = append(out, byte(ev.Char))
		}
	}
	return string(out)
}

func TestUnknownCSIBracketedPasteForwardsVerbatim(t *testing.T) {
	const in = "\x1b[200~"
	if keys := New().Feed([]byte(in)); len(keys) != 0 {
		t.Fatalf("Feed produced legacy keys for a paste marker: %+v", keys)
	}
	if got := textUnits(New().FeedEvents([]byte(in))); got != in {
		t.Fatalf("typed text = %q, want %q", got, in)
	}
}

func TestCPRAndDARepliesForwardAsText(t *testing.T) {
	cases := []string{
		"\x1b[12;34R",   // CPR reply
		"\x1b[?1;2c",    // DA1 reply
		"\x1b[>0;95;0c", // DA2 reply
	}
	for _, in := range cases {
		events := New().FeedEvents([]byte(in))
		if got := textUnits(events); got != in {
			t.Errorf("%q: typed text = %q", in, got)
		}
	}
}

func TestFocusEvents(t *testing.T) {
	in := New().FeedEvents([]byte("\x1b[I"))
	if len(in) != 1 || in[0].Kind != EventFocus || !in[0].Focus {
		t.Fatalf("CSI I = %+v, want one focused FOCUS_EVENT", in)
	}
	out := New().FeedEvents([]byte("\x1b[O"))
	if len(out) != 1 || out[0].Kind != EventFocus || out[0].Focus {
		t.Fatalf("CSI O = %+v, want one unfocused FOCUS_EVENT", out)
	}
	// A parameterised CSI I is CHT, not focus.
	tab := New().FeedEvents([]byte("\x1b[5I"))
	if got := onlyKind(tab, EventKey); len(got) != 2 || got[0].VKey != VKTab {
		t.Fatalf("CSI 5 I = %+v, want a Tab down/up pair", tab)
	}
}

func TestOSCReplyAlsoEntersTypedStream(t *testing.T) {
	const in = "\x1b]11;rgb:1111/2222/3333\x07"
	if keys := New().Feed([]byte(in)); len(keys) != 0 {
		t.Fatalf("OSC leaked legacy keys: %+v", keys)
	}
	if got := textUnits(New().FeedEvents([]byte(in))); got != in {
		t.Fatalf("typed OSC text = %q, want %q", got, in)
	}
}

func TestSGRMousePressMotionRelease(t *testing.T) {
	p := New()
	press := onlyKind(p.FeedEvents([]byte("\x1b[<0;10;5M")), EventMouse)
	if len(press) != 1 {
		t.Fatalf("press events = %+v", press)
	}
	m := press[0].Mouse
	if m.X != 9 || m.Y != 4 || m.Buttons != MouseButton1 || m.Flags != 0 || m.Raw != "\x1b[<0;10;5M" {
		t.Fatalf("press = %+v, want left at (9,4) with raw report", m)
	}

	motion := onlyKind(p.FeedEvents([]byte("\x1b[<32;11;5M")), EventMouse)
	if len(motion) != 1 {
		t.Fatalf("motion events = %+v", motion)
	}
	m = motion[0].Mouse
	if m.X != 10 || m.Y != 4 || m.Buttons != MouseButton1 || m.Flags != MouseMoved {
		t.Fatalf("motion = %+v, want moved left-button state preserved", m)
	}

	release := onlyKind(p.FeedEvents([]byte("\x1b[<0;10;5m")), EventMouse)
	if len(release) != 1 {
		t.Fatalf("release events = %+v", release)
	}
	if m = release[0].Mouse; m.Buttons != 0 || m.Flags != 0 {
		t.Fatalf("release = %+v, want button state cleared", m)
	}
}

func TestSGRMouseModifiersAndWheel(t *testing.T) {
	p := New()
	ctrl := onlyKind(p.FeedEvents([]byte("\x1b[<16;1;1M")), EventMouse)
	if len(ctrl) != 1 || ctrl[0].Mouse.Mods != LeftCtrlPressed {
		t.Fatalf("ctrl press = %+v, want LEFT_CTRL_PRESSED", ctrl)
	}

	wheel := onlyKind(p.FeedEvents([]byte("\x1b[<64;3;4M")), EventMouse)
	if len(wheel) != 1 {
		t.Fatalf("wheel events = %+v", wheel)
	}
	m := wheel[0].Mouse
	if m.Flags != MouseWheeled || m.Buttons != uint32(MouseWheelStep)<<16 || m.X != 2 || m.Y != 3 {
		t.Fatalf("wheel = %+v, want +120 wheel at (2,3)", m)
	}
	down := onlyKind(p.FeedEvents([]byte("\x1b[<65;3;4M")), EventMouse)
	if len(down) != 1 || down[0].Mouse.Buttons != uint32((1<<16)-MouseWheelStep)<<16 {
		t.Fatalf("wheel down = %+v, want -120", down)
	}
}

func TestVTInputPassesThroughKeySequences(t *testing.T) {
	p := New()
	p.SetVTInput(true)
	if keys := p.Feed([]byte("\x1b[A")); len(keys) != 0 {
		t.Fatalf("VT-input arrow leaked legacy keys: %+v", keys)
	}
	if got := textUnits(p.FeedEvents([]byte("\x1b[A"))); got != "\x1b[A" {
		t.Fatalf("VT-input arrow text = %q, want raw CSI A", got)
	}
	p2 := New()
	p2.SetVTInput(true)
	if got := textUnits(p2.FeedEvents([]byte("\x1b[1;5C"))); got != "\x1b[1;5C" {
		t.Fatalf("VT-input modified arrow text = %q", got)
	}
	p3 := New()
	p3.SetVTInput(true)
	if got := textUnits(p3.FeedEvents([]byte("\x1bOP"))); got != "\x1bOP" {
		t.Fatalf("VT-input SS3 text = %q", got)
	}
	p4 := New()
	p4.SetVTInput(true)
	if got := textUnits(p4.FeedEvents([]byte("\x1b[5I"))); got != "\x1b[5I" {
		t.Fatalf("VT-input CHT text = %q", got)
	}
}

func TestWin32RecordCarriesFlag(t *testing.T) {
	events := New().FeedEvents([]byte("\x1b[65;50;97;1;0;1_"))
	if len(events) != 1 || events[0].Kind != EventKey || !events[0].Win32 || events[0].Char != 'a' {
		t.Fatalf("win32 event = %+v, want one flagged key", events)
	}
}

func TestEscCharAltKeyAndVTInputText(t *testing.T) {
	// Default: ESC+char is Alt+char (letter keys carry their VK, like OpenConsole).
	alt := New().Feed([]byte("\x1ba"))
	if len(alt) != 2 || alt[0].Char != 'a' || alt[0].Mods != LeftAltPressed || alt[0].VKey != 'A' {
		t.Fatalf("ESC a = %+v, want Alt+a down/up", alt)
	}
	ctrl := New().Feed([]byte("\x1b\x01"))
	if len(ctrl) != 2 || ctrl[0].Char != 0x01 || ctrl[0].Mods != LeftAltPressed|LeftCtrlPressed || ctrl[0].VKey != 'A' {
		t.Fatalf("ESC C0 = %+v, want Alt+Ctrl+0x01", ctrl)
	}

	// ENABLE_VIRTUAL_TERMINAL_INPUT: the raw bytes go back to the app instead.
	p := New()
	p.SetVTInput(true)
	if keys := p.Feed([]byte("\x1ba")); len(keys) != 0 {
		t.Fatalf("VT-input ESC a leaked legacy keys: %+v", keys)
	}
	if got := textUnits(p.FeedEvents([]byte("\x1ba"))); got != "\x1ba" {
		t.Fatalf("VT-input ESC a text = %q, want raw bytes", got)
	}
}

// TestEscControlChords pins OpenConsole's _DoControlCharacter results for Alt/Alt+Ctrl chords (InputEngineTest AltBackspace/AltCtrlD).
func TestEscControlChords(t *testing.T) {
	cases := []struct {
		in   string
		want KeyEvent
	}{
		{"\x1b\x7f", KeyEvent{VKey: VKBack, Char: 0x08, Mods: LeftAltPressed}},                   // Alt+Backspace
		{"\x1b\x08", KeyEvent{VKey: VKBack, Char: 0x7f, Mods: LeftAltPressed | LeftCtrlPressed}}, // Ctrl+Alt+Backspace
		{"\x1b\x04", KeyEvent{VKey: 'D', Char: 0x04, Mods: LeftAltPressed | LeftCtrlPressed}},    // Alt+Ctrl+D
		{"\x1b\r", KeyEvent{VKey: VKReturn, Char: 0x0d, Mods: LeftAltPressed}},                   // Alt+Enter
		{"\x1b\t", KeyEvent{VKey: VKTab, Char: 0x09, Mods: LeftAltPressed}},                      // Alt+Tab
	}
	for _, c := range cases {
		ev := New().Feed([]byte(c.in))
		if len(ev) != 2 || !ev[0].Down || ev[0].VKey != c.want.VKey || ev[0].Char != c.want.Char || ev[0].Mods != c.want.Mods {
			t.Errorf("%q: got %+v want down %+v", c.in, ev, c.want)
		}
	}
}

// textUnits16 flattens the down-half UTF-16 units of the key events a text run expands into.
func textUnits16(events []Event) []uint16 {
	out := make([]uint16, 0, len(events)/2)
	for _, ev := range events {
		if ev.Kind == EventKey && ev.Down {
			out = append(out, ev.Char)
		}
	}
	return out
}

func TestOSCUTF8PayloadDecodesToUnits(t *testing.T) {
	events := New().FeedEvents([]byte("\x1b]11;中\x07"))
	units := textUnits16(events)
	found := false
	for _, u := range units {
		if u == 0x4E2D { // 中
			found = true
		}
		if u == 0xE4 || u == 0xB8 || u == 0xAD {
			t.Fatalf("UTF-8 bytes leaked as units: %v", units)
		}
	}
	if !found {
		t.Fatalf("decoded units %v lack U+4E2D", units)
	}
}

func TestFocusAndMouseRecordLayout(t *testing.T) {
	focus := FocusRecord(true)
	if focus[0] != FocusEventType || focus[4] != 1 {
		t.Fatalf("focus record = % x", focus)
	}
	mouse := MouseRecord(MouseEvent{X: 10, Y: 20, Buttons: 1, Mods: LeftCtrlPressed, Flags: MouseMoved})
	if mouse[0] != MouseEventType {
		t.Fatalf("mouse EventType = 0x%x", mouse[0])
	}
	if mouse[4] != 10 || mouse[6] != 20 {
		t.Fatalf("mouse coord = % x", mouse[4:8])
	}
	if mouse[8] != 1 || mouse[12] != byte(LeftCtrlPressed) || mouse[16] != byte(MouseMoved) {
		t.Fatalf("mouse payload = % x", mouse)
	}
	if e := (Event{Kind: EventFocus, Focus: true}); e.InputRecord()[0] != FocusEventType {
		t.Fatalf("Event.InputRecord did not dispatch focus")
	}
}
