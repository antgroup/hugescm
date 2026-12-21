package tasks

// problems.go owns VS Code-style problem matchers: tasks.json matcher
// definitions and the built-in $go/$tsc/$eslint matchers, plus the
// streaming scanner that turns task output into structured problems.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

// Problem is one diagnostic scraped from task output. File is the path
// resolved against the matcher's fileLocation base; Line and Column are
// 1-based (0 means the matcher produced no position).
type Problem struct {
	Owner    string
	Source   string
	Severity string // "error", "warning", "info" or "hint"
	Code     string
	Message  string
	File     string
	Line     int
	Column   int
}

// ProblemMatcher is one compiled matcher bound to a resolved base
// directory during Resolve.
type ProblemMatcher struct {
	Owner    string
	Source   string
	Severity string
	FileKind string // "auto" (default), "relative" or "absolute"
	FileBase string
	patterns []problemPattern
}

type problemPattern struct {
	re        *regexp.Regexp
	regexpSrc string
	file      groupRef
	line      groupRef
	column    groupRef
	endLine   groupRef
	endColumn groupRef
	message   groupRef
	severity  groupRef
	code      groupRef
	location  groupRef
}

type groupRef struct {
	set   bool
	index int
	name  string
}

func (g *groupRef) UnmarshalJSON(b []byte) error {
	raw := strings.TrimSpace(string(b))
	if raw == "" || raw == "null" {
		return nil
	}
	var n int
	if err := json.Unmarshal(b, &n); err == nil {
		g.set, g.index = true, n
		return nil
	}
	var name string
	if err := json.Unmarshal(b, &name); err == nil {
		name = strings.TrimSpace(name)
		if name != "" {
			g.set, g.name = true, name
		}
		return nil
	}
	return fmt.Errorf("capture reference must be a group number or name")
}

type matcherJSON struct {
	Owner        string          `json:"owner"`
	Source       string          `json:"source"`
	Severity     string          `json:"severity"`
	FileLocation json.RawMessage `json:"fileLocation"`
	Pattern      json.RawMessage `json:"pattern"`
}

type patternJSON struct {
	Regexp    string          `json:"regexp"`
	File      json.RawMessage `json:"file"`
	Line      json.RawMessage `json:"line"`
	Column    json.RawMessage `json:"column"`
	EndLine   json.RawMessage `json:"endLine"`
	EndColumn json.RawMessage `json:"endColumn"`
	Message   json.RawMessage `json:"message"`
	Severity  json.RawMessage `json:"severity"`
	Code      json.RawMessage `json:"code"`
	Location  json.RawMessage `json:"location"`
}

var jsNamedGroupRE = regexp.MustCompile(`\(\?<([A-Za-z_][A-Za-z0-9_]*)>`)

// convertRegexp accepts JavaScript's (?<name>...) named-group spelling
// and hands Go's parser the equivalent (?P<name>...).
func convertRegexp(expr string) string {
	return jsNamedGroupRE.ReplaceAllString(expr, `(?P<$1>`)
}

// builtinProblemMatchers are the shipped $name matchers tasks.json can
// reference without defining them.
var builtinProblemMatchers = map[string]matcherJSON{
	"$go": {
		Owner: "$go", Source: "go", Severity: "error",
		Pattern: json.RawMessage(`{"regexp":"^(?<file>[^:]+):(?<line>\\d+)(?::(?<column>\\d+))?:\\s*(?<message>.+)$"}`),
	},
	"$tsc": {
		Owner: "$tsc", Source: "tsc", Severity: "error",
		Pattern: json.RawMessage(`{"regexp":"^(?<file>.+)\\((?<line>\\d+),(?<column>\\d+)\\):\\s+(?<severity>error|warning|info)\\s+(?<code>[A-Za-z0-9]+):\\s+(?<message>.+)$"}`),
	},
	"$eslint": {
		Owner: "$eslint", Source: "eslint", Severity: "error",
		Pattern: json.RawMessage(`{"regexp":"^(?<file>.+?):\\s*line\\s+(?<line>\\d+),\\s*col\\s+(?<column>\\d+),\\s*(?<severity>Error|Warning)\\s*-\\s*(?<message>.+?)(?:\\s+\\((?<code>[^)]+)\\))?$"}`),
	},
}

