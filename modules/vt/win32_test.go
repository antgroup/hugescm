package vt

import (
	"testing"
)

// win32_test.go ports ghostty's win32-input-mode vectors onto the modules/vt encoder.

func win32Ctx() EncodeContext { return EncodeContext{Win32Input: true} }

func win32Case(t *testing.T, name string, ev KeyEvent, want string) {
	t.Helper()
	if got := string(enc(ev, win32Ctx())); got != want {
		t.Errorf("%s\n got %q\nwant %q", name, got, want)
	}
}

func TestWin32LettersAndModifiers(t *testing.T) {
	cases := []struct {
		name string
		ev   KeyEvent
		want string
	}{
		{"a", KeyEvent{Key: CharKey('a'), Text: "a"}, "\x1b[65;30;97;1;0;1_"},
		{"a release", KeyEvent{Action: KeyRelease, Key: CharKey('a')}, "\x1b[65;30;97;0;0;1_"},
		{"z", KeyEvent{Key: CharKey('z'), Text: "z"}, "\x1b[90;44;122;1;0;1_"},
		{"shift+a", KeyEvent{Key: CharKey('a'), Mods: ModShift, Text: "A"}, "\x1b[65;30;65;1;16;1_"},
		{"ctrl+a", KeyEvent{Key: CharKey('a'), Mods: ModCtrl}, "\x1b[65;30;1;1;8;1_"},
		{"ctrl+a text", KeyEvent{Key: CharKey('a'), Mods: ModCtrl, Text: "\x01"}, "\x1b[65;30;1;1;8;1_"},
		{"ctrl+shift+a", KeyEvent{Key: CharKey('a'), Mods: ModCtrl | ModShift}, "\x1b[65;30;1;1;24;1_"},
		{"right ctrl+a", KeyEvent{Key: CharKey('a'), Mods: ModCtrl, RightCtrl: true}, "\x1b[65;30;1;1;4;1_"},
		{"alt+a", KeyEvent{Key: CharKey('a'), Mods: ModAlt, Text: "a"}, "\x1b[65;30;97;1;2;1_"},
		{"alt+a release", KeyEvent{Action: KeyRelease, Key: CharKey('a'), Mods: ModAlt}, "\x1b[65;30;0;0;2;1_"},
		{"alt+shift+a", KeyEvent{Key: CharKey('a'), Mods: ModAlt | ModShift, Text: "A"}, "\x1b[65;30;65;1;18;1_"},
		{"right alt+a", KeyEvent{Key: CharKey('a'), Mods: ModAlt, RightAlt: true, Text: "a"}, "\x1b[65;30;97;1;1;1_"},
		{"ctrl+alt+a", KeyEvent{Key: CharKey('a'), Mods: ModCtrl | ModAlt}, "\x1b[65;30;0;1;10;1_"},
		{"caps+a", KeyEvent{Key: CharKey('a'), Mods: ModCapsLock, Text: "A"}, "\x1b[65;30;65;1;128;1_"},
		{"caps+shift+a", KeyEvent{Key: CharKey('a'), Mods: ModCapsLock | ModShift, Text: "a"}, "\x1b[65;30;97;1;144;1_"},
		{"numlock+a", KeyEvent{Key: CharKey('a'), Mods: ModNumLock, Text: "a"}, "\x1b[65;30;97;1;32;1_"},
	}
	for _, c := range cases {
		win32Case(t, c.name, c.ev, c.want)
	}
}

