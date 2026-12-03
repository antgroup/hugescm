package crosswords

import (
	"bytes"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/parser"
)

// dcs_decrqss_test.go locks the DECRQSS (DCS $ q … ST) reply contract for the settings crane supports. Every DCS final that isn't Sixel no-ops (see dcs_sixel.go), so this surface is crane-native — and the reply is a side-channel the ptyWriter-less vt-oracle drops anyway, so these tests are the only lock on it.  Reply shapes mirror ghostty's Command.DECRQSS.encode (dts. c.zig, "DECRQSS response encoding"): recognized → `DCS 1 $ r {value} ST`, everything else → `DCS 0 $ r ST` (xterm's documented nack).

// feedDCS drives a raw byte string (a whole DCS, including ESC P … ST) through the Williams parser so the Perform Hook/Put/PutSlice/Unhook path fires the same way the vt-oracle would.
func feedDCS(t *testing.T, term *Crosswords, s string) {
	t.Helper()
	parser.New().Advance(term, []byte(s))
}

func TestDECRQSSSGRDefault(t *testing.T) {
	// No SGR set: the cursor template is the default cell → writeSgr emits "\x1b[0m"; strip the "\x1b[" prefix for the DCS body → "0m".
	term, _, pty := newSpyTerm(24, 80, 0)
	feedDCS(t, term, "\x1bP$qm\x1b\\")
	want := []byte("\x1bP1$r0m\x1b\\")
	if got := pty.Bytes(); !bytes.Equal(got, want) {
		t.Fatalf("default SGR reply = %q, want %q", got, want)
	}
}

func TestDECRQSSSGRBold(t *testing.T) {
	// SGR 1 (bold) on the cursor template, then query → "0;1m".
	term, _, pty := newSpyTerm(24, 80, 0)
	feedDCS(t, term, "\x1b[1m\x1bP$qm\x1b\\")
	want := []byte("\x1bP1$r0;1m\x1b\\")
	if got := pty.Bytes(); !bytes.Equal(got, want) {
		t.Fatalf("bold SGR reply = %q, want %q", got, want)
	}
}

func TestDECRQSSDECSCUSRDefault(t *testing.T) {
	// newTerm ⇒ Block + steady → DECSCUSR Ps=2.
	term, _, pty := newSpyTerm(24, 80, 0)
	feedDCS(t, term, "\x1bP$q q\x1b\\")
	want := []byte("\x1bP1$r2 q\x1b\\")
	if got := pty.Bytes(); !bytes.Equal(got, want) {
		t.Fatalf("DECSCUSR default reply = %q, want %q", got, want)
	}
}

func TestDECRQSSDECSCUSRSteadyUnderline(t *testing.T) {
	// CSI 4 SP q → steady underline (DECSCUSR Ps=4).
	term, _, pty := newSpyTerm(24, 80, 0)
	feedDCS(t, term, "\x1b[4 q\x1bP$q q\x1b\\")
	want := []byte("\x1bP1$r4 q\x1b\\")
	if got := pty.Bytes(); !bytes.Equal(got, want) {
		t.Fatalf("DECSCUSR steady-underline reply = %q, want %q", got, want)
	}
}

func TestDECRQSSDECSTBMDefault(t *testing.T) {
	// Full-screen region on a 24-row term: top 1, bottom 24 (scrollEnd is exclusive, so the 1-indexed inclusive bottom == scrollEnd == 24).
	term, _, pty := newSpyTerm(24, 80, 0)
	feedDCS(t, term, "\x1bP$qr\x1b\\")
	want := []byte("\x1bP1$r1;24r\x1b\\")
	if got := pty.Bytes(); !bytes.Equal(got, want) {
		t.Fatalf("default DECSTBM reply = %q, want %q", got, want)
	}
}

func TestDECRQSSDECSTBMRegion(t *testing.T) {
	// CSI 5;20 r sets a region (1-indexed top=5, bottom=20); scrollStart=4, scrollEnd=20 (exclusive). Reply mirrors that.
	term, _, pty := newSpyTerm(24, 80, 0)
	feedDCS(t, term, "\x1b[5;20r\x1bP$qr\x1b\\")
	want := []byte("\x1bP1$r5;20r\x1b\\")
	if got := pty.Bytes(); !bytes.Equal(got, want) {
		t.Fatalf("DECSTBM region reply = %q, want %q", got, want)
	}
}

