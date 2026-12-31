package crosswords

import (
	"math"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// semantic_test.go — OSC 133 per-cell content tags and the command-output boundary API.

func semTerm(cols, rows, sb int) *Crosswords { return newTerm(rows, cols, sb) }

func feedSem(cw *Crosswords, s string) {
	s = strings.ReplaceAll(s, "<A>", "\x1b]133;A\x07")
	s = strings.ReplaceAll(s, "<B>", "\x1b]133;B\x07")
	s = strings.ReplaceAll(s, "<I>", "\x1b]133;I\x07")
	s = strings.ReplaceAll(s, "<C>", "\x1b]133;C\x07")
	s = strings.ReplaceAll(s, "<D>", "\x1b]133;D;0\x07")
	s = strings.ReplaceAll(s, "<Ps>", "\x1b]133;P;k=s\x07")
	feed(cw, s)
}

func semLastText(cw *Crosswords) (string, bool) {
	out, ok := cw.LastCommandOutput()
	if !ok {
		return "", false
	}
	return cw.CommandOutputText(out)
}

func TestSemanticCommandOutputBasic(t *testing.T) {
	cw := semTerm(20, 6, 100)
	feedSem(cw, "<A>$ <B>ls\r\n<C>one\r\n  two\r\n<D><A>$ <B>ec")
	out, ok := cw.LastCommandOutput()
	if !ok {
		t.Fatal("no last command output")
	}
	if !out.HasPrompt || out.Prompt != 0 {
		t.Fatalf("prompt=%v has=%v want row0", out.Prompt, out.HasPrompt)
	}
	if out.Running || out.Truncated {
		t.Fatalf("running=%v truncated=%v", out.Running, out.Truncated)
	}
	if !out.HasOutput || out.Start != grid.NewPos(1, 0) || out.End != grid.NewPos(2, 4) {
		t.Fatalf("output=%v..%v has=%v want (1,0)..(2,4)", out.Start, out.End, out.HasOutput)
	}
	if got, _ := cw.CommandOutputText(out); got != "one\n  two" {
		t.Fatalf("text=%q want %q", got, "one\n  two")
	}
}

func TestSemanticRunningOutputSoFar(t *testing.T) {
	cw := semTerm(20, 6, 100)
	feedSem(cw, "<A>$ <B>make\r\n<C>")
	out, ok := cw.LastCommandOutput()
	if !ok || !out.Running || out.HasOutput {
		t.Fatalf("out=%+v ok=%v want running with no output", out, ok)
	}
	feed(cw, "step 1\r\nstep 2")
	out, _ = cw.LastCommandOutput()
	if got, _ := cw.CommandOutputText(out); got != "step 1\nstep 2" {
		t.Fatalf("text=%q", got)
	}
	feedSem(cw, "\r\n<D>")
	out, _ = cw.LastCommandOutput()
	if out.Running {
		t.Fatal("command still running after D")
	}
}

func TestSemanticCommandWithoutOutput(t *testing.T) {
	cw := semTerm(20, 6, 100)
	feedSem(cw, "<A>$ <B>true\r\n<C><D><A>$ <B>")
	out, ok := cw.LastCommandOutput()
	if !ok {
		t.Fatal("no output record")
	}
	if !out.HasPrompt || out.Prompt != 0 || out.HasOutput {
		t.Fatalf("out=%+v want prompt 0 no output", out)
	}
	if cw.grid.Row(1).SemanticPrompt() != grid.SemanticPromptPrompt {
		t.Fatalf("row1 mark=%v want Prompt", cw.grid.Row(1).SemanticPrompt())
	}
}

func TestSemanticPreviousOutputPastEmpty(t *testing.T) {
	cw := semTerm(20, 8, 100)
	feedSem(cw, "<A>$ <B>ls\r\n<C>out\r\n<D><A>$ <B>true\r\n<C><D><A>$ <B>")
	older, ok := cw.CommandOutputAt(1)
	if !ok || !older.HasPrompt || older.Prompt != 0 {
		t.Fatalf("older=%+v ok=%v", older, ok)
	}
	if got, _ := cw.CommandOutputText(older); got != "out" {
		t.Fatalf("older text=%q", got)
	}
	last, _ := cw.LastCommandOutput()
	if last.HasOutput {
		t.Fatalf("last=%+v want no output", last)
	}
}

func TestSemanticAbandonedPrompts(t *testing.T) {
	cw := semTerm(30, 8, 100)
	feedSem(cw, "<A>$ <B>ls\r\n<C>out\r\n<D><A>$ <B>half\r\n<A>$ <B>")
	if got, _ := semLastText(cw); got != "out" {
		t.Fatalf("text=%q want out", got)
	}
	cw = semTerm(30, 8, 100)
	feedSem(cw, "<A>$ <B>ls\r\n<C>out\r\n<D><A>$ <B>\x1b[H\x1b[2J<A>$ <B>")
	if got, _ := semLastText(cw); got != "out" {
		t.Fatalf("after clear: text=%q want out", got)
	}
	cw = semTerm(30, 8, 100)
	feedSem(cw, "<A>$ <B>ls\r\n<C>out\r\n<D><A>$ <B>true\r\n<C><D><A>$ <B>\r\n<A>$ <B>")
	out, _ := cw.LastCommandOutput()
	if out.HasOutput {
		t.Fatalf("incremental empty true output=%v want none", out)
	}
}

func TestSemanticPromptFreshLine(t *testing.T) {
	cw := semTerm(20, 6, 100)
	feedSem(cw, "<A>$ <B>printf foo\r\n<C>foo<D><A>$ <B>")
	if pos := cw.grid.CursorPos(); pos != grid.NewPos(2, 2) {
		t.Fatalf("cursor=%v want (2,2)", pos)
	}
	if got, _ := semLastText(cw); got != "foo" {
		t.Fatalf("text=%q want foo", got)
	}
	cw = semTerm(10, 6, 100)
	feedSem(cw, "<A>$ <B>echo\r\n<C>0123456789<D><A>$ <B>")
	if cw.grid.Row(1).SemanticPrompt() != grid.SemanticPromptNone {
		t.Fatalf("row1 mark=%v want None", cw.grid.Row(1).SemanticPrompt())
	}
	if cw.grid.Row(2).SemanticPrompt() != grid.SemanticPromptPrompt {
		t.Fatalf("row2 mark=%v want Prompt", cw.grid.Row(2).SemanticPrompt())
	}
	if got, _ := semLastText(cw); got != "0123456789" {
		t.Fatalf("text=%q want 0123456789", got)
	}
}

func TestSemanticInputUntilEOL(t *testing.T) {
	cw := semTerm(20, 6, 100)
	feedSem(cw, "<A>$ <I>ls\r\nout\r\n")
	if cw.osc133.kind != osc133Output {
		t.Fatalf("flow kind=%v want output", cw.osc133.kind)
	}
	out, ok := cw.LastCommandOutput()
	if !ok || out.Running {
		t.Fatalf("out=%+v ok=%v want not running", out, ok)
	}
	if got, _ := cw.CommandOutputText(out); got != "out" {
		t.Fatalf("text=%q want out", got)
	}
}

func TestSemanticOutputOnCommandRow(t *testing.T) {
	cw := semTerm(20, 6, 100)
	feedSem(cw, "<A>$ <B>ls<C> out\r\nmore")
	out, _ := cw.LastCommandOutput()
	if got, _ := cw.CommandOutputText(out); got != "out\nmore" {
		t.Fatalf("text=%q want out\\nmore", got)
	}
}

func TestSemanticMidLinePromptJunkExcluded(t *testing.T) {
	cw := semTerm(20, 6, 100)
	feedSem(cw, "junk<A>$ <B>ls\r\n<C>out\r\n<D><A>$ <B>")
	out, _ := cw.LastCommandOutput()
	if got, _ := cw.CommandOutputText(out); got != "out" {
		t.Fatalf("text=%q want out", got)
	}
}

func TestSemanticScrollbackOutput(t *testing.T) {
	cw := semTerm(20, 4, 100)
	lines := make([]string, 12)
	for i := range lines {
		lines[i] = "line " + itoa(i)
	}
	feedSem(cw, "<A>$ <B>seq\r\n<C>"+strings.Join(lines, "\r\n")+"\r\n<D><A>$ <B>")
	out, ok := cw.LastCommandOutput()
	if !ok {
		t.Fatal("no output")
	}
	if !out.HasPrompt || out.Prompt >= 0 {
		t.Fatalf("prompt=%v want scrollback row", out.Prompt)
	}
	if out.Truncated {
		t.Fatal("unexpectedly truncated")
	}
	if got, _ := cw.CommandOutputText(out); got != strings.Join(lines, "\n") {
		t.Fatalf("text=%q want all lines", got)
	}
}

func TestSemanticEvictedPromptTruncated(t *testing.T) {
	cw := semTerm(20, 4, 5)
	lines := make([]string, 30)
	for i := range lines {
		lines[i] = "line " + itoa(i)
	}
	feedSem(cw, "<A>$ <B>seq\r\n<C>"+strings.Join(lines, "\r\n"))
	out, ok := cw.LastCommandOutput()
	if !ok || !out.Running || !out.Truncated || out.HasPrompt {
		t.Fatalf("out=%+v ok=%v", out, ok)
	}
	got, _ := cw.CommandOutputText(out)
	if !strings.HasSuffix(got, "line 28\nline 29") || strings.Contains(got, "seq") {
		t.Fatalf("text=%q", got)
	}
}

func TestSemanticNoShellIntegration(t *testing.T) {
	cw := semTerm(20, 5, 100)
	feedSem(cw, "$ ls\r\nout\r\n$ ")
	if cw.SemanticPromptSeen() {
		t.Fatal("seen should be false")
	}
	if _, ok := cw.LastCommandOutput(); ok {
		t.Fatal("expected no output without OSC 133")
	}
}

func TestSemanticAltScreenIsNotOutput(t *testing.T) {
	cw := semTerm(20, 6, 100)
	feedSem(cw, "<A>$ <B>vim\r\n<C>before\r\n\x1b[?1049h")
	if _, ok := cw.LastCommandOutput(); ok {
		t.Fatal("alt screen must hide output")
	}
	feedSem(cw, "editor text\r\n<A>fake<B>")
	feedSem(cw, "\x1b[?1049l<D><A>$ <B>")
	out, ok := cw.LastCommandOutput()
	if !ok {
		t.Fatal("no output after leaving alt")
	}
	if got, _ := cw.CommandOutputText(out); got != "before" {
		t.Fatalf("text=%q want before", got)
	}
}

func TestSemanticFullResetClears(t *testing.T) {
	cw := semTerm(20, 6, 100)
	feedSem(cw, "<A>$ <B>ls\r\n<C>out")
	feedSem(cw, "\x1bc")
	if cw.SemanticPromptSeen() {
		t.Fatal("seen should be false after RIS")
	}
	if _, ok := cw.LastCommandOutput(); ok {
		t.Fatal("output survives RIS")
	}
}

func TestSemanticTagsCellsByContent(t *testing.T) {
	cw := semTerm(20, 5, 100)
	feedSem(cw, "<A>$ <B>ls\r\n<C>out")
	row0 := cw.grid.Row(0).All()
	if !row0[0].SemanticNonOutput() {
		t.Fatal("prompt cell not tagged")
	}
	if !row0[2].SemanticNonOutput() {
		t.Fatal("input cell not tagged")
	}
	if row0[5].SemanticNonOutput() {
		t.Fatal("output cell wrongly tagged")
	}
	if cw.grid.Row(1).At(0).SemanticNonOutput() {
		t.Fatal("output row cell wrongly tagged")
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [8]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func TestSemanticMultiLinePromptAndWrappedInput(t *testing.T) {
	cw := semTerm(10, 8, 100)
	feedSem(cw, "<A>user@host\r\n<Ps>$ <B>echo 0123456789\r\n<C>0123456789\r\n<D><A>$ <B>")
	if cw.grid.Row(1).SemanticPrompt() != grid.SemanticPromptContinuation {
		t.Fatalf("row1 mark=%v want continuation", cw.grid.Row(1).SemanticPrompt())
	}
	if cw.grid.Row(2).SemanticPrompt() != grid.SemanticPromptContinuation {
		t.Fatalf("row2 mark=%v want continuation", cw.grid.Row(2).SemanticPrompt())
	}
	out, ok := cw.LastCommandOutput()
	if !ok || !out.HasPrompt || out.Prompt != 0 {
		t.Fatalf("out=%+v ok=%v", out, ok)
	}
	if got, _ := cw.CommandOutputText(out); got != "0123456789" {
		t.Fatalf("text=%q want 0123456789", got)
	}
}

func TestSemanticOutputSurvivesReflow(t *testing.T) {
	cw := semTerm(20, 6, 100)
	feedSem(cw, "<A>$ <B>cat\r\n<C>abcdefghijklmnop\r\nxyz\r\n<D><A>$ <B>")
	cw.SetSize(6, 6)
	out, ok := cw.LastCommandOutput()
	if !ok {
		t.Fatal("no output after shrink")
	}
	if got, _ := cw.CommandOutputText(out); got != "abcdefghijklmnop\nxyz" {
		t.Fatalf("shrink text=%q", got)
	}
	cw.SetSize(6, 30)
	out, _ = cw.LastCommandOutput()
	if got, _ := cw.CommandOutputText(out); got != "abcdefghijklmnop\nxyz" {
		t.Fatalf("grow text=%q", got)
	}
}

func TestSemanticRunningStaysRunningAsPromptEvicts(t *testing.T) {
	cw := semTerm(20, 4, 3)
	feedSem(cw, "<A>user@host\r\n<Ps>$ <B>seq\r\n<C>")
	for i := range 8 {
		out, ok := cw.LastCommandOutput()
		if !ok || !out.Running {
			t.Fatalf("after %d lines: out=%+v ok=%v want running", i, out, ok)
		}
		feedSem(cw, itoa(i)+"\r\n")
	}
	out, ok := cw.LastCommandOutput()
	if !ok || !out.Running || !out.Truncated || out.HasPrompt {
		t.Fatalf("final out=%+v ok=%v", out, ok)
	}
	feedSem(cw, "<D>")
	out, _ = cw.LastCommandOutput()
	if out.Running {
		t.Fatal("still running after D")
	}
}

func TestSemanticNarrowingKeepsTwoLinePrompt(t *testing.T) {
	cw := semTerm(30, 12, 100)
	feedSem(cw, "<A>~/some/long/path/x\r\n<Ps>$ <B>ls\r\n<C>out\r\n<D><A>~/some/long/path/x\r\n<Ps>$ <B>")
	cw.SetSize(12, 10)
	// prompt marks survive narrow
	var marks []grid.SemanticPrompt
	for l := grid.Line(-int32(cw.grid.HistorySize())); l <= cw.grid.BottommostLine(); l++ {
		if m := cw.grid.Row(l).SemanticPrompt(); m != grid.SemanticPromptNone {
			marks = append(marks, m)
		}
	}
	if len(marks) == 0 {
		t.Fatal("no prompt marks after narrowing")
	}
	out, ok := cw.LastCommandOutput()
	if !ok {
		t.Fatal("no output after narrowing")
	}
	if got, _ := cw.CommandOutputText(out); got != "out" {
		t.Fatalf("text=%q want out", got)
	}
	if at, ok := cw.CommandOutputAt(out.Prompt); !ok {
		t.Fatal("no output at prompt")
	} else if got, _ := cw.CommandOutputText(at); got != "out" {
		t.Fatalf("at text=%q want out", got)
	}
	cw.SetSize(12, 30)
	if got, _ := semLastText(cw); got != "out" {
		t.Fatalf("widened text=%q", got)
	}
}

func TestSemanticTagsCombineWithHyperlinkAndMarks(t *testing.T) {
	cw := semTerm(30, 5, 100)
	feedSem(cw, "<A>\x1b]8;;http://a\x07$ <B>x\x1b]8;;\x07yé")
	row := cw.grid.Row(0).All()
	if !row[0].SemanticNonOutput() || !row[0].HasHyperlink() {
		t.Fatalf("col0 sem=%v link=%v", row[0].SemanticNonOutput(), row[0].HasHyperlink())
	}
	if !row[2].SemanticNonOutput() || !row[2].HasHyperlink() || row[2].HasGrapheme() {
		t.Fatalf("col2 sem=%v link=%v graph=%v", row[2].SemanticNonOutput(), row[2].HasHyperlink(), row[2].HasGrapheme())
	}
	if !row[4].SemanticNonOutput() || !row[4].HasGrapheme() {
		t.Fatalf("col4 sem=%v graph=%v", row[4].SemanticNonOutput(), row[4].HasGrapheme())
	}
}

func TestSemanticPrevOutputPastAnEmptyCommand(t *testing.T) {
	cw := semTerm(20, 8, 100)
	feedSem(cw, "<A>$ <B>ls\r\n<C>out\r\n<D><A>$ <B>true\r\n<C><D><A>$ <B>")
	older, ok := cw.CommandOutputAt(1)
	if !ok || !older.HasPrompt || older.Prompt != 0 {
		t.Fatalf("older=%+v ok=%v", older, ok)
	}
	if got, _ := cw.CommandOutputText(older); got != "out" {
		t.Fatalf("older text=%q want out", got)
	}
}

// TestCommandOutputTextClampsHostSpan pins the host-span bounds clamp: extreme rows/columns from a stale or hostile CommandOutput must not loop or index out of range.
func TestCommandOutputTextClampsHostSpan(t *testing.T) {
	cw := semTerm(20, 4, 10)
	feedSem(cw, "<A>$ <B>ls\r\n<C>out\r\n<D><A>$ <B>")
	cases := []CommandOutput{
		{HasOutput: true, Start: grid.NewPos(0, 0), End: grid.NewPos(math.MaxInt32, math.MaxInt32)},
		{HasOutput: true, Start: grid.NewPos(math.MinInt32, -5), End: grid.NewPos(1, -1)},
		{HasOutput: true, Start: grid.NewPos(3, 100), End: grid.NewPos(0, 5)},
	}
	for i, out := range cases {
		_, _ = cw.CommandOutputText(out)
		t.Logf("case %d ok", i)
	}
}