func TestWin32DigitsAndPunctuation(t *testing.T) {
	cases := []struct {
		name string
		ev   KeyEvent
		want string
	}{
		{"1", KeyEvent{Key: CharKey('1'), Text: "1"}, "\x1b[49;2;49;1;0;1_"},
		{"shift+1", KeyEvent{Key: CharKey('1'), Mods: ModShift, Text: "!"}, "\x1b[49;2;33;1;16;1_"},
		{"ctrl+1", KeyEvent{Key: CharKey('1'), Mods: ModCtrl}, "\x1b[49;2;0;1;8;1_"},
		{"ctrl+shift+2", KeyEvent{Key: CharKey('2'), Mods: ModCtrl | ModShift}, "\x1b[50;3;0;1;24;1_"},
		{"ctrl+shift+6", KeyEvent{Key: CharKey('6'), Mods: ModCtrl | ModShift}, "\x1b[54;7;30;1;24;1_"},
		{"minus", KeyEvent{Key: CharKey('-'), Text: "-"}, "\x1b[189;12;45;1;0;1_"},
		{"ctrl+minus", KeyEvent{Key: CharKey('-'), Mods: ModCtrl}, "\x1b[189;12;0;1;8;1_"},
		{"ctrl+shift+minus", KeyEvent{Key: CharKey('-'), Mods: ModCtrl | ModShift}, "\x1b[189;12;31;1;24;1_"},
		{"[", KeyEvent{Key: CharKey('['), Text: "["}, "\x1b[219;26;91;1;0;1_"},
		{"ctrl+[", KeyEvent{Key: CharKey('['), Mods: ModCtrl}, "\x1b[219;26;27;1;8;1_"},
		{"alt+[", KeyEvent{Key: CharKey('['), Mods: ModAlt, Text: "["}, "\x1b[219;26;91;1;2;1_"},
		{"ctrl+backslash", KeyEvent{Key: CharKey('\\'), Mods: ModCtrl}, "\x1b[220;43;28;1;8;1_"},
		{"ctrl+]", KeyEvent{Key: CharKey(']'), Mods: ModCtrl}, "\x1b[221;27;29;1;8;1_"},
		{"quote", KeyEvent{Key: CharKey('\''), Text: "'"}, "\x1b[222;40;39;1;0;1_"},
		{"shift+quote", KeyEvent{Key: CharKey('\''), Mods: ModShift, Text: "\""}, "\x1b[222;40;34;1;16;1_"},
		{"backquote", KeyEvent{Key: CharKey('`'), Text: "`"}, "\x1b[192;41;96;1;0;1_"},
		{"semicolon", KeyEvent{Key: CharKey(';'), Text: ";"}, "\x1b[186;39;59;1;0;1_"},
		{"slash", KeyEvent{Key: CharKey('/'), Text: "/"}, "\x1b[191;53;47;1;0;1_"},
		{"comma", KeyEvent{Key: CharKey(','), Text: ","}, "\x1b[188;51;44;1;0;1_"},
		{"period", KeyEvent{Key: CharKey('.'), Text: "."}, "\x1b[190;52;46;1;0;1_"},
		{"equal", KeyEvent{Key: CharKey('='), Text: "="}, "\x1b[187;13;61;1;0;1_"},
	}
	for _, c := range cases {
		win32Case(t, c.name, c.ev, c.want)
	}
}

