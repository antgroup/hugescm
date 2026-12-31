package vt

import (
	"bytes"
	"sync"
	"testing"
	"time"
)

// key_test.go ports the reference key.rs unit tests verbatim onto the modules/vt key encoder. They drive [Encode] with a hand-built [KeyEvent] / [EncodeContext] directly (never through a Surface) and assert the exact bytes the encoder must emit; a few extra tests exercise the [Surface.Key] glue end-to-end via an output recorder. All non-ASCII literals use \U/\u escapes so the source is byte-unambiguous.

// enc runs the encoder with value args (addressing copies), so tests can pass function results directly without storing them into addressed locals.
func enc(ev KeyEvent, ctx EncodeContext) []byte {
	return Encode(&ev, &ctx)
}

func press(k Key) KeyEvent { return KeyEvent{Key: k} }

func withMods(k Key, mods Modifiers) KeyEvent { return KeyEvent{Key: k, Mods: mods} }

func legacy() EncodeContext            { return EncodeContext{AltIsMeta: true} }
func off() EncodeContext               { return EncodeContext{} } // alt_is_meta off
func kitty(f KittyFlags) EncodeContext { return EncodeContext{Kitty: f, AltIsMeta: true} }

func assertEq(t *testing.T, what string, got, want []byte) {
	t.Helper()
	if (want == nil) != (got == nil) || (want != nil && !bytes.Equal(got, want)) {
		t.Errorf("%s\n got %q\nwant %q", what, got, want)
	}
}

// --- plain char uses platform text ------------------------------------------

func TestShiftTabSendsBackTab(t *testing.T) {
	// kcbt (the XTGETTCAP table's Shift-Tab entry): the encoder must keep producing CSI Z regardless of app-cursor/kitty state — a regression here silently breaks back-tab in every TUI.
	assertEq(t, "shift+tab", enc(withMods(Tab, ModShift), legacy()), []byte("\x1b[Z"))
	assertEq(t, "shift+tab (kitty)", enc(withMods(Tab, ModShift), kitty(0)), []byte("\x1b[Z"))
}

func TestPlainCharUsesPlatformText(t *testing.T) {
	// The platform's text wins: shift, dead keys and non-Latin layouts all work.
	ev := KeyEvent{Key: CharKey('a'), Mods: ModShift, Text: "A"}
	assertEq(t, "shift+a uses platform 'A'",
		enc(ev, legacy()), []byte("A"))
}

// --- ctrl covers more than letters ------------------------------------------

func TestCtrlCoversMoreThanLetters(t *testing.T) {
	cases := []struct {
		c    rune
		want byte
	}{
		{'c', 0x03}, {'C', 0x03}, {' ', 0x00}, {'[', 0x1b}, {'\\', 0x1c},
		{']', 0x1d}, {'_', 0x1f}, {'/', 0x1f}, {'?', 0x7f},
	}
	for _, c := range cases {
		ev := withMods(CharKey(c.c), ModCtrl)
		assertEq(t, "ctrl+"+string(c.c), enc(ev, legacy()), []byte{c.want})
	}
}

// --- alt is meta when enabled ------------------------------------------------

func TestAltIsMetaWhenEnabled(t *testing.T) {
	ev := withMods(CharKey('d'), ModAlt)
	assertEq(t, "alt+d meta", enc(ev, legacy()), []byte{0x1b, 'd'})

	// With the policy off, the platform's text goes through (on macOS that inserts ∂, not ESC+d).
	ev2 := KeyEvent{Key: CharKey('d'), Mods: ModAlt, Text: "∂"}
	assertEq(t, "alt+d text (policy off)", enc(ev2, off()), []byte("∂"))
}

func TestConsumedAltIsNotMeta(t *testing.T) {
	// A layout where alt is part of typing the character: encoding meta would send ESC instead of the bracket the user typed.
	ev := KeyEvent{Key: CharKey('8'), Mods: ModAlt, ConsumedMods: ModAlt, Text: "["}
	assertEq(t, "consumed alt not meta", enc(ev, legacy()), []byte("["))
}

// --- arrows follow application cursor mode ----------------------------------

