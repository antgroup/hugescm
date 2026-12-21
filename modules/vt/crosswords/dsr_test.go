package crosswords

import (
	"bytes"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/parser"
)

// dsrSuiteChunkReply feeds `query` to a fresh terminal (after `setup`, which uses the plain whole-string feed) via ONE parser split into two halves at every byte offset, plus the unsplit form — the stream-split coverage of ghostty's DECRQM responses test. Every variant must produce byte-identical output on its capture buffer; that reply is returned.
func dsrSuiteChunkReply(t *testing.T, setup, query string) string {
	t.Helper()
	var want string
	for split := 0; split <= len(query); split++ {
		term, pty := newTermW(24, 80, 0)
		feed(term, setup)
		p := parser.New()
		p.Advance(term, []byte(query[:split]))
		p.Advance(term, []byte(query[split:]))
		got := pty.String()
		if want == "" {
			want = got
		} else if got != want {
			t.Fatalf("query %q split %d: reply %q, want the set/reset-invariant %q",
				query, split, got, want)
		}
	}
	return want
}

// dsrSuiteWant asserts the PTY capture holds exactly the expected reply.
func dsrSuiteWant(t *testing.T, term *Crosswords, pty *bytes.Buffer, want, msg string) {
	t.Helper()
	if got := pty.String(); got != want {
		t.Fatalf("%s: reply = %q, want %q", msg, got, want)
	}
}

// Ghostty "device status: operating status": CSI 5 n → the OK report.
func TestDsrSuiteOperatingStatusOK(t *testing.T) {
	term, pty := newTermW(24, 80, 0)
	feed(term, "\x1b[5n")
	dsrSuiteWant(t, term, pty, "\x1b[0n", "CSI 5n → OK report")
}

// Ghostty "device status: cursor position": CPR is 1-indexed and absolute (default home reads 1;1; CSI 5;10H then reads 5;10).
func TestDsrSuiteCursorPosition(t *testing.T) {
	term, pty := newTermW(24, 80, 0)
	feed(term, "\x1b[6n")
	dsrSuiteWant(t, term, pty, "\x1b[1;1R", "CPR at home")

	pty.Reset()
	feed(term, "\x1b[5;10H\x1b[6n")
	dsrSuiteWant(t, term, pty, "\x1b[5;10R", "CPR after 5;10H")

	// DECXCPR (the ? form) answers the same position with the ?-prefix (kitty/tmux shape, no page element).
	pty.Reset()
	feed(term, "\x1b[?6n")
	dsrSuiteWant(t, term, pty, "\x1b[?5;10R", "DECXCPR after 5;10H")
}

// Ghostty "device status: cursor position with origin mode": CPR/DECXCPR report REGION-relative while DECOM (DECSET 6) is on — region rows 5-20 + `3;5H` under origin reads `\x1b[3;5R`. Serow matches (RFC 0052 §2.8).
func TestDsrSuiteCursorPosUnderOriginMode(t *testing.T) {
	term, pty := newTermW(24, 80, 0)
	feed(term, "\x1b[5;20r\x1b[?6h\x1b[3;5H\x1b[6n")
	dsrSuiteWant(t, term, pty, "\x1b[3;5R", "CPR under DECOM")

	pty.Reset()
	feed(term, "\x1b[?6n")
	dsrSuiteWant(t, term, pty, "\x1b[?3;5R", "DECXCPR under DECOM")
}

// Ghostty "device status: readonly ignores all" (and the DA sibling "device attributes: readonly ignores"): with no PTY writer attached the queries drop silently and the terminal stays functional.
func TestDsrSuiteQueriesWithoutPTYWriterDrop(t *testing.T) {
	term := newTerm(24, 80, 0) // no SetPTYWriter — writePTY drops
	feed(term, "\x1b[5n\x1b[6n\x1b[?6n\x1b[?996n\x1b[?998n"+
		"\x1b[c\x1b[>c\x1b[=c\x1b[4$p\x1b[?7$p")
	// Mode placement still works and printing is unaffected.
	feed(term, "\x1b[1;1H\x1b[4hTest")
	if !term.Mode().Has(ModeInsert) {
		t.Fatal("insert mode lost after writePTY-less DSR/DA round")
	}
	assertRow(t, term, 0, "Test", "model usable without a PTY writer")
}

// Xterm's DECRQM answers 4 ("permanently reset") for every mode the model does not recognize — esctest's arizer; ghostty agrees since d432b01a3.  NB: ghostty recognizes DECSET 2033 (report_visibility) and answers `?998n` with `?999;1|2n`; basco has no visibility model (missing-semantics P3 candidate), ?998n still drains silently.
func TestDsrSuiteVisibilityModeUnknown(t *testing.T) {
	term, pty := newTermW(24, 80, 0)
	feed(term, "\x1b[?2033$p")
	dsrSuiteWant(t, term, pty, "\x1b[?2033;4$y", "?2033 DECRQM permanently reset")

	pty.Reset()
	feed(term, "\x1b[?998n")
	dsrSuiteWant(t, term, pty, "", "?998n visibility query drains")
}

