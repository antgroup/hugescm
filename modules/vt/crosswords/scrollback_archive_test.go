package crosswords

// Main-screen ED 2 archives visible rows into scrollback instead of wiping.

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

func gridLine(l int) grid.Line {
	return grid.Line(int32(l))
}

func rowText(term *Crosswords, l int) string {
	return strings.TrimRight(string(rowRunes(term, gridLine(l))), " ")
}

func TestED2MainScreenArchivesIntoHistory(t *testing.T) {
	term := newTerm(4, 40, 1000)
	feed(term, "P01\r\nP02\r\nP03\r\nP04")
	if hs := term.grid.HistorySize(); hs != 0 {
		t.Fatalf("pre-clear history = %d, want 0", hs)
	}
	feed(term, "\x1b[0m\x1b[2J\x1b[H")
	// A full screen of content retires whole (bottom-most non-empty row+1).
	if hs, want := term.grid.HistorySize(), 4; hs != want {
		t.Fatalf("post-ED2 history = %d, want %d", hs, want)
	}
	assertRow(t, term, gridLine(-4), "P01", "archived oldest")
	assertRow(t, term, gridLine(-1), "P04", "archived newest")
	for l := range 4 {
		if got := rowText(term, l); got != "" {
			t.Fatalf("post-ED2 visible row %d = %q, want blank", l, got)
		}
	}
	// Post-clear content prints into the blank screen; the archived rows stay.
	feed(term, "FILE TOP\r\n")
	assertRow(t, term, gridLine(0), "FILE TOP", "post-clear print")
	assertRow(t, term, gridLine(-1), "P04", "archive survives")
}

func TestEraseDisplay2SkipsLeadingBlankRows(t *testing.T) {
	term := newTerm(6, 40, 1000)
	feed(term, "\r\n\r\nP03\r\nP04")
	feed(term, "\x1b[0m\x1b[2J\x1b[H")
	// Leading blanks are padding: ED 2 archives content rows only.
	if hs, want := term.grid.HistorySize(), 2; hs != want {
		t.Fatalf("post-ED2 history = %d, want %d", hs, want)
	}
	assertRow(t, term, gridLine(-2), "P03", "archived first content row")
	assertRow(t, term, gridLine(-1), "P04", "archived last content row")
	for l := range 6 {
		if got := rowText(term, l); got != "" {
			t.Fatalf("post-ED2 visible row %d = %q, want blank", l, got)
		}
	}
}

func TestCatWithoutEraseKeepsEverything(t *testing.T) {
	// Negative control: no erase byte wipes nothing; CRLF = ONLCR.
	raw, err := os.ReadFile(smokePath)
	if err != nil {
		t.Fatalf("read smoke corpus: %v", err)
	}
	term := newTerm(24, 80, 10000)
	feed(term, "$ env\r\nHOME=/home/admin\r\n") // the reported pre-cat strip
	feed(term, "$ cat docs/perf/serow-cluster-smoke.txt\r\n")
	feed(term, strings.ReplaceAll(string(raw), "\n", "\r\n")) // body, ONLCR'd
	feed(term, "\r\n$ \x1b[m")                                // trailing prompt

	for _, anchor := range []string{
		"HOME=/home/admin",      // the env output
		"$ cat docs/perf/serow", // the second prompt line
		"SEROW CLUSTER SMOKE",   // the body's head
		"OFF-block widths",      // the body's tail
	} {
		found := false
		for l := -term.grid.HistorySize(); l < term.grid.ScreenLines(); l++ {
			if strings.Contains(rowText(term, l), anchor) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("wipe-free cat lost %q (must stay resident: no erase byte EVER eats output)", anchor)
		}
	}
}

