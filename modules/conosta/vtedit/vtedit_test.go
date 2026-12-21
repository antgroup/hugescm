package vtedit_test

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/antgroup/hugescm/modules/conosta/vtedit"
	"github.com/antgroup/hugescm/modules/vt/console/vtparse"
)

// feed parses the keystroke stream through vtparse and applies events to a fresh editor, returning (line, accumulated echo, parser).
func feed(stream string) (e *vtedit.Editor, line []byte, echo []byte, parser *vtparse.Parser) {
	e = vtedit.New()
	p := vtparse.New()
	echo = drainEcho(p, e, stream)
	return e, e.Line(), echo, p
}

// drainEcho accumulates all echoed bytes from e across multiple Apply sessions.
func drainEcho(p *vtparse.Parser, e *vtedit.Editor, stream string) []byte {
	var out bytes.Buffer
	for _, ev := range p.Feed([]byte(stream)) {
		e.Apply(ev)
		out.Write(e.Echo())
	}
	return out.Bytes()
}

func TestInsertAppends(t *testing.T) {
	e, line, _, _ := feed("abc")
	if string(line) != "abc" {
		t.Fatalf("line=%q want abc", line)
	}
	if c := e.Cursor(); c != 3 {
		t.Fatalf("cursor=%d want 3", c)
	}
}

func TestEnterFinalizesLine(t *testing.T) {
	e, line, _, _ := feed("hi\r")
	if string(line) != "hi" {
		t.Fatalf("line=%q want hi", line)
	}
	if !e.Done() {
		t.Fatal("not Done after CR")
	}
}

func TestBackspaceRemoves(t *testing.T) {
	e, line, _, _ := feed("abc\b") // \b deletes the char BEFORE cursor
	if string(line) != "ab" {
		t.Fatalf("line=%q want ab (last char removed)", line)
	}
	if c := e.Cursor(); c != 2 {
		t.Fatalf("cursor=%d want 2", c)
	}
}

// TestBackspaceViaDel checks that the DEL byte (0x7f) reaches the cooked editor as backspace.
func TestBackspaceViaDel(t *testing.T) {
	e, line, _, _ := feed("xyz\x7f")
	if string(line) != "xy" {
		t.Fatalf("DEL-backspace: line=%q want xy", line)
	}
	if c := e.Cursor(); c != 2 {
		t.Fatalf("cursor=%d want 2", c)
	}
	_ = e
}

func TestArrowLeftThenBackspaceMidLine(t *testing.T) {
	// "abcd" → left thrice (cursor at 'b', byte offset 1) → backspace removes 'a'.
	e, line, _, _ := feed("abcd\x1b[D\x1b[D\x1b[D\b")
	if c := e.Cursor(); c != 0 {
		t.Fatalf("cursor after backspace=%d want 0", c)
	}
	if string(line) != "bcd" {
		t.Fatalf("line=%q want bcd (the 'a' before cursor removed)", line)
	}
}

func TestMidLineInsert(t *testing.T) {
	// "ac" → left (cursor at 'c' offset 1) → insert 'B' → "aBc".
	e, line, _, _ := feed("ac\x1b[DB")
	if string(line) != "aBc" {
		t.Fatalf("line=%q want aBc (mid-line insert)", line)
	}
	if c := e.Cursor(); c != 2 { // after the B
		t.Fatalf("cursor=%d want 2", c)
	}
}

func TestDeleteMidLine(t *testing.T) {
	// "abc" → left twice (cursor offset 1, after 'a') → Del → "ac".
	e, line, _, _ := feed("abc\x1b[D\x1b[D\x1b[3~")
	if string(line) != "ac" {
		t.Fatalf("line=%q want ac (delete removed b)", line)
	}
	if c := e.Cursor(); c != 1 {
		t.Fatalf("cursor=%d want 1 (stays where delete happened)", c)
	}
}

func TestEndKey(t *testing.T) {
	e, _, _, _ := feed("ab\x1b[F") // F = End
	if c := e.Cursor(); c != 2 {
		t.Fatalf("End: cursor=%d want 2 (end of 'ab')", c)
	}
}

