package crosswords

import (
	"bytes"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
	"github.com/antgroup/hugescm/modules/vt/parser"
)

// ghostty_stream_effects_parity_test.go — deltas against the upstream stream_terminal.zig (vt-1.0.0) OSC/color-query/semantic-prompt/effect-callback family; roster and NB verdicts in docs/serow-vt-roadmap.md.

// titleCountDelegate adds a call count on top of spyDelegate, pinning "each effect fires exactly once / nothing fires without a delegate".
type titleCountDelegate struct {
	spyDelegate
	calls int
}

func (d *titleCountDelegate) OnTitle(t string) {
	d.calls++
	d.spyDelegate.OnTitle(t)
}

// newCountingTerm builds a terminal wired with a pty writer and the counting delegate.
func newCountingTerm(rows, cols int) (*Crosswords, *titleCountDelegate, *bytes.Buffer) {
	term := newTerm(rows, cols, 0)
	pty := &bytes.Buffer{}
	term.SetPTYWriter(pty)
	d := &titleCountDelegate{}
	term.SetDelegate(d)
	return term, d, pty
}

// feedSplit feeds the sequence split in half through one shared parser (feed() builds a fresh parser each time, so a continuation must share one).
func feedSplit(term *Crosswords, first, second string) {
	p := parser.New()
	p.Advance(term, []byte(first))
	p.Advance(term, []byte(second))
}

// Upstream "OSC color query responses" — verdict: silent without an override, chained queries answered one by one, mixed set+query answering only the query slot; after 112 clears, 12;? is silent (upstream falls back to fg, divergence in the ledger).
func TestGhosttyOSCColorQueryReplyMatrix(t *testing.T) {
	term, _, pty := newSpyTerm(2, 10, 0)
	feed(term, "\x1b]10;?\x07")
	feed(term, "\x1b]11;?\x1b\\")
	if got := pty.String(); got != "" {
		t.Fatalf("the 10/11 queries without an override must not answer: %q", got)
	}
	// The three chained queries echo their overrides one by one (same as upstream's three concatenated replies).
	feed(term, "\x1b]10;rgb:01/02/03\x07")
	feed(term, "\x1b]11;rgb:04/05/06\x07")
	feed(term, "\x1b]12;rgb:07/08/09\x07")
	pty.Reset()
	feed(term, "\x1b]10;?;?;?\x1b\\")
	want := "\x1b]10;rgb:0101/0202/0303\x1b\\" +
		"\x1b]11;rgb:0404/0505/0606\x1b\\" +
		"\x1b]12;rgb:0707/0808/0909\x1b\\"
	if got := pty.String(); got != want {
		t.Fatalf("10;?;?;? = %q, want %q", got, want)
	}
	// Mixed set+query: the same index is set then queried, answering the fresh value.
	pty.Reset()
	feed(term, "\x1b]4;2;rgb:12/34/56;2;?\x1b\\")
	if got, want := pty.String(), "\x1b]4;2;rgb:1212/3434/5656\x1b\\"; got != want {
		t.Fatalf("mixed set+query = %q, want %q", got, want)
	}
	// After 112 clears, 12;? stays silent (upstream falls back to the cursor color, divergence).
	pty.Reset()
	feed(term, "\x1b]112\x1b\\")
	feed(term, "\x1b]12;?\x07")
	if got := pty.String(); got != "" {
		t.Fatalf("12;? after the clear must stay silent: %q", got)
	}
}

// Upstream "OSC 11 set and reset background color" — verdict: 111 clears back to the theme default (nil), semantically equivalent.
func TestGhosttyOSC11BackgroundSetReset(t *testing.T) {
	term, _, _ := newSpyTerm(1, 4, 0)
	feed(term, "\x1b]11;rgb:00/ff/00\x07")
	if c := term.ReadPaletteColor(int(grid.NamedBackground)); c == nil || *c != (ColorRGB{0, 0xff, 0}) {
		t.Fatalf("bg override=%v", c)
	}
	feed(term, "\x1b]111\x07")
	if term.ReadPaletteColor(int(grid.NamedBackground)) != nil {
		t.Fatal("OSC 111 did not clear the bg override")
	}
}

