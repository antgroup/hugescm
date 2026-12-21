package term

// shell_integration.go is the terminal's passive shell-integration
// capability layer. It observes OSC 7 / 133 / 633 bytes on their way to
// the vt surface without altering them: no bytes are consumed, nothing
// is printed, and no input is ever sent to the shell. The tracker keeps
// bounded, read-only command and directory history for the host; a
// command line is marked trusted only when an OSC 633;E nonce matches
// the terminal's own spawn nonce.

import (
	"bytes"
	"crypto/subtle"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	shellHistoryLimit = 100
	shellDirLimit     = 50
	shellLineLimit    = 4096
	shellOSCLimit     = 64 * 1024
	shellOutputLimit  = 1 << 20
)

// ShellCommand is one completed command reported by shell integration.
type ShellCommand struct {
	Line      string
	Cwd       string
	ExitCode  int
	HasExit   bool
	Trusted   bool // the command line came from a nonce-verified 633;E
	Truncated bool // Line was cut at shellLineLimit; never trusted
}

// ShellOutput is the output captured between the OSC 133;C output-start
// marker and the matching 133;D finish marker.
type ShellOutput struct {
	Text      string
	Truncated bool // Text was capped at shellOutputLimit bytes
}

// ShellCapabilities is a read-only snapshot of one terminal's observed
// shell state.
type ShellCapabilities struct {
	FinalTerm bool // OSC 133 markers seen
	VSCode    bool // OSC 633 markers seen
	Cwd       string
	Running   bool
	LastExit  int
	HasExit   bool
	// RecentDirs are oldest to newest, unique, consecutive duplicates collapsed.
	RecentDirs []string
	// RecentCommands are completed commands, oldest to newest.
	RecentCommands []ShellCommand
	// CurrentCommand is the in-flight command between C and D, if known.
	CurrentCommand *ShellCommand
}

// LastCommand returns the most recent completed command, if any.
func (c ShellCapabilities) LastCommand() (ShellCommand, bool) {
	if len(c.RecentCommands) == 0 {
		return ShellCommand{}, false
	}
	return c.RecentCommands[len(c.RecentCommands)-1], true
}

// shellTracker is the mutable capability store behind one View.
type shellTracker struct {
	nonce     string
	finalTerm bool
	vsCode    bool
	cwd       string
	dirs      []string

	pendingLine    string
	pendingTrusted bool

	current  *ShellCommand
	running  bool
	commands []ShellCommand
	lastExit int
	hasExit  bool

	// Output capture between C and D; bounded at shellOutputLimit.
	capturing   bool
	cap         []byte
	capTrunc    bool
	pendingCR   bool
	lastOutput  string
	hasOutput   bool
	outputTrunc bool
}

// observeOutput feeds raw PTY output through the passive OSC scanner.
// It never modifies p.
func (tv *View) observeOutput(p []byte) {
	if len(p) == 0 {
		return
	}
	tv.shellMu.Lock()
	scan := &tv.shellScan
	scan.feedText(p, func(body []byte) { tv.shell.handleOSC(body) }, tv.shell.handleOutputText)
	tv.shellMu.Unlock()
}

// LastOutput returns the captured output of the most recent completed
// command, when shell integration marked an output region.
func (tv *View) LastOutput() (ShellOutput, bool) {
	if tv == nil {
		return ShellOutput{}, false
	}
	tv.shellMu.Lock()
	defer tv.shellMu.Unlock()
	if !tv.shell.hasOutput {
		return ShellOutput{}, false
	}
	return ShellOutput{Text: tv.shell.lastOutput, Truncated: tv.shell.outputTrunc}, true
}

// observeCwd records an OSC 7 / 9;9 cwd already validated by the vt
// surface, so directory history follows the same source as the head.
func (tv *View) observeCwd(cwd string) {
	tv.shellMu.Lock()
	tv.shell.setCwd(cwd)
	tv.shellMu.Unlock()
}

// ShellCapabilities returns a copy of this terminal's observed shell
// state. It is safe to call on a nil or zero View.
func (tv *View) ShellCapabilities() ShellCapabilities {
	if tv == nil {
		return ShellCapabilities{}
	}
	tv.shellMu.Lock()
	defer tv.shellMu.Unlock()
	return tv.shell.snapshot()
}

