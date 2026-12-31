package crosswords

import (
	"bytes"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// cwd parses an OSC 7 payload, returning the decoded path and acceptance.
func oscCwd(payload string) (string, bool) {
	return parseCurrentDirectory([]byte(payload))
}

// hostCwd keeps rooted paths rooted on every target (only /C:/ drops its slash).
func hostCwd(p string) string { return p }

// bareCwd makes an OSC 9;9 absolute path valid on the host (Windows needs a drive).
func bareCwd(p string) string {
	if runtime.GOOS == "windows" {
		return `C:` + strings.ReplaceAll(p, "/", `\`)
	}
	return p
}

// --- parseCurrentDirectory ---

func TestOSCCurrentDirectoryFromFileURL(t *testing.T) {
	// Empty host is the common shape; a named host is informational.
	if got, ok := oscCwd("file:///home/user"); !ok || got != hostCwd("/home/user") {
		t.Fatalf("empty host: got (%q,%v)", got, ok)
	}
	if got, ok := oscCwd("file://localhost/home/user"); !ok || got != hostCwd("/home/user") {
		t.Fatalf("localhost host: got (%q,%v)", got, ok)
	}
	if got, ok := oscCwd("file:///"); !ok || got != hostCwd("/") {
		t.Fatalf("bare root: got (%q,%v)", got, ok)
	}
	// Schemes are case-insensitive.
	if got, ok := oscCwd("FILE:///home/user"); !ok || got != hostCwd("/home/user") {
		t.Fatalf("uppercase scheme: got (%q,%v)", got, ok)
	}
}

func TestOSCCurrentDirectoryHostnames(t *testing.T) {
	names := localHostnames()
	if len(names) == 0 {
		t.Skip("no hostname available on this host")
	}
	for _, local := range names {
		// Own hostname: either case, FQDN root dot — all accepted.
		if got, ok := oscCwd("file://" + local + "/tmp"); !ok || got != hostCwd("/tmp") {
			t.Fatalf("local %q: got (%q,%v)", local, got, ok)
		}
		if got, ok := oscCwd("file://" + strings.ToUpper(local) + "/tmp"); !ok || got != hostCwd("/tmp") {
			t.Fatalf("uppercase local %q: got (%q,%v)", local, got, ok)
		}
		if got, ok := oscCwd("file://" + local + "./tmp"); !ok || got != hostCwd("/tmp") {
			t.Fatalf("FQDN-root-dot local %q: got (%q,%v)", local, got, ok)
		}
	}
}

func TestOSCCurrentDirectoryRejectsRemoteHost(t *testing.T) {
	// A shell on the far side of an ssh session must not move our cwd.
	if _, ok := oscCwd("file://not-this-machine.invalid/tmp"); ok {
		t.Fatal("remote host accepted; want rejected")
	}
}

func TestOSCCurrentDirectoryRejectsNonFilePayloads(t *testing.T) {
	for _, in := range []string{
		"http://example.com/home/user", // not a file scheme
		"home/user",                    // relative path
		"",                             // empty
		"file://localhost",             // no path component
	} {
		if _, ok := oscCwd(in); ok {
			t.Fatalf("%q accepted; want rejected", in)
		}
	}
}

func TestOSCCurrentDirectoryAcceptsBareAndKittyShellCwd(t *testing.T) {
	if got, ok := oscCwd(bareCwd("/home/user")); !ok || got != bareCwd("/home/user") {
		t.Fatalf("bare absolute path: got (%q,%v)", got, ok)
	}
	// A bare path is taken verbatim: ? and # are path bytes, not URL syntax.
	if got, ok := oscCwd("/home/a?b#c"); !ok || got != "/home/a?b#c" {
		t.Fatalf("bare path query bytes: got (%q,%v)", got, ok)
	}
	// kitty-shell-cwd:// carries the path raw (no percent-decoding, no query strip).
	if got, ok := oscCwd("kitty-shell-cwd:///home/a%20b?x"); !ok || got != "/home/a%20b?x" {
		t.Fatalf("kitty-shell-cwd: got (%q,%v)", got, ok)
	}
	if _, ok := oscCwd("kitty-shell-cwd://not-this-machine.invalid/tmp"); ok {
		t.Fatal("kitty-shell-cwd remote host accepted; want rejected")
	}
	// A file URL decodes an escaped host before the local check.
	if got, ok := oscCwd("file://%6cocalhost/home/user"); !ok || got != hostCwd("/home/user") {
		t.Fatalf("percent-encoded localhost: got (%q,%v)", got, ok)
	}
}

func TestOSCCurrentDirectoryRejectsShares(t *testing.T) {
	for _, in := range []string{
		"//server/share",
		`\\server\share`,
		"file:////server/share",
		"file:///%2F%2Fserver/share",
		"kitty-shell-cwd:////server/share",
	} {
		if _, ok := oscCwd(in); ok {
			t.Fatalf("%q accepted; want share rejected", in)
		}
	}
}

func TestOSCCurrentDirectoryPercentDecodes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("leading-slash strip differs on Windows; covered elsewhere")
	}
	if got, ok := oscCwd("file:///home/My%20Files"); !ok || got != "/home/My Files" {
		t.Fatalf("space escape: got (%q,%v)", got, ok)
	}
	// Multi-byte UTF-8 arrives as a run of escapes.
	if got, ok := oscCwd("file:///home/%E1%BF%AC%CF%8C%CE%B4%CE%BF%CF%82"); !ok || got != "/home/Ῥόδος" {
		t.Fatalf("greek multi-byte: got (%q,%v)", got, ok)
	}
}

func TestOSCCurrentDirectoryKeepsMalformedEscapes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("leading-slash strip differs on Windows")
	}
	for in, want := range map[string]string{
		"file:///home/100%": "/home/100%", // stray %
		"file:///home/a%zz": "/home/a%zz", // non-hex after %
		"file:///home/a%2":  "/home/a%2",  // truncated escape
	} {
		if got, ok := oscCwd(in); !ok || got != want {
			t.Fatalf("%q: got (%q,%v) want %q", in, got, ok, want)
		}
	}
}

func TestOSCCurrentDirectoryIgnoresQueryAndFragment(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("leading-slash strip differs on Windows")
	}
	if got, ok := oscCwd("file:///home/user?x=1"); !ok || got != "/home/user" {
		t.Fatalf("query: got (%q,%v)", got, ok)
	}
	if got, ok := oscCwd("file:///home/user#frag"); !ok || got != "/home/user" {
		t.Fatalf("fragment: got (%q,%v)", got, ok)
	}
}

func TestOSCCurrentDirectoryRejectsNonHexEscapes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("leading-slash strip differs on Windows")
	}
	// from_str_radix accepts a leading sign, so %+A must not decode.
	if got, ok := oscCwd("file:///home/a%+A"); !ok || got != "/home/a%+A" {
		t.Fatalf("%%+A: got (%q,%v)", got, ok)
	}
	if got, ok := oscCwd("file:///home/a% 1"); !ok || got != "/home/a% 1" {
		t.Fatalf("%%<space>: got (%q,%v)", got, ok)
	}
}

func TestOSCCurrentDirectoryRejectsInvalidUTF8Escape(t *testing.T) {
	// Decoding must still yield valid UTF-8.
	if _, ok := oscCwd("file:///home/%FF%FE"); ok {
		t.Fatal("invalid UTF-8 escape accepted; want rejected")
	}
}

func TestOSCCurrentDirectoryWindowsStripsLeadingSlash(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows-only")
	}
	if got, ok := oscCwd("file:///C:/Users/user"); !ok || got != "C:/Users/user" {
		t.Fatalf("windows leading slash: got (%q,%v)", got, ok)
	}
}

// --- xparseColor ---

func TestOSCxparseColor(t *testing.T) {
	tests := []struct {
		in   string
		want ColorRGB
		ok   bool
	}{
		// #rgb: 0xf/channel, <<4 → 0xf0 (quirks ported verbatim).
		{"#fff", ColorRGB{0xf0, 0xf0, 0xf0}, true},
		{"#abc", ColorRGB{0xa0, 0xb0, 0xc0}, true}, // a<<4=a0, b<<4=b0, c<<4=c0
		// #rrggbb: hex value <<4 then >>4 = the byte.
		{"#abcdef", ColorRGB{0xab, 0xcd, 0xef}, true},
		{"#000000", ColorRGB{0, 0, 0}, true},
		// rgb:/ scaled to 0..255 by value/max.
		{"rgb:ff/00/00", ColorRGB{0xff, 0x00, 0x00}, true},
		{"rgb:f/f/f", ColorRGB{0xff, 0xff, 0xff}, true}, // 1-digit: 255*15/15
		{"rgb:ff/ff/ff", ColorRGB{0xff, 0xff, 0xff}, true},
		{"rgb:0/0/0", ColorRGB{0, 0, 0}, true},
		// Malformed.
		{"", ColorRGB{}, false},
		{"nope", ColorRGB{}, false},
		{"#12", ColorRGB{}, false}, // only 2 hex digits (item_len=0)
		{"rgb:ff/ff", ColorRGB{}, false},
		{"rgb:fffff/f/f", ColorRGB{}, false}, // channel > 4 digits
	}
	for _, tc := range tests {
		got, ok := xparseColor([]byte(tc.in))
		if ok != tc.ok || (ok && got != tc.want) {
			t.Fatalf("xparseColor(%q) = (%+v,%v) want (%+v,%v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

// --- palette entries / dynamic colors ---

func TestOSCParsePaletteEntries(t *testing.T) {
	// "4;0;#abc;1;rgb:0/0/0" → params ["4","0","#abc","1","rgb:0/0/0"].
	params := [][]byte{[]byte("4"), []byte("0"), []byte("#abc"), []byte("1"), []byte("rgb:0/0/0")}
	entries, ok := parsePaletteEntries(params)
	if !ok {
		t.Fatal("parsePaletteEntries rejected a valid 2-entry list")
	}
	if len(entries) != 2 || entries[0].index != 0 || entries[1].index != 1 {
		t.Fatalf("entries=%+v", entries)
	}
	if entries[0].spec != colorSet || entries[0].rgb != (ColorRGB{0xa0, 0xb0, 0xc0}) {
		t.Fatalf("entry0=%+v", entries[0])
	}
	// Query form.
	params = [][]byte{[]byte("4"), []byte("5"), []byte("?")}
	entries, ok = parsePaletteEntries(params)
	if !ok || len(entries) != 1 || entries[0].spec != colorQuery || entries[0].index != 5 {
		t.Fatalf("query entry=%+v ok=%v", entries, ok)
	}
	// Odd total count (3 params) is a single entry — accepted.
	if entries, ok := parsePaletteEntries([][]byte{[]byte("4"), []byte("0"), []byte("#fff")}); !ok || len(entries) != 1 {
		t.Fatalf("odd 1-entry list rejected: entries=%+v ok=%v", entries, ok)
	}
	// Trailing lone index keeps the valid prefix (ghostty tokenizer stops at the missing pair).
	entries, ok = parsePaletteEntries([][]byte{[]byte("4"), []byte("0"), []byte("#fff"), []byte("1")})
	if !ok || len(entries) != 1 || entries[0].index != 0 {
		t.Fatalf("trailing lone index: entries=%+v ok=%v", entries, ok)
	}
	// A bad pair ends the list, keeping the valid prefix (ghostty/xterm).
	params = [][]byte{[]byte("4"), []byte("300"), []byte("#abc"), []byte("1"), []byte("bogus"), []byte("2"), []byte("?")}
	entries, ok = parsePaletteEntries(params)
	if !ok || len(entries) != 0 {
		t.Fatalf("bad leading pair prefix: entries=%+v ok=%v", entries, ok)
	}
	params = [][]byte{[]byte("4"), []byte("0"), []byte("#abc"), []byte("1"), []byte("bogus"), []byte("2"), []byte("?")}
	entries, ok = parsePaletteEntries(params)
	if !ok || len(entries) != 1 || entries[0].index != 0 {
		t.Fatalf("bad pair stopped wrong: entries=%+v ok=%v", entries, ok)
	}
	// Empty segments are skipped like ghostty's tokenizer.
	entries, ok = parsePaletteEntries([][]byte{[]byte("4"), []byte(""), []byte("1"), []byte("#fff")})
	if !ok || len(entries) != 1 || entries[0].index != 1 {
		t.Fatalf("empty segment: entries=%+v ok=%v", entries, ok)
	}
}

func TestOSCParseDynamicColors(t *testing.T) {
	// OSC 10..19: "10;c1;..;c3" walks fg/bg/cursor (codes 10/11/12).
	params := [][]byte{[]byte("10"), []byte("#abcdef"), []byte("#000000"), []byte("#ffffff")}
	entries, ok := parseDynamicEntries(params)
	if !ok || len(entries) != 3 {
		t.Fatalf("entries=%+v ok=%v", entries, ok)
	}
	wantKind := []SpecialColor{SpecialForeground, SpecialBackground, SpecialCursor}
	wantCode := []uint16{10, 11, 12}
	for i, e := range entries {
		if e.kind != wantKind[i] || e.prefix != itoaU16(wantCode[i]) || e.spec != colorSet {
			t.Fatalf("entry%d=%+v want kind=%d code=%d", i, e, wantKind[i], wantCode[i])
		}
	}
	// Query + set mixed.
	params = [][]byte{[]byte("11"), []byte("?")}
	entries, ok = parseDynamicEntries(params)
	if !ok || len(entries) != 1 || entries[0].spec != colorQuery || entries[0].kind != SpecialBackground {
		t.Fatalf("dynamic query=%+v ok=%v", entries, ok)
	}
}

// --- hyperlink / semantic prompt / clipboard ---

func TestOSCParseHyperlink(t *testing.T) {
	// id= parsed out of link params.
	hl, ok := parseHyperlink([]byte("id=42"), []byte("https://x.example/a"))
	if !ok || hl == nil || hl.ID() == "" || hl.URI() != "https://x.example/a" {
		t.Fatalf("id= hyperlink=%+v ok=%v", hl, ok)
	}
	// No id= → auto-generated numeric id.
	hl, ok = parseHyperlink([]byte("render=fold"), []byte("https://y.example"))
	if !ok || hl == nil || hl.URI() != "https://y.example" {
		t.Fatalf("auto-id hyperlink=%+v ok=%v", hl, ok)
	}
	if !strings.HasSuffix(hl.ID(), "_basco") {
		t.Fatalf("auto id=%q want _basco suffix", hl.ID())
	}
	// Empty URI with an id is ignored, not a close (ghostty/rio).
	if hl, ok = parseHyperlink([]byte("id=1"), []byte("")); ok || hl != nil {
		t.Fatalf("empty URI with id: hl=%+v ok=%v want nil,false", hl, ok)
	}
	// Empty URI without an id clears (nil, true).
	if hl, ok = parseHyperlink([]byte("render=fold"), []byte("")); !ok || hl != nil {
		t.Fatalf("empty URI close: hl=%+v ok=%v want nil,true", hl, ok)
	}
}

func TestOSCParseSemanticPromptKind(t *testing.T) {
	tests := []struct {
		params [][]byte
		want   grid.SemanticPrompt
		ok     bool
	}{
		{[][]byte{[]byte("133"), []byte("A")}, grid.SemanticPromptPrompt, true},
		{[][]byte{[]byte("133"), []byte("N")}, grid.SemanticPromptPrompt, true},
		{[][]byte{[]byte("133"), []byte("A"), []byte("k=c")}, grid.SemanticPromptContinuation, true},
		{[][]byte{[]byte("133"), []byte("A"), []byte("k=s")}, grid.SemanticPromptContinuation, true},
		{[][]byte{[]byte("133"), []byte("A"), []byte("k=x")}, grid.SemanticPromptPrompt, true},
		{[][]byte{[]byte("133"), []byte("P")}, grid.SemanticPromptPrompt, true},
		{[][]byte{[]byte("133"), []byte("P"), []byte("k=c")}, grid.SemanticPromptContinuation, true},
		{[][]byte{[]byte("133"), []byte("P"), []byte("k=s")}, grid.SemanticPromptContinuation, true},
		{[][]byte{[]byte("133"), []byte("P"), []byte("k=d")}, grid.SemanticPromptPrompt, true},
		// The redraw option alone does not disturb the kind.
		{[][]byte{[]byte("133"), []byte("A"), []byte("redraw=last"), []byte("cl=line")}, grid.SemanticPromptPrompt, true},
	}
	for _, tc := range tests {
		got, ok := parseSemanticPromptKind(tc.params)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("parseSemanticPromptKind(%v) = (%v,%v) want (%v,%v)",
				tc.params, got, ok, tc.want, tc.ok)
		}
	}
}

func TestOSCParseClipboard(t *testing.T) {
	// Store, clipboard kind 'c'.
	op, ok := parseClipboard([][]byte{[]byte("52"), []byte("c"), []byte("aGVsbG8")})
	if !ok || op.load || op.kind != 'c' || string(op.payload) != "aGVsbG8" {
		t.Fatalf("store=%+v ok=%v", op, ok)
	}
	// Load query.
	op, ok = parseClipboard([][]byte{[]byte("52"), []byte("p"), []byte("?")})
	if !ok || !op.load || op.kind != 'p' {
		t.Fatalf("load=%+v ok=%v", op, ok)
	}
	// Default kind 'c' when params[1] empty.
	op, ok = parseClipboard([][]byte{[]byte("52"), []byte(""), []byte("?")})
	if !ok || op.kind != 'c' {
		t.Fatalf("default kind=%+v ok=%v", op, ok)
	}
	if _, ok := parseClipboard([][]byte{[]byte("52"), []byte("c")}); ok {
		t.Fatal("2-param clipboard accepted; want rejected")
	}
}

func TestOSCParseProgressReport(t *testing.T) {
	// 9;4;1;50 → Set, 50%.
	r, ok := parseProgressReport([][]byte{[]byte("9"), []byte("4"), []byte("1"), []byte("50")})
	if !ok || r.State != ProgressSet || r.Progress != 50 || !r.HasProgress {
		t.Fatalf("got %+v ok=%v", r, ok)
	}
	// Indeterminate: 9;4;3 → no progress.
	r, ok = parseProgressReport([][]byte{[]byte("9"), []byte("4"), []byte("3")})
	if !ok || r.State != ProgressIndeterminate || r.HasProgress {
		t.Fatalf("indeterminate got %+v ok=%v", r, ok)
	}
	// All five states.
	for state, s := range map[byte]ProgressState{'0': ProgressRemove, '1': ProgressSet, '2': ProgressError, '3': ProgressIndeterminate, '4': ProgressPause} {
		r, ok = parseProgressReport([][]byte{[]byte("9"), []byte("4"), []byte(string(state))})
		if !ok || r.State != s {
			t.Fatalf("state %c got %+v ok=%v", state, r, ok)
		}
	}
	// Progress clamps to 100.
	r, _ = parseProgressReport([][]byte{[]byte("9"), []byte("4"), []byte("1"), []byte("250")})
	if r.Progress != 100 {
		t.Fatalf("progress clamp got %d want 100", r.Progress)
	}
	// Non-4 second param rejects.
	if _, ok := parseProgressReport([][]byte{[]byte("9"), []byte("notify"), []byte("ignored")}); ok {
		t.Fatal("non-9;4 progress accepted")
	}
	if _, ok := parseProgressReport([][]byte{[]byte("9"), []byte("4")}); ok {
		t.Fatal("2-param progress accepted")
	}
}

// spyDelegate captures Delegate fan-outs; OSC runs without a host.

type spyDelegate struct {
	title            string
	cwd              string
	bell             bool
	notifyT          string
	notifyB          string
	osc99            []OSC99Notification
	dnd              []DND72Event
	progress         ProgressReport
	prog             bool
	pointer          PointerShape
	pointerSet       bool
	storeK           ClipboardKind
	storeT           string
	loadK            ClipboardKind
	loadR            func(string)
	kittyWriteReqs   []KittyClipWriteRequest
	kittyWriteFinish func(KittyClipStatus)
	kittyReadReqs    []KittyClipReadRequest
	kittyReadReply   func(KittyClipReadReply)
	shiftEscape      []bool
	resizes          []ResizeRequest
	colorIdx         int
	colorRGB         *ColorRGB
	colorQueryIdx    int
	colorQuerySet    bool
	// specialKind/RGB/Set capture OSC 5/13..19; specialQuery answers '?'.
	specialKind   SpecialColor
	specialRGB    *ColorRGB
	specialSet    bool
	specialSeen   int
	specialQueryM map[SpecialColor]*ColorRGB
	cmdExitSeen   bool
	cmdExitCode   int
	cmdStarted    []cmdStart
	userVars      []userVarEvent
	shellStatuses []ShellStatus
	unknowns      []unknownSeqRecord
	// OSC 7501: LAST snapshot fanned (psCalls counts fan-outs).
	ps      []ProgramStatusRecord
	psCalls int
	// OSC 7577: every fanned judged report, in order.
	prr []ProgramResumeRead
	// XTWINOPS 1t/2t window visibility requests, in order.
	visibility []bool
}

type cmdStart struct{ cmdline, expanded string }

type userVarEvent struct {
	name, value string
	set         bool
}

// unknownSeqRecord is one OnUnknownSequence capture (kind + the identity).
type unknownSeqRecord struct {
	kind UnknownSeqKind
	name string
}

func (s *spyDelegate) OnTitle(t string)                           { s.title = t }
func (s *spyDelegate) OnCwd(p string)                             { s.cwd = p }
func (s *spyDelegate) OnBell()                                    { s.bell = true }
func (s *spyDelegate) OnDesktopNotification(title, body string)   { s.notifyT = title; s.notifyB = body }
func (s *spyDelegate) OnOSC99Notification(n OSC99Notification)    { s.osc99 = append(s.osc99, n) }
func (s *spyDelegate) OnKittyDnd(e DND72Event)                    { s.dnd = append(s.dnd, e) }
func (s *spyDelegate) OnProgress(r ProgressReport)                { s.progress = r; s.prog = true }
func (s *spyDelegate) OnPointerShape(shape PointerShape)          { s.pointer = shape; s.pointerSet = true }
func (s *spyDelegate) OnMouseShiftCapture(on bool)                { s.shiftEscape = append(s.shiftEscape, on) }
func (s *spyDelegate) OnResizeWindow(req ResizeRequest)           { s.resizes = append(s.resizes, req) }
func (s *spyDelegate) OnWindowVisibility(visible bool)            { s.visibility = append(s.visibility, visible) }
func (s *spyDelegate) OnClipboardStore(k ClipboardKind, t string) { s.storeK = k; s.storeT = t }
func (s *spyDelegate) OnClipboardLoad(k ClipboardKind, reply func(string)) {
	s.loadK = k
	s.loadR = reply
}
func (s *spyDelegate) OnKittyClipWrite(req KittyClipWriteRequest, finish func(KittyClipStatus)) {
	s.kittyWriteReqs = append(s.kittyWriteReqs, req)
	s.kittyWriteFinish = finish
}
func (s *spyDelegate) OnKittyClipRead(req KittyClipReadRequest, reply func(KittyClipReadReply)) {
	s.kittyReadReqs = append(s.kittyReadReqs, req)
	s.kittyReadReply = reply
}
func (s *spyDelegate) OnColorChange(i int, c *ColorRGB) { s.colorIdx = i; s.colorRGB = c }
func (s *spyDelegate) OnColorQuery(i int) *ColorRGB {
	s.colorQueryIdx = i
	s.colorQuerySet = true
	return nil // no host theme in this spy; override path tested separately
}
func (s *spyDelegate) OnCommandExit(code int) { s.cmdExitSeen = true; s.cmdExitCode = code }
func (s *spyDelegate) OnCommandStarted(cmdline, expanded string) {
	s.cmdStarted = append(s.cmdStarted, cmdStart{cmdline, expanded})
}
func (s *spyDelegate) OnUserVar(name, value string, set bool) {
	s.userVars = append(s.userVars, userVarEvent{name, value, set})
}

func (s *spyDelegate) OnShellStatus(st ShellStatus) { s.shellStatuses = append(s.shellStatuses, st) }

func (s *spyDelegate) OnTransfer(action TransferAction) {}

func (s *spyDelegate) OnUnknownSequence(kind UnknownSeqKind, name string) {
	s.unknowns = append(s.unknowns, unknownSeqRecord{kind, name})
}

func (s *spyDelegate) OnProgramStatus(records []ProgramStatusRecord) {
	s.ps = records
	s.psCalls++
}

func (s *spyDelegate) OnProgramResume(read ProgramResumeRead) {
	s.prr = append(s.prr, read)
}

func (s *spyDelegate) OnSpecialColorChange(kind SpecialColor, c *ColorRGB) {
	s.specialKind = kind
	s.specialRGB = c
	s.specialSet = c != nil
	s.specialSeen++
}

func (s *spyDelegate) OnSpecialColorQuery(kind SpecialColor) *ColorRGB {
	if s.specialQueryM == nil {
		return nil // no host theme wired in this spy
	}
	return s.specialQueryM[kind]
}

func newSpyTerm(rows, cols, scrollback int) (*Crosswords, *spyDelegate, *bytes.Buffer) {
	term := newTerm(rows, cols, scrollback)
	pty := &bytes.Buffer{}
	term.SetPTYWriter(pty)
	s := &spyDelegate{}
	term.SetDelegate(s)
	return term, s, pty
}

func TestOSCTitle(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	feed(term, "\x1b]0;My Title\x07") // BEL-terminated.
	if term.title != "My Title" || spy.title != "My Title" {
		t.Fatalf("title=%q spy=%q", term.title, spy.title)
	}
	// No title-change event when the title is identical.
	spy.title = ""
	feed(term, "\x1b]0;My Title\x07")
	if spy.title != "" {
		t.Fatalf("unchanged title re-emitted: %q", spy.title)
	}
	// OSC 0; clears.
	feed(term, "\x1b]0;\x07")
	if term.title != "" || spy.title != "" {
		t.Fatalf("clear title=%q spy=%q", term.title, spy.title)
	}
	// OSC 2 is the same set-title path.
	feed(term, "\x1b]2;Other\x1b\\") // ST-terminated.
	if term.title != "Other" {
		t.Fatalf("OSC 2 title=%q", term.title)
	}
}

// TestOSCTitleDroppedWhole pins rio #1983: bad UTF-8/over-cap drop whole.
func TestOSCTitleDroppedWhole(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	feed(term, "\x1b]0;Keep\x07")
	// Over the cap: nothing changes (no truncation, no event).
	long := strings.Repeat("a", maxTitleBytes+1)
	feed(term, "\x1b]0;"+long+"\x07")
	if term.title != "Keep" || spy.title != "Keep" {
		t.Fatalf("over-cap title applied: title=%q spy=%q", term.title, spy.title)
	}
	// Exactly at the cap is accepted.
	feed(term, "\x1b]0;"+strings.Repeat("b", maxTitleBytes)+"\x07")
	if term.title != strings.Repeat("b", maxTitleBytes) {
		t.Fatalf("cap-length title dropped: len=%d", len(term.title))
	}
	// Invalid UTF-8 drops whole; the title survives for a valid follow-up.
	spy.title = ""
	feed(term, "\x1b]0;ab\xffcd\x07")
	if term.title != strings.Repeat("b", maxTitleBytes) || spy.title != "" {
		t.Fatalf("invalid UTF-8 title applied: title=%q spy=%q", term.title, spy.title)
	}
	feed(term, "\x1b]0;Valid\x07")
	if term.title != "Valid" {
		t.Fatalf("valid title after drops: %q", term.title)
	}
}

func TestOSCCwd(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	feed(term, "\x1b]7;file:///tmp\x07")
	if want := hostCwd("/tmp"); term.currentDirectory != want || spy.cwd != want {
		t.Fatalf("cwd=%q spy=%q", term.currentDirectory, spy.cwd)
	}
	// Remote host leaves ours in place.
	feed(term, "\x1b]7;file://not-this-machine.invalid/var\x07")
	if want := hostCwd("/tmp"); term.currentDirectory != want {
		t.Fatalf("remote cwd clobbered: %q", term.currentDirectory)
	}
	// Empty payload clears stored cwd (rio #1983).
	feed(term, "\x1b]7;\x07")
	if term.currentDirectory != "" || spy.cwd != "" {
		t.Fatalf("empty OSC 7 did not clear: cwd=%q spy=%q", term.currentDirectory, spy.cwd)
	}
}

func TestOSCPaletteColorRoundtrip(t *testing.T) {
	term, spy, pty := newSpyTerm(1, 4, 0)
	// OSC 4;0;rgb:ab/cd/ef sets palette[0].
	feed(term, "\x1b]4;0;rgb:ab/cd/ef\x07")
	if c := term.ReadPaletteColor(0); c == nil || *c != (ColorRGB{0xab, 0xcd, 0xef}) {
		t.Fatalf("palette[0]=%v", c)
	}
	spy.colorRGB = nil
	// OSC 4;0;? queries it → reply doubles each hex digit.
	feed(term, "\x1b]4;0;?\x07")
	const want = "\x1b]4;0;rgb:abab/cdcd/efef\x07"
	if got := pty.String(); got != want {
		t.Fatalf("palette query reply=%q want %q", got, want)
	}
	if spy.colorRGB != nil {
		t.Fatalf("query should not fan out OnColorChange; got %v", *spy.colorRGB)
	}
	pty.Reset()
	// ST-terminated path emits the ST terminator.
	feed(term, "\x1b]4;0;?\x1b\\")
	const wantST = "\x1b]4;0;rgb:abab/cdcd/efef\x1b\\"
	if got := pty.String(); got != wantST {
		t.Fatalf("ST query reply=%q want %q", got, wantST)
	}
}

func TestOSCDynamicColorRoundtrip(t *testing.T) {
	term, _, pty := newSpyTerm(1, 4, 0)
	feed(term, "\x1b]10;rgb:01/02/03\x07") // set foreground.
	if c := term.ReadPaletteColor(int(grid.NamedForeground)); c == nil || *c != (ColorRGB{1, 2, 3}) {
		t.Fatalf("fg override=%v", c)
	}
	feed(term, "\x1b]10;?\x07")
	if got, want := pty.String(), "\x1b]10;rgb:0101/0202/0303\x07"; got != want {
		t.Fatalf("fg query reply=%q want %q", got, want)
	}
}

func TestOSCCursorColorDoesNotDamage(t *testing.T) {
	term, _, _ := newSpyTerm(1, 4, 0)
	feed(term, "AB") // mark content; fullDamage must be false.
	term.fullDamage = false
	feed(term, "\x1b]12;rgb:ff/00/00\x07") // cursor color: not viewport damage.
	if term.fullDamage {
		t.Fatal("cursor color change set full damage; upstream gates it out")
	}
	if c := term.ReadPaletteColor(int(grid.NamedCursor)); c == nil || *c != (ColorRGB{0xff, 0, 0}) {
		t.Fatalf("cursor color override=%v", c)
	}
	// OSC 112 resets the cursor color (no damage, override cleared).
	feed(term, "\x1b]112\x07")
	if term.fullDamage || term.ReadPaletteColor(int(grid.NamedCursor)) != nil {
		t.Fatal("OSC 112 did not clear cursor color cleanly")
	}
}

func TestOSCPaletteReset(t *testing.T) {
	term, _, _ := newSpyTerm(1, 4, 0)
	feed(term, "\x1b]4;0;rgb:ab/cd/ef\x07")
	feed(term, "\x1b]4;9;rgb:01/02/03\x07")
	feed(term, "\x1b]10;rgb:ff/00/00\x07") // NamedForeground (256)
	// OSC 104 with no args resets the 0..256 indexed range only.
	feed(term, "\x1b]104\x07")
	if c := term.ReadPaletteColor(0); c != nil {
		t.Fatalf("palette[0] not reset: %v", c)
	}
	if c := term.ReadPaletteColor(9); c != nil {
		t.Fatalf("palette[9] not reset: %v", c)
	}
	// Named slots (256+) not in OSC 104 "all"; need 110/111/112.
	if c := term.ReadPaletteColor(int(grid.NamedForeground)); c == nil {
		t.Fatal("OSC 104 cleared a named slot; upstream clears indexed (0..256) only")
	}
	// OSC 110 resets Foreground.
	feed(term, "\x1b]110\x07")
	if term.ReadPaletteColor(int(grid.NamedForeground)) != nil {
		t.Fatal("OSC 110 did not reset foreground")
	}
}

func TestOSCPaletteResetIndices(t *testing.T) {
	term, _, _ := newSpyTerm(1, 4, 0)
	feed(term, "\x1b]4;0;rgb:ab/cd/ef\x07")
	feed(term, "\x1b]4;5;rgb:ab/cd/ef\x07")
	feed(term, "\x1b]104;5\x07") // reset only index 5.
	if term.ReadPaletteColor(0) == nil {
		t.Fatal("OSC 104;5 reset index 0; only 5 should clear")
	}
	if term.ReadPaletteColor(5) != nil {
		t.Fatal("OSC 104;5 did not reset index 5")
	}
}

func TestOSCHyperlink(t *testing.T) {
	term, _, _ := newSpyTerm(2, 10, 0)
	// OSC 8;id=42;<uri> marks cursor template link+extras; prints carry it.
	feed(term, "\x1b]8;id=42;https://x.example\x07A")
	cell := term.grid.Cell(grid.NewPos(0, 0))
	ex := term.grid.ExtrasContent(cell.ExtrasID())
	if !cell.HasHyperlink() || ex == nil || ex.Hyperlink == nil ||
		!strings.HasPrefix(ex.Hyperlink.URI(), "https://x.example") {
		t.Fatalf("cell (0,0) link=%+v flags=%v", ex, cell.Marks().Has(grid.FlagHyperlink))
	}
	if ex.Hyperlink.ID() == "" {
		t.Fatal("hyperlink id not propagated")
	}
	// Empty-URI OSC 8;; clears the template; later writes carry no link.
	feed(term, "\x1b]8;;\x07B")
	cell2 := term.grid.Cell(grid.NewPos(0, 1))
	if cell2.HasHyperlink() || term.grid.ExtrasContent(cell2.ExtrasID()) != nil {
		t.Fatalf("post-clear cell (0,1) link set")
	}
	// The earlier cell keeps its link (OSC 8 only affects subsequent writes).
	if !term.grid.Cell(grid.NewPos(0, 0)).HasHyperlink() {
		t.Fatal("earlier linked cell lost its hyperlink after clear")
	}
}

func TestOSCClipboard(t *testing.T) {
	term, spy, pty := newSpyTerm(1, 4, 0)
	// OSC 52;c;aGVsbG8 → store "hello".
	feed(term, "\x1b]52;c;aGVsbG8\x07")
	if spy.storeK != ClipboardClipboard || spy.storeT != "hello" {
		t.Fatalf("store kind=%v text=%q", spy.storeK, spy.storeT)
	}
	// OSC 52;c;? load: the host supplies text via the reply closure.
	feed(term, "\x1b]52;c;?\x07")
	if spy.loadK != ClipboardClipboard {
		t.Fatalf("load kind=%v want ClipboardClipboard", spy.loadK)
	}
	if spy.loadR == nil {
		t.Fatal("OSC 52 load did not supply a reply closure")
	}
	spy.loadR("hi")
	if got, want := pty.String(), "\x1b]52;c;aGk=\x07"; got != want {
		t.Fatalf("clipboard load reply=%q want %q", got, want)
	}
	// Invalid base64 payload drops.
	pty.Reset()
	spy.storeT = ""
	feed(term, "\x1b]52;c;!!n@tb@se!!\x07")
	if spy.storeT != "" {
		t.Fatalf("invalid base64 stored: %q", spy.storeT)
	}
	if pty.Len() != 0 {
		t.Fatalf("invalid base64 wrote %q", pty.String())
	}
	// Selection kind ('s') maps to ClipboardSelection.
	feed(term, "\x1b]52;s;aGVsbG8\x07")
	if spy.storeK != ClipboardSelection {
		t.Fatalf("selection store kind=%v want %v", spy.storeK, ClipboardSelection)
	}
}

func TestOSCSemanticPrompt(t *testing.T) {
	term, _, _ := newSpyTerm(3, 4, 0)
	// 133;A marks the cursor row (row 0) as a prompt.
	feed(term, "\x1b]133;A\x07")
	if mark := term.grid.Row(0).SemanticPrompt(); mark != grid.SemanticPromptPrompt {
		t.Fatalf("row0 mark=%v want Prompt", mark)
	}
	// Advance a line; mark row 1 continuation (LF advances the row).
	feed(term, "\n\x1b]133;P;k=c\x07")
	if mark := term.grid.Row(1).SemanticPrompt(); mark != grid.SemanticPromptContinuation {
		t.Fatalf("row1 mark=%v want Continuation", mark)
	}
	// A non-A/P subcommand (B) carries no mark; row 2 stays None.
	feed(term, "\x1b]133;B\x07")
	if mark := term.grid.Row(1).SemanticPrompt(); mark != grid.SemanticPromptContinuation {
		t.Fatalf("B subcommand clobbered row1: %v", mark)
	}
	if mark := term.grid.Row(2).SemanticPrompt(); mark != grid.SemanticPromptNone {
		t.Fatalf("row2 mark=%v want None", mark)
	}
}

// TestOSC133CommandExit asserts OSC 133;D exit codes fan OnCommandExit.
func TestOSC133CommandExit(t *testing.T) {
	term, spy, _ := newSpyTerm(3, 8, 0)

	// OSC 133;D;42 — a command exited 42.
	feed(term, "\x1b]133;D;42\x07")
	if !spy.cmdExitSeen {
		t.Fatal("OSC 133;D;42 did not fire OnCommandExit")
	}
	if spy.cmdExitCode != 42 {
		t.Fatalf("OnCommandExit code=%d want 42", spy.cmdExitCode)
	}

	// D carries no row mark: row 0 stays None.
	if mark := term.grid.Row(0).SemanticPrompt(); mark != grid.SemanticPromptNone {
		t.Fatalf("D clobbered row0 mark=%v want None", mark)
	}

	// OSC 133;D with no numeric code — the exit-less D form surfaces as -1.
	spy.cmdExitSeen = false
	feed(term, "\x1b]133;D\x07")
	if !spy.cmdExitSeen {
		t.Fatal("OSC 133;D (exit-less) did not fire OnCommandExit")
	}
	if spy.cmdExitCode != -1 {
		t.Fatalf("exit-less D code=%d want -1", spy.cmdExitCode)
	}

	// OSC 133;D;0 — a clean command exit (0 surfaces explicitly, not -1).
	spy.cmdExitSeen = false
	feed(term, "\x1b]133;D;0\x07")
	if spy.cmdExitCode != 0 {
		t.Fatalf("OSC 133;D;0 code=%d want 0", spy.cmdExitCode)
	}
}

// TestOSCSetUserVarDropped pins rio #2042: 1337 SetUserVar drops whole.
func TestOSCSetUserVarDropped(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	feed(term, "\x1b]1337;SetUserVar=foo=YmFy\x07")
	if len(spy.unknowns) != 0 {
		t.Fatalf("SetUserVar produced unknowns: %+v", spy.unknowns)
	}
	if spy.title != "" || spy.cwd != "" || spy.notifyT != "" || spy.notifyB != "" {
		t.Fatalf("SetUserVar fanned out to a delegate: title=%q cwd=%q notify=%q/%q", spy.title, spy.cwd, spy.notifyT, spy.notifyB)
	}
	// A malformed SetUserVar body drops the same way (no panic, no unknown).
	feed(term, "\x1b]1337;SetUserVar=\x07")
	if len(spy.unknowns) != 0 {
		t.Fatalf("malformed SetUserVar produced unknowns: %+v", spy.unknowns)
	}
}

// TestOSC99Cwd asserts OSC 9;9 cwd flows to setCurrentDirectory + OnCwd.
func TestOSC99Cwd(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	// Bare-path form (a shell emitting an absolute path directly).
	x := bareCwd("/tmp/x")
	feed(term, "\x1b]9;9;"+x+"\x07")
	if spy.cwd != x {
		t.Fatalf("9;9 bare path: spy.cwd=%q want %q", spy.cwd, x)
	}
	// OSC 9;9 must NOT fire desktopNotification (prior fall-through bug).
	if spy.notifyT != "" || spy.notifyB != "" {
		t.Errorf("9;9 fired a desktop notification: title=%q body=%q (want none)", spy.notifyT, spy.notifyB)
	}
	// Quoted path strips (ConEmu-style shells quote the cwd).
	quoted := bareCwd("/tmp/quoted")
	feed(term, "\x1b]9;9;\""+quoted+"\"\x07")
	if spy.cwd != quoted {
		t.Fatalf("quoted cwd=%q want %q", spy.cwd, quoted)
	}
	single := bareCwd("/tmp/single")
	feed(term, "\x1b]9;9;'"+single+"'\x07")
	if spy.cwd != single {
		t.Fatalf("single-quoted cwd=%q want %q", spy.cwd, single)
	}
	// Relative path drops: host never chdir'd, stale cwd survives.
	feed(term, "\x1b]9;9;..\x07")
	if spy.cwd != single {
		t.Fatalf("relative cwd stored: %q", spy.cwd)
	}
	// Invalid UTF-8 drops.
	feed(term, "\x1b]9;9;/tmp/\xff\x07")
	if spy.cwd != single {
		t.Fatalf("invalid-UTF-8 cwd stored: %q", spy.cwd)
	}
	// Empty payload (and quoted-empty) clears, matching OSC 7 empty door.
	feed(term, "\x1b]9;9;\x07")
	if spy.cwd != "" {
		t.Fatalf("empty 9;9 did not clear: %q", spy.cwd)
	}
	feed(term, "\x1b]9;9;"+bareCwd("/tmp/again")+"\x07")
	feed(term, "\x1b]9;9;\"\"\x07")
	if spy.cwd != "" {
		t.Fatalf("quoted-empty 9;9 did not clear: %q", spy.cwd)
	}
	// The file:// form still decodes through parseCurrentDirectory.
	feed(term, "\x1b]9;9;file:///tmp/from-url\x07")
	if want := hostCwd("/tmp/from-url"); spy.cwd != want {
		t.Fatalf("file:// cwd=%q want %q", spy.cwd, want)
	}
}

// TestPrivateUrxvtMouseMode asserts urxvt (?1015) toggles its Mode bit.
func TestPrivateUrxvtMouseMode(t *testing.T) {
	term, _, _ := newSpyTerm(2, 4, 0)
	// Enable urxvt → ModeUrxvtMouse on.
	feed(term, "\x1b[?1015h")
	if !term.Mode().Has(ModeUrxvtMouse) {
		t.Fatal("?1015h did not set ModeUrxvtMouse")
	}
	// SGR (?1006) then urxvt (?1015): SGR clears, urxvt holds (exclusive).
	feed(term, "\x1b[?1006h")
	if !term.Mode().Has(ModeSgrMouse) || term.Mode().Has(ModeUrxvtMouse) {
		t.Fatalf("after ?1006h: sgr=%v urxvt=%v (want sgr on, urxvt cleared)",
			term.Mode().Has(ModeSgrMouse), term.Mode().Has(ModeUrxvtMouse))
	}
	feed(term, "\x1b[?1015h")
	if term.Mode().Has(ModeSgrMouse) || !term.Mode().Has(ModeUrxvtMouse) {
		t.Fatalf("after ?1015h: sgr=%v urxvt=%v (want sgr cleared, urxvt on)",
			term.Mode().Has(ModeSgrMouse), term.Mode().Has(ModeUrxvtMouse))
	}
	// ?1015l clears it.
	feed(term, "\x1b[?1015l")
	if term.Mode().Has(ModeUrxvtMouse) {
		t.Fatal("?1015l did not clear ModeUrxvtMouse")
	}
}

func TestOSCCursorShape(t *testing.T) {
	term, _, _ := newSpyTerm(1, 4, 0)
	feed(term, "\x1b]50;CursorShape=1\x07") // Beam
	if term.cursorShape != CursorShapeBeam {
		t.Fatalf("shape=%v want Beam", term.cursorShape)
	}
	feed(term, "\x1b]50;CursorShape=2\x07") // Underline
	if term.cursorShape != CursorShapeUnderline {
		t.Fatalf("shape=%v want Underline", term.cursorShape)
	}
}

func TestOSCProgressAndNotify(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	// OSC 9;4;1;50 → progress Set 50%.
	feed(term, "\x1b]9;4;1;50\x07")
	if !spy.prog || spy.progress.State != ProgressSet || spy.progress.Progress != 50 || !spy.progress.HasProgress {
		t.Fatalf("progress=%+v ok=%v", spy.progress, spy.prog)
	}
	// OSC 9;4;3 → indeterminate (no progress field).
	spy.prog = false
	feed(term, "\x1b]9;4;3\x07")
	if !spy.prog || spy.progress.State != ProgressIndeterminate || spy.progress.HasProgress {
		t.Fatalf("indeterminate=%+v", spy.progress)
	}
	// Malformed state (9;4;9): neither progress nor notification.
	spy.prog = false
	spy.notifyT, spy.notifyB = "", ""
	feed(term, "\x1b]9;4;9\x07")
	if spy.prog || spy.notifyT != "" || spy.notifyB != "" {
		t.Fatalf("malformed progress leaked: prog=%v notify=%q/%q", spy.prog, spy.notifyT, spy.notifyB)
	}
	// OSC 9;Hello → desktop notification (empty title).
	feed(term, "\x1b]9;Hello\x07")
	if spy.prog || spy.notifyT != "" || spy.notifyB != "Hello" {
		t.Fatalf("OSC 9 notify prog=%v title=%q body=%q", spy.prog, spy.notifyT, spy.notifyB)
	}
	// Body joins ';' segments; invalid UTF-8 lossy (rio #1983).
	spy.notifyT, spy.notifyB = "", ""
	feed(term, "\x1b]9;disk;90% full\x07")
	if spy.notifyB != "disk;90% full" {
		t.Fatalf("joined body=%q want disk;90%% full", spy.notifyB)
	}
	// Notification text must be valid UTF-8; invalid bytes lossy.
	feed(term, "\x1b]9;caf\xff\xe5\x07")
	if !utf8.ValidString(spy.notifyB) || !strings.HasPrefix(spy.notifyB, "caf") || !strings.ContainsRune(spy.notifyB, '�') {
		t.Fatalf("lossy body=%q (valid=%v) want caf-* with FFFD", spy.notifyB, utf8.ValidString(spy.notifyB))
	}
	// Unimplemented ConEmu sub-commands drop whole (rio #1983).
	for _, sub := range []string{"1", "2", "3", "5", "6", "7", "8", "10", "11", "12"} {
		spy.notifyT, spy.notifyB = "", ""
		feed(term, "\x1b]9;"+sub+";payload\x07")
		if spy.notifyT != "" || spy.notifyB != "" {
			t.Fatalf("OSC 9;%s;payload fired a notification: %q/%q", sub, spy.notifyT, spy.notifyB)
		}
	}
	// Bare 9;<ConEmu n> = one-segment notification; bare 4/9 likewise.
	for _, bare := range []string{"4", "9"} {
		spy.notifyT, spy.notifyB = "", ""
		feed(term, "\x1b]9;"+bare+"\x07")
		if spy.prog || spy.cwd != "" || spy.notifyT != "" || spy.notifyB != bare {
			t.Fatalf("bare 9;%s leaked: prog=%v cwd=%q notify=%q/%q", bare, spy.prog, spy.cwd, spy.notifyT, spy.notifyB)
		}
	}
	// OSC 777;notify;Title;Body → notification.
	feed(term, "\x1b]777;notify;Title;Body\x07")
	if spy.notifyT != "Title" || spy.notifyB != "Body" {
		t.Fatalf("OSC 777 notify=%q/%q", spy.notifyT, spy.notifyB)
	}
	// OSC 777 notify strings read lossy on invalid UTF-8 (rio #1983).
	feed(term, "\x1b]777;notify;a\xffb;Body\x07")
	if spy.notifyT != "a�b" || spy.notifyB != "Body" {
		t.Fatalf("OSC 777 lossy notify=%q/%q", spy.notifyT, spy.notifyB)
	}
}

func TestOSCBell(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	feed(term, "\x07") // BEL
	if !spy.bell {
		t.Fatal("BEL did not fan out OnBell")
	}
}

func TestOSCMouseCursorIconNoop(t *testing.T) {
	// OSC 22 must not crash or mutate state (upstream no-op).
	term, _, _ := newSpyTerm(1, 4, 0)
	feed(term, "\x1b]22;pointer\x07")
	// No state to assert beyond "didn't panic"; ensure the grid is intact.
	if cell := term.grid.Cell(grid.NewPos(0, 0)); cell.Char() != 0 {
		t.Fatalf("OSC 22 touched a cell: %+v", cell)
	}
}

func TestOSCPostRISWrite(t *testing.T) {
	// OSC 8 + RIS + a fresh write must not panic; RIS clears the grid.
	term, _, _ := newSpyTerm(2, 10, 0)
	feed(term, "\x1b]8;id=1;https://z\x07A")
	feed(term, "\x1bc") // RIS
	feed(term, "X")
	if c := term.grid.Cell(grid.NewPos(0, 0)); c.Char() != 'X' {
		t.Fatalf("post-RIS cell=%+v", c)
	}
}

// Adjacent OSC 8 links need distinct cell-owned Extras (aliasing fix).
func TestOSC8TwoDistinctLinksUseDistinctExtras(t *testing.T) {
	term := newTerm(5, 40, 10000)
	feed(term, "\x1b]8;;https://a.example\x07A\x1b]8;;\x07\x1b]8;;https://b.example\x07B\x1b]8;;\x07")

	a := cellAt(term, 0, 0)
	b := cellAt(term, 0, 1)
	ea, eb := term.grid.ExtrasContent(a.ExtrasID()), term.grid.ExtrasContent(b.ExtrasID())
	if !a.HasHyperlink() || ea == nil || ea.Hyperlink == nil {
		t.Fatalf("cell0 (A) missing its hyperlink: %+v", a)
	}
	if !b.HasHyperlink() || eb == nil || eb.Hyperlink == nil {
		t.Fatalf("cell1 (B) missing its hyperlink: %+v", b)
	}
	if got := ea.Hyperlink.URI(); got != "https://a.example" {
		t.Fatalf("cell0 uri=%q want https://a.example", got)
	}
	if got := eb.Hyperlink.URI(); got != "https://b.example" {
		t.Fatalf("cell1 uri=%q want https://b.example", got)
	}
	if ea == eb {
		t.Fatal("two distinct links share one extras slot — should be distinct")
	}
}

// DECSTBM narrows the scroll region but must not shrink the viewport.

// OSC 8 spanning a linefeed: both rows carry the same link.
func TestOSC8HyperlinkSpansLinefeed(t *testing.T) {
	term := newTerm(5, 40, 10000)
	feed(term, "\x1b]8;;https://example.com\x07AB\r\nCD\x1b]8;;\x07")

	uri := "https://example.com"
	for _, p := range [4]struct{ r, c int }{{0, 0}, {0, 1}, {1, 0}, {1, 1}} {
		cell := cellAt(term, p.r, grid.Column(p.c))
		ex := term.grid.ExtrasContent(cell.ExtrasID())
		if !cell.HasHyperlink() || ex == nil || ex.Hyperlink == nil {
			t.Fatalf("cell(%d,%d) missing the spanning hyperlink: %+v", p.r, p.c, ex)
		}
		if got := ex.Hyperlink.URI(); got != uri {
			t.Fatalf("cell(%d,%d) uri=%q want %q", p.r, p.c, got, uri)
		}
	}
}

// Legacy (2027 off): VS on non-emoji base drops; marks still attach.

func TestOSC7PercentEncodedEndToEnd(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	feed(term, "\x1b]7;file:///home/My%20Files\x07")

	want := hostCwd("/home/My Files")
	if term.currentDirectory != want {
		t.Fatalf("currentDirectory=%q want %q", term.currentDirectory, want)
	}
	if spy.cwd != want {
		t.Fatalf("OnCwd got %q want %q", spy.cwd, want)
	}
}

// TestLossyString: byte-walk port pinned vs strings.ToValidUTF8 oracle.
func TestLossyString(t *testing.T) {
	inputs := []string{
		"",
		"plain ascii",
		"caf\xc3\xa9 ok",
		"caf\xff\xe5",
		"a\xffb",
		"\xff\xfe",
		"\xffA\xff",
		"ok\xff",
		"\xffhead",
		"\xc3",               // truncated lead
		"a\x80tail",          // continuation-only
		"\xe6\x96\x87\xffok", // valid UTF-8 then invalid
		"中文ok\xffbeginning",
	}
	for _, in := range inputs {
		want := strings.ToValidUTF8(in, "�")
		got := lossyString([]byte(in))
		if got != want {
			t.Fatalf("lossy(%q)=%q want %q", in, got, want)
		}
	}
	// Deterministic LCG over the whole byte space hits every walk branch.
	seed := uint32(0x2f6e2b1)
	for nCase := range 64 {
		n := 1 + int(seed%77)
		buf := make([]byte, n)
		for j := range buf {
			seed = seed*1664525 + 1013904223
			buf[j] = byte(seed >> 16)
		}
		if got := lossyString(buf); got != strings.ToValidUTF8(string(buf), "\uFFFD") {
			t.Fatalf("random case %d diverged: got=%q", nCase, got)
		}
	}
	// Retained string reads pre-mutation content after backing mutates.
	b := make([]byte, 0, 64)
	b = append(b, "caf\xffbytes"...)
	s := lossyString(b)
	const want = "caf�bytes"
	if s != want {
		t.Fatalf("lossy(%q)=%q want %q", b, s, want)
	}
	b[0] = 'Z'
	if s != want {
		t.Fatalf("lossy aliased the caller backing: s=%q after the source was stomped", s)
	}
	if got := lossyString([]byte("clean")); got != "clean" {
		t.Fatalf("valid arm diverged: %q", got)
	}
}