func TestDECRQSSNotRecognized(t *testing.T) {
	// An unknown setting ("z") nacks with `DCS 0 $ r ST` and no echo (xterm's documented "not recognized" reply — better than the prior silent swallow). DECSLRM ("s") answers `1 $ r 1;80s` now (rect_ops batch), pinned by TestDECRQSSDECSLRM.
	term, _, pty := newSpyTerm(24, 80, 0)
	feedDCS(t, term, "\x1bP$qz\x1b\\")
	want := []byte("\x1bP0$r\x1b\\")
	if got := pty.Bytes(); !bytes.Equal(got, want) {
		t.Fatalf("unrecognized reply for z = %q, want %q", got, want)
	}
}

func TestDECRQSSDoesNotTrashSixelHook(t *testing.T) {
	// The DECRQSS routing reuses the Hook/Put/PutSlide/Unhook surface that Sixel lives on; make sure a DECRQSS session clearing in Unhook doesn't leave decrqssActive set so a subsequent DCS bare-`q` is still treated as Sixel (a regression guard for the shared surface).
	term, _, pty := newSpyTerm(5, 10, 0)
	feedDCS(t, term, "\x1bP$qm\x1b\\") // DECRQSS — drains into decrqssBody
	if got := pty.Bytes(); !bytes.Equal(got, []byte("\x1bP1$r0m\x1b\\")) {
		t.Fatalf("DECRQSS pre-sixel = %q", got)
	}
	// decrqssActive must be false now: feeding a bare-q DCS should start a sixel decoder (not be dropped as "DECRQSS body").
	pty.Reset()
	feedDCS(t, term, "\x1bPq\x1b\\") // bare DCS q, empty sixel
	// An empty sixel stream Unhooks to a zero-size graphic that's dropped, so there's no image + no reply — the guard is that t.decrqssActive is false (no panic, no misroute). If decrqssActive leaked true, the empty-body bare-q would instead reply `DCS 0 $ r ST` into the pty buffer.
	if got := pty.Bytes(); len(got) != 0 {
		t.Fatalf("post-DECRQSS bare-q sixel misrouted into DECRQSS: %q", got)
	}
}

//  The m arm answers the EXACTING style (unlike writeSgr's lossy screen replay): fancy underlines carry `4:{2|3|4|5}` and the underline color rides SGR 58, ghostty's DECRQSS `sgr` shape (dcs.zig "DECRQSS response encoding") minus its blink/overline bits — crane parses SGR 5/53 but models neither, so claiming them in a reply would advertise a no-op.

func TestDECRQSSSGRFancyUnderlines(t *testing.T) {
	// 4:2 double / 4:3 curl / 4:4 dotted / 4:5 dashed round-trip their subparameter. 4:1-style plain underline answers plain `4` (applySGR's [4, other] default), matching both crane's model and ghostty.
	for _, tc := range []struct{ sgr, want string }{
		{"4:2", "4:2"},
		{"4:3", "4:3"},
		{"4:4", "4:4"},
		{"4:5", "4:5"},
		{"4", "4"},
	} {
		term, _, pty := newSpyTerm(24, 80, 0)
		feedDCS(t, term, "\x1b["+tc.sgr+"m\x1bP$qm\x1b\\")
		want := []byte("\x1bP1$r0;" + tc.want + "m\x1b\\")
		if got := pty.Bytes(); !bytes.Equal(got, want) {
			t.Fatalf("underline %s reply = %q, want %q", tc.sgr, got, want)
		}
	}
}

func TestDECRQSSSGRBoldCurlMatchesGhostty(t *testing.T) {
	// ghostty's DECRQSS test: bold + curly → "\x1BP1$r0;1;4:3m\x1B\\".
	term, _, pty := newSpyTerm(24, 80, 0)
	feedDCS(t, term, "\x1b[1;4:3m\x1bP$qm\x1b\\")
	if got, want := pty.String(), "\x1bP1$r0;1;4:3m\x1b\\"; got != want {
		t.Fatalf("bold+curl reply = %q, want %q", got, want)
	}
}