func TestCtrlCInterruptsWithProcessedInput(t *testing.T) {
	e := vtedit.New()
	e.SetOptions(vtedit.Options{ProcessedInput: true})
	p := vtparse.New()
	for _, ev := range p.Feed([]byte("abc\x03")) {
		e.Apply(ev)
	}
	if !e.Interrupted() {
		t.Fatal("Ctrl-C did not set Interrupted under ENABLE_PROCESSED_INPUT")
	}
	if !e.Finished() {
		t.Fatal("editor should be Finished after Ctrl-C")
	}
}

// TestCtrlCWithoutProcessedInputIgnored pins corehost's rule: only ENABLE_PROCESSED_INPUT turns Ctrl-C into STATUS_ALERTED; otherwise the control byte is not a line character.
func TestCtrlCWithoutProcessedInputIgnored(t *testing.T) {
	e, line, _, _ := feed("ab\x03")
	if e.Interrupted() || e.Finished() {
		t.Fatal("Ctrl-C without processed input should be ignored")
	}
	if string(line) != "ab" {
		t.Fatalf("line=%q want ab", line)
	}
}

// TestCtrlDIgnored pins the console cooked read: Ctrl-D is not EOF and does not submit the line (corehost drops non-special control characters).
func TestCtrlDIgnored(t *testing.T) {
	e, line, _, _ := feed("ab\x04")
	if e.Finished() {
		t.Fatal("Ctrl-D should not finish a console cooked line")
	}
	if string(line) != "ab" {
		t.Fatalf("line=%q want ab", line)
	}
}

// TestCtrlZSubmitsWithProcessControlZ pins the request flag: Ctrl-Z completes the current line without echoing a visible character.
func TestCtrlZSubmitsWithProcessControlZ(t *testing.T) {
	e := vtedit.New()
	e.SetOptions(vtedit.Options{ProcessedInput: true, ProcessControlZ: true})
	p := vtparse.New()
	for _, ev := range p.Feed([]byte("ab\x1a")) {
		e.Apply(ev)
	}
	if !e.Done() {
		t.Fatal("Ctrl-Z with ProcessControlZ should finish the line")
	}
	if c := e.Cursor(); c != 2 {
		t.Fatalf("cursor=%d want 2", c)
	}
}

// TestCtrlWakeupMaskCompletes pins CtrlWakeupMask: a masked control character is inserted in the line and finishes the read.
func TestCtrlWakeupMaskCompletes(t *testing.T) {
	e := vtedit.New()
	e.SetOptions(vtedit.Options{ProcessedInput: true, WakeupMask: 1 << 4}) // Ctrl-E (5)
	p := vtparse.New()
	for _, ev := range p.Feed([]byte("ab\x05")) {
		e.Apply(ev)
	}
	if !e.Done() {
		t.Fatal("masked Ctrl-E should finish the line")
	}
	if string(e.Line()) != "ab\x05" {
		t.Fatalf("line=%q want ab\\x05", e.Line())
	}
}

// TestCtrlWakeupMaskDoesNotEchoControl pins the echo: the inserted control character is in the line but must not reach the terminal as an action.
func TestCtrlWakeupMaskDoesNotEchoControl(t *testing.T) {
	e := vtedit.New()
	e.SetOptions(vtedit.Options{ProcessedInput: true, WakeupMask: 1 << 4})
	p := vtparse.New()
	var echo []byte
	for _, ev := range p.Feed([]byte("a\x05")) {
		e.Apply(ev)
		echo = append(echo, e.Echo()...)
	}
	if bytes.Contains(echo, []byte{0x05}) {
		t.Fatalf("echo leaked the control byte: %q", echo)
	}
}

// TestTabExpandsToTabStop pins corehost tab handling: spaces to the next 8-column stop (the returned line has no HT).
func TestTabExpandsToTabStop(t *testing.T) {
	e, line, _, _ := feed("ab\tc")
	if string(line) != "ab      c" {
		t.Fatalf("line=%q want %q", line, "ab      c")
	}
	if c := e.Cursor(); c != 9 {
		t.Fatalf("cursor=%d want 9", c)
	}
}

