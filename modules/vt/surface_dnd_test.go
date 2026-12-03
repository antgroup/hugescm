// surface_dnd_test.go — the Surface drop-surface arms: locked, reply bytes replay through delegate.Output after unlock (the no-pty-write-inside-mu invariant).
package vt

import (
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords"
)

func TestSurfaceDragArmsReplayReplies(t *testing.T) {
	d := &captureDelegate{}
	s := newTestSurfaceWith(t, d, 40, 5, 1000)
	s.Inject([]byte("\x1b]72;t=a\x1b\\")) // drop target registered

	s.DragMove(crosswords.DND72MoveEvent{CellX: 3, CellY: 2, PixelX: 320, PixelY: 200, Operations: 3}, []string{"text/uri-list"})
	if got := d.out.String(); got != "\x1b]72;t=m:x=3:y=2:X=320:Y=200:o=3:m=0;text/uri-list \x1b\\" {
		t.Fatalf("move reply %q", got)
	}
	d.out.Reset()
	s.DragDrop(crosswords.DND72MoveEvent{CellX: 3, CellY: 2, PixelX: 320, PixelY: 200, Operations: 3}, []crosswords.DND72Item{{Mime: "text/uri-list", Data: "file:///tmp"}})
	if got := d.out.String(); !strings.Contains(got, "t=M:x=3:y=2") {
		t.Fatalf("drop reply %q", got)
	}
	d.out.Reset()
	s.DragLeave() // after a drop: held data survives, no wire
	if d.out.Len() != 0 {
		t.Fatalf("leave after drop leaked %q", d.out.String())
	}
	// a later move re-arms a fresh drag.
	s.DragMove(crosswords.DND72MoveEvent{CellX: 5, CellY: 4, Operations: 1}, []string{"text/plain"})
	if got := d.out.String(); !strings.Contains(got, "t=m:x=5:y=4") {
		t.Fatalf("re-armed move reply %q", got)
	}
}

func TestSurfaceDragArmsInertUnregistered(t *testing.T) {
	d := &captureDelegate{}
	s := newTestSurfaceWith(t, d, 40, 5, 1000)
	s.DragMove(crosswords.DND72MoveEvent{Operations: 3}, []string{"text/plain"})
	s.DragDrop(crosswords.DND72MoveEvent{}, nil)
	s.DragLeave()
	if d.out.Len() != 0 {
		t.Fatalf("unregistered drag arms leaked %q", d.out.String())
	}
}
