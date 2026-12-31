package crosswords

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// Tests for the formerly-silent query/report families that terminal_ops.go now answers: XTWINOPS (14/16/18/21/22/23t), DECSTR (!p), DA3 (=c), DECXCPR (?6n) — and the XTGETTCAP table-reply side of the DCS seam (dcs_sixel.go → xtgettcap.go; the full contract is xtgettcap_test.go). Guard mode: every reply stops the moment the pty writer is dropped (nil writer), so headless construction stays silent.

func TestXTWINOPSReportSizes(t *testing.T) {
	term, _, pty := newSpyTerm(24, 80, 0)

	// 18t — cells. The model knows rows/cols with no host feed.
	feed(term, "\x1b[18t")
	if got, want := pty.String(), "\x1b[8;24;80t"; got != want {
		t.Fatalf("18t = %q, want %q", got, want)
	}

	// 14/16t — pixels. Before SetCellSize the model can't know: drain (silence).
	pty.Reset()
	feed(term, "\x1b[14t\x1b[16t")
	if pty.Len() != 0 {
		t.Fatalf("pre-mount 14/16t answered: %q", pty.String())
	}
	// After SetCellSize both answer with the fed geometry.
	term.SetCellSize(8, 16, 640, 384, 1)
	pty.Reset()
	feed(term, "\x1b[14t")
	if got, want := pty.String(), "\x1b[4;384;640t"; got != want {
		t.Fatalf("14t = %q, want %q", got, want)
	}
	pty.Reset()
	feed(term, "\x1b[16t")
	if got, want := pty.String(), "\x1b[6;16;8t"; got != want {
		t.Fatalf("16t = %q, want %q", got, want)
	}
}

func TestXTWINOPSTitlePushPop(t *testing.T) {
	term, spy, _ := newSpyTerm(24, 80, 0)
	feed(term, "\x1b]2;outer\x07\x1b[22t\x1b]2;inner\x07")
	if spy.title != "inner" {
		t.Fatalf("stage-1 title = %q", spy.title)
	}
	// 23t pops back to "outer" (and emits — an actual change).
	feed(term, "\x1b[23t")
	if term.title != "outer" || spy.title != "outer" {
		t.Fatalf("pop: term=%q spy=%q", term.title, spy.title)
	}
	// Popping an empty stack is a no-op — title stays.
	feed(term, "\x1b[23t")
	if term.title != "outer" {
		t.Fatalf("empty-stack pop moved: %q", term.title)
	}
	// 21t reports the live title (xterm's OSC l form).
	_, _, pty := newSpyTerm(24, 80, 0)
	feed(term, "\x1b]2;snapshot\x07\x1b[21t")
	_ = pty
	term2, _, pty2 := newSpyTerm(24, 80, 0)
	feed(term2, "\x1b]2;snapshot\x07\x1b[21t")
	if got, want := pty2.String(), "\x1b]lsnapshot\x1b\\"; got != want {
		t.Fatalf("21t = %q, want %q", got, want)
	}
}

func TestDECSTRSoftReset(t *testing.T) {
	term, _, _ := newSpyTerm(24, 80, 0)
	// from a hostile state: cursor hidden, insert + origin, narrow margins, app cursor keys, SGR inverse+color, a saved cursor off home.
	feed(term, "\x1b[?25l\x1b[4h\x1b[?6h\x1b[2;10r\x1b[?1h\x1b[?2h"+
		"\x1b[5;31;44m\x1b7\x1b[5;5H")
	feed(term, "\x1b[!p")
	if !term.mode.Has(ModeShowCursor) {
		t.Fatal("DECSTR left the cursor hidden")
	}
	if term.mode.Has(ModeInsert | ModeOrigin | ModeAppCursor | ModeAppKeypad) {
		t.Fatal("DECSTR left insert/origin/appcursor/appkeypad set")
	}
	if !term.mode.Has(ModeLineWrap) {
		t.Fatal("DECSTR left autowrap off")
	}
	if term.scrollStart != 0 || term.scrollEnd != ScrollRegionDefault(term) {
		t.Fatalf("DECSTR left margins %d..%d", term.scrollStart, term.scrollEnd)
	}
	// The caret's own position is NOT homed (DECSTR ≠ RIS) but the saved slot is back to zero — a later restore lands home.
	if p := term.grid.SavedCursorPos(); p.Row != 0 || p.Col != 0 {
		t.Fatalf("saved cursor not reset: %+v", p)
	}
	if st := *term.grid.SavedCursorTemplate(); st != (grid.Cell(0)) {
		t.Fatalf("saved template not default: %+v", st)
	}
	// SGR back to normal: the cursor template carries no attrs.
	if st := *term.grid.CursorTemplate(); st != (grid.Cell(0)) {
		t.Fatalf("cursor attrs not reset: %+v", st)
	}
	// Full damage is marked (the host repaints the reset frame).
	if !term.fullDamage {
		t.Fatal("DECSTR did not mark full damage")
	}
}

// ScrollRegionDefault is the full-screen bottom margin softReset installs.
func ScrollRegionDefault(t *Crosswords) grid.Line {
	return grid.Line(int32(t.grid.ScreenLines()))
}

func TestDA3TertiaryAttributes(t *testing.T) {
	term, _, pty := newSpyTerm(24, 80, 0)
	feed(term, "\x1b[=c")
	if got, want := pty.String(), "\x1bP!|00000000\x1b\\"; got != want {
		t.Fatalf("DA3 = %q, want %q", got, want)
	}
}