// parseTaskProblemMatchers expands the task-level problemMatcher field:
// a matcher name, an inline matcher object, or an array mixing both.
func parseTaskProblemMatchers(raw json.RawMessage, defs map[string]ProblemMatcher) ([]ProblemMatcher, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil, nil
	}
	if trimmed[0] == '[' {
		var items []json.RawMessage
		if err := json.Unmarshal(trimmed, &items); err != nil {
			return nil, fmt.Errorf("problemMatcher: %w", err)
		}
		out := make([]ProblemMatcher, 0, len(items))
		for i, item := range items {
			m, err := parseOneTaskMatcher(item, defs)
			if err != nil {
				return nil, fmt.Errorf("problemMatcher[%d]: %w", i, err)
			}
			out = append(out, m)
		}
		return out, nil
	}
	m, err := parseOneTaskMatcher(trimmed, defs)
	if err != nil {
		return nil, fmt.Errorf("problemMatcher: %w", err)
	}
	return []ProblemMatcher{m}, nil
}

func parseOneTaskMatcher(raw json.RawMessage, defs map[string]ProblemMatcher) (ProblemMatcher, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return ProblemMatcher{}, fmt.Errorf("empty matcher")
	}
	if trimmed[0] == '"' {
		var name string
		if err := json.Unmarshal(trimmed, &name); err != nil {
			return ProblemMatcher{}, err
		}
		name = strings.TrimSpace(name)
		if m, ok := defs[name]; ok {
			return m, nil
		}
		if builtin, ok := builtinProblemMatchers[name]; ok {
			m, err := parseMatcherJSON(builtin)
			if err != nil {
				return ProblemMatcher{}, err
			}
			return m, nil
		}
		return ProblemMatcher{}, fmt.Errorf("unknown problem matcher %q", name)
	}
	if trimmed[0] == '{' {
		return parseProblemMatcher(trimmed)
	}
	return ProblemMatcher{}, fmt.Errorf("matcher must be a name or object")
}

func parseProblemMatcher(raw []byte) (ProblemMatcher, error) {
	var mj matcherJSON
	if err := json.Unmarshal(raw, &mj); err != nil {
		return ProblemMatcher{}, err
	}
	return parseMatcherJSON(mj)
}

func parseMatcherJSON(mj matcherJSON) (ProblemMatcher, error) {
	m := ProblemMatcher{
		Owner:    strings.TrimSpace(mj.Owner),
		Source:   strings.TrimSpace(mj.Source),
		Severity: normalizeSeverity(mj.Severity, "error"),
		FileKind: "auto",
	}
	if m.Source == "" {
		m.Source = m.Owner
	}
	if kind, base, err := parseFileLocation(mj.FileLocation); err != nil {
		return ProblemMatcher{}, err
	} else {
		if kind != "" {
			m.FileKind = kind
		}
		m.FileBase = base
	}
	patternsRaw := bytes.TrimSpace(mj.Pattern)
	if len(patternsRaw) == 0 || string(patternsRaw) == "null" {
		return ProblemMatcher{}, fmt.Errorf("matcher %q has no pattern", m.Owner)
	}
	var rawPatterns []patternJSON
	switch patternsRaw[0] {
	case '[':
		if err := json.Unmarshal(patternsRaw, &rawPatterns); err != nil {
			return ProblemMatcher{}, fmt.Errorf("pattern: %w", err)
		}
	case '{':
		var one patternJSON
		if err := json.Unmarshal(patternsRaw, &one); err != nil {
			return ProblemMatcher{}, fmt.Errorf("pattern: %w", err)
		}
		rawPatterns = []patternJSON{one}
	default:
		return ProblemMatcher{}, fmt.Errorf("pattern must be an object or array")
	}
	if len(rawPatterns) == 0 {
		return ProblemMatcher{}, fmt.Errorf("matcher %q has no pattern", m.Owner)
	}
	m.patterns = make([]problemPattern, 0, len(rawPatterns))
	for i, rp := range rawPatterns {
		p, err := parsePattern(rp)
		if err != nil {
			return ProblemMatcher{}, fmt.Errorf("pattern %d: %w", i+1, err)
		}
		m.patterns = append(m.patterns, p)
	}
	return m, nil
}