// Upstream "palette dirty flag set on color change" — verdict: basco's equivalent dirty flag is fullDamage (the SpecialColor family is carried by osc_color_test.go).
func TestGhosttyPaletteColorDamageFlag(t *testing.T) {
	term, _, _ := newSpyTerm(1, 4, 0)
	feed(term, "AB")
	term.fullDamage = false
	feed(term, "\x1b]4;0;rgb:ff/00/00\x07")
	if !term.fullDamage {
		t.Fatal("OSC 4 set did not flag the viewport dirty")
	}
	term.fullDamage = false
	feed(term, "\x1b]104;0\x07")
	if !term.fullDamage {
		t.Fatal("OSC 104;0 reset did not flag the viewport dirty")
	}
}

// Upstream "kitty color protocol set/reset palette" — OSC 21 is wired: palette slots and foreground/background/cursor set/reset/query through the existing color paths, no unknown fan-out.
func TestGhosttyKittyColorProtocolWired(t *testing.T) {
	term, spy, pty := newSpyTerm(2, 10, 0)
	feed(term, "\x1b]21;5=rgb:ff/00/ff;7=#aabbcc;7=\x1b\\")
	feed(term, "\x1b]21;foreground=rgb:12/34/56\x1b\\")
	feed(term, "\x1b]21;foreground=?\x1b\\")
	if got, want := pty.String(), "\x1b]21;foreground=rgb:12/34/56\x1b\\"; got != want {
		t.Fatalf("OSC 21 query reply=%q want %q", got, want)
	}
	if len(spy.unknowns) != 0 {
		t.Fatalf("OSC 21 fan-out=%d, want 0 (handled family)", len(spy.unknowns))
	}
	if c := term.ReadPaletteColor(5); c == nil || *c != (ColorRGB{0xff, 0, 0xff}) {
		t.Fatalf("palette[5]=%v", c)
	}
	if c := term.ReadPaletteColor(7); c != nil {
		t.Fatalf("palette[7] reset left %v", c)
	}
	if c := term.ReadPaletteColor(int(grid.NamedForeground)); c == nil || *c != (ColorRGB{0x12, 0x34, 0x56}) {
		t.Fatalf("foreground=%v", c)
	}
}

// Upstream "semantic prompt fresh line/new_command" (ghostty's fresh_line family, now followed): 133;L is the CR+LF fresh line only (a non-margin cursor lands on the next row at column 0); A/N do the same fresh line, then mark their kind (k absent → Prompt) and set the prompt flow.
func TestGhosttySemanticPromptFreshLine(t *testing.T) {
	term, _, _ := newSpyTerm(4, 10, 0)
	feed(term, "Hello")
	feed(term, "\x1b]133;L\x07")
	if pos := term.grid.CursorPos(); pos.Row != 1 || pos.Col != 0 {
		t.Fatalf("133;L did not fresh-line: (%d,%d), want (1,0) (upstream fresh line)", pos.Row, pos.Col)
	}
	if mark := term.grid.Row(1).SemanticPrompt(); mark != grid.SemanticPromptNone {
		t.Fatalf("133;L mark=%v, want None (fresh line is layout-only)", mark)
	}
	feed(term, "\x1b[H\x1b]133;A\x07")
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 0 {
		t.Fatalf("133;A at column 0 moved the cursor: (%d,%d), want (0,0)", pos.Row, pos.Col)
	}
	if mark := term.grid.Row(0).SemanticPrompt(); mark != grid.SemanticPromptPrompt {
		t.Fatalf("133;A mark=%v, want Prompt (k absent)", mark)
	}
	feed(term, "\x1b[1;6H\x1b]133;A\x07x")
	if pos := term.grid.CursorPos(); pos.Row != 1 || pos.Col != 1 {
		t.Fatalf("133;A fresh line: (%d,%d), want (1,1) (the fresh line first, then the x)", pos.Row, pos.Col)
	}
	if mark := term.grid.Row(1).SemanticPrompt(); mark != grid.SemanticPromptPrompt {
		t.Fatalf("133;A after fresh line mark=%v, want Prompt on the landed row", mark)
	}
	feed(term, "\x1b[H\x1b]133;N\x07")
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 0 {
		t.Fatalf("133;N at column 0 moved the cursor: (%d,%d), want (0,0) (upstream N ≡ A)", pos.Row, pos.Col)
	}
	if mark := term.grid.Row(0).SemanticPrompt(); mark != grid.SemanticPromptPrompt {
		t.Fatalf("column-0 N mark=%v, want Prompt (N ≡ A)", mark)
	}
}