// ---- tracker ----

func (s *shellTracker) snapshot() ShellCapabilities {
	c := ShellCapabilities{
		FinalTerm:      s.finalTerm,
		VSCode:         s.vsCode,
		Cwd:            s.cwd,
		Running:        s.running,
		LastExit:       s.lastExit,
		HasExit:        s.hasExit,
		RecentDirs:     append([]string(nil), s.dirs...),
		RecentCommands: append([]ShellCommand(nil), s.commands...),
	}
	if s.current != nil {
		cur := *s.current
		c.CurrentCommand = &cur
	}
	return c
}

func (s *shellTracker) setCwd(cwd string) {
	if cwd == "" {
		s.cwd = ""
		return
	}
	s.cwd = cwd
	if n := len(s.dirs); n > 0 && s.dirs[n-1] == cwd {
		return
	}
	for i := range s.dirs {
		if s.dirs[i] == cwd {
			s.dirs = append(s.dirs[:i], s.dirs[i+1:]...)
			break
		}
	}
	if len(s.dirs) >= shellDirLimit {
		copy(s.dirs, s.dirs[1:])
		s.dirs = s.dirs[:len(s.dirs)-1]
	}
	s.dirs = append(s.dirs, cwd)
}

func (s *shellTracker) promptStart() {
	// A new prompt without a 133;D means the previous command was aborted
	// or a duplicate marker arrived; drop the in-flight record rather than
	// inventing a history entry.
	s.current = nil
	s.running = false
	s.pendingLine = ""
	s.pendingTrusted = false
	s.cancelOutput()
}

// beginOutput arms output capture at an output-start marker.
func (s *shellTracker) beginOutput() {
	s.capturing = true
	s.cap = s.cap[:0]
	s.capTrunc = false
	s.pendingCR = false
}

// cancelOutput drops an unfinished capture at an interrupted command.
func (s *shellTracker) cancelOutput() {
	s.capturing = false
	s.cap = s.cap[:0]
	s.capTrunc = false
	s.pendingCR = false
}

// endOutput seals the capture at a command-finished marker.
func (s *shellTracker) endOutput() {
	if !s.capturing {
		return
	}
	if s.pendingCR {
		s.pendingCR = false
		s.appendOutputByte('\n')
	}
	s.lastOutput = strings.ToValidUTF8(string(s.cap), "�")
	s.hasOutput = true
	s.outputTrunc = s.capTrunc
	s.capturing = false
	s.cap = s.cap[:0]
	s.capTrunc = false
}

// handleOutputText collects plain ground text while an output capture is
// armed: CRLF becomes one newline, a lone CR a line break, backspace
// erases the last rune, and other control bytes are dropped.
func (s *shellTracker) handleOutputText(p []byte) {
	if !s.capturing || len(p) == 0 {
		return
	}
	for _, b := range p {
		if s.pendingCR {
			s.pendingCR = false
			if b != '\n' {
				s.appendOutputByte('\n')
			}
		}
		switch b {
		case '\r':
			s.pendingCR = true
		case '\n':
			s.appendOutputByte('\n')
		case '\t':
			s.appendOutputByte('\t')
		case '\b':
			s.backspaceOutput()
		default:
			if b < 0x20 || b == 0x7f {
				continue
			}
			s.appendOutputByte(b)
		}
	}
}

func (s *shellTracker) appendOutputByte(b byte) {
	if len(s.cap) >= shellOutputLimit {
		s.capTrunc = true
		return
	}
	s.cap = append(s.cap, b)
}

func (s *shellTracker) backspaceOutput() {
	if n := len(s.cap); n > 0 {
		_, size := utf8.DecodeLastRune(s.cap)
		if size > 0 {
			s.cap = s.cap[:n-size]
		}
	}
}

func (s *shellTracker) promptEnd() {
	s.pendingLine = ""
	s.pendingTrusted = false
}

