package vt

import (
	"bytes"
	"testing"
)

// keyboard_mode_test.go drives the kitty-keyboard-protocol activation + modifyOtherKeys through a real Surface (Inject feeds the CSIs a real program sends) and reads state back two ways: [Surface.encodeContext] for what the key encoder sees, and the `CSI ? u` report reply captured through the pty writer sink for the raw stack top (the report distinguishes a Replace-set from a Union of the same bits and a pop from a set-to-zero). All state lives behind [Surface.mu]; these tests run single-threaded so direct reads of s.term.Mode are race-free.

// kbSurface builds an Inject-fed Surface with a recorded pty sink (the report reply and any host→child Key output both land there).
func kbSurface(t *testing.T) (*Surface, *outputTesterDelegate) {
	t.Helper()
	d := &outputTesterDelegate{}
	return newKeySurface(t, d), d
}

// reportMode Injects `CSI ? u` and returns the writer-recorded reply ("\x1b[?Ntu") after clearing the recorder.
func reportMode(t *testing.T, s *Surface, d *outputTesterDelegate) []byte {
	t.Helper()
	d.buf.Reset()
	s.Inject([]byte("\x1b[?u"))
	return d.output()
}

// Set keyboard mode =nu (Replace / Union / Difference).

func TestSetKeyboardModeReplace(t *testing.T) {
	s, _ := kbSurface(t)
	// `CSI = 1 u` sets disambiguate (bit 0) by Replace — the only bit on.
	s.Inject([]byte("\x1b[=1u"))
	if k := s.encodeContext().Kitty; !k.Has(KittyDisambiguate) || k.Has(KittyReportEventTypes) {
		t.Errorf("after =1u: kitty flags %v, want DISAMBIGUATE only", k)
	}
	// `CSI = 2 u` replaces with report-event-types — disambiguate is cleared.
	s.Inject([]byte("\x1b[=2u"))
	if k := s.encodeContext().Kitty; !k.Has(KittyReportEventTypes) || k.Has(KittyDisambiguate) {
		t.Errorf("after =2u: kitty flags %v, want REPORT_EVENT_TYPES only (replace)", k)
	}
}

func TestSetKeyboardModeUnion(t *testing.T) {
	s, _ := kbSurface(t)
	s.Inject([]byte("\x1b[=1u"))   // disambiguate
	s.Inject([]byte("\x1b[=2;2u")) // union report-event-types
	k := s.encodeContext().Kitty
	if !k.Has(KittyDisambiguate) || !k.Has(KittyReportEventTypes) {
		t.Errorf("after =1u + =2;2u (union): %v, want both DISAMBIGUATE + REPORT_EVENT_TYPES", k)
	}
}

func TestSetKeyboardModeDifference(t *testing.T) {
	s, _ := kbSurface(t)
	s.Inject([]byte("\x1b[=1;2u")) // union: set disambiguate
	s.Inject([]byte("\x1b[=1;3u")) // difference: clear disambiguate
	if k := s.encodeContext().Kitty; k.Has(KittyDisambiguate) {
		t.Errorf("after =1;2u + =1;3u (difference): %v, want disambiguate cleared", k)
	}
}

// Push / pop >nu / <nu + report ?u.

func TestPushPopKeyboardModeViaReport(t *testing.T) {
	s, d := kbSurface(t)

	// Initial top is NO_MODE (0).
	if reply := reportMode(t, s, d); !bytes.Equal(reply, []byte("\x1b[?0u")) {
		t.Errorf("initial report %q, want \\x1b[?0u", reply)
	}

	// Push disambiguate (1), then report-event-types (2).
	s.Inject([]byte("\x1b[>1u"))
	s.Inject([]byte("\x1b[>2u"))
	if reply := reportMode(t, s, d); !bytes.Equal(reply, []byte("\x1b[?2u")) {
		t.Errorf("after >1u >2u: report %q, want \\x1b[?2u", reply)
	}

	// Pop one → top reverts to 1.
	s.Inject([]byte("\x1b[<1u"))
	if reply := reportMode(t, s, d); !bytes.Equal(reply, []byte("\x1b[?1u")) {
		t.Errorf("after <1u: report %q, want \\x1b[?1u", reply)
	}

	// Pop the whole stack (>= max depth) → clears to NO_MODE.
	s.Inject([]byte("\x1b[<8u"))
	if reply := reportMode(t, s, d); !bytes.Equal(reply, []byte("\x1b[?0u")) {
		t.Errorf("after <8u (clear): report %q, want \\x1b[?0u", reply)
	}
}

