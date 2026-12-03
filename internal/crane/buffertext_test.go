package crane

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
