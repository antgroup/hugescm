package crosswords

import (
	"strings"
	"testing"
)

// unknown_seq_test.go: the observability-seat tests for Delegate.OnUnknownSequence. Each silent-drain point must fire exactly one bounded record; the handled-sequence battery must stay silent (no false positives).

func TestUnknownSequenceHookFires(t *testing.T) {
	cases := []struct {
		name string
		feed string
		kind UnknownSeqKind
		want string
	}{
		// --- CSI: unknown finals with no intermediate ---
		{"csi-unknown-final", "\x1b[5U", KindCsi, "CSI U"},
		{"csi-y-drain", "\x1b[5y", KindCsi, "CSI y"},
		// --- CSI: ?-private branch defaults ---
		{"csi-private-unknown-final", "\x1b[?99V", KindCsi, "CSI ?V"},
		// --- CSI: unknown private/ANSI mode NUMBERS ---
		{"mode-private-unknown", "\x1b[?99h", KindMode, "DEC h 99"},
		{"mode-private-unknown-l", "\x1b[?99l", KindMode, "DEC l 99"},
		{"mode-ansi-unknown", "\x1b[11h", KindMode, "ANSI h 11"},
		// --- CSI: param saturation → the parser's ignore dropper ---
		{"csi-saturated-dropped", "\x1b[" + strings.Repeat("1;", 40) + "m", KindCsi, "CSI m (dropped)"},
		// --- CSI: the other intermediate-group defaults ---
		{"csi-gt-unknown", "\x1b[>4X", KindCsi, "CSI >X"},
		{"csi-eq-unknown", "\x1b[=4X", KindCsi, "CSI =X"},
		{"csi-lt-unknown", "\x1b[<4X", KindCsi, "CSI <X"},
		{"csi-W-drain", "\x1b[?W", KindCsi, "CSI ?W"},
		// --- ESC: designators without a handler ---
		{"esc-charset-untranslatable", "\x1b(U", KindEsc, "ESC ( U"},
		{"esc-hash-non8", "\x1b#5", KindEsc, "ESC # 5"},
		{"esc-bare-unknown", "\x1b2", KindEsc, "ESC 2"},
		{"esc-unknown-inter", "\x1b%G", KindEsc, "ESC %G"},
		// --- OSC: unknown command number ---
		{"osc-unknown", "\x1b]12345;abc\x07", KindOsc, "OSC 12345"},
		// --- DCS: a hook that opens no session ---
		{"dcs-unknown", "\x1bP7X\x1b\\", KindDcs, "DCS X"},
		// --- APC: not the kitty G family ---
		{"apc-nonkitty", "\x1b_Njunk\x1b\\", KindApc, "APC Njunk"},
		// --- SOS/PM: whole-string no-ops become observable at the Unhook ---
		{"sos-body", "\x1bXjunk\x1b\\", KindString, "SOS junk"},
		{"pm-body", "\x1b^junk\x1b\\", KindString, "PM junk"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			term := newTerm(4, 20, 0)
			spy := &spyDelegate{}
			term.SetDelegate(spy)
			feed(term, tc.feed)
			if len(spy.unknowns) != 1 {
				t.Fatalf("want exactly 1 unknown record, got %d: %+v", len(spy.unknowns), spy.unknowns)
			}
			got := spy.unknowns[0]
			if got.kind != tc.kind || got.name != tc.want {
				t.Fatalf("unknown = (kind %d, %q), want (kind %d, %q)",
					got.kind, got.name, tc.kind, tc.want)
			}
		})
	}
}