func TestWin32ControlKeys(t *testing.T) {
	cases := []struct {
		name string
		ev   KeyEvent
		want string
	}{
		{"enter", KeyEvent{Key: Enter, Text: "\r"}, "\x1b[13;28;13;1;0;1_"},
		{"enter release", KeyEvent{Action: KeyRelease, Key: Enter}, "\x1b[13;28;13;0;0;1_"},
		{"ctrl+enter", KeyEvent{Key: Enter, Mods: ModCtrl}, "\x1b[13;28;10;1;8;1_"},
		{"right ctrl+enter", KeyEvent{Key: Enter, Mods: ModCtrl, RightCtrl: true}, "\x1b[13;28;10;1;4;1_"},
		{"shift+enter", KeyEvent{Key: Enter, Mods: ModShift}, "\x1b[13;28;13;1;16;1_"},
		{"ctrl+shift+enter", KeyEvent{Key: Enter, Mods: ModCtrl | ModShift}, "\x1b[13;28;0;1;24;1_"},
		{"ctrl+alt+enter", KeyEvent{Key: Enter, Mods: ModCtrl | ModAlt}, "\x1b[13;28;0;1;10;1_"},
		{"caps+shift+enter", KeyEvent{Key: Enter, Mods: ModCapsLock | ModShift}, "\x1b[13;28;13;1;144;1_"},
		{"numpad enter", KeyEvent{Key: NumpadKey(NumpadEnter)}, "\x1b[13;28;13;1;256;1_"},
		{"ctrl+numpad enter", KeyEvent{Key: NumpadKey(NumpadEnter), Mods: ModCtrl}, "\x1b[13;28;10;1;264;1_"},
		{"shift+numpad enter", KeyEvent{Key: NumpadKey(NumpadEnter), Mods: ModShift}, "\x1b[13;28;13;1;272;1_"},
		{"ctrl+shift+numpad enter", KeyEvent{Key: NumpadKey(NumpadEnter), Mods: ModCtrl | ModShift}, "\x1b[13;28;0;1;280;1_"},
		{"ctrl+alt+numpad enter", KeyEvent{Key: NumpadKey(NumpadEnter), Mods: ModCtrl | ModAlt}, "\x1b[13;28;0;1;266;1_"},
		{"tab", KeyEvent{Key: Tab, Text: "\t"}, "\x1b[9;15;9;1;0;1_"},
		{"shift+tab", KeyEvent{Key: Tab, Mods: ModShift}, "\x1b[9;15;9;1;16;1_"},
		{"ctrl+tab", KeyEvent{Key: Tab, Mods: ModCtrl}, "\x1b[9;15;0;1;8;1_"},
		{"ctrl+shift+tab", KeyEvent{Key: Tab, Mods: ModCtrl | ModShift}, "\x1b[9;15;0;1;24;1_"},
		{"escape", KeyEvent{Key: Escape, Text: "\x1b"}, "\x1b[27;1;27;1;0;1_"},
		{"escape release", KeyEvent{Action: KeyRelease, Key: Escape}, "\x1b[27;1;27;0;0;1_"},
		{"shift+escape", KeyEvent{Key: Escape, Mods: ModShift}, "\x1b[27;1;27;1;16;1_"},
		{"backspace", KeyEvent{Key: Backspace, Text: "\x7f"}, "\x1b[8;14;8;1;0;1_"},
		{"shift+backspace", KeyEvent{Key: Backspace, Mods: ModShift}, "\x1b[8;14;8;1;16;1_"},
		{"ctrl+backspace", KeyEvent{Key: Backspace, Mods: ModCtrl}, "\x1b[8;14;127;1;8;1_"},
		{"ctrl+shift+backspace", KeyEvent{Key: Backspace, Mods: ModCtrl | ModShift}, "\x1b[8;14;0;1;24;1_"},
		{"alt+backspace", KeyEvent{Key: Backspace, Mods: ModAlt}, "\x1b[8;14;8;1;2;1_"},
		{"alt+backspace release", KeyEvent{Action: KeyRelease, Key: Backspace, Mods: ModAlt}, "\x1b[8;14;0;0;2;1_"},
		{"ctrl+alt+backspace", KeyEvent{Key: Backspace, Mods: ModCtrl | ModAlt}, "\x1b[8;14;0;1;10;1_"},
		{"space", KeyEvent{Key: CharKey(' '), Text: " "}, "\x1b[32;57;32;1;0;1_"},
		{"shift+space", KeyEvent{Key: CharKey(' '), Mods: ModShift, Text: " "}, "\x1b[32;57;32;1;16;1_"},
		{"ctrl+space", KeyEvent{Key: CharKey(' '), Mods: ModCtrl}, "\x1b[32;57;32;1;8;1_"},
		{"ctrl+shift+space", KeyEvent{Key: CharKey(' '), Mods: ModCtrl | ModShift}, "\x1b[32;57;0;1;24;1_"},
	}
	for _, c := range cases {
		win32Case(t, c.name, c.ev, c.want)
	}
}