func TestArrowsFollowApplicationCursorMode(t *testing.T) {
	app := EncodeContext{AppCursor: true, AltIsMeta: true}
	assertEq(t, "up (no app cursor)", enc(press(Up), legacy()), []byte{0x1b, '[', 'A'})
	assertEq(t, "up (app cursor)", enc(press(Up), app), []byte{0x1b, 'O', 'A'})
}

func TestModifiedArrowsCarryTheModifier(t *testing.T) {
	cases := []struct {
		mods Modifiers
		want string
	}{
		{ModShift, "\x1b[1;2D"},
		{ModAlt, "\x1b[1;3D"},
		{ModCtrl, "\x1b[1;5D"},
		{ModCtrl | ModShift, "\x1b[1;6D"},
	}
	for _, c := range cases {
		ev := withMods(Left, c.mods)
		assertEq(t, "modified left "+c.want, enc(ev, legacy()), []byte(c.want))
	}
}

// --- modifier keys report only in kitty report-all ---------------------------

func TestModifierKeysReportOnlyInKittyReportAll(t *testing.T) {
	// Outside kitty report-all mode a bare modifier press encodes nothing.
	ev := KeyEvent{Key: ShiftLeft, Mods: ModShift}
	assertEq(t, "shift press, no kitty", enc(ev, EncodeContext{}), nil)

	all := EncodeContext{Kitty: KittyDisambiguate | KittyReportEventTypes | KittyReportAllAsEsc}
	assertEq(t, "shift press, report-all", enc(ev, all), []byte("\x1b[57441;2u"))

	rel := KeyEvent{Key: ShiftLeft, Action: KeyRelease}
	assertEq(t, "shift release, report-all", enc(rel, all), []byte("\x1b[57441;1:3u"))
}

// --- text-only events pass text through --------------------------------------

func TestTextOnlyEventsPassTextThrough(t *testing.T) {
	// Key == none: an input method commit carries text and no key.
	ev := KeyEvent{Text: "こん"}
	assertEq(t, "text-only commit", enc(ev, EncodeContext{}), []byte("こん"))
}

func TestComposingEncodesNothing(t *testing.T) {
	ev := KeyEvent{Key: CharKey('a'), Text: "a", Composing: true}
	assertEq(t, "composing emits nothing", enc(ev, legacy()), nil)
}

func TestReleaseOnlyWhenEventTypesAreRequested(t *testing.T) {
	ev := KeyEvent{Key: CharKey('a'), Action: KeyRelease}
	assertEq(t, "release, no event-types", enc(ev, legacy()), nil)

	ctx := kitty(KittyReportEventTypes)
	assertEq(t, "release, event-types", enc(ev, ctx), []byte("\x1b[97;1:3u"))
}

// --- kitty disambiguates only what legacy loses ------------------------------

func TestKittyDisambiguatesOnlyWhatLegacyLoses(t *testing.T) {
	ctx := kitty(KittyDisambiguate)

	// Escape and ctrl combos become CSI u.
	assertEq(t, "kitty escape", enc(press(Escape), ctx), []byte("\x1b[27u"))
	assertEq(t, "kitty ctrl+i", enc(withMods(CharKey('i'), ModCtrl), ctx), []byte("\x1b[105;5u"))

	// A plain text key still sends its text: disambiguation alone does not ask for everything as an escape sequence.
	ev := KeyEvent{Key: CharKey('a'), Text: "a"}
	assertEq(t, "kitty plain 'a' still text", enc(ev, ctx), []byte("a"))
}

func TestKittyReportsEveryKeyWhenAsked(t *testing.T) {
	ctx := kitty(KittyReportAllAsEsc)
	ev := KeyEvent{Key: CharKey('a'), Text: "a"}
	assertEq(t, "kitty-all 'a'", enc(ev, ctx), []byte("\x1b[97u"))
	assertEq(t, "kitty-all functional keeps legacy shape", enc(press(Left), ctx), []byte{0x1b, '[', 'D'})
}

func TestKittyRepeatCarriesTheEventType(t *testing.T) {
	ctx := kitty(KittyReportEventTypes)
	ev := KeyEvent{Key: Left, Action: KeyRepeat}
	assertEq(t, "kitty repeat left", enc(ev, ctx), []byte("\x1b[1;1:2D"))
}

// --- modifyOtherKeys ---------------------------------------------------------