func (s *shellTracker) startCommand(line string, trusted bool) {
	if s.current != nil {
		s.finishCommand(0, false)
	}
	line, truncated := clampShellLine(line)
	s.current = &ShellCommand{
		Line:      line,
		Cwd:       s.cwd,
		Trusted:   trusted && !truncated,
		Truncated: truncated,
	}
	s.running = true
	s.pendingLine = ""
	s.pendingTrusted = false
}

func (s *shellTracker) finishCommand(code int, hasCode bool) {
	if cur := s.current; cur != nil {
		if hasCode {
			cur.ExitCode, cur.HasExit = code, true
		}
		if cur.Line != "" {
			if len(s.commands) >= shellHistoryLimit {
				copy(s.commands, s.commands[1:])
				s.commands = s.commands[:len(s.commands)-1]
			}
			s.commands = append(s.commands, *cur)
		}
		s.current = nil
	}
	s.running = false
	if hasCode {
		s.lastExit, s.hasExit = code, true
	}
	s.endOutput()
}

func clampShellLine(line string) (string, bool) {
	if len(line) <= shellLineLimit {
		return line, false
	}
	b := line[:shellLineLimit]
	for len(b) > 0 && !utf8.ValidString(b) {
		b = b[:len(b)-1]
	}
	return b + "…", true
}

// handleOSC parses one complete OSC body (without ESC ] / terminator).
func (s *shellTracker) handleOSC(body []byte) {
	if len(body) == 0 {
		return
	}
	cmd, rest, hasRest := bytes.Cut(body, []byte(";"))
	switch string(cmd) {
	case "133":
		s.finalTerm = true
		if hasRest {
			s.handleFinalTerm(rest)
		}
	case "633":
		s.vsCode = true
		if hasRest {
			s.handleVSCode(rest)
		}
	}
}

func (s *shellTracker) handleFinalTerm(rest []byte) {
	parts := bytes.Split(rest, []byte(";"))
	if len(parts) == 0 || len(parts[0]) == 0 {
		return
	}
	switch parts[0][0] {
	case 'A', 'N':
		s.promptStart()
	case 'B', 'I':
		s.promptEnd()
	case 'C':
		line := parse133CommandLine(parts[1:])
		if line == "" && s.pendingLine != "" {
			line = s.pendingLine
			trusted := s.pendingTrusted
			s.startCommand(line, trusted)
			s.beginOutput()
			return
		}
		s.startCommand(line, false)
		s.beginOutput()
	case 'D':
		code, ok := parseExitCode(parts[1:])
		s.finishCommand(code, ok)
	}
}

func (s *shellTracker) handleVSCode(rest []byte) {
	parts := bytes.Split(rest, []byte(";"))
	if len(parts) == 0 {
		return
	}
	switch string(parts[0]) {
	case "A":
		s.promptStart()
	case "B":
		s.promptEnd()
	case "C":
		s.startCommand(s.pendingLine, s.pendingTrusted)
		s.beginOutput()
	case "D":
		code, ok := parseExitCode(parts[1:])
		s.finishCommand(code, ok)
	case "E":
		line := ""
		if len(parts) >= 2 {
			line = decodeOSCValue(string(parts[1]))
		}
		trusted := false
		if len(parts) >= 3 && s.nonce != "" {
			nonce := parts[2]
			trusted = subtle.ConstantTimeCompare(nonce, []byte(s.nonce)) == 1
		}
		line, truncated := clampShellLine(strings.ToValidUTF8(line, "�"))
		s.pendingLine = line
		s.pendingTrusted = trusted && !truncated
	case "P":
		if len(parts) < 2 {
			return
		}
		key, val, ok := bytes.Cut(parts[1], []byte("="))
		if ok && string(key) == "Cwd" {
			cwd := decodeOSCValue(string(val))
			s.setCwd(strings.ToValidUTF8(cwd, "�"))
		}
	}
}

func parseExitCode(params [][]byte) (int, bool) {
	if len(params) == 0 || len(params[0]) == 0 {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(params[0])))
	if err != nil {
		return 0, false
	}
	return n, true
}

