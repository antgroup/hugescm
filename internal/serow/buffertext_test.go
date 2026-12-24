package serow

// buffertext_test.go pins the editor buffer's byte-for-byte save text.

import (
	"testing"

	"github.com/egoist/mygo/ui/editor"
)

func TestBufferWriteToKeepsLineEndings(t *testing.T) {
	for _, in := range []string{
		"one\r\ntwo\r\n",
		"one\ntwo",
		"a\r\nb\nc\r",
		"\n",
		"one\r\ntwo\nthree\r\n",
		"",
	} {
		buf := editor.NewBuffer(in)
		if got := string(bufferBytes(buf.Snapshot())); got != in {
			t.Errorf("bufferBytes = %q, want %q", got, in)
		}
		if got := bufferString(buf); got != in {
			t.Errorf("bufferString = %q, want %q", got, in)
		}
	}
}

func TestFormatReplaceKeepsLineEndings(t *testing.T) {
	in := "package a\r\n\r\nfunc f() {\r\n\r\n}\r\n"
	formatted := "package a\n\nfunc f() {\n\n}\n"
	buf := editor.NewBuffer(in)
	st := &editor.State{Buffer: buf}
	st.Select(0, buf.Len())
	st.Insert(formatted)
	snap := buf.Snapshot()
	if got := string(bufferBytes(snap)); got != in {
		t.Errorf("after format-style replace = %q, want %q", got, in)
	}
	for i := range 5 {
		if got := snap.LineEndingAt(i); got != "\r\n" {
			t.Errorf("line %d ending = %q, want CRLF", i, got)
		}
	}
}