// TestOvertypeReplaces pins the Insert toggle: overtype replaces the grapheme under the cursor instead of shifting the rest.
func TestOvertypeReplaces(t *testing.T) {
	e, line, _, _ := feed("abc\x1b[2~\x1b[D\x1b[DX")
	if !e.Overtype() {
		t.Fatal("Insert did not enable overtype")
	}
	if string(line) != "aXc" {
		t.Fatalf("line=%q want aXc", line)
	}
	if c := e.Cursor(); c != 2 {
		t.Fatalf("cursor=%d want 2", c)
	}
}

// fakeHistory is a minimal History over a fixed entry list.
type fakeHistory struct {
	entries []string
	index   int
	saved   []byte
	broken  int
}

func (h *fakeHistory) BrowseUp(current []byte) ([]byte, bool) {
	if len(h.entries) == 0 {
		return nil, false
	}
	if h.index < 0 {
		h.saved = append(h.saved[:0], current...)
		h.index = len(h.entries) - 1
	} else if h.index > 0 {
		h.index--
	}
	return []byte(h.entries[h.index]), true
}

func (h *fakeHistory) BrowseDown() ([]byte, bool) {
	if h.index < 0 {
		return nil, false
	}
	if h.index+1 < len(h.entries) {
		h.index++
		return []byte(h.entries[h.index]), true
	}
	saved := append([]byte(nil), h.saved...)
	h.index = -1
	return saved, true
}

func (h *fakeHistory) BreakBrowse() {
	if h.index >= 0 {
		h.index = -1
		h.broken++
	}
}

// TestHistoryBrowseUpDown pins Up/Down browsing and the restored in-progress input.
func TestHistoryBrowseUpDown(t *testing.T) {
	e := vtedit.New()
	h := &fakeHistory{entries: []string{"first", "second"}, index: -1}
	e.SetHistory(h)
	p := vtparse.New()
	for _, ev := range p.Feed([]byte("draft\x1b[A")) {
		e.Apply(ev)
	}
	if string(e.Line()) != "second" {
		t.Fatalf("after Up line=%q want second", e.Line())
	}
	for _, ev := range p.Feed([]byte("\x1b[A")) {
		e.Apply(ev)
	}
	if string(e.Line()) != "first" {
		t.Fatalf("after second Up line=%q want first", e.Line())
	}
	for _, ev := range p.Feed([]byte("\x1b[B\x1b[B")) {
		e.Apply(ev)
	}
	if string(e.Line()) != "draft" {
		t.Fatalf("after Down Down line=%q want the saved draft", e.Line())
	}
	if c := e.Cursor(); c != 5 {
		t.Fatalf("cursor=%d want 5 (end of restored input)", c)
	}
}

// TestEditBreaksHistoryBrowse pins that typing after Up detaches from history.
func TestEditBreaksHistoryBrowse(t *testing.T) {
	e := vtedit.New()
	h := &fakeHistory{entries: []string{"old"}, index: -1}
	e.SetHistory(h)
	p := vtparse.New()
	for _, ev := range p.Feed([]byte("\x1b[AX")) {
		e.Apply(ev)
	}
	if string(e.Line()) != "oldX" {
		t.Fatalf("line=%q want oldX", e.Line())
	}
	if h.broken != 1 {
		t.Fatalf("BreakBrowse calls=%d want 1", h.broken)
	}
}

// TestWideCharWrapsBeforeLastColumn pins xterm wide-char wrapping: a 2-cell cluster that would straddle the right margin moves to the next row.
func TestWideCharWrapsBeforeLastColumn(t *testing.T) {
	e := vtedit.NewAt(0, 0, 4)
	p := vtparse.New()
	for _, ev := range p.Feed([]byte("abc你")) {
		e.Apply(ev)
	}
	if want := []byte("\x1b[2;3H"); !bytes.HasSuffix(e.Echo(), want) {
		t.Fatalf("echo tail=%q want cursor %q (wide char on row 2, col 3)", e.Echo(), want)
	}
}