func TestPopKeyboardModeDefaultOne(t *testing.T) {
	s, d := kbSurface(t)
	s.Inject([]byte("\x1b[>1u")) // push 1
	s.Inject([]byte("\x1b[>2u")) // push 2 → top 2
	// `CSI < u` with no count: default 1 (handler uses nextParamOr(1)).
	s.Inject([]byte("\x1b[<u"))
	if reply := reportMode(t, s, d); !bytes.Equal(reply, []byte("\x1b[?1u")) {
		t.Errorf("after <u (default 1): report %q, want \\x1b[?1u", reply)
	}
}

// modifyOtherKeys >4;n m.

func TestModifyOtherKeysLevel(t *testing.T) {
	s, _ := kbSurface(t)
	if lvl, has := s.encodeContext().ModifyOtherKeys, s.encodeContext().HasOtherKeys; has || lvl != 0 {
		t.Errorf("initial ModifyOtherKeys=(%d,%v), want (0,false)", lvl, has)
	}
	// Level 2 enables the unambiguous form.
	s.Inject([]byte("\x1b[>4;2m"))
	ctx := s.encodeContext()
	if ctx.ModifyOtherKeys != 2 || !ctx.HasOtherKeys {
		t.Errorf("after >4;2m: ModifyOtherKeys=(%d,%v), want (2,true)", ctx.ModifyOtherKeys, ctx.HasOtherKeys)
	}
	// Level 0 disables (HasOtherKeys false).
	s.Inject([]byte("\x1b[>4;0m"))
	ctx = s.encodeContext()
	if ctx.HasOtherKeys {
		t.Errorf("after >4;0m: HasOtherKeys=true, want false (level 0 disables)")
	}
	// A non-4 resource is unhandled → level stays 0 / disabled.
	s.Inject([]byte("\x1b[>4;1m")) // set level 1 first
	s.Inject([]byte("\x1b[>9;2m")) // resource 9 → dropped
	if lvl, has := s.encodeContext().ModifyOtherKeys, s.encodeContext().HasOtherKeys; !has || lvl != 1 {
		t.Errorf("after >4;1m then >9;2m: ModifyOtherKeys=(%d,%v), want (1,true) (resource-9 dropped)", lvl, has)
	}
}

// Integration: Surface.Key reaches modifyOtherKeys via Inject.

func TestSurfaceKeyReachesModifyOtherKeysViaInject(t *testing.T) {
	s, d := kbSurface(t)
	// First enable modifyOtherKeys level 2 (a real program does this).
	s.Inject([]byte("\x1b[>4;2m"))

	d.buf.Reset()
	ev := withMods(CharKey('i'), ModCtrl)
	if !s.Key(&ev) {
		t.Fatalf("ctrl+i should be consumed")
	}
	// The 27;mods;codepoint~ form (mods param for ctrl=5, codepoint 'i'=105).
	if got := d.output(); string(got) != "\x1b[27;5;105~" {
		t.Errorf("ctrl+i under modifyOtherKeys = %q, want \\x1b[27;5;105~", got)
	}
}

func TestSurfaceKeyLegacyCtrlINoModes(t *testing.T) {
	s, d := kbSurface(t)
	// No modifyOtherKeys, no kitty: legacy control byte (ctrl+i = 0x09).
	d.buf.Reset()
	ev := withMods(CharKey('i'), ModCtrl)
	if !s.Key(&ev) {
		t.Fatalf("ctrl+i should be consumed")
	}
	if got := d.output(); !bytes.Equal(got, []byte{0x09}) {
		t.Errorf("ctrl+i legacy = %v, want [0x09]", got)
	}
}

// Integration: Surface.Key reaches kitty disambiguate via Inject.

func TestSurfaceKeyReachesKittyDisambiguateViaInject(t *testing.T) {
	s, d := kbSurface(t)
	// `CSI = 1 u` sets disambiguate.
	s.Inject([]byte("\x1b[=1u"))

	d.buf.Reset()
	ev := withMods(CharKey('i'), ModCtrl)
	if !s.Key(&ev) {
		t.Fatalf("ctrl+i should be consumed")
	}
	// Disambiguate + ctrl → CSI 105 ; 5 u.
	if got := d.output(); string(got) != "\x1b[105;5u" {
		t.Errorf("ctrl+i under disambiguate = %q, want \\x1b[105;5u", got)
	}
}

// RIS resets the keyboard-mode state.

