package vt

import (
	"testing"
	"time"

	_ "github.com/antgroup/hugescm/modules/vt/codec/flate"
)

func TestSurfaceCompressScrollbackIfIdle(t *testing.T) {
	e := NewEngine(nil)
	s, err := e.CreateSurface(&SurfaceDesc{Cols: 24, Rows: 4, Scrollback: 500})
	if err != nil {
		t.Fatal(err)
	}
	// Scroll a few hundred numbered rows into history.
	line := []byte("0123456789abcdefghijklm\n")
	for range 300 {
		s.Inject(line)
	}
	if p, _, _ := s.CompressScrollbackIfIdle(time.Hour); p != 0 {
		t.Fatalf("just-injected surface compressed %d pages", p)
	}
	packed, raw, stored := s.CompressScrollbackIfIdle(0)
	if packed == 0 || stored >= raw {
		t.Fatalf("compress packed=%d raw=%d stored=%d", packed, raw, stored)
	}
	if p, _, _ := s.CompressScrollbackIfIdle(time.Hour); p != 0 {
		t.Fatalf("idle-gated compress packed %d pages", p)
	}
	blob := s.StateSnapshot()
	if len(blob) == 0 {
		t.Fatal("state snapshot empty after compression")
	}
}