func TestModifyOtherKeysReportsCtrlCombinations(t *testing.T) {
	ctx := EncodeContext{ModifyOtherKeys: 2, HasOtherKeys: true, AltIsMeta: true}
	ev := withMods(CharKey('i'), ModCtrl)
	assertEq(t, "mok ctrl+i", enc(ev, ctx), []byte("\x1b[27;5;105~"))

	// Unmodified keys are untouched by it.
	plain := KeyEvent{Key: CharKey('a'), Text: "a"}
	assertEq(t, "mok plain 'a' untouched", enc(plain, ctx), []byte("a"))
}

// --- super / shift-tab / function keys ---------------------------------------

func TestSuperIsNotTheTerminalsToSend(t *testing.T) {
	ev := withMods(CharKey('c'), ModSuper)
	assertEq(t, "super swallowed", enc(ev, legacy()), nil)
}

func TestShiftTabIsBackTab(t *testing.T) {
	ev := withMods(Tab, ModShift)
	assertEq(t, "shift+tab", enc(ev, legacy()), []byte{0x1b, '[', 'Z'})
}

func TestFunctionKeysSplitBetweenSs3AndTilde(t *testing.T) {
	assertEq(t, "F1 ss3", enc(press(FuncKey(1)), legacy()), []byte{0x1b, 'O', 'P'})
	assertEq(t, "F5 tilde", enc(press(FuncKey(5)), legacy()), []byte("\x1b[15~"))
	assertEq(t, "shift+F1", enc(withMods(FuncKey(1), ModShift), legacy()), []byte("\x1b[1;2P"))
}

func TestAppendEncodeMatchesEncode(t *testing.T) {
	contexts := []EncodeContext{
		{AltIsMeta: true},
		{Kitty: KittyDisambiguate | KittyReportEventTypes, AltIsMeta: true},
		{Win32Input: true, AltIsMeta: true},
	}
	events := []KeyEvent{
		{Key: CharKey('a'), Text: "a"},
		{Key: CharKey('a'), Mods: ModAlt, Text: "a"},
		{Key: CharKey('a'), Mods: ModAlt},
		{Key: CharKey('\u00e9'), Mods: ModAlt, Text: "\u00e9"},
		{Key: CharKey('a'), Mods: ModCtrl},
		{Key: CharKey('a'), Mods: ModShift, Text: "A"},
		{Key: Up},
		{Key: FuncKey(5)},
		{Key: CharKey('x'), Mods: ModCtrl | ModAlt},
		{Key: CharKey('\u00e9'), Text: "\u00e9"},
		{Key: CharKey('a'), Mods: ModSuper},
	}
	prefixes := [][]byte{nil, {1, 2, 3}}
	for _, ctx := range contexts {
		for _, ev := range events {
			want := Encode(&ev, &ctx)
			for _, prefix := range prefixes {
				dst := make([]byte, len(prefix), len(prefix)+8)
				copy(dst, prefix)
				got := AppendEncode(dst, &ev, &ctx)
				if want == nil {
					if got != nil {
						t.Fatalf("AppendEncode(%q, %+v, %+v) = %q, want nil", prefix, ev, ctx, got)
					}
					continue
				}
				full := append(append([]byte(nil), prefix...), want...)
				if !bytes.Equal(got, full) {
					t.Fatalf("AppendEncode(%q, %+v, %+v) = %q, want %q", prefix, ev, ctx, got, full)
				}
			}
		}
	}
}

// Surface.Key glue.

// outputTesterDelegate captures the bytes Surface.Key routes to the child (the non-pty sink → Output); one delegate records everything a session emits.
type outputTesterDelegate struct {
	DefaultSurfaceDelegate
	mu  sync.Mutex
	buf bytes.Buffer
}

func (d *outputTesterDelegate) Output(_ SurfaceID, b []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.buf.Write(b)
}

func (d *outputTesterDelegate) output() []byte {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]byte, d.buf.Len())
	copy(out, d.buf.Bytes())
	return out
}

func newKeySurface(t *testing.T, d *outputTesterDelegate) *Surface {
	t.Helper()
	e := NewEngine(d)
	s, err := e.CreateSurface(&SurfaceDesc{Cols: 80, Rows: 24, Scrollback: 1000})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	return s
}