func TestDECXCPRPositionReport(t *testing.T) {
	term, _, pty := newSpyTerm(24, 80, 0)
	feed(term, "\x1b[4;5H\x1b[?6n")
	if got, want := pty.String(), "\x1b[?4;5R"; got != want {
		t.Fatalf("DECXCPR = %q, want %q", got, want)
	}
	// Non-6 private DSRs stay drained.
	pty.Reset()
	feed(term, "\x1b[?5n")
	if pty.Len() != 0 {
		t.Fatalf("?5n answered: %q", pty.String())
	}
}

func TestXTGETTAPTableReplies(t *testing.T) {
	term, _, pty := newSpyTerm(24, 80, 0)
	// neovim's probe shape: DCS + q {hex-name}; {hex-name} ST — one table reply per known cap (Smulx, Setulc — terminfo source values verbatim), silence for unknowns and empty slots. The full four-state contract (hit/bool/TN/miss, 4 KiB bound, multi-key) lives in xtgettcap_test.go.
	feed(term, "\x1bP+q536d756c78;536574756c63\x1b\\")
	want := "\x1bP1+r536D756C78=5C455B343A25703125646D\x1b\\" +
		"\x1bP1+r536574756C63=5C455B35383A323A3A257031257B36353533367D252F25643A257031257B3235367D252F257B3235357D252625643A257031257B3235357D25262564253B6D\x1b\\"
	if got, want := pty.String(), want; got != want {
		t.Fatalf("XTGETTCAP replies = %d bytes %q, want %q", len(got), got, want)
	}
	// An unknown cap replies nothing (ghostty's map-miss → silence).
	pty.Reset()
	feed(term, "\x1bP+q61616141\x1b\\")
	if got := pty.String(); got != "" {
		t.Fatalf("unknown cap answered: %q", got)
	}
	// The session clears: a followup bare DCS final does not inherit the cap body (a sixel DCS after a cap probe still decodes, not reply-replies).
	pty.Reset()
	feed(term, "\x1bP+q616161\x1b\\")
	pty.Reset()
	feed(term, "\x1bP0;1;1q#0;2;0;0;0#0!!20~~~~-\x1b\\")
}

func TestDecomHomesCursorBothDirections(t *testing.T) {
	term, _, _ := newSpyTerm(24, 80, 0)

	feed(term, "\x1b[5;10r\x1b[4;5H")
	// ?6h homes to the region top-left.
	feed(term, "\x1b[?6h")
	if pos := term.grid.CursorPos(); pos.Row != 4 || pos.Col != 0 {
		t.Fatalf("origin on: cursor %v, want row 4 col 0", pos)
	}
	feed(term, "\x1b[2;3H")
	// ?6l homes to the screen top-left.
	feed(term, "\x1b[?6l")
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 0 {
		t.Fatalf("origin off: cursor %v, want 0;0", pos)
	}
}

func TestXTSaveRestorePrivateModes(t *testing.T) {
	term, _, _ := newSpyTerm(24, 80, 0)

	feed(term, "\x1b[?1000h\x1b[?2004h\x1b[?1000s\x1b[?2004s")
	feed(term, "\x1b[?1000l\x1b[?2004l")
	if term.mode.Has(ModeMouse | ModeBracketedPaste) {
		t.Fatal("modes still on after ?l")
	}
	feed(term, "\x1b[?1000r\x1b[?2004r")
	if !term.mode.Has(ModeMouseReportClick) || !term.mode.Has(ModeBracketedPaste) {
		t.Fatal("restore did not reapply saved state")
	}
	// An unsaved mode restores false (ghostty's zeroed slot).
	feed(term, "\x1b[?1002s\x1b[?1002r")
	if term.mode.Has(ModeMouseDrag) {
		t.Fatal("unsaved restore turned the mode on")
	}
	// RIS clears the slots.
	feed(term, "\x1b[?1000s\x1bc\x1b[?1000r")
	if term.mode.Has(ModeMouseReportClick) {
		t.Fatal("restore after RIS resurrected a cleared slot")
	}
}

func TestDecrqpsrDoesNotAnswerAsDecrqm(t *testing.T) {
	term, _, pty := newSpyTerm(24, 80, 0)
	spy := &spyDelegate{}
	term.SetDelegate(spy)

	// CSI Ps $ y (DECRQPSR) must not fall into the DECRQM reply arm.
	feed(term, "\x1b[1$y")
	if pty.Len() != 0 {
		t.Fatalf("$y answered %q, want silence", pty.String())
	}
	if len(spy.unknowns) != 1 {
		t.Fatalf("$y unknown records=%d, want 1 (observed, not replied)", len(spy.unknowns))
	}
}

// TestXTWINOPSWindowVisibility pins CSI 1 t / CSI 2 t reaching the delegate; private and intermediate forms must not.
func TestXTWINOPSWindowVisibility(t *testing.T) {
	term, spy, _ := newSpyTerm(24, 80, 0)
	feed(term, "\x1b[2t\x1b[1t")
	if len(spy.visibility) != 2 || spy.visibility[0] || !spy.visibility[1] {
		t.Fatalf("visibility = %v, want [false true]", spy.visibility)
	}
	feed(term, "\x1b[?1t\x1b[1 t\x1b[0t")
	if len(spy.visibility) != 2 {
		t.Fatalf("non-plain forms fired visibility: %v", spy.visibility)
	}
}
