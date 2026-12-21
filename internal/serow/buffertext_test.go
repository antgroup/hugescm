package serow

// buffertext_test.go pins the save text's round trip: what the editor
// holds comes back out byte for byte, line endings and final newline
// included.

import (
	"testing"

	"github.com/egoist/mygo/ui/editor"
)

// TestBufferWriteToKeepsLineEndings once through NewBuffer's parse and
// WriteTo's render restores every shape of line ending.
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
			t.Errorf("snapshot bytes = %q, want %q", got, in)
		}
		if got := bufferString(buf); got != in {
			t.Errorf("buffer string = %q, want %q", got, in)
		}
	}
}

// TestFormatReplaceKeepsLineEndings pins the formatter's whole-text
// replace (editorformat.go's Select + Insert of gofmt's LF text): each
// new break takes the ending of the break it replaces, so a CRLF file
// stays CRLF rather than saving as LF. Snapshot.LineEndingAt is the
// editor's own witness of the endings.
func TestFormatReplaceKeepsLineEndings(t *testing.T) {
	in := "package a\r\n\r\nfunc f() {\r\n\r\n}\r\n"
	formatted := "package a\n\nfunc f() {\n\n}\n"
	buf := editor.NewBuffer(in)
	st := &editor.State{Buffer: buf}
	st.Select(0, buf.Len())
	st.Insert(formatted)
	snap := buf.Snapshot()
	if got := string(bufferBytes(snap)); got != in {
		t.Errorf("after a format-style replace = %q, want %q", got, in)
	}
	for i, want := range []string{"\r\n", "\r\n", "\r\n", "\r\n", "\r\n"} {
		if got := snap.LineEndingAt(i); got != want {
			t.Errorf("line %d ending = %q, want %q", i, got, want)
		}
	}
}