// TestOriginWrapUsesFirstLineCapacity pins the origin-relative row math: the first row holds width-originX columns, later rows the full width.
func TestOriginWrapUsesFirstLineCapacity(t *testing.T) {
	e := vtedit.NewAt(2, 0, 6)
	p := vtparse.New()
	for _, ev := range p.Feed([]byte("abcdefgh")) {
		e.Apply(ev)
	}
	if want := []byte("\x1b[2;5H"); !bytes.HasSuffix(e.Echo(), want) {
		t.Fatalf("echo tail=%q want cursor %q", e.Echo(), want)
	}
}

func TestEventsAfterFinishIgnored(t *testing.T) {
	e, line, _, _ := feed("ab\r") // Done
	// Subsequent keystrokes must NOT mutate.
	_ = drainEcho(vtparse.New(), e, "xyz")
	if string(line) != "ab" || !e.Done() {
		t.Fatalf("post-Done events leaked into state: line=%q", line)
	}
}

// TestEchoEndsWithFinalRedraw verifies the last redraw reflects the final state (line + cursor) at the editor's origin.
func TestEchoEndsWithFinalRedraw(t *testing.T) {
	_, _, got, _ := feed("ab")
	want := expectRedrawEcho("ab", 2, false)
	if !bytes.HasSuffix(got, want) {
		t.Fatalf("echo tail = %q want suffix %q", got, want)
	}
}

// expectRedrawEcho is the redraw shape for an origin-(0,0) editor.
func expectRedrawEcho(line string, cur int, erase bool) []byte {
	s := "\x1b[1;1H" + line
	if erase {
		s += "\x1b[K"
	}
	s += "\x1b[1;" + strconv.Itoa(cur+1) + "H"
	return []byte(s)
}

func TestBackspaceRedraw(t *testing.T) {
	// "abc" then \b: line="ab", cur=2; the longer previous rendering is erased.
	defer func() {}()
	p := vtparse.New()
	e := vtedit.New()
	var echoToCheck []byte
	for _, ev := range p.Feed([]byte("abc\b")) {
		e.Apply(ev)
		echoToCheck = e.Echo()
	}
	if want := expectRedrawEcho("ab", 2, true); !bytes.HasSuffix(echoToCheck, want) {
		t.Fatalf("BS redraw echo tail = %q want suffix %q", echoToCheck, want)
	}
}

// TestPromptOriginNotSwallowed pins the cooked echo at the read's origin cell: redrawing from column 0 would erase the prompt cmd printed before ReadConsole.
func TestPromptOriginNotSwallowed(t *testing.T) {
	e := vtedit.NewAt(19, 2, 80)
	p := vtparse.New()
	var echo []byte
	for _, ev := range p.Feed([]byte("dir")) {
		e.Apply(ev)
		echo = append(echo, e.Echo()...)
	}
	if bytes.Contains(echo, []byte{'\r'}) {
		t.Fatalf("echo contains CR (returns to column 0 and wipes the prompt): %q", echo)
	}
	if want := []byte("\x1b[3;20H"); !bytes.Contains(echo, want) {
		t.Fatalf("echo = %q, want a CUP to the origin cell %q", echo, want)
	}
	if want := []byte("\x1b[3;23H"); !bytes.HasSuffix(echo, want) {
		t.Fatalf("echo tail = %q, want cursor CUP %q", echo, want)
	}
}

// TestWrapAwareCursorAndErase pins row math across a wrap boundary and the row-by-row erase of a previously longer rendering.
func TestWrapAwareCursorAndErase(t *testing.T) {
	e := vtedit.NewAt(0, 0, 4)
	p := vtparse.New()
	var echo []byte
	for _, ev := range p.Feed([]byte("abcdefgh\x7f")) { // 8 cols = 2 full rows, then backspace
		e.Apply(ev)
		echo = append(echo, e.Echo()...)
	}
	if want := []byte("\x1b[2;4H\x1b[K\x1b[2;4H"); !bytes.HasSuffix(echo, want) {
		t.Fatalf("erase tail = %q want %q", echo, want)
	}
}