func TestSurfaceKeyPlainCharSendsPlatformText(t *testing.T) {
	d := &outputTesterDelegate{}
	s := newKeySurface(t, d)
	ev := KeyEvent{Key: CharKey('A'), Text: "A"}
	if !s.Key(&ev) {
		t.Fatalf("Key should consume a plain char")
	}
	if got := d.output(); string(got) != "A" {
		t.Errorf("Surface.Key plain 'A' output %q, want \"A\"", got)
	}
}

func TestSurfaceKeyArrowFollowsAppCursorMode(t *testing.T) {
	d := &outputTesterDelegate{}
	s := newKeySurface(t, d)

	up := press(Up)
	s.Key(&up)
	if got := d.output(); !bytes.Equal(got, []byte{0x1b, '[', 'A'}) {
		t.Errorf("up (no app cursor) = %q, want \\x1b[A", got)
	}

	// Turn application cursor keys on (DECCKM, CSI ?1h).
	s.Inject([]byte("\x1b[?1h"))
	d.buf.Reset()
	up2 := press(Up)
	s.Key(&up2)
	if got := d.output(); !bytes.Equal(got, []byte{0x1b, 'O', 'A'}) {
		t.Errorf("up (app cursor) = %q, want \\x1bOA", got)
	}
}

func TestSurfaceKeyCtrlC(t *testing.T) {
	d := &outputTesterDelegate{}
	s := newKeySurface(t, d)
	ev := withMods(CharKey('c'), ModCtrl)
	if !s.Key(&ev) {
		t.Fatalf("ctrl+c should be consumed")
	}
	if got := d.output(); !bytes.Equal(got, []byte{0x03}) {
		t.Errorf("ctrl+c = %v, want [0x03]", got)
	}
}

func TestSurfaceKeySwallowedModifierReturnsFalse(t *testing.T) {
	d := &outputTesterDelegate{}
	s := newKeySurface(t, d)
	// A bare shift press with no kitty report-all: nothing to send.
	ev := KeyEvent{Key: ShiftLeft, Mods: ModShift}
	if s.Key(&ev) {
		t.Errorf("bare shift should not be consumed (no kitty report-all)")
	}
	if got := d.output(); len(got) != 0 {
		t.Errorf("bare shift emitted %q, want nothing", got)
	}
}

// --- kitty alternate keys / associated text -----------------------------------
// Rio d2400983c3's key.rs tests ported onto the flags-4/16 encoder arms; the
// shape cross-checks against ghostty key_encode.zig ("report alternates colon"
// et al.). Rio never reports the base-layout key and gates text on report-all,
// and this encoder follows both; our mods param is the effective (post-
// consumed) set, so a couple of expectations differ from rio's full-mods ones.

// yaziCtx is what yazi pushes: disambiguate, report all, alternate keys and
// associated text (kitty wire flags 1|8|16).
func yaziCtx() EncodeContext {
	return kitty(KittyDisambiguate | KittyReportAllAsEsc | KittyReportAlternateKeys | KittyReportAssociatedText)
}

func typed(k Key, mods Modifiers, text string) KeyEvent {
	return KeyEvent{Key: k, Mods: mods, Text: text}
}

func TestAlternateKeyReportsTheShiftedCharacter(t *testing.T) {
	ctx := kitty(KittyReportAllAsEsc | KittyReportAlternateKeys)
	// The kitty spec's own example: shift+a.
	assertEq(t, "shift+a", enc(typed(CharKey('a'), ModShift, "A"), ctx), []byte("\x1b[97:65;2u"))
	// A symbol shift produces on the same key: `1` gives `!`.
	assertEq(t, "shift+1", enc(typed(CharKey('1'), ModShift, "!"), ctx), []byte("\x1b[49:33;2u"))
	// ghostty's "report alternates colon (shift+';')" with text armed too.
	assertEq(t, "shift+; with text", enc(typed(CharKey(';'), ModShift, ":"), yaziCtx()), []byte("\x1b[59:58;2;58u"))
}

func TestAlternateKeyNeedsShiftAndADifferentCharacter(t *testing.T) {
	ctx := kitty(KittyReportAllAsEsc | KittyReportAlternateKeys)
	assertEq(t, "plain a has no shifted key", enc(typed(CharKey('a'), 0, "a"), ctx), []byte("\x1b[97u"))
	// ctrl+shift+a produces no text, so there is no shifted key to add.
	assertEq(t, "ctrl+shift+a", enc(typed(CharKey('a'), ModShift|ModCtrl, ""), ctx), []byte("\x1b[97;6u"))
}