func TestWin32NavigationFunctionAndLocks(t *testing.T) {
	cases := []struct {
		name string
		ev   KeyEvent
		want string
	}{
		{"up", KeyEvent{Key: Up}, "\x1b[38;72;0;1;256;1_"},
		{"up release", KeyEvent{Action: KeyRelease, Key: Up}, "\x1b[38;72;0;0;256;1_"},
		{"down", KeyEvent{Key: Down}, "\x1b[40;80;0;1;256;1_"},
		{"left", KeyEvent{Key: Left}, "\x1b[37;75;0;1;256;1_"},
		{"right", KeyEvent{Key: Right}, "\x1b[39;77;0;1;256;1_"},
		{"ctrl+up", KeyEvent{Key: Up, Mods: ModCtrl}, "\x1b[38;72;0;1;264;1_"},
		{"shift+left", KeyEvent{Key: Left, Mods: ModShift}, "\x1b[37;75;0;1;272;1_"},
		{"alt+right", KeyEvent{Key: Right, Mods: ModAlt}, "\x1b[39;77;0;1;258;1_"},
		{"insert", KeyEvent{Key: Insert}, "\x1b[45;82;0;1;256;1_"},
		{"delete", KeyEvent{Key: Delete}, "\x1b[46;83;0;1;256;1_"},
		{"home", KeyEvent{Key: Home}, "\x1b[36;71;0;1;256;1_"},
		{"end", KeyEvent{Key: End}, "\x1b[35;79;0;1;256;1_"},
		{"page up", KeyEvent{Key: PageUp}, "\x1b[33;73;0;1;256;1_"},
		{"page down", KeyEvent{Key: PageDown}, "\x1b[34;81;0;1;256;1_"},
		{"context menu", KeyEvent{Key: ContextMenu}, "\x1b[93;93;0;1;256;1_"},
		{"f1", KeyEvent{Key: FuncKey(1)}, "\x1b[112;59;0;1;0;1_"},
		{"f2", KeyEvent{Key: FuncKey(2)}, "\x1b[113;60;0;1;0;1_"},
		{"f5", KeyEvent{Key: FuncKey(5)}, "\x1b[116;63;0;1;0;1_"},
		{"f10", KeyEvent{Key: FuncKey(10)}, "\x1b[121;68;0;1;0;1_"},
		{"f12", KeyEvent{Key: FuncKey(12)}, "\x1b[123;88;0;1;0;1_"},
		{"f13", KeyEvent{Key: FuncKey(13)}, "\x1b[124;100;0;1;0;1_"},
		{"shift+f1", KeyEvent{Key: FuncKey(1), Mods: ModShift}, "\x1b[112;59;0;1;16;1_"},
		{"ctrl+f5", KeyEvent{Key: FuncKey(5), Mods: ModCtrl}, "\x1b[116;63;0;1;8;1_"},
		{"pause", KeyEvent{Key: Pause}, "\x1b[19;69;0;1;0;1_"},
		{"ctrl+pause", KeyEvent{Key: Pause, Mods: ModCtrl}, "\x1b[3;70;3;1;264;1_"},
		{"ctrl+pause release", KeyEvent{Action: KeyRelease, Key: Pause, Mods: ModCtrl}, "\x1b[3;70;3;0;264;1_"},
		{"right ctrl+pause release", KeyEvent{Action: KeyRelease, Key: Pause, Mods: ModCtrl, RightCtrl: true}, "\x1b[3;70;3;0;260;1_"},
		{"ctrl+alt+pause", KeyEvent{Key: Pause, Mods: ModCtrl | ModAlt}, "\x1b[3;70;0;1;266;1_"},
		{"shift left", KeyEvent{Key: ShiftLeft, Mods: ModShift}, "\x1b[16;42;0;1;16;1_"},
		{"shift left release", KeyEvent{Action: KeyRelease, Key: ShiftLeft}, "\x1b[16;42;0;0;0;1_"},
		{"shift left release with mods", KeyEvent{Action: KeyRelease, Key: ShiftLeft, Mods: ModShift}, "\x1b[16;42;0;0;0;1_"},
		{"shift right", KeyEvent{Key: ShiftRight, Mods: ModShift}, "\x1b[16;54;0;1;16;1_"},
		{"control left", KeyEvent{Key: ControlLeft, Mods: ModCtrl}, "\x1b[17;29;0;1;8;1_"},
		{"control left release", KeyEvent{Action: KeyRelease, Key: ControlLeft}, "\x1b[17;29;0;0;0;1_"},
		{"control right", KeyEvent{Key: ControlRight, Mods: ModCtrl}, "\x1b[17;29;0;1;260;1_"},
		{"control right release", KeyEvent{Action: KeyRelease, Key: ControlRight, Mods: ModCtrl}, "\x1b[17;29;0;0;256;1_"},
		{"alt left", KeyEvent{Key: AltLeft, Mods: ModAlt}, "\x1b[18;56;0;1;2;1_"},
		{"alt left release", KeyEvent{Action: KeyRelease, Key: AltLeft}, "\x1b[18;56;0;0;0;1_"},
		{"alt right", KeyEvent{Key: AltRight, Mods: ModAlt, RightAlt: true}, "\x1b[18;56;0;1;257;1_"},
		{"alt right release", KeyEvent{Action: KeyRelease, Key: AltRight}, "\x1b[18;56;0;0;256;1_"},
		{"shift while ctrl", KeyEvent{Key: ShiftLeft, Mods: ModCtrl | ModShift}, "\x1b[16;42;0;1;24;1_"},
		{"shift release while ctrl", KeyEvent{Action: KeyRelease, Key: ShiftLeft, Mods: ModCtrl}, "\x1b[16;42;0;0;8;1_"},
		{"meta left", KeyEvent{Key: SuperLeft, Mods: ModSuper}, "\x1b[91;91;0;1;256;1_"},
		{"meta left release", KeyEvent{Action: KeyRelease, Key: SuperLeft}, "\x1b[91;91;0;0;256;1_"},
		{"caps lock", KeyEvent{Key: CapsLock, Mods: ModCapsLock}, "\x1b[20;58;0;1;128;1_"},
		{"caps lock release", KeyEvent{Key: CapsLock}, "\x1b[20;58;0;1;0;1_"},
		{"num lock", KeyEvent{Key: NumLock, Mods: ModNumLock}, "\x1b[144;69;0;1;288;1_"},
		{"num lock release", KeyEvent{Key: NumLock}, "\x1b[144;69;0;1;256;1_"},
	}
	for _, c := range cases {
		win32Case(t, c.name, c.ev, c.want)
	}
}

