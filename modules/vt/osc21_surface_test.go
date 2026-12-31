package vt

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords"
)

func TestOSC21SurfaceSeam(t *testing.T) {
	d := &colorReadbackDelegate{theme: map[crosswords.SpecialColor]ColorRGB{
		crosswords.SpecialHighlightBackground: {R: 0x33, G: 0x33, B: 0x44},
		crosswords.SpecialCursorText:          {R: 0xaa, G: 0xbb, B: 0xcc},
	}}
	s := newColorSurface(t, d)
	s.Inject([]byte("\x1b]21;selection_background=?;cursor_text=?;5=#010203;5=?\x07"))
	want := "\x1b]21;selection_background=rgb:33/33/44;cursor_text=rgb:aa/bb/cc;5=rgb:01/02/03\x07"
	if got := d.output(); got != want {
		t.Fatalf("OSC 21 resolver reply=%q want %q", got, want)
	}
	s.Inject([]byte("\x1b]21;selection_foreground=#112233\x07"))
	actions := d.fanouts()
	if len(actions) != 1 || actions[0].Kind != crosswords.SpecialHighlightForeground || !actions[0].Set || actions[0].Color != (ColorRGB{R: 0x11, G: 0x22, B: 0x33}) {
		t.Fatalf("selection_foreground fan-out=%+v", actions)
	}
}