func TestAlternateKeyIsOnlyWhatShiftAloneMakes(t *testing.T) {
	ctx := kitty(KittyReportAllAsEsc | KittyReportAlternateKeys)
	// alt+shift+g types a dead-key glyph, not g's shifted key.
	assertEq(t, "alt+shift+g", enc(typed(CharKey('g'), ModShift|ModAlt, "\u02dd"), ctx), []byte("\x1b[103;4u"))
	// Same when the platform marks alt as spent on the text: alt still blocks.
	ev := typed(CharKey('g'), ModShift|ModAlt, "\u02dd")
	ev.ConsumedMods = ModAlt
	assertEq(t, "consumed alt still blocks the shifted key", enc(ev, ctx), []byte("\x1b[103;2u"))
}

func TestAssociatedTextReportsWhatWasTyped(t *testing.T) {
	// Issue rio #2119's shape: shift was lost unless the shifted key rode along.
	assertEq(t, "shift+g", enc(typed(CharKey('g'), ModShift, "G"), yaziCtx()), []byte("\x1b[103:71;2;71u"))
	// The modifiers slot stays empty when no modifier is held.
	assertEq(t, "plain g", enc(typed(CharKey('g'), 0, "g"), yaziCtx()), []byte("\x1b[103;;103u"))
	// Caps lock types a capital with no shift held: text, no shifted key.
	assertEq(t, "caps lock capital", enc(typed(CharKey('g'), 0, "G"), yaziCtx()), []byte("\x1b[103;;71u"))
	// A non-Latin layout: shift+u+043f is u+041f.
	assertEq(t, "russian shift", enc(typed(CharKey('\u043f'), ModShift, "\u041f"), yaziCtx()), []byte("\x1b[1087:1055;2;1055u"))
	// Multi-codepoint text is colon separated; not one character, so no shifted key.
	assertEq(t, "dead key e", enc(typed(CharKey('e'), ModShift, "E\u0301"), yaziCtx()), []byte("\x1b[101;2;69:769u"))
	// Shift on a key it does not change: no shifted key, text still rides.
	assertEq(t, "shift+space", enc(typed(CharKey(' '), ModShift, " "), yaziCtx()), []byte("\x1b[32;2;32u"))
	// Control characters in the text are skipped, not sent.
	assertEq(t, "text with newline", enc(typed(CharKey('a'), ModShift, "A\n"), yaziCtx()), []byte("\x1b[97;2;65u"))
}

func TestAssociatedTextChordsCarryNoText(t *testing.T) {
	y := yaziCtx()
	// Embedders translate without ctrl, so ctrl+a comes with text `a`.
	assertEq(t, "ctrl+a", enc(typed(CharKey('a'), ModCtrl, "a"), y), []byte("\x1b[97;5u"))
	// Alt acting as meta: the `g` is not typed text.
	assertEq(t, "meta alt+g", enc(typed(CharKey('g'), ModAlt, "g"), y), []byte("\x1b[103;3u"))
	// Super is a chord everywhere.
	assertEq(t, "super+g", enc(typed(CharKey('g'), ModSuper, "g"), y), []byte("\x1b[103;9u"))
}

func TestAssociatedTextOptionTypingKeepsItsText(t *testing.T) {
	// Mac option spent on the text: the (c) was typed, and alt is not meta.
	ev := typed(CharKey('g'), ModAlt, "\u00a9")
	ev.ConsumedMods = ModAlt
	ctx := EncodeContext{Kitty: yaziCtx().Kitty, AltIsMeta: false}
	// Our mods param is the effective set, so the consumed alt drops out of it.
	assertEq(t, "option+g", enc(ev, ctx), []byte("\x1b[103;;169u"))
}

func TestAssociatedTextNeverOnRelease(t *testing.T) {
	ctx := kitty(KittyReportAllAsEsc | KittyReportEventTypes | KittyReportAssociatedText)
	ev := typed(CharKey('g'), 0, "g")
	ev.Action = KeyRelease
	assertEq(t, "release carries no text", enc(ev, ctx), []byte("\x1b[103;1:3u"))
}