func parseFileLocation(raw json.RawMessage) (kind, base string, err error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return "", "", nil
	}
	if trimmed[0] == '"' {
		var word string
		if err := json.Unmarshal(trimmed, &word); err != nil {
			return "", "", err
		}
		kind, err := normalizeFileKind(word)
		if err != nil {
			return "", "", err
		}
		return kind, "", nil
	}
	if trimmed[0] == '[' {
		var parts []string
		if err := json.Unmarshal(trimmed, &parts); err != nil {
			return "", "", fmt.Errorf("fileLocation: %w", err)
		}
		if len(parts) == 0 {
			return "", "", fmt.Errorf("fileLocation array is empty")
		}
		kind, err := normalizeFileKind(parts[0])
		if err != nil {
			return "", "", err
		}
		if len(parts) > 1 {
			base = strings.TrimSpace(parts[1])
		}
		return kind, base, nil
	}
	return "", "", fmt.Errorf("fileLocation must be a string or array")
}

func normalizeFileKind(word string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(word)) {
	case "", "autodetect", "auto":
		return "auto", nil
	case "relative":
		return "relative", nil
	case "absolute":
		return "absolute", nil
	}
	return "", fmt.Errorf("unsupported fileLocation %q", word)
}

func parsePattern(rp patternJSON) (problemPattern, error) {
	var p problemPattern
	p.regexpSrc = strings.TrimSpace(rp.Regexp)
	if p.regexpSrc == "" {
		return p, fmt.Errorf("missing regexp")
	}
	re, err := regexp.Compile(convertRegexp(p.regexpSrc))
	if err != nil {
		return p, fmt.Errorf("regexp %q: %w", p.regexpSrc, err)
	}
	p.re = re
	refs := []struct {
		name string
		raw  json.RawMessage
		dst  *groupRef
	}{
		{"file", rp.File, &p.file},
		{"line", rp.Line, &p.line},
		{"column", rp.Column, &p.column},
		{"endLine", rp.EndLine, &p.endLine},
		{"endColumn", rp.EndColumn, &p.endColumn},
		{"message", rp.Message, &p.message},
		{"severity", rp.Severity, &p.severity},
		{"code", rp.Code, &p.code},
		{"location", rp.Location, &p.location},
	}
	for _, ref := range refs {
		trimmed := bytes.TrimSpace(ref.raw)
		if len(trimmed) == 0 || string(trimmed) == "null" {
			// A named capture with the field's own name binds implicitly,
			// matching the built-in matchers' (?<file>...)-style regexps.
			if idx := re.SubexpIndex(ref.name); idx >= 0 {
				ref.dst.set, ref.dst.index, ref.dst.name = true, idx, ""
			}
			continue
		}
		if err := json.Unmarshal(trimmed, ref.dst); err != nil {
			return p, fmt.Errorf("%s: %w", ref.name, err)
		}
		if err := validateGroupRef(*ref.dst, re, ref.name); err != nil {
			return p, err
		}
	}
	return p, nil
}

func validateGroupRef(ref groupRef, re *regexp.Regexp, field string) error {
	if !ref.set {
		return nil
	}
	if ref.name != "" {
		if re.SubexpIndex(ref.name) < 0 {
			return fmt.Errorf("%s: unknown capture group %q", field, ref.name)
		}
		return nil
	}
	if ref.index < 1 || ref.index > re.NumSubexp() {
		return fmt.Errorf("%s: capture group %d out of range", field, ref.index)
	}
	return nil
}

func normalizeSeverity(raw, fallback string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "error":
		return "error"
	case "warning", "warn":
		return "warning"
	case "info", "information":
		return "info"
	case "hint":
		return "hint"
	}
	if fallback == "" {
		return "error"
	}
	return fallback
}

// ProblemScanner consumes task output bytes and collects deduplicated
// problems. It is safe for concurrent Write/Flush/Problems calls: task
// output arrives from the PTY reader while the frame reads the menu.
type ProblemScanner struct {
	mu       sync.Mutex
	matchers []scannerMatcher
	buf      []byte
	dropping bool
	seen     map[string]bool
	problems []Problem
}