// Ghostty mode 9001 (win32-input-mode) is tracked: set/reset and DECRQM, no encoder yet.
func TestDsrSuiteDECRQMWin32Input(t *testing.T) {
	if got := dsrSuiteChunkReply(t, "", "\x1b[?9001$p"); got != "\x1b[?9001;2$y" {
		t.Fatalf("DECRQM ?9001 before set = %q, want reset", got)
	}
	if got := dsrSuiteChunkReply(t, "\x1b[?9001h", "\x1b[?9001$p"); got != "\x1b[?9001;1$y" {
		t.Fatalf("DECRQM ?9001 after set = %q, want set", got)
	}
	if got := dsrSuiteChunkReply(t, "\x1b[?9001h\x1b[?9001l", "\x1b[?9001$p"); got != "\x1b[?9001;2$y" {
		t.Fatalf("DECRQM ?9001 after reset = %q, want reset", got)
	}

	term, _ := newTermW(24, 80, 0)
	feed(term, "\x1b[?9001h")
	if !term.Mode().Has(ModeWin32Input) {
		t.Fatal("?9001h did not set ModeWin32Input")
	}
	feed(term, "\x1b[?9001l")
	if term.Mode().Has(ModeWin32Input) {
		t.Fatal("?9001l did not clear ModeWin32Input")
	}
}

// DECRQM public/ANSI mode reply matrix (the ANSI half of ghostty's "request mode DECRQM ANSI responses", modes 4/20), with the query fed whole and also split at every byte offset. DECRQM is report-only: querying must not flip the underlying mode bit.  Modes 2 (KAM) and 12 (SRM) are tracked reportable bits now (2 reset / 1 set), keyed on the model having no keyboard/echo side effects.
func TestDsrSuiteDECRQMANSIModes(t *testing.T) {
	cases := []struct {
		mode string // raw mode number as fed
		want map[string]string
	}{
		{
			// Insert: supports set/reset and reports real state.
			mode: "4",
			want: map[string]string{
				"":        "\x1b[4;2$y", // default off
				"\x1b[4h": "\x1b[4;1$y", // set
				"\x1b[4l": "\x1b[4;2$y", // reset
			},
		},
		{
			// LNM (linefeed/newline): same set/reset/query shape.
			mode: "20",
			want: map[string]string{
				"":         "\x1b[20;2$y",
				"\x1b[20h": "\x1b[20;1$y",
				"\x1b[20l": "\x1b[20;2$y",
			},
		},
		{
			// ANSI 2 = KAM (keyboard action mode): xterm tracks it, basco tracks the reportable bit.
			mode: "2",
			want: map[string]string{
				"":        "\x1b[2;2$y",
				"\x1b[2h": "\x1b[2;1$y",
			},
		},
		{
			// NB: ghostty knows ANSI 12 (SRM, default ON); basco tracks the reportable bit too (default reset — no local echo model).
			mode: "12",
			want: map[string]string{
				"":         "\x1b[12;2$y",
				"\x1b[12h": "\x1b[12;1$y",
			},
		},
	}
	for _, tc := range cases {
		for setup, want := range tc.want {
			got := dsrSuiteChunkReply(t, setup, "\x1b["+tc.mode+"$p")
			if got != want {
				t.Fatalf("ANSI DECRQM mode %s after %q: reply %q, want %q",
					tc.mode, setup, got, want)
			}
		}
	}

	// Query is side-effect free: the mode must still read set after the report.
	term := newTerm(24, 80, 0)
	feed(term, "\x1b[4h\x1b[4$p")
	if !term.Mode().Has(ModeInsert) {
		t.Fatal("DECRQM query flipped the insert mode bit")
	}
}

// Ghostty "request mode DECRQM ANSI responses" trailing block: the ANSI and DEC namespaces are independent for the same number (4), and an unrecognized ANSI mode answers 0.  NB: ghostty's DEC mode 4 (slow_scroll) is a real mode reading `?4;2$y`; basco has no DEC-4 model so the private side reads not-recognized, 0.
func TestDsrSuiteDECRQMNamespaceIndependent(t *testing.T) {
	term := newTerm(24, 80, 0)
	feed(term, "\x1b[4h\x1b[?4l")

	term2, pty := newTermW(24, 80, 0)
	feed(term2, "\x1b[4h\x1b[?4l\x1b[4$p")
	dsrSuiteWant(t, term2, pty, "\x1b[4;1$y", "ANSI 4 still set after ?4l")

	pty.Reset()
	feed(term2, "\x1b[?4$p")
	dsrSuiteWant(t, term2, pty, "\x1b[?4;2$y", "DEC ?4 tracks independently of ANSI 4")

	// An untracked ANSI mode answers 4; ghostty's same block reads 0 for these (divergence).
	pty.Reset()
	feed(term2, "\x1b[9999$p")
	dsrSuiteWant(t, term2, pty, "\x1b[9999;4$y", "unknown ANSI 9999 answered 4")
}