// Upstream "semantic prompt end of input, then start output" — NB: basco has no cursor semantic states, B/I/C set no mark and LF clears none (divergence in the ledger).
func TestGhosttySemanticPromptCursorStates(t *testing.T) {
	term, _, _ := newSpyTerm(4, 10, 0)
	feed(term, "\x1b]133;B\x07\x1b]133;C\x07\x1b]133;I\x07")
	if mark := term.grid.Row(0).SemanticPrompt(); mark != grid.SemanticPromptNone {
		t.Fatalf("B/C/I set mark %v, want None (NB: upstream input/output cursor states)", mark)
	}
	feed(term, "\n")
	if mark := term.grid.Row(0).SemanticPrompt(); mark != grid.SemanticPromptNone {
		t.Fatalf("LF changed the line mark: %v", mark)
	}
}

// Upstream "semantic prompt prompt_start" — verdict: P never moves the cursor; k=r folds into primary (NB); cmdline options are tolerated and ignored; D passes negative codes through.
func TestGhosttySemanticPromptStartKinds(t *testing.T) {
	term, spy, _ := newSpyTerm(4, 10, 0)
	feed(term, "Hello")
	feed(term, "\x1b]133;P\x07")
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 5 {
		t.Fatalf("133;P moved the cursor: (%d,%d), want (0,5)", pos.Row, pos.Col)
	}
	if mark := term.grid.Row(0).SemanticPrompt(); mark != grid.SemanticPromptPrompt {
		t.Fatalf("133;P mark=%v, want Prompt", mark)
	}
	feed(term, "\x1b]133;P;k=r\x07")
	if mark := term.grid.Row(0).SemanticPrompt(); mark != grid.SemanticPromptPrompt {
		t.Fatalf("k=r mark=%v, want Prompt (NB: upstream right prompt)", mark)
	}
	feed(term, "\x1b[2;1H\x1b]133;P;k=c\x07")
	if mark := term.grid.Row(1).SemanticPrompt(); mark != grid.SemanticPromptContinuation {
		t.Fatalf("k=c mark=%v, want Continuation", mark)
	}
	feed(term, "\x1b[3;1H\x1b]133;P;k=x\x07")
	if mark := term.grid.Row(2).SemanticPrompt(); mark != grid.SemanticPromptPrompt {
		t.Fatalf("k=x mark=%v, want Prompt (unknown kinds fold into primary)", mark)
	}
	// Cmdline options are ignored (the line-mark model stores no command line).
	feed(term, "\x1b[4;1H\x1b]133;C;cmdline_url=ls%20-la\x07\x1b]133;C;cmdline='echo hi'\x07")
	if mark := term.grid.Row(3).SemanticPrompt(); mark != grid.SemanticPromptNone {
		t.Fatalf("C with options set mark %v, want None (NB: upstream output_start + command capture)", mark)
	}
	// D;-2 passes through; the Lx/Z rejection shapes stay silent.
	spy.cmdExitSeen, spy.cmdExitCode = false, 0
	feed(term, "\x1b]133;D;-2;err=boom\x07")
	if !spy.cmdExitSeen || spy.cmdExitCode != -2 {
		t.Fatalf("D;-2 fan-out=%v code=%d, want -2", spy.cmdExitSeen, spy.cmdExitCode)
	}
	spy.cmdExitSeen = false
	feed(term, "\x1b]133;Lx\x07\x1b]133;Z\x07")
	if spy.cmdExitSeen {
		t.Fatal("133;Lx/Z triggered OnCommandExit")
	}
}

// Upstream "bell effect callback" — no delegate does not crash; with a delegate the bell always arrives.
func TestGhosttyDesktopNotificationSplit(t *testing.T) {
	term := newTerm(2, 20, 0)
	feed(term, "\x1b]9;Ignored\x1b\\AfterNotification")
	assertRow(t, term, 0, "AfterNotification", "terminal usable after the notification without a delegate")
	term2, spy, _ := newSpyTerm(2, 20, 0)
	feedSplit(term2, "\x1b]9;Build ", "complete\x1b\\")
	if spy.notifyT != "" || spy.notifyB != "Build complete" {
		t.Fatalf("cross-write notification title=%q body=%q, want empty title + Build complete", spy.notifyT, spy.notifyB)
	}
	feed(term2, "\x1b]777;notify;Codex;Needs attention\x07")
	if spy.notifyT != "Codex" || spy.notifyB != "Needs attention" {
		t.Fatalf("OSC 777 notification title=%q body=%q", spy.notifyT, spy.notifyB)
	}
}