func TestWin32Keypad(t *testing.T) {
	num := ModNumLock
	cases := []struct {
		name string
		ev   KeyEvent
		want string
	}{
		{"numpad 0 off", KeyEvent{Key: NumpadKey(Numpad0)}, "\x1b[45;82;0;1;0;1_"},
		{"numpad 1 off", KeyEvent{Key: NumpadKey(Numpad1)}, "\x1b[35;79;0;1;0;1_"},
		{"numpad 5 off", KeyEvent{Key: NumpadKey(Numpad5)}, "\x1b[12;76;0;1;0;1_"},
		{"numpad 8 off", KeyEvent{Key: NumpadKey(Numpad8)}, "\x1b[38;72;0;1;0;1_"},
		{"numpad decimal off", KeyEvent{Key: NumpadKey(NumpadDecimal)}, "\x1b[46;83;0;1;0;1_"},
		{"numpad add", KeyEvent{Key: NumpadKey(NumpadAdd), Text: "+"}, "\x1b[107;78;43;1;0;1_"},
		{"numpad subtract", KeyEvent{Key: NumpadKey(NumpadSubtract), Text: "-"}, "\x1b[109;74;45;1;0;1_"},
		{"numpad multiply", KeyEvent{Key: NumpadKey(NumpadMultiply), Text: "*"}, "\x1b[106;55;42;1;0;1_"},
		{"numpad divide", KeyEvent{Key: NumpadKey(NumpadDivide), Text: "/"}, "\x1b[111;53;47;1;256;1_"},
		{"numpad equal", KeyEvent{Key: NumpadKey(NumpadEqual)}, "\x1b[12;89;0;1;0;1_"},
		{"numpad 0", KeyEvent{Key: NumpadKey(Numpad0), Mods: num, Text: "0"}, "\x1b[96;82;48;1;32;1_"},
		{"numpad 0 release", KeyEvent{Action: KeyRelease, Key: NumpadKey(Numpad0), Mods: num}, "\x1b[96;82;48;0;32;1_"},
		{"numpad 5", KeyEvent{Key: NumpadKey(Numpad5), Mods: num, Text: "5"}, "\x1b[101;76;53;1;32;1_"},
		{"numpad decimal", KeyEvent{Key: NumpadKey(NumpadDecimal), Mods: num, Text: "."}, "\x1b[110;83;46;1;32;1_"},
		{"shift numpad 8", KeyEvent{Key: NumpadKey(Numpad8), Mods: num | ModShift}, "\x1b[38;72;0;1;32;1_"},
		{"ctrl numpad 8", KeyEvent{Key: NumpadKey(Numpad8), Mods: num | ModCtrl}, "\x1b[104;72;0;1;40;1_"},
		{"numpad 8 typed", KeyEvent{Key: NumpadKey(Numpad8), Text: "8"}, "\x1b[104;72;56;1;32;1_"},
		{"numpad 8 typed release", KeyEvent{Action: KeyRelease, Key: Key{Kind: KeyNumpad, Numpad: Numpad8, Char: '8'}}, "\x1b[104;72;56;0;32;1_"},
		{"shift numpad 8 typed", KeyEvent{Key: Key{Kind: KeyNumpad, Numpad: Numpad8, Char: '8'}, Mods: ModShift, Text: "8"}, "\x1b[104;72;56;1;48;1_"},
		{"numpad decimal comma", KeyEvent{Key: Key{Kind: KeyNumpad, Numpad: NumpadDecimal, Char: ','}, Text: ","}, "\x1b[110;83;44;1;32;1_"},
	}
	for _, c := range cases {
		win32Case(t, c.name, c.ev, c.want)
	}
}