// Ghostty "request mode DECRQM with write_pty callback": wraparound (DECSET 7) defaults to SET and reports 1, and a reset flips the report to 2.
func TestDsrSuiteDECRQMPrivateWraparound(t *testing.T) {
	got := dsrSuiteChunkReply(t, "", "\x1b[?7$p")
	if got != "\x1b[?7;1$y" {
		t.Fatalf("wraparound default: reply %q, want ?7;1$y", got)
	}
	got = dsrSuiteChunkReply(t, "\x1b[?7l", "\x1b[?7$p")
	if got != "\x1b[?7;2$y" {
		t.Fatalf("wraparound after reset: reply %q, want ?7;2$y", got)
	}
}

// modes.zig "getReport known DEC mode": DECCKM (DECSET 1) defaults to RESET (state 2) and reads set (state 1) after ?1h. Report via real CSI bytes.
func TestDsrSuiteDECRQMPrivateCursorKeys(t *testing.T) {
	got := dsrSuiteChunkReply(t, "", "\x1b[?1$p")
	if got != "\x1b[?1;2$y" {
		t.Fatalf("DECCKM default: reply %q, want ?1;2$y", got)
	}
	got = dsrSuiteChunkReply(t, "\x1b[?1h", "\x1b[?1$p")
	if got != "\x1b[?1;1$y" {
		t.Fatalf("DECCKM after set: reply %q, want ?1;1$y", got)
	}
}

// Ghostty's no-alias rules: a large unknown mode number must not truncate/alias a small known mode — 32775 (DEC) and 32772 (ANSI 4|0x8000 bait) both answer not-recognized without touching any mode, and plain unknowns answer 4 (esctest arbitrated "permanently reset" over ghostty's 0).  NB: ghostty treats DEC 117 (DECECM) recognized-but-permanently-reset — basco now answers the same 4 through the unknown arm.
func TestDsrSuiteDECRQMUnknownDoesNotAlias(t *testing.T) {
	term, pty := newTermW(24, 80, 0)
	before := term.Mode()
	feed(term, "\x1b[?32775$p")
	dsrSuiteWant(t, term, pty, "\x1b[?32775;4$y", "DEC 32775 permanently reset")
	if term.Mode() != before {
		t.Fatalf("querying DEC 32775 mutated the mode bitset: %v -> %v", before, term.Mode())
	}

	pty.Reset()
	feed(term, "\x1b[32772$p") // 4 | 0x8000 — the ANSI insert bait
	dsrSuiteWant(t, term, pty, "\x1b[32772;4$y", "ANSI 32772 does not alias insert")

	pty.Reset()
	feed(term, "\x1b[?32885$p")
	dsrSuiteWant(t, term, pty, "\x1b[?32885;4$y", "DEC 32885 permanently reset")

	pty.Reset()
	feed(term, "\x1b[?9999$p")
	dsrSuiteWant(t, term, pty, "\x1b[?9999;4$y", "DEC 9999 permanently reset")

	pty.Reset()
	feed(term, "\x1b[?117$p")
	dsrSuiteWant(t, term, pty, "\x1b[?117;4$y", "DECECM 117 reads permanently reset")
}

// Ghostty "device attributes: primary DA" + device_attributes.zig "primary default".  NB: ghostty's default primary reply is `\x1b[?62;22c` (level-2 only: ANSI-color 22); basco answers `\x1b[?62;4;6;22;52c`, advertising sixel (4), selective erase (6) and OSC 52 clipboard (52) on top — deliberate divergence.
func TestDsrSuitePrimaryDA(t *testing.T) {
	term, pty := newTermW(24, 80, 0)
	feed(term, "\x1b[c")
	dsrSuiteWant(t, term, pty, "\x1b[?62;4;6;22;52c", "DA1")
}

// Ghostty "device attributes: secondary DA".  NB: ghostty's secondary reply is `\x1b[>1;0;0c` (Pp=1 VT220, version 0, ROM-terminated 0); basco answers `\x1b[>0;1;1c` with its own CrosswordsVersion folded through versionNumber (0.0.1-next → 1) (divergence).
func TestDsrSuiteSecondaryDA(t *testing.T) {
	term, pty := newTermW(24, 80, 0)
	feed(term, "\x1b[>c")
	dsrSuiteWant(t, term, pty, "\x1b[>0;1;1c", "DA2")
}