// Upstream "progress_report effect callback" — all five states fan once across writes; NB: basco keeps no progress state and RIS does not touch the 9;4 seam (seam survival carried by TestProgramStatusFullResetDropsAll).
func TestGhosttyProgressFanoutStates(t *testing.T) {
	term, spy, _ := newSpyTerm(2, 20, 0)
	cases := []struct {
		seq       string
		state     ProgressState
		progress  uint8
		hasProgrs bool
	}{
		{"\x1b]9;4;0;\x1b\\", ProgressRemove, 0, false},
		{"\x1b]9;4;1;42\x07", ProgressSet, 42, true},
		{"\x1b]9;4;2;7\x1b\\", ProgressError, 7, true},
		{"\x1b]9;4;3\x1b\\", ProgressIndeterminate, 0, false},
		{"\x1b]9;4;4;75\x1b\\", ProgressPause, 75, true},
	}
	for _, tc := range cases {
		mid := len(tc.seq) / 2
		spy.prog = false
		feedSplit(term, tc.seq[:mid], tc.seq[mid:])
		if !spy.prog {
			t.Fatalf("%q did not fan out across writes", tc.seq)
		}
		if spy.progress.State != tc.state || spy.progress.HasProgress != tc.hasProgrs ||
			(tc.hasProgrs && spy.progress.Progress != tc.progress) {
			t.Fatalf("%q = %+v, want state=%d progress=%d has=%v", tc.seq, spy.progress, tc.state, tc.progress, tc.hasProgrs)
		}
	}
	spy.prog = false
	feed(term, "\x1bc")
	if spy.prog {
		t.Fatal("RIS triggered a progress fan-out (NB: upstream re-sends state=remove, basco has no seam)")
	}
}

// Upstream "program_status effect callback" (the query/RIS half carried by program_status_test.go) — verdict: the reply seam is the PTY writer, absent means silent.
func TestGhosttyProgramStatusWriteSeams(t *testing.T) {
	term := newTerm(2, 20, 0) // no PTY writer, no delegate
	feed(term, "\x1b]7501;?\x1b\\\x1b]7501;state=idle\x1b\\")
	assertRow(t, term, 0, "", "terminal usable after the 7501 round without a writer")
	term2, spy, _ := newSpyTerm(2, 20, 0)
	feedSplit(term2, "\x1b]7501;state=working:id=sync:msg=U3lu", "Y2luZyBwaG90b3M=\x07")
	if len(spy.ps) != 1 {
		t.Fatalf("cross-write report landed records=%d, want 1", len(spy.ps))
	}
	if r := spy.ps[0]; r.State != ProgramStatusWorking || r.ID != "sync" || r.Msg != "Syncing photos" {
		t.Fatalf("cross-write record=%+v", r)
	}
}

// Upstream "reset effect callback" — NB: basco has no reset seam; the host observes OnProgramStatus(nil) exactly once on RIS, DECSTR does not fan.
func TestGhosttyResetEffectObservation(t *testing.T) {
	term, spy, _ := newSpyTerm(2, 20, 0)
	feed(term, "\x1b]7501;state=working:id=a\x07")
	spy.psCalls = 0
	feed(term, "\x1b[!p") // DECSTR soft reset
	if spy.psCalls != 0 || len(spy.ps) != 1 {
		t.Fatalf("DECSTR fan=%d ps=%d, want 0/1", spy.psCalls, len(spy.ps))
	}
	feed(term, "\x1bc") // RIS frame
	if spy.psCalls != 1 || len(spy.ps) != 0 {
		t.Fatalf("RIS fan=%d ps=%d, want 1/0 (reset observation seam)", spy.psCalls, len(spy.ps))
	}
}

// Upstream "window_title effect" — verdict: the delegate fires exactly once, writing proceeds without a delegate; an empty title on a fresh field is a no-op (NB: upstream still calls once).
func TestGhosttyWindowTitleDelegateFanout(t *testing.T) {
	term, d, _ := newCountingTerm(2, 20)
	feed(term, "\x1b]2;Hello World\x1b\\")
	if term.title != "Hello World" || d.calls != 1 {
		t.Fatalf("title=%q calls=%d, want Hello World/1", term.title, d.calls)
	}
	// Writing proceeds without a delegate.
	term2 := newTerm(2, 20, 0)
	feed(term2, "\x1b]2;Hello World\x1b\\")
	if term2.title != "Hello World" {
		t.Fatalf("title without a delegate=%q", term2.title)
	}
	// An empty title is a fresh no-op; clearing a non-empty title fans once.
	term3, d3, _ := newCountingTerm(2, 20)
	feed(term3, "\x1b]2;\x1b\\")
	if term3.title != "" || d3.calls != 0 {
		t.Fatalf("empty title fresh: title=%q calls=%d, want empty-title no-op (NB: upstream calls=1)", term3.title, d3.calls)
	}
	feed(term3, "\x1b]2;T\x07\x1b]2;\x1b\\")
	if term3.title != "" || d3.calls != 2 {
		t.Fatalf("title cleared: title=%q calls=%d, want empty/2", term3.title, d3.calls)
	}
}