type scannerMatcher struct {
	m        ProblemMatcher
	step     int
	captures []patternCapture
}

type patternCapture struct {
	pattern problemPattern
	sub     []string
}

const (
	scannerMaxLine  = 64 * 1024
	scannerMaxProbs = 500
)

// NewProblemScanner builds a scanner over resolved matchers.
func NewProblemScanner(matchers []ProblemMatcher) *ProblemScanner {
	s := &ProblemScanner{seen: map[string]bool{}}
	for _, m := range matchers {
		if len(m.patterns) == 0 {
			continue
		}
		s.matchers = append(s.matchers, scannerMatcher{m: m})
	}
	return s
}

// Write feeds a chunk of task output; partial lines stay buffered until
// a newline arrives or Flush runs.
func (s *ProblemScanner) Write(p []byte) {
	if s == nil || len(p) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.matchers) == 0 {
		return
	}
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			s.appendPartial(p)
			return
		}
		chunk := p[:i]
		p = p[i+1:]
		if s.dropping {
			s.dropping = false
			s.buf = s.buf[:0]
			continue
		}
		if len(s.buf) > 0 {
			s.buf = append(s.buf, chunk...)
			line := string(s.buf)
			s.buf = s.buf[:0]
			s.scanLine(line)
		} else {
			s.scanLine(string(chunk))
		}
	}
}

func (s *ProblemScanner) appendPartial(p []byte) {
	if s.dropping {
		return
	}
	if len(s.buf)+len(p) > scannerMaxLine {
		s.buf = s.buf[:0]
		s.dropping = true
		return
	}
	s.buf = append(s.buf, p...)
}

// Flush drains a final unterminated line and resets partial state.
func (s *ProblemScanner) Flush() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.dropping && len(s.buf) > 0 {
		line := string(s.buf)
		s.buf = s.buf[:0]
		s.scanLine(line)
	}
	s.dropping = false
	s.buf = s.buf[:0]
	for i := range s.matchers {
		s.matchers[i].step = 0
		s.matchers[i].captures = nil
	}
}

// Problems returns a snapshot of the problems found so far in output order.
func (s *ProblemScanner) Problems() []Problem {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Problem(nil), s.problems...)
}

func (s *ProblemScanner) scanLine(raw string) {
	line := stripANSI(raw)
	line = strings.TrimRight(line, "\r")
	if line == "" {
		return
	}
	for i := range s.matchers {
		s.matchMatcher(&s.matchers[i], line)
	}
}

func (s *ProblemScanner) matchMatcher(sm *scannerMatcher, line string) {
	patterns := sm.m.patterns
	if len(patterns) == 0 {
		return
	}
	if len(patterns) == 1 {
		if sub := patterns[0].re.FindStringSubmatch(line); sub != nil {
			s.emit(sm.m, []patternCapture{{pattern: patterns[0], sub: sub}}, line)
		}
		return
	}
	if sm.step > 0 {
		p := patterns[sm.step]
		if sub := p.re.FindStringSubmatch(line); sub != nil {
			sm.captures = append(sm.captures, patternCapture{pattern: p, sub: sub})
			sm.step++
			if sm.step >= len(patterns) {
				caps := sm.captures
				sm.step, sm.captures = 0, nil
				s.emit(sm.m, caps, line)
			}
			return
		}
		sm.step, sm.captures = 0, nil
	}
	if sub := patterns[0].re.FindStringSubmatch(line); sub != nil {
		sm.captures = []patternCapture{{pattern: patterns[0], sub: sub}}
		sm.step = 1
		if sm.step >= len(patterns) {
			caps := sm.captures
			sm.step, sm.captures = 0, nil
			s.emit(sm.m, caps, line)
		}
	}
}

