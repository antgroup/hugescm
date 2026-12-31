package crosswords

import (
	"bytes"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// commandLineLimit bounds the command line carried on a prompt row.
const commandLineLimit = 4096

// osc133.go — the OSC 133 semantic-content flow (ghostty 1.1): the flow kind
// drives the print-flow continuation marks (wrap/LF) and the ED 2 archive
// gate; `I`'s terminate-on-newline resets the flow at the next LF instead.

// osc133Kind is the flow kind under which printable output runs; zero is output, so
// shells without OSC 133 integration see no flow-differentiated behavior.
type osc133Kind uint8

const (
	osc133Output osc133Kind = iota
	osc133Prompt
	osc133Input
)

// osc133Flow holds the 133 semantic-content flow: kind drives the print-flow
// continuation marks, seen gates the ED 2 erase-vs-archive split (a shell
// without OSC 133 keeps the serow archive behavior), and clearEol holds
// 133;I's terminate-on-newline (the next LF resets the flow to output).
type osc133Flow struct {
	kind     osc133Kind
	seen     bool
	clearEol bool
}

// atOsc133Running reports the output-flow state while 133 integration is live:
// ED 2 with this on erases instead of archiving (the erase comes from a
// command, not from Ctrl+L at a prompt). Fresh terminals and prompt/input
// flows keep the archive.
func (t *Crosswords) atOsc133Running() bool {
	return t.osc133.seen && t.osc133.kind == osc133Output
}

// saveOsc133Input records the shell modes a command changed; only the first C of a command saves.
func (t *Crosswords) saveOsc133Input() {
	if t.osc133InputSaved {
		return
	}
	t.osc133InputSaved = true
	t.osc133PasteEvents = t.mode.Has(ModePasteEvents)
}

// restoreOsc133Input gives the shell back the modes a command left changed.
func (t *Crosswords) restoreOsc133Input() {
	if !t.osc133InputSaved {
		return
	}
	t.mode = t.mode.Set(ModePasteEvents, t.osc133PasteEvents)
	t.osc133InputSaved = false
}

// parseSemanticPromptKind classifies an A/N/P body: k=c/k=s continues the prompt
// above ( Continuation), k=i/k=r/absent start one (Prompt).
func parseSemanticPromptKind(params [][]byte) (grid.SemanticPrompt, bool) {
	if len(params) > 2 {
		for _, opt := range params[2:] {
			kind, hasKind := bytes.CutPrefix(opt, []byte("k="))
			if !hasKind {
				continue
			}
			if len(kind) == 1 && (kind[0] == 'c' || kind[0] == 's') {
				return grid.SemanticPromptContinuation, true
			}
		}
	}
	return grid.SemanticPromptPrompt, true
}

// promptRedrawMode is the 133;A redraw option: the spec default clears the whole prompt zone on resize,
// `last` clears only the prompt/input line the cursor sits on, and off disables the clearing (bash).
type promptRedrawMode uint8

const (
	promptRedrawTrue promptRedrawMode = iota
	promptRedrawOff
	promptRedrawLast
)

// parsePromptRedraw reads A/N's redraw= option: absent/invalid leaves the stored mode untouched
// (ok=false), 0 → off, 1 → the whole-prompt default, last → bash's cursor-line-only redraw.
func parsePromptRedraw(params [][]byte) (promptRedrawMode, bool) {
	if len(params) <= 2 {
		return promptRedrawTrue, false
	}
	for _, opt := range params[2:] {
		v, isRedraw := bytes.CutPrefix(opt, []byte("redraw="))
		if !isRedraw {
			continue
		}
		switch string(v) {
		case "0":
			return promptRedrawOff, true
		case "1":
			return promptRedrawTrue, true
		case "last":
			return promptRedrawLast, true
		default:
			return promptRedrawTrue, false
		}
	}
	return promptRedrawTrue, false
}

// promptRedrawForResize maps the stored 133 redraw mode onto the grid's enum
// for the SetSize blanking plan.
func promptRedrawForResize(m promptRedrawMode) grid.PromptRedraw {
	switch m {
	case promptRedrawOff:
		return grid.PromptRedrawOff
	case promptRedrawLast:
		return grid.PromptRedrawLast
	default:
		return grid.PromptRedrawTrue
	}
}

// promptFreshLine moves a non-margin cursor to the next row at column 0 (133;A/N
// first do a fresh line; 133;L is exactly this). A col-0 cursor stays put.
func (t *Crosswords) promptFreshLine() {
	if int(t.grid.CursorPos().Col) != 0 {
		t.carriageReturn()
		t.linefeed()
	}
}

// clearPromptWrapAbove drops the wrap flag the row above a col-0 prompt holds,
// ending that line at the row above so reflow cannot join the prompt onto it;
// a wide lead at the last column withers to narrow (upstream normalizes it).
func (t *Crosswords) clearPromptWrapAbove(row grid.Line) {
	if int(row) <= 0 {
		return
	}
	if c := t.grid.Row(row - 1).Last(); c != nil {
		if c.Wide() == grid.WideLeadingSpacer {
			*c = c.WithWide(grid.WideNarrow)
		}
		c.SetWrapLine(false)
	}
}

// markOsc133Wrap marks the row the cursor landed on after a soft wrap: under
// the prompt/input flow kinds that row is a prompt continuation. Output rows
// stay unmarked and the clear-eol flag is a LF-only reset.
func (t *Crosswords) markOsc133Wrap() {
	if t.osc133.kind == osc133Output {
		return
	}
	t.grid.Row(t.grid.CursorPos().Row).SetSemanticPrompt(grid.SemanticPromptContinuation)
	t.grid.PromptMetadataChanged()
}

// markOsc133Land stamps the row an LF landed on; under the input+clear-eol flow
// it resets the flow to output instead of marking (133;I means end of input).
func (t *Crosswords) markOsc133Land() {
	switch {
	case t.osc133.clearEol:
		t.osc133 = osc133Flow{kind: osc133Output, seen: t.osc133.seen}
	case t.osc133.kind != osc133Output:
		t.grid.Row(t.grid.CursorPos().Row).SetSemanticPrompt(grid.SemanticPromptContinuation)
		t.grid.PromptMetadataChanged()
	}
}

// beginOutputCommand starts the output flow and stamps the nearest prompt
// row above the cursor with the command line that started it. A col-0
// prompt-marked cursor row still un-prompts (the fish heuristic).
func (t *Crosswords) beginOutputCommand(cmdline string) {
	pos := t.grid.CursorPos()
	if cmdline != "" {
		if line, ok := t.promptRowUp(pos.Row); ok {
			t.grid.SetRowCommandLine(line, clampCommandLine(cmdline))
			t.grid.SetRowCommandExitCode(line, 0)
			t.grid.PromptMetadataChanged()
		}
	}
	t.osc133 = osc133Flow{kind: osc133Output, seen: true}
	if int(pos.Col) == 0 {
		row := t.grid.Row(pos.Row)
		if row.SemanticPrompt() != grid.SemanticPromptNone {
			row.SetSemanticPrompt(grid.SemanticPromptNone)
			t.grid.PromptMetadataChanged()
		}
	}
}

// recordCommandExit attaches one OSC 133;D exit code to the nearest
// prompt row above the cursor.
func (t *Crosswords) recordCommandExit(code int, hasCode bool) {
	if !hasCode {
		return
	}
	if line, ok := t.promptRowUp(t.grid.CursorPos().Row); ok {
		t.grid.SetRowCommandExitCode(line, code)
		t.grid.PromptMetadataChanged()
	}
}

// promptRowUp returns the nearest prompt-marked row at or above row.
func (t *Crosswords) promptRowUp(row grid.Line) (grid.Line, bool) {
	oldest := -t.grid.HistorySize()
	for r := int(row); r >= oldest; r-- {
		if t.grid.Row(grid.Line(int32(r))).SemanticPrompt() == grid.SemanticPromptPrompt {
			return grid.Line(int32(r)), true
		}
	}
	return 0, false
}

// handleVSCodeOSC mirrors VS Code's OSC 633 shell integration onto the
// same prompt marks: A/B/D mirror 133's flow, E stores the command line
// and C carries it onto the prompt row.
func (t *Crosswords) handleVSCodeOSC(params [][]byte) {
	if len(params) < 2 || len(params[1]) == 0 {
		return
	}
	switch params[1][0] {
	case 'A':
		t.promptFreshLine()
		if pos := t.grid.CursorPos(); int(pos.Col) == 0 {
			t.clearPromptWrapAbove(pos.Row)
		}
		rowLine := t.grid.CursorPos().Row
		row := t.grid.Row(rowLine)
		row.SetSemanticPrompt(grid.SemanticPromptPrompt)
		t.grid.SetRowCommandLine(rowLine, "")
		t.grid.SetRowCommandExitCode(rowLine, 0)
		t.grid.PromptMetadataChanged()
		t.pendingCommand = ""
		t.programStatusPromptTick()
		t.osc133 = osc133Flow{kind: osc133Prompt, seen: true}
	case 'B':
		t.osc133 = osc133Flow{kind: osc133Input, seen: true}
	case 'E':
		if len(params) < 3 {
			return
		}
		line := decodeOSC633Value(string(params[2]))
		t.pendingCommand = clampCommandLine(strings.ToValidUTF8(line, "\uFFFD"))
	case 'C':
		cmdline := t.pendingCommand
		t.pendingCommand = ""
		t.beginOutputCommand(cmdline)
	case 'D':
		code, hasCode := parseOSCExitCode(params[2:])
		if !hasCode {
			code = -1
		}
		t.osc133 = osc133Flow{kind: osc133Output, seen: true}
		t.recordCommandExit(code, hasCode)
		t.delegate.OnCommandExit(code)
	}
}

// parseOSCExitCode reads the optional numeric exit code after 133;D / 633;D.
func parseOSCExitCode(params [][]byte) (int, bool) {
	if len(params) == 0 || len(params[0]) == 0 {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(params[0])))
	if err != nil {
		return 0, false
	}
	return n, true
}

