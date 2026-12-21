package vtparse_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/console/vtparse"
)

// ev renders an Event to a comparable string (slices alias parser buffers, so string-form the fields for stable cross-feed comparison).
func ev(e vtparse.Event) string {
	priv := ""
	if e.Private != 0 {
		priv = string(e.Private)
	}
	switch e.Kind {
	case vtparse.KindText:
		return "Text(" + string(e.Text) + ")"
	case vtparse.KindControl:
		return fmt.Sprintf("Ctrl(%#x)", e.Final)
	case vtparse.KindESC:
		return fmt.Sprintf("ESC(final=%c,inter=%q)", rune(e.Final), e.Inter)
	case vtparse.KindCSI:
		return fmt.Sprintf("CSI(final=%c,params=%v,priv=%q,inter=%q)", rune(e.Final), e.Params, priv, e.Inter)
	case vtparse.KindOSC:
		return fmt.Sprintf("OSC(%q)", e.Payload)
	case vtparse.KindDCS:
		return "DCS"
	}
	return "?"
}

// evs stringifies an event slice (for assertion diffs).
func evs(es []vtparse.Event) string {
	parts := make([]string, 0, len(es))
	for _, e := range es {
		parts = append(parts, ev(e))
	}
	return strings.Join(parts, " | ")
}

func TestPlainText(t *testing.T) {
	got := vtparse.New().Feed([]byte("hello"))
	if len(got) != 1 || got[0].Kind != vtparse.KindText || string(got[0].Text) != "hello" {
		t.Fatalf("got %s want Text(hello)", evs(got))
	}
}

func TestUTF8TextRunKeepsHighBytes(t *testing.T) {
	// "café" + 中(3 bytes) — all flow into one text run; no C0 to split it.
	got := vtparse.New().Feed([]byte("café中"))
	if len(got) != 1 || string(got[0].Text) != "café中" {
		t.Fatalf("got %s want one Text run 'café中'", evs(got))
	}
}

func TestControlsSplitText(t *testing.T) {
	got := vtparse.New().Feed([]byte("ab\rcd"))
	want := "Text(ab) | Ctrl(0xd) | Text(cd)"
	if g := evs(got); g != want {
		t.Fatalf("got %s want %s", g, want)
	}
}

// TestGroundEmitsC0AndDel checks that every C0 control and DEL is dispatched, not dropped.
func TestGroundEmitsC0AndDel(t *testing.T) {
	got := vtparse.New().Feed([]byte{'a', 0x18, 0x1a, 0x7f})
	if g := evs(got); g != "Text(a) | Ctrl(0x18) | Ctrl(0x1a) | Ctrl(0x7f)" {
		t.Fatalf("got %s", g)
	}
}

func TestCSIParams(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"cup", "\x1b[2;5H", "CSI(final=H,params=[2 5],priv=\"\",inter=\"\")"},
		{"cup_defaults", "\x1b[H", "CSI(final=H,params=[],priv=\"\",inter=\"\")"},
		{"ed", "\x1b[2J", "CSI(final=J,params=[2],priv=\"\",inter=\"\")"},
		{"el_default", "\x1b[K", "CSI(final=K,params=[],priv=\"\",inter=\"\")"},
		{"sgr_multi", "\x1b[1;31;42m", "CSI(final=m,params=[1 31 42],priv=\"\",inter=\"\")"},
		{"private_show", "\x1b[?25h", "CSI(final=h,params=[25],priv=\"?\",inter=\"\")"},
		{"omit_param", "\x1b[1;3H", "CSI(final=H,params=[1 3],priv=\"\",inter=\"\")"},
		{"leading_omit", "\x1b[;5H", "CSI(final=H,params=[0 5],priv=\"\",inter=\"\")"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := vtparse.New().Feed([]byte(c.in))
			if g := evs(got); g != c.want {
				t.Fatalf("input %q → %s want %s", c.in, g, c.want)
			}
		})
	}
}

func TestESCFinalAndIntermediates(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"\x1bc", "ESC(final=c,inter=\"\")"},   // RIS reset
		{"\x1bD", "ESC(final=D,inter=\"\")"},   // IND index
		{"\x1bM", "ESC(final=M,inter=\"\")"},   // RI reverse index
		{"\x1b#8", "ESC(final=8,inter=\"#\")"}, // DECALN
	}
	for _, c := range cases {
		got := vtparse.New().Feed([]byte(c.in))
		if g := evs(got); g != c.want {
			t.Fatalf("input %q → %s want %s", c.in, g, c.want)
		}
	}
}

func TestOSCBelTerminated(t *testing.T) {
	got := vtparse.New().Feed([]byte("\x1b]0;hello world\x07"))
	if want := "OSC(\"0;hello world\")"; evs(got) != want {
		t.Fatalf("got %s want %s", evs(got), want)
	}
}

func TestOSCSTTerminated(t *testing.T) {
	// ST = ESC '\'
	got := vtparse.New().Feed([]byte("\x1b]2;title\x1b\\"))
	if want := "OSC(\"2;title\")"; evs(got) != want {
		t.Fatalf("got %s want %s", evs(got), want)
	}
}

