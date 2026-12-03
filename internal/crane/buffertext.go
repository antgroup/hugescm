package crane

// buffertext.go renders editor buffers as the bytes a file keeps. The
// editor stores each line's ending apart from the text (Buffer.String
// is the \n-only form it edits), so anything that writes to disk must
// go through WriteTo instead.

import (
	"bytes"
	"strings"

	"github.com/egoist/mygo/ui/editor"
)

// bufferBytes renders a snapshot as the file's bytes, each line with
// its own line ending.
func bufferBytes(snap editor.Snapshot) []byte {
	var b bytes.Buffer
	_, _ = snap.WriteTo(&b)
	return b.Bytes()
}

// bufferString renders a buffer as the file's text, each line with its
// own line ending.
func bufferString(buf *editor.Buffer) string {
	var b strings.Builder
	_, _ = buf.WriteTo(&b)
	return b.String()
}
