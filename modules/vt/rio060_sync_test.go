package vt

import (
	"bytes"
	"testing"
)

// rio060_sync_test.go — behaviors brought in by rio 0.6.0: LNM CR expansion,
// paste encoding, unclaimed APC hook.

type lnmDelegate struct {
	DefaultSurfaceDelegate
	buf bytes.Buffer
}

func (d *lnmDelegate) Output(_ SurfaceID, b []byte) { d.buf.Write(b) }

func TestWriteExpandsLoneCRInLNM(t *testing.T) {
	d := &lnmDelegate{}
	s := newTestSurfaceWith(t, d, 20, 4, 10)
	s.Write([]byte("a\rb"))
	if got := d.buf.String(); got != "a\rb" {
		t.Fatalf("LNM off: %q", got)
	}
	d.buf.Reset()
	s.Inject([]byte("\x1b[20h"))
	s.Write([]byte("a\rb\r\nc\r"))
	if got := d.buf.String(); got != "a\r\nb\r\nc\r\n" {
		t.Fatalf("LNM on: %q want CRLF expansion without doubling CRLF", got)
	}
}