func TestED2SwallowReproKeepsPromptGap(t *testing.T) {
	// Shape: env fills the screen, cat payload leads with ESC[0m ESC[2J ESC[H.
	term := newTerm(24, 80, 10000)
	feed(term, "$ env\r\n")
	for i := range 30 {
		feed(term, "VAR_"+strconv.Itoa(i)+"=value\r\n")
	}
	feed(term, "$ cat docs/key.txt\r\n")
	foundPromptGap := func(what string) bool {
		for l := -term.grid.HistorySize(); l < term.grid.ScreenLines(); l++ {
			if strings.Contains(rowText(term, l), what) {
				return true
			}
		}
		return false
	}
	if !foundPromptGap("cat docs/key.txt") {
		t.Fatal("pre-condition: cat prompt line not on screen")
	}
	feed(term, "\x1b[0m\x1b[2J\x1b[H")
	feed(term, "SEROW CLUSTER SMOKE — cat this\r\n\r\n\x1b[m")
	if hs := term.grid.HistorySize(); hs < 24 {
		t.Fatalf("post-ED2 history = %d, want >= 24 (screen archived)", hs)
	}
	if !foundPromptGap("cat docs/key.txt") {
		t.Fatal("the cat prompt line was wiped (ED2 ate the prompt gap)")
	}
	if !foundPromptGap("VAR_29=value") {
		t.Fatal("the env output between the two prompts was wiped (ED2 ate it)")
	}
	if !foundPromptGap("SEROW CLUSTER SMOKE") {
		t.Fatal("post-erase file content missing")
	}
}

func TestED2AltScreenStaysAWipe(t *testing.T) {
	term := newTerm(4, 40, 1000)
	feed(term, "\x1b[?1049hA\r\nB\r\nC\r\nD\r\n")
	feed(term, "\x1b[2J\x1b[H")
	if hs := term.grid.HistorySize(); hs != 0 {
		t.Fatalf("alt-screen ED2 history = %d, want 0 (reset_region)", hs)
	}
}

func TestAltScreenSelectionRoundTrip(t *testing.T) {
	// Primary selection survives ?1049 excursion; alt keeps its own.
	term := newTerm(6, 40, 1000)
	feed(term, "alpha\r\nbeta\r\n")
	term.SetSelection(NewSelection(SelectionSimple, grid.NewPos(grid.Line(0), grid.Column(0)), SideLeft))
	primarySel := term.Selection()
	if primarySel == nil {
		t.Fatal("precondition: no selection")
	}
	// Enter alt: the active selection clears...
	feed(term, "\x1b[?1049h")
	if sel := term.Selection(); sel != nil {
		t.Fatalf("alt screen should start selection-free, got %v", sel)
	}
	feed(term, "vim text\r\n")
	// ...give the alt screen its own selection...
	term.SetSelection(NewSelection(SelectionSimple, grid.NewPos(grid.Line(2), grid.Column(0)), SideLeft))
	altSel := term.Selection()
	// ...and return: the primary's selection is live again, NOT the alt's.
	feed(term, "\x1b[?1049l")
	if sel := term.Selection(); sel != primarySel {
		t.Fatalf("returning home restored %v, want the primary's %v", sel, primarySel)
	}
	if sel := term.Selection(); sel == altSel {
		t.Fatalf("the alt screen's selection leaked onto the primary")
	}
	// ?47 lane: alt slot restores prior session's selection (persistent).
	feed(term, "\x1b[?47h")
	if sel := term.Selection(); sel != altSel {
		t.Fatalf("?47 swap should land on the alt slot (%v), want the previous session's %v", sel, altSel)
	}
	feed(term, "\x1b[?47l")
	if sel := term.Selection(); sel != primarySel {
		t.Fatal("?47 return should restore the primary's selection")
	}
}