func TestRISResetsKeyboardMode(t *testing.T) {
	s, _ := kbSurface(t)
	s.Inject([]byte("\x1b[=1u"))   // disambiguate on the primary
	s.Inject([]byte("\x1b[>4;2m")) // modifyOtherKeys level 2

	// RIS clears everything.
	s.Inject([]byte("\x1bc"))
	ctx := s.encodeContext()
	if ctx.Kitty.Has(KittyDisambiguate) {
		t.Errorf("RIS should clear the kitty disambiguate bit; got %v", ctx.Kitty)
	}
	if ctx.HasOtherKeys {
		t.Errorf("RIS should clear modifyOtherKeys; HasOtherKeys=true")
	}
}

// Alt-screen round-trips the keyboard-mode stack.

func TestAltScreenKeyboardModeRoundtrips(t *testing.T) {
	s, d := kbSurface(t)

	// Primary screen: set disambiguate.
	s.Inject([]byte("\x1b[=1u"))
	if got := reportMode(t, s, d); !bytes.Equal(got, []byte("\x1b[?1u")) {
		t.Fatalf("primary report %q, want \\x1b[?1u", got)
	}

	// Enter the alternate screen (DECSET 1049): the primary's stack moves to the inactive side, the alt screen's stack is the fresh default (0).
	s.Inject([]byte("\x1b[?1049h"))
	if got := reportMode(t, s, d); !bytes.Equal(got, []byte("\x1b[?0u")) {
		t.Errorf("after entering alt: report %q, want \\x1b[?0u (fresh stack)", got)
	}

	// Set report-event-types on the alt screen's stack.
	s.Inject([]byte("\x1b[=2u"))
	if got := reportMode(t, s, d); !bytes.Equal(got, []byte("\x1b[?2u")) {
		t.Errorf("alt screen report %q, want \\x1b[?2u", got)
	}

	// Leave the alternate screen (DECRST 1049): the primary's stack restores.
	s.Inject([]byte("\x1b[?1049l"))
	if got := reportMode(t, s, d); !bytes.Equal(got, []byte("\x1b[?1u")) {
		t.Errorf("after leaving alt: report %q, want \\x1b[?1u (primary restored)", got)
	}
}

// Wire flag values 4 and 16 arm report-alternate-keys and report-associated-text
// end to end: `CSI = 29 u` (1|4|8|16, yazi's push) reaches the key encoder through the modes.

func TestAlternateAndTextFlagsArmViaWire(t *testing.T) {
	s, d := kbSurface(t)
	s.Inject([]byte("\x1b[=29u"))
	if got := reportMode(t, s, d); !bytes.Equal(got, []byte("\x1b[?29u")) {
		t.Fatalf("report %q, want \\x1b[?29u", got)
	}
	ctx := s.encodeContext()
	if !ctx.Kitty.Has(KittyReportAlternateKeys) || !ctx.Kitty.Has(KittyReportAssociatedText) || !ctx.Kitty.Has(KittyReportAllAsEsc) {
		t.Fatalf("kitty flags = %v, want report-all|alternate|text", ctx.Kitty)
	}

	// The kitty spec's shift+a example, with the text field riding too.
	d.buf.Reset()
	ev := KeyEvent{Key: CharKey('a'), Mods: ModShift, Text: "A"}
	if !s.Key(&ev) {
		t.Fatalf("shift+a should be consumed")
	}
	if got := d.output(); string(got) != "\x1b[97:65;2;65u" {
		t.Errorf("shift+a = %q, want \\x1b[97:65;2;65u", got)
	}

	// Plain 'a': the text in the third field behind an empty modifier slot.
	d.buf.Reset()
	ev = KeyEvent{Key: CharKey('a'), Text: "a"}
	if !s.Key(&ev) {
		t.Fatalf("plain a should be consumed")
	}
	if got := d.output(); string(got) != "\x1b[97;;97u" {
		t.Errorf("plain a = %q, want \\x1b[97;;97u", got)
	}

	// Difference of 12 (wire 4|8) clears alternates and report-all; the
	// text flag rides on wire 16 and legitimately stays.
	s.Inject([]byte("\x1b[=12;3u"))
	ctx = s.encodeContext()
	if ctx.Kitty.Has(KittyReportAlternateKeys) || ctx.Kitty.Has(KittyReportAllAsEsc) {
		t.Errorf("difference of 12 should clear flags 4+8; got %v", ctx.Kitty)
	}
	if !ctx.Kitty.Has(KittyReportAssociatedText) {
		t.Errorf("difference of 12 should keep flag 16; got %v", ctx.Kitty)
	}
}
