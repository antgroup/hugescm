package crosswords

import (
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// ghostty_redraw_parity_test.go — port of the upstream libghostty-vt 1.1.0
// Terminal.zig prompt-redraw resize tests ("resize prompt redraw ..."); the
// semantics live in grid/resize.go (promptPlan + the two reflow blank loops)
// and the crosswords side gates the active primary screen on the 133 flow.

// redrawWant is one upstream table row: feed at cols, resize to newCols, then
// the text and cursor the shell-redraw clearing must leave behind.
type redrawWant struct {
	cols, newCols, x, y int
	input               string
	text                string
}

// The upstream case inputs, verbatim.
const (
	redrawTwoLine = "out\r\n" +
		"\x1b]133;A;cl=line\x07" + "LLLLLLLLLLLLLLLLLLLR" + "\r\n" +
		"\x1b]133;P;k=s\x07" + "> " + "\x1b]133;B\x07" + "ls"
	redrawOneLine = "out\r\n" +
		"\x1b]133;A;cl=line\x07" + "user@host ~/d $ " + "\x1b]133;B\x07" + "echo"
	redrawBash = "out\r\n" +
		"\x1b]133;A;redraw=last;cl=line\x07" + "first" + "\r\n" +
		"\x1b]133;P;k=s\x07" + "abcdefghij"
	redrawBashWrapped = "out\r\n" +
		"\x1b]133;A;redraw=last;cl=line\x07" + "first" + "\r\n" +
		"\x1b]133;P;k=s\x07" + "abcdefghijklmno"
	redrawBashAfterCR = "0123456789abcdef\r\x1b[K" +
		"\x1b]133;A;redraw=last;cl=line\x07" + "$ ls"
	redrawBashOverOutput = "0123456789abcdef\x1b[H" +
		"\x1b]133;A;redraw=last;cl=line\x07" + "$ ls"
	redrawBashAfterFullRow = "\x1b]133;A;redraw=last;cl=line\x07" + "$ " +
		"\x1b]133;B\x07" + ": xxxxxxxx \r\x1b[A\x1b[C\x1b[C\r\n\r" +
		"\x1b]133;A;redraw=last\x07" + "$ "
)

// TestGhosttyRedrawLastReflowSplitsOrJoins = upstream "resize prompt redraw
// clears prompts that reflow splits or joins": after the resize only the text
// the shell will not redraw is left, rows are kept, and the cursor keeps its
// position with only its column clamped to the new width.
func TestGhosttyRedrawLastReflowSplitsOrJoins(t *testing.T) {
	cases := []redrawWant{
		{cols: 20, newCols: 15, x: 4, y: 2, input: redrawTwoLine, text: "out"},
		{cols: 20, newCols: 25, x: 4, y: 2, input: redrawTwoLine, text: "out"},
		{cols: 30, newCols: 8, x: 7, y: 1, input: redrawOneLine, text: "out"},
		{cols: 30, newCols: 40, x: 20, y: 1, input: redrawOneLine, text: "out"},
		{cols: 12, newCols: 6, x: 5, y: 2, input: redrawBash, text: "out\nfirst"},
		// One column narrower is enough to split the row above the cursor.
		{cols: 12, newCols: 11, x: 3, y: 3, input: redrawBashWrapped, text: "out\nfirst"},
		{cols: 12, newCols: 20, x: 3, y: 3, input: redrawBashWrapped, text: "out\nfirst"},
		{cols: 12, newCols: 6, x: 3, y: 3, input: redrawBashWrapped, text: "out\nfirst"},
		// The line takes three rows; widening keeps one blank row per old row.
		{cols: 6, newCols: 20, x: 3, y: 4, input: redrawBashWrapped, text: "out\nfirst"},
		// The output above the prompt isn't part of the line bash redraws.
		{cols: 12, newCols: 20, x: 4, y: 1, input: redrawBashAfterCR, text: "0123456789ab"},
		// Nor is the output below it.
		{cols: 12, newCols: 20, x: 4, y: 0, input: redrawBashOverOutput, text: "\ncdef"},
		// Nor is the previous command.
		{cols: 12, newCols: 20, x: 2, y: 1, input: redrawBashAfterFullRow, text: "$ : xxxxxxxx"},
	}
	for _, c := range cases {
		term := newTerm(6, c.cols, 0)
		feed(term, c.input)
		term.SetSize(6, c.newCols)
		if got := wrapMPlain(term); got != c.text {
			t.Fatalf("cols %d→%d: plain=%q want %q", c.cols, c.newCols, got, c.text)
		}
		pos := term.grid.CursorPos()
		if pos.Col != grid.Column(c.x) || pos.Row != grid.Line(c.y) {
			t.Fatalf("cols %d→%d: cursor=(%d,%d) want x=%d y=%d", c.cols, c.newCols, pos.Col, pos.Row, c.x, c.y)
		}
	}
}

// TestGhosttyRedrawKeepsPromptOnJoin = upstream "resize prompt redraw keeps the
// previous prompt when reflow joins rows": widening folds each prompt's rows
// and both prompts must stay prompt starts.
func TestGhosttyRedrawKeepsPromptOnJoin(t *testing.T) {
	term := newTerm(8, 10, 0)
	feed(term, "out\r\n"+
		"\x1b]133;A;cl=line\x07"+"P1-abcdefghijk$ "+"\x1b]133;B\x07"+"\r\n"+
		"\x1b]133;D;0\x07"+
		"\x1b]133;A;cl=line\x07"+"P2-abcdefghijk$ "+"\x1b]133;B\x07"+"ls")
	term.SetSize(8, 30)
	if got := wrapMPlain(term); got != "out\nP1-abcdefghijk$" {
		t.Fatalf("plain=%q want %q", got, "out\nP1-abcdefghijk$")
	}
	for y, want := range []grid.SemanticPrompt{grid.SemanticPromptNone, grid.SemanticPromptPrompt, grid.SemanticPromptPrompt} {
		if got := term.grid.Row(grid.Line(y)).SemanticPrompt(); got != want {
			t.Fatalf("row %d mark=%v want %v", y, got, want)
		}
	}
}

// TestGhosttyRedrawNoPileZshRedraw = upstream "resize prompt redraw doesn't
// pile up prompts when zsh redraws": the replay of zsh's post-resize redraw
// keeps exactly one "out" and one "LEFT" at every width and the cursor at y=2.
func TestGhosttyRedrawNoPileZshRedraw(t *testing.T) {
	term := newTerm(10, 80, 0)
	for i, cols := range []int{80, 60, 80, 60, 80, 100, 80, 40, 80} {
		if i > 0 {
			term.SetSize(10, cols)
		}
		var b strings.Builder
		if i > 0 {
			b.WriteString("\r\r\x1b[A\x1b[J")
		} else {
			b.WriteString("out\r\n")
		}
		b.WriteString("\x1b]133;A;cl=line\x07LEFT")
		b.WriteString(strings.Repeat(" ", cols-9))
		b.WriteString("RIGHT\r\n\x1b]133;P;k=s\x07> \x1b]133;B\x07ls")
		feed(term, b.String())
		s := wrapMPlain(term)
		if got := strings.Count(s, "out"); got != 1 {
			t.Fatalf("width %d: %d outs in %q", cols, got, s)
		}
		if got := strings.Count(s, "LEFT"); got != 1 {
			t.Fatalf("width %d: %d LEFTs in %q", cols, got, s)
		}
		if pos := term.grid.CursorPos(); pos.Row != grid.Line(2) {
			t.Fatalf("width %d: cursor row %d want 2", cols, pos.Row)
		}
	}
}

// TestGhosttyRedrawTrueClearsAbovePromptAndBelow = the redraw=true default
// (zsh): the walk lands on the prompt above the cursor's continuation run, and
// after a non-reflow resize everything from there to the bottom is blank with
// its mark kept while rows above stay untouched.
func TestGhosttyRedrawTrueClearsBelowPromptStart(t *testing.T) {
	term := newTerm(6, 20, 0)
	feed(term, "out\r\n"+
		"\x1b]133;A;cl=line\x07"+"PR "+
		"\x1b]133;B\x07"+"ls\r\n"+"extra")
	term.SetSize(6, 25)
	if got := wrapMPlain(term); got != "out" {
		t.Fatalf("plain=%q want %q (whole zone blanked)", got, "out")
	}
	for l, want := range map[int]grid.SemanticPrompt{
		0: grid.SemanticPromptNone,
		1: grid.SemanticPromptPrompt,
		2: grid.SemanticPromptContinuation,
	} {
		if got := term.grid.Row(grid.Line(l)).SemanticPrompt(); got != want {
			t.Fatalf("row %d mark=%v want %v", l, got, want)
		}
	}
}

// TestGhosttyRedrawLastCursorLineOnly = upstream "Screen: resize with
// prompt_redraw last clears only one line": only the cursor's row is cleared,
// and the marks above survive the non-reflow resize.
func TestGhosttyRedrawLastCursorLineOnly(t *testing.T) {
	term := newTerm(6, 10, 0)
	feed(term, "ABCDE\r\n"+
		"\x1b]133;A;redraw=last;cl=line\x07"+"> "+
		"\x1b]133;B\x07"+"hello\r\n"+"world")
	term.SetSize(6, 20)
	if got := wrapMPlain(term); got != "ABCDE\n> hello" {
		t.Fatalf("plain=%q want %q (cursor line only)", got, "ABCDE\n> hello")
	}
	for l, want := range map[int]grid.SemanticPrompt{
		1: grid.SemanticPromptPrompt,
		2: grid.SemanticPromptContinuation,
	} {
		if got := term.grid.Row(grid.Line(l)).SemanticPrompt(); got != want {
			t.Fatalf("row %d mark=%v want %v", l, got, want)
		}
	}
}

// TestGhosttyRedrawOffJoinLikeOutput = upstream Terminal.zig "resize reflow
// doesn't join a prompt onto the row above" under redraw=0: nothing blanks,
// and the col-0 unwrap of 133;A keeps the prompt line its own.
func TestGhosttyRedrawOffJoinLikeOutput(t *testing.T) {
	term := newTerm(5, 12, 0)
	feed(term, "0123456789abcdef\r\x1b[K"+"\x1b]133;A;redraw=0\x07"+"$ "+"\x1b]133;B\x07"+"ls")
	term.SetSize(5, 20)
	if got := wrapMPlain(term); got != "0123456789ab\n$ ls" {
		t.Fatalf("plain=%q want %q", got, "0123456789ab\n$ ls")
	}
}

// TestOSC133AX0EndsWideWrapAbove = upstream "OSC133A at x=0 ends a wide char
// wrap above it": the col-0 unwrap converts the trailing wide-lead spacer and
// drops the wrap the wide char left, so the reflow walk cannot climb past A.
func TestOSC133AX0EndsWideWrapAbove(t *testing.T) {
	term := newTerm(5, 12, 0)
	feed(term, "0123456789a中\r\x1b]133;A\x07")
	if c := cellAt(term, 0, 11); c.Wide() != grid.WideNarrow || c.WrapLine() {
		t.Fatalf("A at x=0 left the wide-lead cell: wide=%v wrap=%v want narrow/unwrapped", c.Wide(), c.WrapLine())
	}
	if c := cellAt(term, 1, 0); c.Char() != '中' || c.Wide() != grid.WideWide {
		t.Fatalf("wide char cell=%q/%v landed elsewhere", string(c.Char()), c.Wide())
	}
}

// TestOSC133PX0KeepsWrappedPromptWrap = upstream "OSC133P at x=0 keeps a
// wrapped prompt's wrap": P repaints a wrapped prompt row without unwrapping,
// so the later column resize still joins it.
func TestOSC133PX0KeepsWrappedPromptWrap(t *testing.T) {
	term := newTerm(5, 12, 0)
	feed(term, "\x1b]133;A;redraw=0\x07"+"0123456789abcdef"+"\r"+"\x1b]133;P;k=i\x07"+"cdef")
	term.SetSize(5, 20)
	if got := wrapMPlain(term); got != "0123456789abcdef" {
		t.Fatalf("plain=%q want the joined prompt (P kept the wrap)", got)
	}
}

// TestGhosttyRedrawModeParse = upstream flags.shell_redraws_prompt: A/N's redraw=
// stores the mode (0 → off, 1 → the default, last → the cursor-line form),
// absent/invalid and P keep it, and RIS resets it to true.
func TestGhosttyRedrawModeParse(t *testing.T) {
	term := newTerm(4, 10, 0)
	if term.osc133Redraw != promptRedrawTrue {
		t.Fatalf("fresh redraw mode=%v want true", term.osc133Redraw)
	}
	feed(term, "\x1b]133;A;redraw=last\x07")
	if term.osc133Redraw != promptRedrawLast {
		t.Fatalf("redraw=last → %v, want last", term.osc133Redraw)
	}
	feed(term, "\x1b]133;A;redraw=0\x07")
	if term.osc133Redraw != promptRedrawOff {
		t.Fatalf("redraw=0 → %v, want off", term.osc133Redraw)
	}
	feed(term, "\x1b]133;P;redraw=last\x07")
	if term.osc133Redraw != promptRedrawOff {
		t.Fatalf("P must not store redraw: %v, want off", term.osc133Redraw)
	}
	feed(term, "\x1b]133;A;redraw=nonsense\x07")
	if term.osc133Redraw != promptRedrawOff {
		t.Fatalf("invalid redraw keeps the stored mode: %v, want off", term.osc133Redraw)
	}
	feed(term, "\x1b]133;A;redraw=1\x07")
	if term.osc133Redraw != promptRedrawTrue {
		t.Fatalf("redraw=1 → %v, want true", term.osc133Redraw)
	}
	feed(term, "\x1b]133;A\x07")
	if term.osc133Redraw != promptRedrawTrue {
		t.Fatalf("absent redraw keeps the stored mode: %v, want true", term.osc133Redraw)
	}
	feed(term, "\x1bc")
	if term.osc133Redraw != promptRedrawTrue {
		t.Fatalf("RIS resets redraw: %v, want true", term.osc133Redraw)
	}
}

// TestGhosttyRedrawLastMultilineRowsOnly = upstream "Screen: resize with
// prompt_redraw last multiline prompt clears only last line": a rows-only
// resize reflows nothing, so the .last clearing is exactly the cursor's row.
func TestGhosttyRedrawLastMultilineRowsOnly(t *testing.T) {
	term := newTerm(6, 10, 0)
	feed(term, "\x1b]133;A;redraw=last;cl=line\x07line1\r\n"+
		"\x1b]133;P;k=s\x07line2\r\n"+
		"\x1b]133;P;k=s\x07line3")
	term.SetSize(4, 10)
	if got := wrapMPlain(term); got != "line1\nline2" {
		t.Fatalf("plain=%q want %q (cursor row only)", got, "line1\nline2")
	}
	if got := term.grid.Row(grid.Line(1)).SemanticPrompt(); got != grid.SemanticPromptContinuation {
		t.Fatalf("line2 mark=%v want continuation", got)
	}
	if got := term.grid.Row(grid.Line(2)).SemanticPrompt(); got != grid.SemanticPromptContinuation {
		t.Fatalf("blanked line3 mark=%v want continuation kept", got)
	}
	pos := term.grid.CursorPos()
	if pos.Row != grid.Line(2) || pos.Col != grid.Column(5) {
		t.Fatalf("cursor=(%d,%d) want (2,5)", pos.Row, pos.Col)
	}
}

// TestGhosttyRedrawSkippedOnAltScreen: the alt screen never reflows and never
// gets the plan; the prompt row painted there survives the resize whole.
func TestGhosttyRedrawSkippedOnAltScreen(t *testing.T) {
	term := newTerm(6, 20, 0)
	feed(term, "\x1b[?1049h\x1b]133;A;cl=line\x07$ ls\x1b]133;B\x07-l")
	term.SetSize(10, 30)
	if got := wrapMPlain(term); got != "$ ls-l" {
		t.Fatalf("alt plain=%q want the untouched prompt row", got)
	}
	if got := term.grid.Row(0).SemanticPrompt(); got != grid.SemanticPromptPrompt {
		t.Fatalf("alt row 0 mark=%v want prompt", got)
	}
}

// True's walk passes rows without a prompt mark (upstream promptIterator's
// .none arm keeps looking) until it finds the nearest prompt-marked row; a blank
// terminal with no marks anywhere stays untouched.
// True's walk passes rows without a prompt mark (upstream promptIterator's
// .none arm keeps looking) until it finds the nearest prompt-marked row or a
// continuation run; from an unmarked cursor row the plan still finds the
// prompt above and clears the zone.
func TestGhosttyRedrawTrueKeepsLookingThroughUnmarked(t *testing.T) {
	term := newTerm(6, 20, 0)
	feed(term, "\x1b]133;A\x07P1\r\n\x1b]133;B\x07")
	// Cursor moved to row 3 through two unmarked rows; the flow is input, so
	// nothing marked the way up except the LF row.
	feed(term, "\x1b[4;1Hplain")
	if mark := term.grid.Row(3).SemanticPrompt(); mark != grid.SemanticPromptNone {
		t.Fatalf("precondition: row 3 mark=%v, want None", mark)
	}
	if mark := term.grid.Row(0).SemanticPrompt(); mark != grid.SemanticPromptPrompt {
		t.Fatalf("precondition: row 0 mark=%v, want Prompt", mark)
	}
	term.SetSize(6, 24)
	for l := 0; l < term.grid.ScreenLines(); l++ {
		if got := rowText(term, l); got != "" {
			t.Fatalf("post .true row %d = %q, want blank (walk found the prompt through unmarked rows)", l, got)
		}
	}
	if got := term.grid.Row(0).SemanticPrompt(); got != grid.SemanticPromptPrompt {
		t.Fatalf("row 0 mark=%v, want Prompt kept", got)
	}
}

// TestPromptRedrawSameSizeKeepsPrompt: a host resize with unchanged dimensions must not clear the prompt the shell never heard about.
func TestPromptRedrawSameSizeKeepsPrompt(t *testing.T) {
	term := newTerm(6, 20, 0)
	feed(term, "out\r\n\x1b]133;A;cl=line\x07PR \x1b]133;B\x07ls")
	term.SetSize(6, 20)
	if got := wrapMPlain(term); got != "out\nPR ls" {
		t.Fatalf("plain=%q want %q", got, "out\nPR ls")
	}
}

// TestReplicaResizeSkipsPromptRedraw: a host-replayed replica must keep received prompt cells across resizes; the authoritative host emits the shell redraw.
func TestReplicaResizeSkipsPromptRedraw(t *testing.T) {
	term := newTerm(6, 20, 0)
	term.SetReplica(true)
	feed(term, "out\r\n\x1b]133;A;cl=line\x07PR \x1b]133;B\x07ls")
	term.SetSize(6, 25)
	if got := wrapMPlain(term); got != "out\nPR ls" {
		t.Fatalf("plain=%q want %q", got, "out\nPR ls")
	}
}
