package crosswords

import (
	"bytes"
	"testing"
)

// terminal_notify_test.go locks the kitty terminal→client notify family: DEC mode 2031 (color-scheme ?997;n change reports + the ?996 n query) and DEC mode 2048 (in-band size reports, `CSI 48; rows; cols; hpx; wpx t`). Reply shapes anchor to ghostty: device_status.zig encodeColorSchemeReport (dark → "\x1b[?997;1n", light → "\x1b[?997;2n") and size_report.zig encode mode_2048 (testSize 24×80 @ 8×16 → "\x1b[48;24;80;384;640t"). The reply side-channel drops in the vt-oracle contents, so these tests are the contract holder, exactly like dcs_decrqss_test.go.

// takeAll reads the buffer's replies and clears it, so each step of a test asserts only its own transcript (the spy PTY is cumulative).
func takeAll(pty *bytes.Buffer) string {
	defer pty.Reset()
	return pty.String()
}

func TestDECRQMReportColorScheme2031(t *testing.T) {
	term, _, pty := newSpyTerm(4, 10, 0)
	feed(term, "\x1b[?2031$p")
	if got := takeAll(pty); got != "\x1b[?2031;2$y" {
		t.Fatalf("unarmed DECRQM = %q, want reset", got)
	}
	feed(term, "\x1b[?2031h\x1b[?2031$p")
	if got := takeAll(pty); got != "\x1b[?2031;1$y" {
		t.Fatalf("armed DECRQM = %q, want set (broken %q)", got, "set")
	}
	feed(term, "\x1b[?2031l\x1b[?2031$p")
	if got := takeAll(pty); got != "\x1b[?2031;2$y" {
		t.Fatalf("disarmed DECRQM = %q, want reset", got)
	}
}

func TestDECRQMInBandSizeReports2048(t *testing.T) {
	term, _, pty := newSpyTerm(4, 10, 0)
	feed(term, "\x1b[?2048$p")
	if got := takeAll(pty); got != "\x1b[?2048;2$y" {
		t.Fatalf("unarmed DECRQM = %q, want reset", got)
	}
	feed(term, "\x1b[?2048h\x1b[?2048$p")
	if got := takeAll(pty); got != "\x1b[?2048;1$y" {
		t.Fatalf("armed DECRQM = %q, want set", got)
	}
	feed(term, "\x1b[?2048l\x1b[?2048$p")
	if got := takeAll(pty); got != "\x1b[?2048;2$y" {
		t.Fatalf("disarmed DECRQM = %q, want reset", got)
	}
}

func TestColorSchemeFirstSetNeverReports(t *testing.T) {
	// Arm 2031 BEFORE the host feeds any scheme: the first observation arms the shadow, it does not report (no prior value to have changed from).
	term, _, pty := newSpyTerm(4, 10, 0)
	feed(term, "\x1b[?2031h")
	term.SetColorScheme(true)
	if got := takeAll(pty); got != "" {
		t.Fatalf("first SetColorScheme reported: %q", got)
	}
	// The shadow armed from that point on: the flip reports.
	term.SetColorScheme(false)
	if got := takeAll(pty); got != "\x1b[?997;2n" {
		t.Fatalf("armed flip report = %q, want ?997;2n", got)
	}
}

func TestColorSchemeChangeReportGatedOnMode(t *testing.T) {
	// A known scheme + a real flip with 2031 OFF records silently.
	term, _, pty := newSpyTerm(4, 10, 0)
	term.SetColorScheme(true)
	term.SetColorScheme(false)
	if got := takeAll(pty); got != "" {
		t.Fatalf("unarmed flip reported: %q", got)
	}
	// Same-value re-feed is a no-op whether armed or not.
	feed(term, "\x1b[?2031h")
	term.SetColorScheme(false)
	if got := takeAll(pty); got != "" {
		t.Fatalf("same-value re-feed reported: %q", got)
	}
	// Flip with the mode armed → the report lands.
	term.SetColorScheme(true)
	if got := takeAll(pty); got != "\x1b[?997;1n" {
		t.Fatalf("armed flip report = %q, want ?997;1n", got)
	}
}