func TestUnknownSequenceSilence(t *testing.T) {
	// The handled battery: every one of these must produce ZERO unknown records — a false positive here defeats the class accounting.
	noise := []string{
		"hello", "\r\n\t\x07",
		// CSI core
		"\x1b[2J", "\x1b[1J", "\x1b[0J", "\x1b[3J", "\x1b[2K", "\x1b[1X",
		"\x1b[r", "\x1b[H", "\x1b[2;3H", "\x1b[3A", "\x1b[3B", "\x1b[3C", "\x1b[3D",
		"\x1b[3d", "\x1b[3G", "\x1b[3L", "\x1b[3M", "\x1b[3P", "\x1b[2S", "\x1b[2T",
		"\x1b[3I", "\x1b[3Z", "\x1b[b", "\x1b[3@",
		// SGR
		"\x1b[31;1mX\x1b[0m", "\x1b[4:3mY\x1b[0m", "\x1b[38;5;9mred\x1b[48;2;0;0;0mBG\x1b[0m",
		// modes: ANSI + DEC, set+reset. NB: CSI 3 h (the public DECCOLM alias) and ?5 (DECSCNM reverse video) are NOT handled today — they surface as unknowns here and are Phase-4 fix candidates, so they're excluded from the silence battery.
		"\x1b[4h\x1b[4l", "\x1b[20h\x1b[20l",
		"\x1b[?1049h\x1b[?1049l", "\x1b[?25l\x1b[?25h", "\x1b[?2004h\x1b[?2004l",
		"\x1b[?1000h\x1b[?1000l", "\x1b[?1006h\x1b[?1006l", "\x1b[?2027l\x1b[?2027h",
		"\x1b[?2026h\x1b[?2026l", "\x1b[?1h\x1b[?1l",
		// DA / DSR / DECRQM / DA2 / DA3
		"\x1b[6n", "\x1b[5n", "\x1b[0c", "\x1b[>c", "\x1b[=c",
		"\x1b[4$p", "\x1b[8$p", "\x1b[?1$p", "\x1b[?2026$p",
		// XTWINOPS / DECSCUSR / kitty keyboard
		"\x1b[14t", "\x1b[16t", "\x1b[18t", "\x1b[23t",
		"\x1b[1 q", "\x1b[2 q", "\x1b[0 q",
		"\x1b[>4;1m", "\x1b[>0u", "\x1b[=1;1u", "\x1b[<u", "\x1b[?u",
		// ESC family
		"\x1b(B", "\x1b(0", "\x1b)0", "\x1b*+", "\x1b#8", "\x1b7", "\x1b8",
		"\x1b(Aa#b", // British designated + '#' → £ (mapped, no unknown)
		"\x1bM", "\x1bD", "\x1bE", "\x1bH", "\x1bc", "\x1b=", "\x1b>", "\x1bZ",
		"\x1bN", "\x1bO", "\x1b\\", "\x0f", "\x0e",
		// OSC family
		"\x1b]0;title\x07", "\x1b]2;t\x1b\\", "\x1b]8;;http://x\x07text\x1b]8;;\x07",
		"\x1b]4;1;rgb:ff/00/00\x1b\\", "\x1b]10;?\x1b\\", "\x1b]5;1;?\x1b\\",
		"\x1b]52;c;aGVsbG8=\x07", "\x1b]9;4;3;50\x07", "\x1b]9;hello\x07",
		"\x1b]133;A\x07", "\x1b]133;B\x07", "\x1b]133;D;0\x07",
		"\x1b]1337;SetUserVar=k=v\x07", "\x1b]777;notify;t;b\x07",
		"\x1b]7;file:///tmp\x07", "\x1b]110\x1b\\", "\x1b]104;1\x07", "\x1b]105\x1b\\",
		// DCS + APC known sessions
		"\x1bP$qm\x1b\\", "\x1bP+q5345\x1b\\", "\x1bP=1s\x1b\\", "\x1b_Ga=q\x1b\\",
		// DECSTR
		"\x1b[!p",
	}
	term := newTerm(4, 20, 0)
	spy := &spyDelegate{}
	term.SetDelegate(spy)
	feed(term, strings.Join(noise, ""))
	if len(spy.unknowns) != 0 {
		t.Fatalf("handled battery produced %d unknowns: %+v", len(spy.unknowns), spy.unknowns)
	}
}

func TestUnknownSequenceNameCap(t *testing.T) {
	term := newTerm(4, 20, 0)
	spy := &spyDelegate{}
	term.SetDelegate(spy)
	// A megabyte SOS body → the accumulated preview stays bounded and the record's name never exceeds the cap.
	feed(term, "\x1bX"+strings.Repeat("A", 4096)+"\x1b\\")
	if len(spy.unknowns) != 1 {
		t.Fatalf("want 1 unknown record, got %d", len(spy.unknowns))
	}
	if n := spy.unknowns[0].name; len(n) > unknownSeqNameCap || !strings.HasPrefix(n, "SOS AAA") {
		t.Fatalf("name %q (len %d) exceeds cap %d or wrong prefix", n, len(n), unknownSeqNameCap)
	}
}