func (s *ProblemScanner) emit(m ProblemMatcher, caps []patternCapture, fallbackLine string) {
	var p Problem
	p.Owner = m.Owner
	p.Source = m.Source
	p.Severity = m.Severity
	sevRaw := ""
	fileRaw := ""
	lineRaw := ""
	colRaw := ""
	messageRaw := ""
	for _, cap := range caps {
		pat := cap.pattern
		sub := cap.sub
		if v := groupValue(pat.file, pat.re, sub); v != "" {
			fileRaw = v
		}
		if v := groupValue(pat.line, pat.re, sub); v != "" {
			lineRaw = v
		}
		if v := groupValue(pat.column, pat.re, sub); v != "" {
			colRaw = v
		}
		if v := groupValue(pat.message, pat.re, sub); v != "" {
			messageRaw = v
		}
		if v := groupValue(pat.severity, pat.re, sub); v != "" {
			sevRaw = v
		}
		if v := groupValue(pat.code, pat.re, sub); v != "" {
			p.Code = v
		}
		if v := groupValue(pat.location, pat.re, sub); v != "" && fileRaw == "" {
			fileRaw = v
		}
	}
	msg := strings.TrimSpace(messageRaw)
	if msg == "" {
		msg = strings.TrimSpace(stripANSI(fallbackLine))
	}
	if fileRaw != "" {
		p.File = resolveProblemFile(fileRaw, m.FileKind, m.FileBase)
	}
	p.Line, _ = strconv.Atoi(strings.TrimSpace(lineRaw))
	p.Column, _ = strconv.Atoi(strings.TrimSpace(colRaw))
	if p.Line < 0 {
		p.Line = 0
	}
	if p.Column < 0 {
		p.Column = 0
	}
	if strings.TrimSpace(sevRaw) != "" {
		p.Severity = normalizeSeverity(sevRaw, p.Severity)
	}
	p.Message = msg
	if p.File == "" && p.Message == "" {
		return
	}
	key := strings.Join([]string{p.Owner, p.Severity, p.File, strconv.Itoa(p.Line), strconv.Itoa(p.Column), p.Code, p.Message}, "\x00")
	if s.seen[key] {
		return
	}
	if len(s.problems) >= scannerMaxProbs {
		return
	}
	s.seen[key] = true
	s.problems = append(s.problems, p)
}

func groupValue(ref groupRef, re *regexp.Regexp, sub []string) string {
	if !ref.set {
		return ""
	}
	idx := ref.index
	if ref.name != "" {
		idx = re.SubexpIndex(ref.name)
	}
	if idx <= 0 || idx >= len(sub) {
		return ""
	}
	return strings.TrimSpace(sub[idx])
}

func resolveProblemFile(file, kind, base string) string {
	file = strings.TrimSpace(file)
	if file == "" {
		return ""
	}
	switch kind {
	case "relative":
		if base != "" {
			file = filepath.Join(base, file)
		}
		return filepath.Clean(file)
	case "absolute":
		return filepath.Clean(file)
	default: // autoDetect
		if !filepath.IsAbs(file) && base != "" {
			file = filepath.Join(base, file)
		}
		return filepath.Clean(file)
	}
}

// stripANSI removes CSI, OSC and other escape sequences from a line so
// matcher regexps see compiler text, not terminal control bytes.
func stripANSI(line string) string {
	if !strings.ContainsRune(line, '\x1b') {
		return line
	}
	var b strings.Builder
	b.Grow(len(line))
	const (
		stNone = iota
		stEsc
		stCSI
		stString
		stStringEsc
		stCharset
	)
	state := stNone
	for i := 0; i < len(line); {
		r, size := utf8.DecodeRuneInString(line[i:])
		i += size
		c := byte(r)
		if r > 0x7f {
			if state == stNone {
				b.WriteRune(r)
			}
			continue
		}
		switch state {
		case stNone:
			if c == 0x1b {
				state = stEsc
			} else if c == '\t' || c >= 0x20 {
				b.WriteByte(c)
			}
		case stEsc:
			switch c {
			case '[':
				state = stCSI
			case ']', 'P', 'X', '^', '_':
				state = stString
			case '(', ')', '*', '+':
				state = stCharset
			default:
				state = stNone
			}
		case stCSI:
			if c >= 0x40 && c <= 0x7e {
				state = stNone
			}
		case stString:
			if c == 0x07 {
				state = stNone
			} else if c == 0x1b {
				state = stStringEsc
			}
		case stStringEsc:
			if c == '\\' {
				state = stNone
			} else if c == '[' {
				state = stCSI
			} else if c == ']' {
				state = stString
			} else {
				state = stString
			}
		case stCharset:
			state = stNone
		}
	}
	return b.String()
}