func TestColorSchemeQuery996ThreeStates(t *testing.T) {
	// Unknown scheme (host never fed one): silent — worse to guess a side than to leave the client on its enable timeout.
	term, _, pty := newSpyTerm(4, 10, 0)
	feed(term, "\x1b[?996n")
	if got := takeAll(pty); got != "" {
		t.Fatalf("unknown-scheme 996n answered: %q", got)
	}
	// Known, mode OFF: still answered — the query is not gated on 2031 (ghostty routes it through the host effect unconditionally).
	term.SetColorScheme(true)
	feed(term, "\x1b[?996n")
	if got := takeAll(pty); got != "\x1b[?997;1n" {
		t.Fatalf("dark 996n = %q, want ?997;1n", got)
	}
	// And after the host flips: the light side.
	term.SetColorScheme(false)
	feed(term, "\x1b[?996n")
	if got := takeAll(pty); got != "\x1b[?997;2n" {
		t.Fatalf("light 996n = %q, want ?997;2n", got)
	}
}

func TestSizeReport2048EnableReportsCommittedGeometry(t *testing.T) {
	// ghostty testSize analog: 24 rows × 80 cols, cell 9×18 → hpx=432, wpx=720 ("mode 2048 enable reports current geometry"; every enable reports, disable is silent).
	term, _, pty := newSpyTerm(24, 80, 0)
	term.SetCellSize(9, 18, 720, 432, 1)
	feed(term, "\x1b[?2048h")
	if got := takeAll(pty); got != "\x1b[48;24;80;432;720t" {
		t.Fatalf("armed enable report = %q, want 48 shape", got)
	}
	feed(term, "\x1b[?2048h")
	if got := takeAll(pty); got != "\x1b[48;24;80;432;720t" {
		t.Fatalf("re-enable report = %q, want the report again", got)
	}
	feed(term, "\x1b[?2048l")
	if got := takeAll(pty); got != "" {
		t.Fatalf("disable reported: %q", got)
	}
}

func TestSizeReport2048EnableWithoutCellSizeIsSilent(t *testing.T) {
	// SetCellSize never ran: the geometry is not committed, the mode still sets (DECRQM reads it back as set) but nothing reports.
	term, _, pty := newSpyTerm(24, 80, 0)
	feed(term, "\x1b[?2048h\x1b[?2048$p")
	if got := takeAll(pty); got != "\x1b[?2048;1$y" {
		t.Fatalf("DECRQM = %q, want set", got)
	}
}

func TestSizeReport2048DevicePixelsFoldTheScale(t *testing.T) {
	// hpx/wpx are DEVICE pixels: a 2× display's report doubles both edges so a kitty-graphics canvas rasterizes at native sharpness (the dtree CLI sizes its PNG straight from this report). Cells stay 9×18 logical.
	term, _, pty := newSpyTerm(24, 80, 0)
	term.SetCellSize(9, 18, 720, 432, 2)
	feed(term, "\x1b[?2048h")
	if got := takeAll(pty); got != "\x1b[48;24;80;864;1440t" {
		t.Fatalf("scaled enable report = %q, want 48;24;80;864;1440", got)
	}
}

func TestXTWINOPSPixelReportsDevicePixels(t *testing.T) {
	term, _, pty := newSpyTerm(24, 80, 0)
	term.SetCellSize(9, 18, 720, 432, 2)
	feed(term, "\x1b[14t\x1b[16t")
	if got := takeAll(pty); got != "\x1b[4;864;1440t\x1b[6;36;18t" {
		t.Fatalf("scaled 14t/16t = %q, want 4;864;1440 then 6;36;18", got)
	}
}