// parseOSCCommandLine reads the optional Ghostty-style cmdline params on
// 133;C: cmdline= (quoted) and cmdline_url= (percent-encoded).
func parseOSCCommandLine(params [][]byte) string {
	raw, rawURL := "", ""
	for _, p := range params {
		if v, ok := bytes.CutPrefix(p, []byte("cmdline_url=")); ok {
			if s, err := url.PathUnescape(string(v)); err == nil && s != "" {
				rawURL = s
			}
		} else if v, ok := bytes.CutPrefix(p, []byte("cmdline=")); ok {
			s := string(v)
			if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
				s = s[1 : len(s)-1]
			}
			raw = strings.ToValidUTF8(s, "\uFFFD")
		}
	}
	if raw != "" {
		return raw
	}
	return strings.ToValidUTF8(rawURL, "\uFFFD")
}

// decodeOSC633Value decodes VS Code's OSC 633 value escaping: a doubled
// backslash and \xAB hex bytes.
func decodeOSC633Value(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var out []byte
	out = make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' {
			if i+1 < len(s) && s[i+1] == '\\' {
				out = append(out, '\\')
				i++
				continue
			}
			if i+3 < len(s) && s[i+1] == 'x' {
				hi, ok1 := hexNibble633(s[i+2])
				lo, ok2 := hexNibble633(s[i+3])
				if ok1 && ok2 {
					out = append(out, hi<<4|lo)
					i += 3
					continue
				}
			}
		}
		out = append(out, s[i])
	}
	return string(out)
}

func hexNibble633(c byte) (byte, bool) {
	switch {
	case '0' <= c && c <= '9':
		return c - '0', true
	case 'a' <= c && c <= 'f':
		return c - 'a' + 10, true
	case 'A' <= c && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// clampCommandLine bounds a stored command line and trims invalid UTF-8.
func clampCommandLine(line string) string {
	line = strings.ToValidUTF8(line, "\uFFFD")
	if len(line) <= commandLineLimit {
		return line
	}
	b := line[:commandLineLimit]
	for len(b) > 0 && !utf8.ValidString(b) {
		b = b[:len(b)-1]
	}
	return b + "…"
}