// parse133CommandLine reads the optional Ghostty-style cmdline params on
// 133;C. The values are unverified by definition (no nonce).
func parse133CommandLine(params [][]byte) string {
	raw := ""
	rawURL := ""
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
			raw = strings.ToValidUTF8(s, "�")
		}
	}
	if raw != "" {
		return raw
	}
	return rawURL
}

// decodeOSCValue decodes the 633 value escaping: backslash doubles and
// \xAB hex bytes.
func decodeOSCValue(s string) string {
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
				hi, ok1 := hexNibble(s[i+2])
				lo, ok2 := hexNibble(s[i+3])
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

func hexNibble(c byte) (byte, bool) {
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

// ---- OSC scanner ----

type oscScanState uint8

const (
	oscGround oscScanState = iota
	oscEsc
	oscEscInterm
	oscBody
	oscBodyEsc
	oscString
	oscStringEsc
	oscCSI
)

// oscScanner extracts OSC bodies from a raw byte stream without
// modifying or delaying the bytes themselves. It skips CSI, DCS, SOS,
// PM and APC strings so an ESC ] inside them cannot be mistaken for an
// OSC start. Oversized OSC bodies are dropped in O(1) memory.
type oscScanner struct {
	state    oscScanState
	buf      []byte
	tb       []byte
	overflow bool
}

func (s *oscScanner) feed(p []byte, emit func([]byte)) {
	s.feedText(p, emit, nil)
}

// feedText is feed plus the stream's ground text: bytes outside OSC and
// escape sequences, handed to text in stream order alongside the emitted
// OSC bodies.
func (s *oscScanner) feedText(p []byte, emit func([]byte), text func([]byte)) {
	if text != nil {
		s.tb = s.tb[:0]
	}
	flushText := func() {
		if text != nil && len(s.tb) > 0 {
			text(s.tb)
			s.tb = s.tb[:0]
		}
	}
	for _, b := range p {
		switch s.state {
		case oscGround:
			if b == 0x1b {
				flushText()
				s.state = oscEsc
			} else if text != nil {
				s.tb = append(s.tb, b)
			}
		case oscEsc:
			switch b {
			case ']':
				s.state = oscBody
				s.buf = s.buf[:0]
				s.overflow = false
			case '[':
				s.state = oscCSI
			case 'P', 'X', '^', '_':
				s.state = oscString
			case 0x1b:
				// stay in ESC (the next byte decides)
			default:
				if b >= 0x20 && b <= 0x2f {
					s.state = oscEscInterm
				} else {
					s.state = oscGround
				}
			}
		case oscEscInterm:
			if b >= 0x20 && b <= 0x2f {
				continue
			}
			if b == 0x1b {
				s.state = oscEsc
				continue
			}
			s.state = oscGround
		case oscCSI:
			if b >= 0x40 && b <= 0x7e {
				s.state = oscGround
			}
		case oscString:
			if b == 0x1b {
				s.state = oscStringEsc
			} else if b == 0x9c {
				s.state = oscGround
			}
		case oscStringEsc:
			if b == '\\' {
				s.state = oscGround
			} else if b != 0x1b {
				s.state = oscString
			}
		case oscBody:
			switch b {
			case 0x07, 0x9c:
				if !s.overflow && len(s.buf) > 0 && emit != nil {
					emit(s.buf)
				}
				s.buf = s.buf[:0]
				s.overflow = false
				s.state = oscGround
			case 0x1b:
				s.state = oscBodyEsc
			default:
				if len(s.buf) < shellOSCLimit {
					s.buf = append(s.buf, b)
				} else {
					s.overflow = true
				}
			}
		case oscBodyEsc:
			if b == '\\' {
				if !s.overflow && len(s.buf) > 0 && emit != nil {
					emit(s.buf)
				}
				s.buf = s.buf[:0]
				s.overflow = false
				s.state = oscGround
			} else if b == 0x1b {
				// stay in ESC
			} else {
				// ESC inside an OSC body: keep it as data and continue.
				if len(s.buf) < shellOSCLimit {
					s.buf = append(s.buf, 0x1b, b)
				} else {
					s.overflow = true
				}
				s.state = oscBody
			}
		}
	}
	flushText()
}