// Upstream "window_title not changed by cancelled OSC" — CAN/SUB abandon leaves title and count untouched; a normal OSC proceeds.
func TestGhosttyWindowTitleCancelledOSC(t *testing.T) {
	term, d, _ := newCountingTerm(2, 20)
	feed(term, "\x1b]2;before\x07")
	if term.title != "before" || d.calls != 1 {
		t.Fatalf("preset title=%q calls=%d", term.title, d.calls)
	}
	for _, cancel := range []struct {
		seq  string
		name string
	}{{"\x1b]2;can\x18", "CAN"}, {"\x1b]2;sub\x1a", "SUB"}} {
		feed(term, cancel.seq)
		// Fed byte by byte (one parser retains the OSC state across Advances).
		p := parser.New()
		for i := 0; i < len(cancel.seq); i++ {
			p.Advance(term, []byte{cancel.seq[i]})
		}
		if term.title != "before" || d.calls != 1 {
			t.Fatalf("%s abandoned: title=%q calls=%d, want before/1", cancel.name, term.title, d.calls)
		}
	}
	feed(term, "\x1b]2;after\x1b\\")
	if term.title != "after" || d.calls != 2 {
		t.Fatalf("recovered: title=%q calls=%d, want after/2", term.title, d.calls)
	}
}

// Upstream "resize_window effect callback": CSI 8t reports {rows,cols} to the host without changing the grid.
func TestGhosttyResizeWindowRequest(t *testing.T) {
	term, spy, _ := newSpyTerm(24, 80, 0)
	feed(term, "\x1b[8;30;100t\x1b[8;;120t\x1b[8;10t\x1b[8;1;2;3t")
	if got := term.grid.ScreenLines(); got != 24 {
		t.Fatalf("CSI 8t changed the line count: %d, want 24", got)
	}
	if got := term.grid.Columns(); got != 80 {
		t.Fatalf("CSI 8t changed the column count: %d, want 80", got)
	}
	want := []ResizeRequest{{Rows: 30, Columns: 100}, {Rows: 0, Columns: 120}, {Rows: 10, Columns: 0}}
	if len(spy.resizes) != len(want) {
		t.Fatalf("resize requests = %+v, want %+v", spy.resizes, want)
	}
	for i := range want {
		if spy.resizes[i] != want[i] {
			t.Fatalf("resize[%d] = %+v, want %+v", i, spy.resizes[i], want[i])
		}
	}
}

// Upstream "xtversion default/with effect" — verdict: the version is a package-level var (the "serow " prefix is welded in, NB); an empty string does not fall back to a default (NB).
func TestGhosttyKittyDndParsedNotAnswered(t *testing.T) {
	term, spy, pty := newSpyTerm(2, 20, 0)
	feed(term, "\x1b]72;t=q:i=3\x1b\\")
	if got := pty.String(); got != "\x1b]72;t=q:i=3\x1b\\" {
		t.Fatalf("query echo = %q", got)
	}
	pty.Reset()
	feed(term, "\x1b]72;t=a:text/plain text/uri-list\x1b\\")
	feed(term, "\x1b]72;t=r:x=1\x1b\\")
	if want := "\x1b]72;t=R:x=1:m=0;ENOENT:no drop data available\x1b\\"; pty.String() != want {
		t.Fatalf("unregistered request = %q, want %q", pty.String(), want)
	}
	if len(spy.unknowns) != 0 {
		t.Fatalf("OSC 72 is a handled family: unknown fan-out=%d, want 0", len(spy.unknowns))
	}
	// malformed metadata frames are equally silent.
	pty.Reset()
	feed(term, "\x1b]72;t=a: x=1\x1b\\"+"\x1b]72;z=1\x1b\\")
	if pty.String() != "" {
		t.Fatalf("malformed OSC 72 leaked: pty=%q", pty.String())
	}
	feed(term, "\x1bc")
	feed(term, "ok")
	assertRow(t, term, 0, "ok", "terminal usable after the OSC 72 round")
}

