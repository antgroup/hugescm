package cookevent_test

import (
	"bytes"
	"testing"

	"github.com/antgroup/hugescm/modules/conosta/cookevent"
	"github.com/antgroup/hugescm/modules/conosta/vtedit"
	"github.com/antgroup/hugescm/modules/conosta/vtinput"
	"github.com/antgroup/hugescm/modules/vt/console/vtparse"
)

// key holds a down KeyEvent with the fields cookevent reads.
func key(down bool, vkey uint16, ch uint16, mods uint32) vtinput.KeyEvent {
	return vtinput.KeyEvent{Down: down, VKey: vkey, Char: ch, Mods: mods, Scan: 0}
}

// eventsEq reports whether two vtparse.Event slices match by the fields the cooked editor observes (Kind, Final, Params, Text). Inter/Private/Payload aren't produced by cookevent.
func eventsEq(a, b []vtparse.Event) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if x.Kind != y.Kind || x.Final != y.Final || !bytes.Equal(x.Text, y.Text) {
			return false
		}
		if len(x.Params) != len(y.Params) {
			return false
		}
		for j := range x.Params {
			if x.Params[j] != y.Params[j] {
				return false
			}
		}
	}
	return true
}

// TestMap covers the direct KeyEvent→Event reverse of vtinput's decode tables, on the down half only (up yields none).
func TestMap(t *testing.T) {
	cases := []struct {
		name string
		ke   vtinput.KeyEvent
		want []vtparse.Event
	}{
		{"up yields none", key(false, vtinput.VKReturn, 0x0d, 0), nil},
		{"Enter", key(true, vtinput.VKReturn, 0x0d, 0),
			[]vtparse.Event{{Kind: vtparse.KindControl, Final: '\r'}}},
		{"Backspace", key(true, vtinput.VKBack, 0x08, 0),
			[]vtparse.Event{{Kind: vtparse.KindControl, Final: 0x08}}},
		{"Tab", key(true, vtinput.VKTab, 0x09, 0),
			[]vtparse.Event{{Kind: vtparse.KindControl, Final: '\t'}}},
		{"Left", key(true, vtinput.VKLeft, 0, 0),
			[]vtparse.Event{{Kind: vtparse.KindCSI, Final: 'D', Params: []int{1}}}},
		{"Right", key(true, vtinput.VKRight, 0, 0),
			[]vtparse.Event{{Kind: vtparse.KindCSI, Final: 'C', Params: []int{1}}}},
		{"Up", key(true, vtinput.VKUp, 0, 0),
			[]vtparse.Event{{Kind: vtparse.KindCSI, Final: 'A', Params: []int{1}}}},
		{"Down", key(true, vtinput.VKDown, 0, 0),
			[]vtparse.Event{{Kind: vtparse.KindCSI, Final: 'B', Params: []int{1}}}},
		{"Home", key(true, vtinput.VKHome, 0, 0),
			[]vtparse.Event{{Kind: vtparse.KindCSI, Final: 'H'}}},
		{"End", key(true, vtinput.VKEnd, 0, 0),
			[]vtparse.Event{{Kind: vtparse.KindCSI, Final: 'F'}}},
		{"Delete", key(true, vtinput.VKDelete, 0, 0),
			[]vtparse.Event{{Kind: vtparse.KindCSI, Final: '~', Params: []int{3}}}},
		{"Insert", key(true, vtinput.VKInsert, 0, 0),
			[]vtparse.Event{{Kind: vtparse.KindCSI, Final: '~', Params: []int{2}}}},
		{"Ctrl-C map", key(true, 0x43, 0x03, vtinput.LeftCtrlPressed),
			[]vtparse.Event{{Kind: vtparse.KindControl, Final: 0x03}}},
		{"Ctrl-D map", key(true, 0x44, 0x04, vtinput.LeftCtrlPressed),
			[]vtparse.Event{{Kind: vtparse.KindControl, Final: 0x04}}},
		{"Ctrl-M == CR", key(true, 0x4D, 0x0d, vtinput.LeftCtrlPressed),
			[]vtparse.Event{{Kind: vtparse.KindControl, Final: '\r'}}},
		{"ESC ignored", key(true, vtinput.VKEscape, 0x1b, 0), nil},
		{"letter a", key(true, 0x41, 0x61, 0),
			[]vtparse.Event{{Kind: vtparse.KindText, Text: []byte("a")}}},
		{"digit 1", key(true, 0x31, 0x31, 0),
			[]vtparse.Event{{Kind: vtparse.KindText, Text: []byte("1")}}},
		{"CJK 世", key(true, 0, 0x4E16, 0),
			[]vtparse.Event{{Kind: vtparse.KindText, Text: []byte{0xE4, 0xB8, 0x96}}}},
		{"F-key ignored (no char)", key(true, vtinput.VKF1, 0, 0), nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := cookevent.Events(c.ke)
			if !eventsEq(got, c.want) {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

// apply decodes a keystroke byte stream through vtinput and cookevent into the cooked editor, returning its echo.
func apply(stream string) (*vtedit.Editor, []byte) {
	ed := vtedit.New()
	p := vtinput.New()
	var echo bytes.Buffer
	for _, ke := range p.Feed([]byte(stream)) {
		for _, ev := range cookevent.Events(ke) {
			ed.Apply(ev)
			echo.Write(ed.Echo())
		}
	}
	// Close any pending ESC parked by vtinput at the end of the batch.
	for _, ke := range p.Flush() {
		for _, ev := range cookevent.Events(ke) {
			ed.Apply(ev)
			echo.Write(ed.Echo())
		}
	}
	return ed, echo.Bytes()
}

// applyStrokes feeds one keystroke per Feed, matching how a terminal writes keys.
func applyStrokes(strokes ...string) (*vtedit.Editor, []byte) {
	ed := vtedit.New()
	p := vtinput.New()
	var echo bytes.Buffer
	flush := func() {
		for _, ke := range p.Flush() {
			for _, ev := range cookevent.Events(ke) {
				ed.Apply(ev)
				echo.Write(ed.Echo())
			}
		}
	}
	for _, s := range strokes {
		for _, ke := range p.Feed([]byte(s)) {
			for _, ev := range cookevent.Events(ke) {
				ed.Apply(ev)
				echo.Write(ed.Echo())
			}
		}
	}
	flush()
	return ed, echo.Bytes()
}

func TestCookedInsert(t *testing.T) {
	ed, _ := apply("abc")
	if line := string(ed.Line()); line != "abc" {
		t.Fatalf("line=%q want abc", line)
	}
	if c := ed.Cursor(); c != 3 {
		t.Fatalf("cursor=%d want 3", c)
	}
}

func TestCookedEnterFinalizes(t *testing.T) {
	ed, _ := apply("hi\r")
	if line := string(ed.Line()); line != "hi" {
		t.Fatalf("line=%q want hi", line)
	}
	if !ed.Done() {
		t.Fatal("not Done after CR")
	}
}

func TestCookedBackspace(t *testing.T) {
	ed, _ := apply("abc\b")
	if line := string(ed.Line()); line != "ab" {
		t.Fatalf("line=%q want ab", line)
	}
	if c := ed.Cursor(); c != 2 {
		t.Fatalf("cursor=%d want 2", c)
	}
}

func TestCookedDELasBackspace(t *testing.T) {
	ed, _ := apply("abc\x7f") // tty DEL → backspace
	if line := string(ed.Line()); line != "ab" {
		t.Fatalf("line=%q want ab", line)
	}
}

func TestCookedTab(t *testing.T) {
	ed, _ := apply("a\tb")
	if line := string(ed.Line()); line != "a       b" {
		t.Fatalf("line=%q want %q (HT expands to the next 8-column stop)", line, "a       b")
	}
}

// TestCookedCtrlCNeedsProcessedInput pins the console rule: without ENABLE_PROCESSED_INPUT the control byte is not a line editor action.
func TestCookedCtrlCNeedsProcessedInput(t *testing.T) {
	ed, _ := apply("ab\x03")
	if ed.Interrupted() {
		t.Fatal("Ctrl-C interrupted without processed input")
	}
	if line := string(ed.Line()); line != "ab" {
		t.Fatalf("line=%q want ab", line)
	}
}

func TestCookedCtrlDIsNotEOF(t *testing.T) {
	ed, _ := apply("\x04")
	if ed.Finished() {
		t.Fatal("Ctrl-D must not finish a console cooked read")
	}
	if line := string(ed.Line()); line != "" {
		t.Fatalf("line=%q want empty", line)
	}
}

func TestCookedArrowLeftMovesCursor(t *testing.T) {
	ed, _ := apply("abc\x1b[D") // one left
	if c := ed.Cursor(); c != 2 {
		t.Fatalf("cursor=%d want 2", c)
	}
	if line := string(ed.Line()); line != "abc" {
		t.Fatalf("line=%q want abc", line)
	}
}

func TestCookedHome(t *testing.T) {
	ed, _ := apply("abc\x1b[H")
	if c := ed.Cursor(); c != 0 {
		t.Fatalf("cursor=%d want 0", c)
	}
}

func TestCookedEnd(t *testing.T) {
	ed, _ := apply("abc\x1b[D\x1b[F") // left then End → back to len
	if c := ed.Cursor(); c != 3 {
		t.Fatalf("cursor=%d want 3", c)
	}
}

func TestCookedDeleteAtCursor(t *testing.T) {
	// "abc" → left (cursor 2, on 'c') → Delete removes 'c' → "ab".
	ed, _ := apply("abc\x1b[D\x1b[3~")
	if line := string(ed.Line()); line != "ab" {
		t.Fatalf("line=%q want ab", line)
	}
}

func TestCookedUpDownNoop(t *testing.T) {
	ed, _ := apply("abc\x1b[A\x1b[B")
	if line := string(ed.Line()); line != "abc" {
		t.Fatalf("line=%q want abc", line)
	}
	if c := ed.Cursor(); c != 3 {
		t.Fatalf("cursor=%d want 3 (Up/Down are no-ops in a single-line editor)", c)
	}
}

func TestCookedCJKBMP(t *testing.T) {
	// 世 as one keystroke (a terminal sends a CJK char as a single write).
	ed, _ := apply("世")
	if line := string(ed.Line()); line != "世" {
		t.Fatalf("line=%q want 世", line)
	}
	if ed.Done() {
		t.Fatal("should not be Done (no Enter)")
	}
}

func TestCookedCJKThenEnter(t *testing.T) {
	// 世 then Enter as separate keystrokes (the realistic per-keystroke path).
	ed, _ := applyStrokes("世", "\r")
	if line := string(ed.Line()); line != "世" {
		t.Fatalf("line=%q want 世", line)
	}
	if !ed.Done() {
		t.Fatal("not Done after 世 + Enter")
	}
}
