package crosswords

import (
	"bytes"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

func pointerQuery(t *testing.T, term *Crosswords, pty *bytes.Buffer, payload string) string {
	t.Helper()
	pty.Reset()
	term.OscDispatch([][]byte{[]byte("22"), []byte(payload)}, false)
	return pty.String()
}

func TestPointerShapeSetPushPop(t *testing.T) {
	term, spy, pty := new5522Term(t)
	feed(term, "\x1b]22;pointer\x1b\\")
	if got := term.PointerShape(); got != PointerShapePointer {
		t.Fatalf("shape = %v, want pointer", got)
	}
	if !spy.pointerSet || spy.pointer != PointerShapePointer {
		t.Fatalf("delegate got %v/%v", spy.pointer, spy.pointerSet)
	}
	feed(term, "\x1b]22;=wait\x1b\\")
	if got := term.PointerShape(); got != PointerShapeWait {
		t.Fatalf("set shape = %v, want wait", got)
	}
	feed(term, "\x1b]22;>wait,crosshair\x1b\\")
	if got := term.PointerShape(); got != PointerShapeCrosshair {
		t.Fatalf("push shape = %v, want crosshair", got)
	}
	feed(term, "\x1b]22;<\x1b\\")
	if got := term.PointerShape(); got != PointerShapeWait {
		t.Fatalf("pop shape = %v, want wait", got)
	}
	feed(term, "\x1b]22;<\x1b\\")
	if got := term.PointerShape(); got != PointerShapeWait {
		t.Fatalf("second pop shape = %v, want wait", got)
	}
	feed(term, "\x1b]22;<\x1b\\")
	if got := term.PointerShape(); got != PointerShapeText {
		t.Fatalf("emptied stack shape = %v, want default text", got)
	}
	// Empty name clears the shape.
	feed(term, "\x1b]22;=wait\x1b\\\x1b]22;\x1b\\")
	if got := term.PointerShape(); got != PointerShapeText {
		t.Fatalf("cleared shape = %v, want default text", got)
	}
	pty.Reset()
	feed(term, "\x1b]22;no-such-name\x1b\\")
	if got := term.PointerShape(); got != PointerShapeText {
		t.Fatalf("unknown name changed shape to %v", got)
	}
}

func TestPointerShapeStackDepthAndAltScreen(t *testing.T) {
	term := newTerm(4, 4, 0)
	for i := range 20 {
		name := pointerShapeTable[i%len(pointerShapeTable)].name
		feed(term, "\x1b]22;>"+name+"\x1b\\")
	}
	if len(term.pointers[grid.PageMain].stack) != pointerStackMaxDepth {
		t.Fatalf("stack depth = %d, want %d", len(term.pointers[grid.PageMain].stack), pointerStackMaxDepth)
	}
	feed(term, "\x1b]22;>grab\x1b\\")
	if got := term.PointerShape(); got != PointerShapeGrab {
		t.Fatalf("pushed shape = %v", got)
	}
	feed(term, "\x1b[?1049h")
	if got := term.PointerShape(); got != PointerShapeText {
		t.Fatalf("alt screen inherited shape %v", got)
	}
	feed(term, "\x1b]22;pointer\x1b\\\x1b[?1049l")
	if got := term.PointerShape(); got != PointerShapeGrab {
		t.Fatalf("main screen lost shape: %v", got)
	}
	feed(term, "\x1bc")
	if got := term.PointerShape(); got != PointerShapeText {
		t.Fatalf("RIS kept shape: %v", got)
	}
}

func TestPointerShapeQueryAndDefaults(t *testing.T) {
	term, _, pty := new5522Term(t)
	if got := pointerQuery(t, term, pty, "?"); got != "\x1b]22;0\x1b\\" {
		t.Fatalf("empty query = %q", got)
	}
	got := pointerQuery(t, term, pty, "?pointer,crosshair,no-such-name,wait")
	if got != "\x1b]22;1,1,0,1\x1b\\" {
		t.Fatalf("query = %q", got)
	}
	if got := pointerQuery(t, term, pty, "?__current__"); got != "\x1b]22;0\x1b\\" {
		t.Fatalf("current = %q", got)
	}
	got = pointerQuery(t, term, pty, "?__current__,__default__,__grabbed__")
	if got != "\x1b]22;0,text,default\x1b\\" {
		t.Fatalf("pseudo = %q", got)
	}
	feed(term, "\x1b]22;>grab\x1b\\")
	got = pointerQuery(t, term, pty, "?__current__,__default__,__grabbed__")
	if got != "\x1b]22;grab,text,default\x1b\\" {
		t.Fatalf("pseudo after set = %q", got)
	}
	// X11 aliases are accepted when set but reported unsupported.
	if got := pointerQuery(t, term, pty, "?left_ptr,xterm,hand2,arrow,beam,hand"); got != "\x1b]22;0,0,0,1,1,1\x1b\\" {
		t.Fatalf("alias query = %q", got)
	}
	feed(term, "\x1b]22;>hand2\x1b\\")
	if term.PointerShape() != PointerShapePointer {
		t.Fatalf("alias set = %v", term.PointerShape())
	}
}

func TestPointerShapeNamesRoundTrip(t *testing.T) {
	for _, info := range pointerShapeTable {
		if got, ok := PointerShapeFromName(info.name); !ok || got != info.shape {
			t.Errorf("from_name(%q) = %v/%v", info.name, got, ok)
		}
		if got := info.shape.CSSName(); got != info.name {
			t.Errorf("css name %v = %q, want %q", info.shape, got, info.name)
		}
		if !pointerQuerySupported[info.name] {
			t.Errorf("query_supported(%q) false", info.name)
		}
	}
	if _, ok := PointerShapeFromName("Pointer"); ok {
		t.Error("names must be case sensitive")
	}
	term, spy, _ := new5522Term(t)
	feed(term, "\x1b]22;\xff\xfepointer\x07")
	if !spy.pointerSet || spy.pointer != PointerShapeText {
		t.Fatalf("invalid utf8 shape = %v/%v", spy.pointer, spy.pointerSet)
	}
}