// Upstream "ignores query actions" — the terminal stays sane after query/bad-payload bombardment.
func TestGhosttyQueryActionsLeaveTerminalSane(t *testing.T) {
	term, _, _ := newSpyTerm(2, 20, 0)
	feed(term, "\x1b[c\x1b[5n\x1b[6n\x1b]4;0;?\x1b\\\x1b]21;foreground=?\x1b\\"+
		"\x1b]52;c;%%%invalid-base64%%%\x1b\\\x1b_Ga=p,i=999\x1b\\\x1b_25a1;r;cp=41;x\x1b\\")
	feed(term, "Test")
	assertRow(t, term, 0, "Test", "terminal usable after the query/bad-payload bombardment")
}

// Upstream print-flow continuation marks (ghostty 1.1): under the prompt/input flow a soft wrap and every LF mark the landed row as a continuation so resize redraw walks find the whole prompt/input zone; 133;I ends the input at the next LF (the flow resets, no mark).
func TestGhosttySemanticPromptFlowContinuations(t *testing.T) {
	term, _, _ := newSpyTerm(4, 10, 0)
	// Prompt flow: the wrapped row inherits a continuation mark (ghostty marks under content != output at LF, prompt-only at the wrap seam — serow marks both at non-output).
	feed(term, "\x1b[H\x1b]133;A\x07abcdefghijklmno")
	if mark := term.grid.Row(1).SemanticPrompt(); mark != grid.SemanticPromptContinuation {
		t.Fatalf("flowed wrap mark=%v, want Continuation", mark)
	}
	if mark := term.grid.Row(0).SemanticPrompt(); mark != grid.SemanticPromptPrompt {
		t.Fatalf("prompt row mark=%v, want Prompt before testWrite", mark)
	}
	// Input flow: LF marks the landed row.
	feed(term, "\x1b]133;B\x07\r\nx")
	if mark := term.grid.Row(2).SemanticPrompt(); mark != grid.SemanticPromptContinuation {
		t.Fatalf("input LF mark=%v, want Continuation", mark)
	}
	// 133;I terminates at the next LF: the flow resets to output and the LF marks nothing.
	feed(term, "\x1b]133;I\x07\r\nmore")
	if pos := term.grid.CursorPos(); pos.Row != 3 || pos.Col != 4 {
		t.Fatalf("after I-LF cursor=(%d,%d), want (3,4)", pos.Row, pos.Col)
	}
	if mark := term.grid.Row(3).SemanticPrompt(); mark != grid.SemanticPromptNone {
		t.Fatalf("post-I LF mark=%v, want None (the flow reset)", mark)
	}
	// Output flow (133;C un-prompts a col-0 marked prompt row — the fish heuristic).
	feed(term, "\x1b[H\x1b]133;A\x07\x1b]133;C\x07")
	if mark := term.grid.Row(0).SemanticPrompt(); mark != grid.SemanticPromptNone {
		t.Fatalf("133;C un-prompt mark=%v, want None", mark)
	}
	// A C away from column 0 keeps the prompt mark while the row still holds prompt/input cells.
	feed(term, "\x1b[4;1H\x1b]133;A\x07$ \x1b[4;2H\x1b]133;C\x07")
	if mark := term.grid.Row(3).SemanticPrompt(); mark != grid.SemanticPromptPrompt {
		t.Fatalf("133;C at col>0 mark=%v, want Prompt kept", mark)
	}
}

// 133;L is the fresh line alone — it must not switch the semantic flow: an ED 2
// right after it still archives like a shell without integration, and the next
// LF marks nothing (upstream .fresh_line only moves the cursor).
func TestGhosttySemanticPromptLKeepsFlow(t *testing.T) {
	term := newTerm(4, 20, 1000)
	feed(term, "P01\r\nP02")
	feed(term, "\x1b]133;L\x07")
	feed(term, "\x1b[2J")
	if hs := term.grid.HistorySize(); hs == 0 {
		t.Fatal("133;L switched the content flow: ED 2 wiped instead of archiving")
	}

	term2 := newTerm(4, 20, 0)
	feed(term2, "\x1b]133;L\x07\n")
	if mark := term2.grid.Row(1).SemanticPrompt(); mark != grid.SemanticPromptNone {
		t.Fatalf("LF after 133;L mark=%v, want None (L leaves the flow untouched)", mark)
	}
}