func TestDCSSkippedNotEmitted(t *testing.T) {
	// A DCS emits only a marker (never its payload as OSC); the bytes must reach the terminal through the raw path.
	got := vtparse.New().Feed([]byte("\x1bPsome$payload\x1b\\text"))
	if want := "DCS | Text(text)"; evs(got) != want {
		t.Fatalf("DCS marker missing: got %s want %s", evs(got), want)
	}
}

func TestOSCSTSplitAcrossFeed(t *testing.T) {
	// ESC of the ST terminator in one Feed, the '\' in the next: the OSC must still terminate at '\' (the streaming state for expectBS persists).
	p := vtparse.New()
	first := p.Feed([]byte("\x1b]0;title\x1b"))
	if len(first) != 0 {
		t.Fatalf("mid-OSC-ESC should emit nothing yet, got %s", evs(first))
	}
	second := p.Feed([]byte("\\after"))
	want := "OSC(\"0;title\") | Text(after)"
	if g := evs(second); g != want {
		t.Fatalf("got %s want %s", g, want)
	}
}

// Cross-feed streaming invariant: the same stream fed whole or split must produce the same grid.

// mirror is the parser test's tiny screen: just enough cell/erase/cursor behavior to compare feeds.
type mirror struct {
	cols, rows int
	x, y       int
	cells      [][]rune
}

func newMirror(cols, rows int) *mirror {
	m := &mirror{cols: cols, rows: rows, cells: make([][]rune, rows)}
	for i := range m.cells {
		m.cells[i] = make([]rune, cols)
	}
	return m
}

func (m *mirror) put(r rune) {
	if m.x >= m.cols {
		m.x, m.y = 0, m.y+1
	}
	if m.y >= m.rows {
		copy(m.cells, m.cells[1:])
		m.cells[m.rows-1] = make([]rune, m.cols)
		m.y = m.rows - 1
	}
	m.cells[m.y][m.x] = r
	m.x++
}

func (m *mirror) carriageReturn() { m.x = 0 }

func (m *mirror) lineFeed() {
	m.y++
	if m.y >= m.rows {
		copy(m.cells, m.cells[1:])
		m.cells[m.rows-1] = make([]rune, m.cols)
		m.y = m.rows - 1
	}
}

func (m *mirror) backspace() {
	if m.x > 0 {
		m.x--
	}
}

func (m *mirror) tab() { m.x = min((m.x/8+1)*8, m.cols-1) }

func (m *mirror) setCursor(x, y int) {
	m.x = min(max(x, 0), m.cols-1)
	m.y = min(max(y, 0), m.rows-1)
}

func (m *mirror) eraseDisplay(mode int) {
	switch mode {
	case 0:
		for x := m.x; x < m.cols; x++ {
			m.cells[m.y][x] = 0
		}
		for y := m.y + 1; y < m.rows; y++ {
			clear(m.cells[y])
		}
	case 1:
		for y := 0; y < m.y; y++ {
			clear(m.cells[y])
		}
		for x := 0; x <= m.x && x < m.cols; x++ {
			m.cells[m.y][x] = 0
		}
	case 2:
		for y := range m.cells {
			clear(m.cells[y])
		}
	}
}

func (m *mirror) eraseLine(mode int) {
	switch mode {
	case 0:
		for x := m.x; x < m.cols; x++ {
			m.cells[m.y][x] = 0
		}
	case 1:
		for x := 0; x <= m.x && x < m.cols; x++ {
			m.cells[m.y][x] = 0
		}
	case 2:
		clear(m.cells[m.y])
	}
}