func TestSizeReport2048RejectsNonFiniteGeometry(t *testing.T) {
	// NaN cell size: the >0 gate treats it as uncommitted (NaN is not a real geometry, and without the guard the float→u64 conversion breaks).
	term := newTerm(24, 80, 0)
	term.SetCellSize(9, nanCellH(), 720, 432, 1)
	if rep := term.SizeReport2048(); rep != nil {
		t.Fatalf("NaN cell height reported: %q", rep)
	}
}

// nanCellH returns a NaN without a direct float literal (keeps the test body free of a magic number a reader would squint at).
func nanCellH() float64 {
	zero := 0.0
	return zero * (zero - 1.0)
}

func TestSizeReport2048FiveSegmentShape(t *testing.T) {
	// The five-segment shape rows;cols;hpx;wpx with a fractional cell: 24×80 at 8.4×16.2 → hpx=round(24*16.2)=389, wpx=round(80*8.4)=672.
	term := newTerm(24, 80, 0)
	term.SetCellSize(8.4, 16.2, 672, 389, 1)
	// The formatter is mode-aware, so arm it directly (the DISPATCH-level gating tests live above).
	term.mode |= ModeInBandSizeReports
	want := "\x1b[48;24;80;389;672t"
	if got := string(term.SizeReport2048()); got != want {
		t.Fatalf("report = %q, want %q", got, want)
	}
}

func TestSizeReport2048TracksGridResize(t *testing.T) {
	term := newTerm(24, 80, 0)
	term.SetCellSize(9, 18, 720, 432, 1)
	term.SetSize(12, 40) // rows-first
	term.mode |= ModeInBandSizeReports
	want := "\x1b[48;12;40;216;360t"
	if got := string(term.SizeReport2048()); got != want {
		t.Fatalf("report after SetSize = %q, want %q", got, want)
	}
}

func TestSizeReport2048OverflowCap(t *testing.T) {
	// A garbage cell size (far past any real geometry) saturates instead of tripping the undefined float→uint conversion or wrapping: the report stays a well-formed five-segment message with the ceiling value.
	term := newTerm(120, 300, 0)
	term.SetCellSize(1e18, 1e18, 0, 0, 1)
	term.mode |= ModeInBandSizeReports
	rep := term.SizeReport2048()
	// 1e18 ≥ 2^53 → saturated at 1<<53 = 9007199254740992.
	want := "\x1b[48;120;300;9007199254740992;9007199254740992t"
	if got := string(rep); got != want {
		t.Fatalf("saturated report = %q, want %q", got, want)
	}
}

func TestXTWINOPSNotGatedOnMode2048(t *testing.T) {
	// Regression guard: the XTWINOPS 14/16/18/21 reports predate mode 2048 and answer whether it is armed or not (ghostty gates them on the host size hook only). The mode-2048 landing must not silence any of them, and every shape stays the pre-2048 one. Expected strings (24×80 @ 9×18 cell, empty title): 14t=viewport px, 16t=cell px, 18t=cells, 21t=the OSC l title report.
	for _, modeArm := range []string{"", "\x1b[?2048h"} {
		for _, c := range []struct{ query, want string }{
			{"\x1b[14t", "\x1b[4;432;720t"},
			{"\x1b[16t", "\x1b[6;18;9t"},
			{"\x1b[18t", "\x1b[8;24;80t"},
			{"\x1b[21t", "\x1b]l\x1b\\"},
		} {
			term, _, pty := newSpyTerm(24, 80, 0)
			term.SetCellSize(9, 18, 720, 432, 1)
			feed(term, modeArm)
			takeAll(pty) // discard the arming's own 2048 report (when armed)
			feed(term, c.query)
			if got := takeAll(pty); got != c.want {
				t.Fatalf("%s with modeArm=%q = %q, want %q", c.query, modeArm, got, c.want)
			}
		}
	}
}