func TestWin32RepeatSurrogateAndText(t *testing.T) {
	win32Case(t, "repeat", KeyEvent{Action: KeyRepeat, Key: CharKey('b'), Text: "b"}, "\x1b[66;48;98;1;0;1_")
	win32Case(t, "surrogate", KeyEvent{Key: CharKey('a'), Text: "\U0001F600"},
		"\x1b[65;30;55357;1;0;1_\x1b[65;30;56832;1;0;1_")
	win32Case(t, "surrogate release", KeyEvent{Action: KeyRelease, Key: Key{Kind: KeyChar, Char: 0x1F600}, Win32: Win32Key{Vk: 0x41, Scan: 0x1E}},
		"\x1b[65;30;0;0;0;1_")

	for _, c := range []struct {
		name string
		ev   KeyEvent
		want string
	}{
		{"ime text", KeyEvent{Text: "日本語"}, "日本語"},
		{"multi rune", KeyEvent{Key: CharKey('e'), Text: "é"}, "é"},
		{"enter composed", KeyEvent{Key: Enter, Text: "あ"}, "あ"},
		{"empty", KeyEvent{}, ""},
		{"keyless release", KeyEvent{Action: KeyRelease, Text: "日"}, ""},
		{"keyless control text", KeyEvent{Text: "\r"}, "\r"},
		{"non-us key", KeyEvent{Key: CharKey('日'), Text: "日"}, "日"},
	} {
		win32Case(t, c.name, c.ev, c.want)
	}

	composing := KeyEvent{Key: CharKey('a'), Text: "a", Composing: true}
	if got := enc(composing, win32Ctx()); got != nil {
		t.Fatalf("composing key encoded %q", got)
	}
}

func TestWin32NativeIdentity(t *testing.T) {
	ev := KeyEvent{Key: CharKey('日'), Text: "日", Win32: Win32Key{Vk: 0x45, Scan: 0x12}}
	win32Case(t, "native vk", ev, "\x1b[69;18;26085;1;0;1_")

	ev = KeyEvent{Action: KeyRelease, Key: Key{Kind: KeyChar, Char: 0x1F600}, Win32: Win32Key{Vk: 0x41, Scan: 0x1E}}
	win32Case(t, "native release", ev, "\x1b[65;30;0;0;0;1_")

	ev = KeyEvent{Key: Key{Kind: KeyNone}, Text: "8", Win32: Win32Key{Vk: 0x68, Scan: 0x48}}
	win32Case(t, "native keyless", ev, "\x1b[104;72;56;1;0;1_")
}

func TestWin32KeyFor(t *testing.T) {
	cases := []struct {
		key  Key
		mods Modifiers
		want Win32Key
		ok   bool
	}{
		{CharKey('a'), 0, Win32Key{Vk: 0x41, Scan: 0x1E}, true},
		{CharKey('1'), 0, Win32Key{Vk: 0x31, Scan: 0x02}, true},
		{CharKey('-'), 0, Win32Key{Vk: 0xBD, Scan: 0x0C}, true},
		{CharKey(' '), 0, Win32Key{Vk: 0x20, Scan: 0x39}, true},
		{CharKey('日'), 0, Win32Key{}, false},
		{Enter, 0, Win32Key{Vk: 0x0D, Scan: 0x1C}, true},
		{Pause, ModCtrl, Win32Key{Vk: 0x03, Scan: 0xE046}, true},
		{Pause, 0, Win32Key{Vk: 0x13, Scan: 0x45}, true},
	}
	for _, c := range cases {
		got, ok := Win32KeyFor(c.key, c.mods)
		if ok != c.ok || got != c.want {
			t.Errorf("Win32KeyFor(%v, %v) = %+v,%v want %+v,%v", c.key, c.mods, got, ok, c.want, c.ok)
		}
	}
}

func TestWin32KittyPrecedence(t *testing.T) {
	flags := KittyDisambiguate | KittyReportEventTypes
	win32 := EncodeContext{Kitty: flags, Win32Input: true}
	plain := EncodeContext{Kitty: flags}
	for _, ev := range []KeyEvent{
		{Key: CharKey('a'), Text: "a"},
		{Action: KeyRelease, Key: CharKey('a')},
		{Key: Enter, Mods: ModCtrl},
		{Key: FuncKey(1)},
	} {
		got, want := enc(ev, win32), enc(ev, plain)
		if string(got) != string(want) {
			t.Errorf("kitty precedence for %+v: win32=%q kitty=%q", ev, got, want)
		}
	}
}