// TestWrapCursorOnBoundary pins the cursor cell when the line ends exactly on a row boundary (absolute CUP avoids the deferred-wrap cell).
func TestWrapCursorOnBoundary(t *testing.T) {
	e := vtedit.NewAt(0, 0, 4)
	p := vtparse.New()
	var echo []byte
	for _, ev := range p.Feed([]byte("abcdefgh")) {
		e.Apply(ev)
		echo = append(echo, e.Echo()...)
	}
	if want := []byte("\x1b[3;1H"); !bytes.HasSuffix(echo, want) {
		t.Fatalf("echo tail = %q want %q", echo, want)
	}
}

// Cross-feed invariant: the same keystrokes fed whole or split must end with the same line, cursor, and finished state.
func TestCrossFeedEndState(t *testing.T) {
	const stream = "hello world\x1b[D\x1b[D\x1b[D\x1b[3~\r" // type hello world, 3-left, Delete, Enter
	want := endState(stream)
	for _, chunk := range []int{1, 2, 3, 7} {
		got := endStateChunked(stream, chunk)
		if got != want {
			t.Fatalf("chunk=%d diverged: got %+v want %+v", chunk, got, want)
		}
	}
}

func endState(stream string) state {
	e := vtedit.New()
	p := vtparse.New()
	drainEcho(p, e, stream)
	return snap(e)
}

func endStateChunked(stream string, chunk int) state {
	e := vtedit.New()
	p := vtparse.New()
	for i := 0; i < len(stream); i += chunk {
		end := min(i+chunk, len(stream))
		for _, ev := range p.Feed([]byte(stream[i:end])) {
			e.Apply(ev)
			e.Echo()
		}
	}
	return snap(e)
}

type state struct {
	line       string
	cur        int
	done, intr bool
}

func snap(e *vtedit.Editor) state {
	return state{string(e.Line()), e.Cursor(), e.Done(), e.Interrupted()}
}

// TestBackspaceRemovesMultiByteRune checks that backspace deletes a whole grapheme, not one UTF-8 byte.
func TestBackspaceRemovesMultiByteRune(t *testing.T) {
	e, line, echo, _ := feed("你\b")
	if len(line) != 0 {
		t.Fatalf("line=%q want empty after backspace over 你", line)
	}
	if c := e.Cursor(); c != 0 {
		t.Fatalf("cursor=%d want 0", c)
	}
	if !utf8.Valid(echo) {
		t.Fatalf("echo carries invalid UTF-8: %q", echo)
	}
}

func TestBackspaceKeepsEarlierCJK(t *testing.T) {
	_, line, _, _ := feed("a你b\b")
	if string(line) != "a你" {
		t.Fatalf("line=%q want a你", line)
	}
}

func TestDeleteRemovesMultiByteRune(t *testing.T) {
	// "你x" → Left (before x) → Left (before 你) → Delete removes 你.
	_, line, _, _ := feed("你x\x1b[D\x1b[D\x1b[3~")
	if string(line) != "x" {
		t.Fatalf("line=%q want x", line)
	}
}

func TestCursorMovesByGrapheme(t *testing.T) {
	e, _, _, _ := feed("你a\x1b[D")
	if c := e.Cursor(); c != 3 {
		t.Fatalf("cursor=%d want 3 (before a, after 你)", c)
	}
	e = drainLeft(e)
	if c := e.Cursor(); c != 0 {
		t.Fatalf("cursor=%d want 0 (before 你)", c)
	}
}

func drainLeft(e *vtedit.Editor) *vtedit.Editor {
	p := vtparse.New()
	for _, ev := range p.Feed([]byte("\x1b[D")) {
		e.Apply(ev)
	}
	return e
}

// TestWideRuneRedrawColumn pins the caret column to display width: 你 is two cells, so the cursor parks at 1-based column 3.
func TestWideRuneRedrawColumn(t *testing.T) {
	e := vtedit.NewAt(0, 0, 80)
	p := vtparse.New()
	for _, ev := range p.Feed([]byte("你")) {
		e.Apply(ev)
	}
	echo := string(e.Echo())
	if !strings.Contains(echo, "\x1b[1;3H") {
		t.Fatalf("echo=%q want caret at column 3", echo)
	}
}