func TestDECRQSSSGRUnderlineColorRidesSGR58(t *testing.T) {
	// SGR 58 (Setulc's wire form) must round-trip as a 58 param — writeSgr drops it, the reply must not.
	term, _, pty := newSpyTerm(24, 80, 0)
	feedDCS(t, term, "\x1b[58;2;13;24;44m\x1bP$qm\x1b\\")
	if got, want := pty.String(), "\x1bP1$r0;58;2;13;24;44m\x1b\\"; got != want {
		t.Fatalf("underline color reply = %q, want %q", got, want)
	}
	// 58;5; indexed form too.
	pty.Reset()
	feedDCS(t, term, "\x1b[4;58;5;7m\x1bP$qm\x1b\\")
	if got, want := pty.String(), "\x1bP1$r0;4;58;5;7m\x1b\\"; got != want {
		t.Fatalf("underline+indexed color reply = %q, want %q", got, want)
	}
}

func TestDECRQSSSGRColorsSemicolonForm(t *testing.T) {
	// Colors answer in the semicolon form (the DECRQSS convention): named, 256-index, and direct RGB all reset to their SGR wire shape (a later 38;2 wins over the earlier named fg — last-wins, sgr.go's loop).
	term, _, pty := newSpyTerm(24, 80, 0)
	feedDCS(t, term, "\x1b[91;48;5;42;38;2;255;0;1m\x1bP$qm\x1b\\")
	if got, want := pty.String(), "\x1bP1$r0;38;2;255;0;1;48;5;42m\x1b\\"; got != want {
		t.Fatalf("colors reply = %q, want %q", got, want)
	}
}

func TestDECRQSSSGRUnrenderedAttrsAreSilent(t *testing.T) {
	// 53 (overline) and 5 (blink) are parsed but modeled by nothing in crane (grid has no such flags; sgr.go attrBlink* are documented no-ops) — the reply must NOT carry a description of a style the terminal cannot hold (no 53 / no 5 in the output, still a valid 1$r form).
	for _, attr := range []string{"53", "5"} {
		term, _, pty := newSpyTerm(24, 80, 0)
		feedDCS(t, term, "\x1b["+attr+"m\x1bP$qm\x1b\\")
		if got, want := pty.String(), "\x1bP1$r0m\x1b\\"; got != want {
			t.Fatalf("SGR %s reply = %q, want %q (unrendered attr leaked)", attr, got, want)
		}
	}
}

func TestDECRQSSTrackEchoStates(t *testing.T) {
	// The esctest set-then-query selectors: each replies `1 $ r {current} {mnemonic}`; supported-but-unqueried states carry the tracked defaults.
	cases := []struct{ body, want string }{
		{"\x1b[65;1\"p\x1bP$q\"p\x1b\\", "\x1bP1$r65;1\"p\x1b\\"}, // DECSCL echoes level + C1 flag
		{"\x1b[1\"q\x1bP$q\"q\x1b\\", "\x1bP1$r1\"q\x1b\\"},       // DECSCA armed → 1
		{"\x1b[0\"q\x1bP$q\"q\x1b\\", "\x1bP1$r0\"q\x1b\\"},       // DECSCA off → 0
		{"\x1b[1$}\x1bP$q$}\x1b\\", "\x1bP1$r1$}\x1b\\"},          // DECSASD status display
		{"\x1b[2$~\x1bP$q$~\x1b\\", "\x1bP1$r2$~\x1b\\"},          // DECSSDT status line type
		{"\x1b[1*x\x1bP$q*x\x1b\\", "\x1bP1$r1*x\x1b\\"},          // DECSACE extent
		{"\x1b[24*|\x1bP$q*|\x1b\\", "\x1bP1$r24*|\x1b\\"},        // DECSNLS lines per screen
		{"\x1b[24t\x1bP$qt\x1b\\", "\x1bP1$r24t\x1b\\"},           // DECSLPP lines per page (Ps is the count)
		{"\x1b[27t\x1bP$qt\x1b\\", "\x1bP1$r27t\x1b\\"},           // DECSLPP another count
		{"\x1b[?69h\x1bP$qs\x1b\\", "\x1bP1$r1;80s\x1b\\"},        // DECSLRM unset margins report the full width
	}
	for _, c := range cases {
		term, _, pty := newSpyTerm(25, 80, 0)
		feedDCS(t, term, c.body)
		if got := pty.String(); got != c.want {
			t.Errorf("body %q reply = %q, want %q", c.body, got, c.want)
		}
	}
}