func TestAlternateAndTextFollowRepeatAndRelease(t *testing.T) {
	ctx := EncodeContext{Kitty: yaziCtx().Kitty | KittyReportEventTypes, AltIsMeta: true}
	rep := typed(CharKey('g'), ModShift, "G")
	rep.Action = KeyRepeat
	assertEq(t, "shift+g repeat", enc(rep, ctx), []byte("\x1b[103:71;2:2;71u"))
	// A plain repeat writes the event type, so the text follows it directly.
	plain := typed(CharKey('g'), 0, "g")
	plain.Action = KeyRepeat
	assertEq(t, "plain repeat", enc(plain, ctx), []byte("\x1b[103;1:2;103u"))
	// A release keeps the shifted key but not the text (rio/ghostty agree).
	rel := typed(CharKey('g'), ModShift, "G")
	rel.Action = KeyRelease
	assertEq(t, "shift+g release", enc(rel, ctx), []byte("\x1b[103:71;2:3u"))
}

func TestAlternateKeysAloneLeaveShiftedTextAsText(t *testing.T) {
	// Without report-all, shift+g is still plain text: the alternate only
	// enriches keys that go out as escape codes.
	ctx := kitty(KittyDisambiguate | KittyReportAlternateKeys)
	assertEq(t, "shift+g stays text", enc(typed(CharKey('g'), ModShift, "G"), ctx), []byte("G"))
	// A chord that is an escape gets no alternate when ctrl is held.
	assertEq(t, "ctrl+shift+g", enc(typed(CharKey('g'), ModShift|ModCtrl, ""), ctx), []byte("\x1b[103;6u"))
}

func TestAssociatedTextNeedsReportAll(t *testing.T) {
	// flag 16 without flag 8 reports nothing (rio gates text on report-all).
	ctx := kitty(KittyDisambiguate | KittyReportAssociatedText)
	assertEq(t, "plain g stays text", enc(typed(CharKey('g'), 0, "g"), ctx), []byte("g"))
}

func TestFunctionKeysKeepTheirShapeUnderAlternateFlags(t *testing.T) {
	y := yaziCtx()
	assertEq(t, "shift+F1", enc(withMods(FuncKey(1), ModShift), y), []byte("\x1b[1;2P"))
	assertEq(t, "F5 tilde", enc(press(FuncKey(5)), y), []byte("\x1b[15~"))
	assertEq(t, "enter", enc(press(Enter), y), []byte("\x1b[13u"))
	// ghostty's "enter with all flags".
	assertEq(t, "modifier key", enc(withMods(ControlLeft, ModCtrl), y), []byte("\x1b[57442;5u"))
	// Report-all alone is unchanged: no flags 4/16, no new fields.
	assertEq(t, "all-only a", enc(typed(CharKey('a'), 0, "a"), kitty(KittyReportAllAsEsc)), []byte("\x1b[97u"))
}

func TestNumpadLegacyAndKitty(t *testing.T) {
	assertEq(t, "numpad5 numlock text", enc(KeyEvent{Key: NumpadKey(Numpad5), Mods: ModNumLock, Text: "5"}, legacy()), []byte("5"))
	assertEq(t, "numpad5 numlock synth", enc(KeyEvent{Key: NumpadKey(Numpad5), Mods: ModNumLock}, legacy()), []byte("5"))
	assertEq(t, "numpad enter", enc(KeyEvent{Key: NumpadKey(NumpadEnter)}, legacy()), []byte{'\r'})
	assertEq(t, "numpad add", enc(KeyEvent{Key: NumpadKey(NumpadAdd)}, legacy()), []byte("+"))
	assertEq(t, "numpad5 numlock off", enc(KeyEvent{Key: NumpadKey(Numpad5)}, legacy()), nil)
	assertEq(t, "numpad5 kitty", enc(KeyEvent{Key: NumpadKey(Numpad5), Mods: ModCtrl}, kitty(KittyDisambiguate)), []byte("\x1b[57404;5u"))
}