// device_attributes.zig "tertiary default" (byte-identical in ghostty's stream_terminal.zig "device attributes: tertiary DA"): the 8-hex zero unit id.
func TestDsrSuiteTertiaryDA(t *testing.T) {
	term, pty := newTermW(24, 80, 0)
	feed(term, "\x1b[=c")
	dsrSuiteWant(t, term, pty, "\x1bP!|00000000\x1b\\", "DA3")
}

// libghostty-vt 1.1 (device_status.zig): the DECDSR feature checks that a no-hardware terminal still answers — printer ?15n→?13n, UDK ?25n→?21n, locator ?55n→?50n + type ?56n→?57;0n, DECMSR ?62n→macro-space-0, DECCKSR ?63;Pid n→`DCS Pid!~0000 ST`, integrity ?75n→?70n, sessions ?85n→?83n. esctest's DECDSR runner times out without them.
func TestDsrSuiteDecdsrFeatureChecks(t *testing.T) {
	cases := [...]struct {
		query, want string
	}{
		{"\x1b[?15n", "\x1b[?13n"},
		{"\x1b[?25n", "\x1b[?21n"},
		{"\x1b[?55n", "\x1b[?50n"},
		{"\x1b[?56n", "\x1b[?57;0n"},
		{"\x1b[?62n", "\x1b[0*{"},
		{"\x1b[?75n", "\x1b[?70n"},
		{"\x1b[?85n", "\x1b[?83n"},
		{"\x1b[?63;123n", "\x1bP123!~0000\x1b\\"},
		{"\x1b[?63n", "\x1bP0!~0000\x1b\\"},
	}
	for _, c := range cases {
		if got := dsrSuiteChunkReply(t, "", c.query); got != c.want {
			t.Fatalf("DECDSR %q reply = %q, want %q", c.query, got, c.want)
		}
	}
}

// libghostty-vt 1.1 (stream.zig dispatch): DECCKSR is the only private DSR with a second parameter: two params on every other request drain silently, as do three on ?63.
func TestDsrSuiteDecdsrInvalidShapesDrain(t *testing.T) {
	if got := dsrSuiteChunkReply(t, "", "\x1b[?15;2n"); got != "" {
		t.Fatalf("two params on printer request: reply %q, want drain", got)
	}
	if got := dsrSuiteChunkReply(t, "", "\x1b[?63;1;2n"); got != "" {
		t.Fatalf("three params on DECCKSR: reply %q, want drain", got)
	}
}

// libghostty-vt 1.1 (XTQMODKEYS): `CSI ? 4 m` echoes the tracked modifyOtherKeys level; the resource is 4 only (unsupported resources drain), and the DECRQSS form (DCS $ q > 4 m ST) shares the payload. NB: ghostty floors the reply at 1 because its encoder is always-numeric; serow's encoder stays silent at level 0, so the report is the tracked value verbatim (deliberate divergence).
func TestDsrSuiteXTQModKeys(t *testing.T) {
	term, pty := newTermW(24, 80, 0)
	feed(term, "\x1b[?4m")
	dsrSuiteWant(t, term, pty, "\x1b[>4;0m", "?4m before set reports the tracked 0")

	// State 2 (as vim/tmux set it), then the query mirrors the live level.
	pty.Reset()
	feed(term, "\x1b[>4;2m\x1b[?4m")
	dsrSuiteWant(t, term, pty, "\x1b[>4;2m", "?4m after >4;2m reports 2")

	// Plain `>4m` resets to 0.
	pty.Reset()
	feed(term, "\x1b[>4m\x1b[?4m")
	dsrSuiteWant(t, term, pty, "\x1b[>4;0m", "?4m after reset reports 0")

	// Pipeline-shape state 1 also echoes verbatim.
	pty.Reset()
	feed(term, "\x1b[>4;1m\x1b[?4m")
	dsrSuiteWant(t, term, pty, "\x1b[>4;1m", "?4m under state 1 reports 1")

	// Unsupported resources drain; the DECRQSS form shares the payload.
	pty.Reset()
	feed(term, "\x1b[?21m")
	dsrSuiteWant(t, term, pty, "", "?21m unsupported drains")

	pty.Reset()
	feedDCS(t, term, "\x1b[>4;2m\x1bP$q>4m\x1b\\")
	dsrSuiteWant(t, term, pty, "\x1bP1$r>4;2m\x1b\\", "DECRQSS >4m under state 2")
}