// Ghostty 1.1: ED 2 while a command's output flows (133;C, held through D) erases instead of archiving — the erase comes from the command (macOS `clear` sends CED3+CED2 inside the command and would scroll the prompt it just erased away). The next 133;A restores the prompt flow and the archive resumes.
func TestED2DuringCommandOutputErases(t *testing.T) {
	term := newTerm(4, 40, 1000)
	feed(term, "P01\r\nP02\r\nP03\r\nP04\x1b[1;1H\x1b]133;A\x07\x1b]133;B\x07\x1b]133;C\x07")
	if hs := term.grid.HistorySize(); hs != 0 {
		t.Fatalf("pre-ED2 history = %d, want 0", hs)
	}
	feed(term, "\x1b[0m\x1b[2J\x1b[H")
	if hs := term.grid.HistorySize(); hs != 0 {
		t.Fatalf("post-output-ED2 history = %d, want 0 (no archive while the command runs)", hs)
	}
	for l := range 4 {
		if got := rowText(term, l); got != "" {
			t.Fatalf("post-ED2 row %d = %q, want blank", l, got)
		}
	}
	// D + a fresh prompt restores the prompt flow: a plain ED 2 archives again.
	feed(term, "\x1b]133;D;0\x07\r\n\x1b]133;A\x07next\r\nmore\x1b[2J")
	if hs := term.grid.HistorySize(); hs == 0 {
		t.Fatal("post-D ED 2 archived nothing (the prompt flow was not restored)")
	}
}

// RIS drops the 133 flow: a fresh terminal archives again even if a prior session was mid-command.
func TestED2ArchiveReturnsAfterRIS(t *testing.T) {
	term := newTerm(4, 40, 1000)
	feed(term, "P01\x1b[1;1H\x1b]133;A\x07\x1b]133;C\x07wip\x1b[2J")
	if hs := term.grid.HistorySize(); hs != 0 {
		t.Fatalf("mid-command ED 2 history = %d, want 0", hs)
	}
	feed(term, "\x1bcP02\r\nP03\r\nP\x1b[2J")
	if hs := term.grid.HistorySize(); hs == 0 {
		t.Fatal("post-RIS ED 2 archived nothing (RIS must drop the 133 flow)")
	}
}

// Ghostty 1.1: a col-0 133;A clears the wrap flag the row above held, so widening the terminal cannot join the prompt onto that output (133;A ends a soft wrap above itself; k-marked 133;P does not — shells repaint wrapped prompt rows with it).
func TestPromptStartCol0EndsWrapAbove(t *testing.T) {
	term := newTerm(6, 12, 0)
	// The wide char 中 wraps: the leading spacer at the last column carries the wrap flag.
	feed(term, "\x1b[1;1H0123456789a中\r\x1b]133;A\x07")
	if c := term.grid.Cell(grid.NewPos(0, term.grid.LastColumn())); c.WrapLine() || c.Wide() != grid.WideNarrow {
		t.Fatalf("133;A left the wide lead intact: wide=%d wrap=%v, want narrow and unwrapped", int(c.Wide()), c.WrapLine())
	}
	if c := term.grid.Row(0).Last(); c != nil && c.WrapLine() {
		t.Fatal("133;A at col 0 left the row above still wrapped")
	}
	if mark := term.grid.Row(1).SemanticPrompt(); mark != grid.SemanticPromptPrompt {
		t.Fatalf("A mark=%v, want Prompt on the landed row", mark)
	}
	// 133;P at column 0 must NOT drop the wrap above (shells repaint wrapped prompt rows with it at col 0).
	feed(term, "\x1b[3;1H0123456789a中\r\x1b]133;P\x07")
	if c := term.grid.Cell(grid.NewPos(2, term.grid.LastColumn())); c.Wide() != grid.WideLeadingSpacer || !c.WrapLine() {
		t.Fatalf("133;P dropped the row above's wrap: wide=%d wrap=%v", int(c.Wide()), c.WrapLine())
	}
	if mark := term.grid.Row(3).SemanticPrompt(); mark != grid.SemanticPromptPrompt {
		t.Fatalf("P mark=%v, want Prompt", mark)
	}
}