func TestBaseLayoutKeyLegacyAndKitty(t *testing.T) {
	// A Cyrillic layout key with ctrl uses the US-layout base key for the legacy control byte.
	ev := KeyEvent{Key: CharKey('с'), Mods: ModCtrl, BaseLayoutKey: 'c'}
	assertEq(t, "ctrl+cyrillic c", enc(ev, legacy()), []byte{0x03})
	evAlt := KeyEvent{Key: CharKey('с'), Mods: ModAlt, BaseLayoutKey: 'c'}
	assertEq(t, "alt+cyrillic c", enc(evAlt, legacy()), []byte{0x1b, 'c'})
	// With alternate keys requested the base-layout key is reported as the third parameter.
	assertEq(t, "kitty base layout", enc(ev, kitty(KittyReportAllAsEsc|KittyReportAlternateKeys)), []byte("\x1b[1089::99;5u"))
	evShift := KeyEvent{Key: CharKey('п'), Mods: ModShift, ShiftedKey: 'П', BaseLayoutKey: 'g'}
	assertEq(t, "kitty shifted+base", enc(evShift, kitty(KittyReportAllAsEsc|KittyReportAlternateKeys)), []byte("\x1b[1087:1055:103;2u"))
}

func TestExplicitShiftedKeyWithCtrl(t *testing.T) {
	ev := KeyEvent{Key: CharKey('a'), Mods: ModShift | ModCtrl, ShiftedKey: 'A'}
	assertEq(t, "explicit shifted with ctrl", enc(ev, kitty(KittyReportAllAsEsc|KittyReportAlternateKeys)), []byte("\x1b[97:65;6u"))
}

func TestKeypadNavigationKeys(t *testing.T) {
	assertEq(t, "kp home legacy", enc(press(NumpadKey(NumpadHome)), legacy()), []byte("\x1b[H"))
	assertEq(t, "kp left kitty", enc(press(NumpadKey(NumpadLeft)), kitty(KittyDisambiguate)), []byte("\x1b[57417u"))
	assertEq(t, "F13 kitty", enc(press(FuncKey(13)), kitty(KittyReportAllAsEsc)), []byte("\x1b[57376u"))
}

// reentrantOutputDelegate re-enters Surface.Key from Output to pin the non-deadlocking key scratch path.
type reentrantOutputDelegate struct {
	DefaultSurfaceDelegate
	s    *Surface
	mu   sync.Mutex
	buf  bytes.Buffer
	once bool
}

func (d *reentrantOutputDelegate) Output(_ SurfaceID, b []byte) {
	d.mu.Lock()
	d.buf.Write(b)
	reenter := !d.once
	d.once = true
	d.mu.Unlock()
	if reenter {
		ev := KeyEvent{Key: CharKey('b'), Text: "b"}
		d.s.Key(&ev)
	}
}

func TestSurfaceKeyReentrantOutputDoesNotDeadlock(t *testing.T) {
	d := &reentrantOutputDelegate{}
	e := NewEngine(d)
	s, err := e.CreateSurface(&SurfaceDesc{Cols: 80, Rows: 24, Scrollback: 1000})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	d.s = s
	done := make(chan bool, 1)
	go func() { done <- s.Key(&KeyEvent{Key: CharKey('a'), Text: "a"}) }()
	select {
	case ok := <-done:
		if !ok {
			t.Fatal("outer Key not consumed")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Surface.Key deadlocked on re-entrant Output")
	}
	if got := d.output(); string(got) != "ab" {
		t.Fatalf("reentrant output = %q, want %q", got, "ab")
	}
}

func (d *reentrantOutputDelegate) output() []byte {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]byte, d.buf.Len())
	copy(out, d.buf.Bytes())
	return out
}

func TestKittyReportAllFunctionalKeyCodepoints(t *testing.T) {
	ctx := kitty(KittyReportAllAsEsc)
	cases := []struct {
		name string
		key  Key
		want string
	}{
		{"caps lock", CapsLock, "\x1b[57358u"},
		{"scroll lock", ScrollLock, "\x1b[57359u"},
		{"num lock", NumLock, "\x1b[57360u"},
		{"print screen", PrintScreen, "\x1b[57361u"},
		{"pause", Pause, "\x1b[57362u"},
		{"context menu", ContextMenu, "\x1b[57363u"},
	}
	for _, tc := range cases {
		assertEq(t, "kitty "+tc.name, enc(press(tc.key), ctx), []byte(tc.want))
	}
	// Cancel has no kitty functional codepoint: emit nothing rather than an invalid CSI 0u.
	assertEq(t, "kitty cancel", enc(press(Cancel), ctx), nil)
}
