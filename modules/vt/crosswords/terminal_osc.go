package crosswords

import (
	"bytes"
	"encoding/base64"
	"strconv"
	"unicode/utf8"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// paletteColorSlots is the color override table width; matches grid.NamedDimForeground+1.
const paletteColorSlots = int(grid.NamedDimForeground) + 1

// paletteTable is the per-grid override; a pointer type so it allocates lazily.
type paletteTable [paletteColorSlots]*ColorRGB

// ReadPaletteColor returns the OSC-set override for a palette index, nil defers to the theme.
func (t *Crosswords) ReadPaletteColor(index int) *ColorRGB { return t.paletteGet(index) }

func (t *Crosswords) paletteGet(index int) *ColorRGB {
	if index < 0 || index >= paletteColorSlots || t.palette == nil {
		return nil
	}
	return t.palette[index]
}

func (t *Crosswords) paletteSet(index int, c ColorRGB) {
	if index < 0 || index >= paletteColorSlots {
		return
	}
	if t.palette == nil {
		t.palette = new(paletteTable)
	}
	t.palette[index] = &c
}

func (t *Crosswords) paletteClear(index int) {
	if index < 0 || index >= paletteColorSlots || t.palette == nil {
		return
	}
	t.palette[index] = nil
}

// OscDispatch routes params[0] to a typed parser then handler; color family lives in osc_color.go.
func (t *Crosswords) OscDispatch(params [][]byte, bellTerminated bool) {
	t.clearPendingPrepend()
	if len(params) == 0 || len(params[0]) == 0 {
		return
	}
	terminator := "\x1b\\"
	if bellTerminated {
		terminator = "\x07"
	}

	switch string(params[0]) {
	case "0", "2": // Set window title.
		if len(params) == 2 && string(params[1]) == t.title {
			return
		}
		if title, ok := parseTitle(params); ok {
			t.setTitle(title)
		}
	case "4": // Set/query a palette color; 256..260 alias the special attribute colors.
		if entries, ok := parsePaletteEntries(params); ok {
			for _, e := range entries {
				if e.index >= 256 {
					kind := SpecialColor(e.index - 256)
					switch e.spec {
					case colorSet:
						t.setSpecialColor(kind, e.rgb)
					case colorQuery:
						c := t.specialColorGet(kind)
						if c == nil {
							c = t.delegate.OnSpecialColorQuery(kind)
						}
						if c != nil {
							t.writeColorReply("4;"+itoaU16(e.index), *c, terminator)
						}
					}
					continue
				}
				switch e.spec {
				case colorSet:
					t.setColor(int(e.index), e.rgb)
				case colorQuery:
					t.dynamicColorSequence("4;"+itoaU16(e.index), int(e.index), terminator)
				}
			}
		}
	case "7": // Inform current directory (a host-local file:// URL only); an empty payload clears the stored cwd rather than leaving a stale one (rio #1983).
		if len(params) >= 2 {
			if path, ok := parseCurrentDirectory(params[1]); ok {
				t.setCurrentDirectory(path)
			} else if len(params[1]) == 0 {
				t.setCurrentDirectory("")
			}
		}
	case "8": // Hyperlink (OSC 8).
		if len(params) > 2 {
			if hl, ok := parseHyperlink(params[1], params[2]); ok {
				t.setHyperlink(hl)
			}
		}
	case "9": // OSC 9;4 progress / OSC 9;9 cwd / else desktop notification.
		if len(params) >= 3 && string(params[1]) == "9" {
			// OSC 9;9 cwd: file:// form decodes, bare form passes parseBareCwd; storage was never raw.
			if path, ok := parseCurrentDirectory(params[2]); ok {
				t.setCurrentDirectory(path)
			} else if path, ok := parseBareCwd(params[2]); ok {
				t.setCurrentDirectory(path)
			}
			return
		}
		if len(params) >= 3 && string(params[1]) == "4" {
			// A malformed progress body notifies nothing: "4" is a ConEmu verb, not a notification.
			if r, ok := parseProgressReport(params); ok {
				t.setProgressReport(r)
			}
		} else if len(params) >= 2 && (len(params) < 3 || !conEmuOsc9Unhandled(params[1])) {
			// Body joins segments verbatim (lossy UTF-8); bare 9;<n> is a one-segment notification.
			t.desktopNotification("", lossyString(bytes.Join(params[1:], []byte(";"))))
		}
	case "133": // Semantic prompt zone (shell integration).
		if len(params) < 2 || len(params[1]) != 1 {
			return
		}
		// OSC 133;D = command finished; exit code fans out via OnCommandExit (-1 when absent); the flow returns to output like end_command.
		if params[1][0] == 'D' {
			code := -1
			codeOK := false
			if len(params) >= 3 {
				if n, err := strconv.Atoi(string(params[2])); err == nil {
					code, codeOK = n, true
				}
			}
			t.osc133EndsReported = true
			t.restoreOsc133Input()
			if t.commandRunning {
				t.commandLine = ""
				t.commandLineExpanded = ""
				t.commandRunning = false
			}
			t.commandExitShellStatus(len(params) >= 3, code, codeOK)
			t.osc133 = osc133Flow{kind: osc133Output, seen: true}
			t.recordCommandExit(code, codeOK)
			t.delegate.OnCommandExit(code)
			return
		}
		switch params[1][0] {
		case 'A', 'N': // A = prompt start, N = the same with an implicit prior-command close (no aid tracking, ghostty's own reading).
			if !t.osc133EndsReported {
				t.restoreOsc133Input()
			}
			t.promptSpecialKey = false
			t.promptClickEvents = 0
			t.parsePromptOptions(params[2:])
			if t.commandRunning {
				t.commandLine = ""
				t.commandLineExpanded = ""
				t.commandRunning = false
			}
			// First a fresh line; then the col-0 unwrap drops the wrap the row above held so a resize cannot join the
			// prompt onto that output (P omits it — shells repaint wrapped prompt rows with k-marked P).
			t.promptFreshLine()
			if pos := t.grid.CursorPos(); int(pos.Col) == 0 {
				t.clearPromptWrapAbove(pos.Row)
			}
			mark, ok := parseSemanticPromptKind(params)
			if ok {
				rowLine := t.grid.CursorPos().Row
				t.grid.Row(rowLine).SetSemanticPrompt(mark)
				if mark == grid.SemanticPromptPrompt {
					t.grid.SetRowCommandLine(rowLine, "")
					t.grid.SetRowCommandExitCode(rowLine, 0)
					t.programStatusPromptTick()
				}
				t.grid.PromptMetadataChanged()
			}
			t.pendingCommand = ""
			// Prompt redraw is a shell capability stored across prompts; absent/invalid keeps the old one.
			if mode, ok := parsePromptRedraw(params); ok {
				t.osc133Redraw = mode
			}
			t.osc133 = osc133Flow{kind: osc133Prompt, seen: true}
			t.setPromptShellStatus()
		case 'P': // prompt-line repaint: k=c/k=s continue the prompt above, else a fresh prompt.
			if !t.osc133EndsReported {
				t.restoreOsc133Input()
			}
			mark, ok := parseSemanticPromptKind(params)
			if ok {
				t.grid.Row(t.grid.CursorPos().Row).SetSemanticPrompt(mark)
				if mark == grid.SemanticPromptPrompt {
					t.programStatusPromptTick()
				}
				t.grid.PromptMetadataChanged()
			}
			t.osc133 = osc133Flow{kind: osc133Prompt, seen: true}
			t.setPromptShellStatus()
		case 'B': // input flow: soft wraps stop marking continuation rows until the next mark kind.
			t.osc133 = osc133Flow{kind: osc133Input, seen: true}
			t.setPromptShellStatus()
		case 'I': // input flow terminating at the next LF: that LF resets the flow instead of marking.
			t.osc133 = osc133Flow{kind: osc133Input, seen: true, clearEol: true}
			t.setPromptShellStatus()
		case 'L': // fresh line only (layout): it leaves the semantic content flow untouched, like upstream's fresh_line.
			t.promptFreshLine()
		case 'C':
			// Output flow; a prompt-marked cursor row at column 0 un-prompts (the fish heuristic; ghostty's end_input_start_output).
			t.saveOsc133Input()
			t.commandRunning = true
			rest := ""
			if len(params) > 2 {
				rest = lossyString(bytes.Join(params[2:], []byte(";")))
			}
			t.commandLine, t.commandLineExpanded, _ = commandLines(rest)
			t.pendingCommand = ""
			t.delegate.OnCommandStarted(t.commandLine, t.commandLineExpanded)
			t.osc133 = osc133Flow{kind: osc133Output, seen: true}
			st := t.shellStatus
			st.Phase = ShellRunning
			t.updateShellStatus(st)
			row := t.grid.CursorPos().Row
			if t.grid.Row(row).SemanticPrompt() != grid.SemanticPromptNone {
				if int(t.grid.CursorPos().Col) == 0 || t.rowAllSemanticOutput(row) {
					t.grid.Row(row).SetSemanticPrompt(grid.SemanticPromptNone)
					t.grid.PromptMetadataChanged()
				}
			}
			if prompt, ok := t.promptStartAtOrAbove(row); ok {
				t.grid.SetRowCommandStart(prompt.line, true)
				if t.commandLine != "" {
					t.grid.SetRowCommandLine(prompt.line, clampCommandLine(t.commandLine))
					t.grid.SetRowCommandExitCode(prompt.line, 0)
					t.grid.PromptMetadataChanged()
				}
			}
		}
	case "633": // VS Code shell integration: mirror the 133 prompt marks and keep 633;E's command line.
		t.handleVSCodeOSC(params)
	case "72": // kitty drag & drop state machine (osc72dnd.go): metadata+payload framed by the first ';'
		if len(params) >= 2 {
			meta := params[1]
			var payload []byte
			for i, part := range params[2:] {
				if i > 0 {
					payload = append(payload, ';')
				}
				payload = append(payload, part...)
			}
			if ev := t.dnd72Handle(meta, payload, bellTerminated); ev != nil {
				t.delegate.OnKittyDnd(*ev)
			}
		}
	case "66": // kitty text sizing: ghostty-parity parser, then grid placement per the kitty spec (textblock.go)
		if len(params) >= 1 {
			var body []byte
			for i, part := range params[1:] {
				if i > 0 {
					body = append(body, ';')
				}
				body = append(body, part...)
			}
			if f, ok := parseOSC66(body); ok {
				t.placeOSC66(f)
			}
		}
	case "99": // kitty desktop notification: metadata[;payload] — ghostty parity (osc99.go)
		if len(params) >= 2 {
			var payload []byte
			for i, part := range params[2:] {
				if i > 0 {
					payload = append(payload, ';')
				}
				payload = append(payload, part...)
			}
			t.osc99Track(params[1], payload, terminator)
		}
	case "777": // rxvt notification: OSC 777 ;notify;<title>;<body>; both strings read lossy (rio #1983).
		if len(params) >= 4 && string(params[1]) == "notify" {
			t.desktopNotification(lossyString(params[2]), lossyString(params[3]))
		}
	case "5": // Set/query xterm's SPECIAL attribute colors (bold..italic).
		// OSC 5 is always this family (unlike the dynamic chain, no unrelated-code shape).
		for _, e := range parseSpecialEntries(params) {
			t.applySpecialColorEntry(e, terminator)
		}
	case "10", "11", "12", "13", "14", "15", "16", "17", "18", "19":
		// Dynamic color set/query: fg/bg/cursor prefix rides the palette slots, others the special table.
		if entries, ok := parseDynamicEntries(params); ok {
			for _, e := range entries {
				t.applySpecialColorEntry(e, terminator)
			}
		}
	case "21": // Kitty color protocol (osc21.go).
		if reqs, ok := parseKittyColorRequests(joinOSCParams(params)); ok {
			t.applyKittyColorRequests(reqs, terminator)
		}
	case "22": // Mouse pointer shape stack (pointer.go).
		if len(params) >= 2 {
			t.handlePointerOSC(params[1], terminator)
		}
	case "50": // OSC 50 CursorShape=N selector.
		if shape, ok := parseCursorShape(params); ok {
			t.setCursorShape(shape)
		}
	case "52": // Clipboard load (?) or store (base64 payload).
		if op, ok := parseClipboard(params); ok {
			if op.load {
				t.clipboardLoad(op.kind, terminator)
			} else {
				t.clipboardStore(op.kind, op.payload)
			}
		}
	case "5522": // Kitty clipboard protocol (clipboard_5522.go).
		t.kittyClipDispatch(params, terminator)
	case "104": // Reset palette colors (all or a list).
		reset := parsePaletteReset(params)
		if reset.all {
			for i := range 256 { // indexed space only (0..255), not the named slots.
				t.resetColor(i)
			}
		} else {
			for _, idx := range reset.indices {
				if idx >= 256 {
					t.resetSpecialColor(SpecialColor(idx - 256))
				} else {
					t.resetColor(int(idx))
				}
			}
		}
	case "105": // Reset the special attribute colors (list or empty = all).
		// xterm resets the palette's specials here, not the dynamic colors (110..119).
		if all, kinds := parseSpecialReset(params); all {
			for k := SpecialBold; k <= SpecialItalic; k++ {
				t.resetSpecialColor(k)
			}
		} else {
			for _, k := range kinds {
				t.resetSpecialColor(k)
			}
		}
	case "110": // Reset foreground; trailing body must be empty.
		if oscEmptyBody(params) {
			t.resetColor(int(grid.NamedForeground))
		}
	case "111": // Reset background; trailing body must be empty.
		if oscEmptyBody(params) {
			t.resetColor(int(grid.NamedBackground))
		}
	case "112": // Reset cursor color; trailing body must be empty.
		if oscEmptyBody(params) {
			t.resetColor(int(grid.NamedCursor))
		}
	case "113", "114", "115", "116", "117", "118", "119":
		// Reset a pointer/tektronix/highlight color; the trailing body must be EMPTY.
		code, ok := parseNumber(params[0])
		if !ok || code < 113 || code > 119 || !oscEmptyBody(params) {
			return
		}
		t.resetSpecialColor(SpecialColor(code - 105)) // 113..119 → the kinds behind OSC 13..19 (kinds 8..14)
	case "5113": // kitty file transfer protocol; no-op unless the host enabled it.
		t.handleFileTransfer(joinOSCParams(params))
	case "7501": // Program Status Protocol (program_status.go).
		// '?' is feature detection — the only bytes this protocol ever writes back.
		body := joinOSCParams(params)
		if len(body) == 1 && body[0] == '?' {
			dst := make([]byte, 0, len(programStatusQueryReply)+len(terminator)+10)
			dst = append(dst, "\x1b]7501;"...)
			dst = append(dst, programStatusQueryReply...)
			dst = append(dst, terminator...)
			t.writePTY(dst)
			return
		}
		if r, ok := parseProgramStatus(body, len(terminator)); ok {
			t.applyProgramStatus(r)
		}
	case "7577": // Program Resume Protocol (program_resume.go): judge + fan; no grid effect.
		t.applyProgramResume(joinOSCParams(params), len(terminator))
	case "1337": // iTerm2 inline image or SetUserVar.
		if len(params) >= 2 && bytes.HasPrefix(params[1], []byte("SetUserVar=")) {
			t.setUserVars(bytes.Join(params[1:], []byte(";")))
			return
		}
		if gd, move, ok := parseITerm2File(params); ok {
			gd.ID = t.nextAtlasGraphicID()
			t.placeInlineImage(gd, move)
		}
	default:
		// An unknown OSC command number — observed, then ignored.
		t.unknownSeq(KindOsc, oscName(params))
	}
}

// setTitle stores the title and emits on change; an empty title clears it (OSC 0 with no payload).
func (t *Crosswords) setTitle(title string) {
	if title != t.title {
		t.title = title
		t.delegate.OnTitle(title)
	}
}

// setCurrentDirectory records the path and fans it out via OnCwd.
func (t *Crosswords) setCurrentDirectory(path string) {
	t.currentDirectory = path
	t.delegate.OnCwd(path)
}

// oscEmptyBody reports whether every parameter after the OSC number is empty.
func oscEmptyBody(params [][]byte) bool {
	for _, p := range params[1:] {
		if len(p) > 0 {
			return false
		}
	}
	return true
}

// joinOSCParams rebuilds the OSC body byte-identical to the wire; empty params keep their ';'.
func joinOSCParams(params [][]byte) []byte {
	if len(params) < 2 {
		return nil
	}
	n := len(params) - 2
	for _, p := range params[1:] {
		n += len(p)
	}
	out := make([]byte, 0, n)
	for i, p := range params[1:] {
		if i > 0 {
			out = append(out, ';')
		}
		out = append(out, p...)
	}
	return out
}

// conEmuOsc9Unhandled reports ConEmu verbs serow does not implement (drop whole).
func conEmuOsc9Unhandled(sub []byte) bool {
	switch string(sub) {
	case "1", "2", "3", "5", "6", "7", "8", "10", "11", "12":
		return true
	}
	return false
}

// setColor stores an indexed override and damages the viewport on change (cursor color never does).
func (t *Crosswords) setColor(index int, c ColorRGB) {
	prev := t.paletteGet(index)
	if index != int(grid.NamedCursor) {
		if prev == nil || *prev != c {
			t.markFullyDamaged()
		}
	}
	t.paletteSet(index, c)
	t.delegate.OnColorChange(index, &c)
}

// resetColor clears an override and damages the transition from a set value.
func (t *Crosswords) resetColor(index int) {
	if index != int(grid.NamedCursor) && t.paletteGet(index) != nil {
		t.markFullyDamaged()
	}
	t.paletteClear(index)
	t.delegate.OnColorChange(index, nil)
}

// dynamicColorSequence answers a query: program override wins, else the delegate's theme color.
func (t *Crosswords) dynamicColorSequence(prefix string, index int, terminator string) {
	c := t.paletteGet(index)
	if c == nil {
		c = t.delegate.OnColorQuery(index)
	}
	if c == nil {
		return
	}
	t.writeColorReply(prefix, *c, terminator)
}

// writeColorReply emits `\x1b]{prefix};rgb:...` — shared by every color-family query reply.
func (t *Crosswords) writeColorReply(prefix string, c ColorRGB, terminator string) {
	dst := make([]byte, 0, len(prefix)+len(terminator)+20)
	dst = append(dst, "\x1b]"...)
	dst = append(dst, prefix...)
	dst = append(dst, ";rgb:"...)
	dst = appendHexPair(dst, c.R)
	dst = append(dst, '/')
	dst = appendHexPair(dst, c.G)
	dst = append(dst, '/')
	dst = appendHexPair(dst, c.B)
	dst = append(dst, terminator...)
	t.writePTY(dst)
}

// appendHexPair writes v twice as its lowercase 2-hex form, the OSC rgb: reply encoding.
func appendHexPair(dst []byte, v uint8) []byte {
	const hexd = "0123456789abcdef"
	hi := hexd[v>>4]
	lo := hexd[v&0x0f]
	return append(dst, hi, lo, hi, lo)
}

// setHyperlink installs/clears the link on the cursor template; nil clears it.
func (t *Crosswords) setHyperlink(hl *grid.Hyperlink) {
	tmpl := t.grid.CursorTemplate()
	if hl != nil {
		*tmpl = tmpl.WithExtrasID(t.grid.ExtrasAlloc(grid.CellExtra{Hyperlink: hl}))
		*tmpl = tmpl.AddMarks(grid.FlagHyperlink)
	} else {
		*tmpl = tmpl.WithExtrasID(0)
		*tmpl = tmpl.WithMarks(tmpl.Marks() &^ grid.FlagHyperlink)
	}
}

// setProgressReport fans out only; OSC 7501 does not intercept it.
func (t *Crosswords) setProgressReport(r ProgressReport) { t.delegate.OnProgress(r) }

// desktopNotification fans out only.
func (t *Crosswords) desktopNotification(title, body string) {
	t.delegate.OnDesktopNotification(title, body)
}

// clipboardStore base64-decodes the payload and drops it on invalid input.
func (t *Crosswords) clipboardStore(kind byte, payload []byte) {
	ck, ok := clipboardKindFor(kind)
	if !ok {
		return
	}
	decoded, ok := decodeBase64(payload)
	if !ok {
		return
	}
	if !utf8.Valid(decoded) {
		return
	}
	t.delegate.OnClipboardStore(ck, string(decoded))
}

// clipboardLoad hands the host a reply closure that writes the OSC 52 reply to the PTY.
func (t *Crosswords) clipboardLoad(kind byte, terminator string) {
	ck, ok := clipboardKindFor(kind)
	if !ok {
		return
	}
	reply := func(text string) {
		// One pre-sized buffer: base64 rides AppendEncode instead of EncodeToString + concat chain.
		dst := make([]byte, 0, base64.StdEncoding.EncodedLen(len(text))+len(terminator)+12)
		dst = append(dst, "\x1b]52;"...)
		dst = append(dst, kind, ';')
		dst = base64.StdEncoding.AppendEncode(dst, []byte(text))
		dst = append(dst, terminator...)
		t.writePTY(dst)
	}
	t.delegate.OnClipboardLoad(ck, reply)
}

// setCursorShape is the OSC 50 path (not DECSCUSR): set the shape with no blink change and no event.
func (t *Crosswords) setCursorShape(shape CursorShape) {
	t.showCursorStyle(shape, t.blinkingCursor)
}

// showCursorStyle sets the cursor's shape and blink, damaging the row only on change.
func (t *Crosswords) showCursorStyle(shape CursorShape, blinking bool) {
	if shape == t.cursorShape && blinking == t.blinkingCursor {
		return
	}
	t.cursorShape = shape
	t.blinkingCursor = blinking
	t.damageCursor()
}

// lossyString maps invalid UTF-8 to U+FFFD; the copy must not alias the reused buffer.
func lossyString(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	// The pre-scan guarantees a first invalid byte exists, so out is non-nil past this scan.
	const replacement = "�"
	var out []byte
	for i := 0; i < len(b); {
		if c := b[i]; c < utf8.RuneSelf {
			i++
			continue
		}
		_, size := utf8.DecodeRune(b[i:])
		if size != 1 {
			i += size
			continue
		}
		out = make([]byte, 0, len(b)+len(replacement))
		out = append(out, b[:i]...)
		b = b[i:]
		break
	}
	// Invalid walk: consecutive invalid bytes fold into one replacement.
	invalid := false
	for i := 0; i < len(b); {
		if c := b[i]; c < utf8.RuneSelf {
			i++
			invalid = false
			out = append(out, c)
			continue
		}
		_, size := utf8.DecodeRune(b[i:])
		if size == 1 {
			i++
			if !invalid {
				invalid = true
				out = append(out, replacement...)
			}
			continue
		}
		invalid = false
		out = append(out, b[i:i+size]...)
		i += size
	}
	return string(out)
}

// rowAllSemanticOutput reports whether every cell on row has been overwritten by output.
func (t *Crosswords) rowAllSemanticOutput(row grid.Line) bool {
	r := t.grid.Row(row)
	if !r.Valid() {
		return true
	}
	cells := r.All()
	cols := min(t.grid.Columns(), len(cells))
	for i := range cols {
		if cells[i].SemanticNonOutput() {
			return false
		}
	}
	return true
}