func (m *mirror) String() string {
	var b strings.Builder
	for _, row := range m.cells {
		for _, r := range row {
			if r == 0 {
				b.WriteByte('.')
			} else {
				b.WriteRune(r)
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// apply renders an event subset to the mirror: CUP/ED/EL/CR/LF/HT/BS, enough to compare feeds.
func apply(m *mirror, events []vtparse.Event) {
	for _, e := range events {
		switch e.Kind {
		case vtparse.KindText:
			for _, b := range e.Text {
				m.put(rune(b))
			}
		case vtparse.KindControl:
			switch e.Final {
			case '\r':
				m.carriageReturn()
			case '\n', 0x0b, 0x0c:
				m.lineFeed()
			case '\b':
				m.backspace()
			case '\t':
				m.tab()
			}
		case vtparse.KindCSI:
			switch e.Final {
			case 'H':
				m.setCursor(paramOr(e.Params, 0, 1)-1, paramOr(e.Params, 1, 1)-1)
			case 'J':
				m.eraseDisplay(paramOr(e.Params, 0, 0))
			case 'K':
				m.eraseLine(paramOr(e.Params, 0, 0))
			}
		}
	}
}

// paramOr returns the i-th param if present (and nonzero is fine), else dflt.
func paramOr(ps []int, i, dflt int) int {
	if i >= len(ps) {
		return dflt
	}
	return ps[i]
}

func render(stream string) string {
	m := newMirror(10, 3)
	apply(m, vtparse.New().Feed([]byte(stream)))
	return m.String()
}

// feedChunks feeds stream in `chunk`-sized pieces, concatenating events, then renders — exercising every split boundary across the chunk sizes 1,2,3,7.
func renderChunked(stream string, chunk int) string {
	p := vtparse.New()
	var all []vtparse.Event
	for i := 0; i < len(stream); i += chunk {
		end := min(i+chunk, len(stream))
		all = append(all, p.Feed([]byte(stream[i:end]))...)
	}
	m := newMirror(10, 3)
	apply(m, all)
	return m.String()
}

func TestCrossFeedEquivalence(t *testing.T) {
	const stream = "ab\r\ncd\x1b[2;3Hef\x1b[2Jgh\x1b[K"
	want := render(stream)
	for _, chunk := range []int{1, 2, 3, 7} {
		got := renderChunked(stream, chunk)
		if got != want {
			t.Fatalf("chunk=%d diverged:\nwhole:\n%s\nchunked:\n%s", chunk, want, got)
		}
	}
}

// TestUTF8SplitAcrossFeed: a rune cut between Feed calls is held back and emitted whole by the next call (no replacement cell in the mirror).
func TestUTF8SplitAcrossFeed(t *testing.T) {
	zh := []byte("中")
	p := vtparse.New()
	if got := p.Feed(append([]byte("a"), zh[:2]...)); evs(got) != "Text(a)" {
		t.Fatalf("prefix feed = %s, want Text(a)", evs(got))
	}
	if got := p.Feed(zh[2:]); evs(got) != "Text(中)" {
		t.Fatalf("suffix feed = %s, want Text(中)", evs(got))
	}
}

// TestUTF8PartialRuneFlushedAtControl: a control byte proves the pending bytes are not a valid prefix, so they flow out as text before the control (renderer marks them).
func TestUTF8PartialRuneFlushedAtControl(t *testing.T) {
	zh := []byte("中")
	p := vtparse.New()
	if got := p.Feed(zh[:1]); len(got) != 0 {
		t.Fatalf("lone lead byte must not emit yet, got %s", evs(got))
	}
	got := p.Feed([]byte("\r"))
	if evs(got) != "Text(\xe4) | Ctrl(0xd)" {
		t.Fatalf("after control = %s, want pending byte then Ctrl", evs(got))
	}
}

// TestPendingBytes pins the exact carried bytes so a switch can re-emit a prefix the terminal never saw.
func TestPendingBytes(t *testing.T) {
	p := vtparse.New()
	if got := p.PendingBytes(); len(got) != 0 {
		t.Fatalf("fresh parser pending = %q", got)
	}
	p.Feed([]byte("abc\x1b[1;"))
	if got := string(p.PendingBytes()); got != "\x1b[1;" {
		t.Fatalf("split CSI pending = %q", got)
	}
	p.Feed([]byte("5H"))
	if got := p.PendingBytes(); len(got) != 0 {
		t.Fatalf("completed CSI pending = %q", got)
	}
	p.Feed([]byte("\xe4\xb8"))
	if got := string(p.PendingBytes()); got != "\xe4\xb8" {
		t.Fatalf("split rune pending = %q", got)
	}
	p.Feed([]byte("\x96"))
	if got := p.PendingBytes(); len(got) != 0 {
		t.Fatalf("completed rune pending = %q", got)
	}
	p.Feed([]byte("\x1b]0;title"))
	if got := string(p.PendingBytes()); got != "\x1b]0;title" {
		t.Fatalf("unterminated OSC pending = %q", got)
	}
	p.Feed([]byte("\x07"))
	if got := p.PendingBytes(); len(got) != 0 {
		t.Fatalf("terminated OSC pending = %q", got)
	}
}

// TestPending pins the mid-unit signal used by the output serializer: a partial escape/OSC or UTF-8 rune keeps the parser pending across Feed.
func TestPending(t *testing.T) {
	p := vtparse.New()
	p.Feed([]byte("abc"))
	if p.Pending() {
		t.Fatal("ground text reported pending")
	}
	p.Feed([]byte("\x1b[1;"))
	if !p.Pending() {
		t.Fatal("split CSI not pending")
	}
	p.Feed([]byte("5H"))
	if p.Pending() {
		t.Fatal("completed CSI still pending")
	}
	p.Feed([]byte("\xe4\xb8")) // first two bytes of 中
	if !p.Pending() {
		t.Fatal("split UTF-8 rune not pending")
	}
	p.Feed([]byte("\x96"))
	if p.Pending() {
		t.Fatal("completed UTF-8 rune still pending")
	}
	p.Feed([]byte("\x1b]0;title"))
	if !p.Pending() {
		t.Fatal("unterminated OSC not pending")
	}
	p.Feed([]byte("\x07"))
	if p.Pending() {
		t.Fatal("terminated OSC still pending")
	}
}
