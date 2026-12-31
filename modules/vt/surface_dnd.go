// surface_dnd.go — the host drop-surface arms for the kitty OSC 72 machine: each arm runs under the lock and replays its reply bytes via [Surface.ptyReplyLocked].

package vt

import "github.com/antgroup/hugescm/modules/vt/crosswords"

// DragMove reports a native drag moving over the terminal (OSC 72 t=m).
func (s *Surface) DragMove(ev crosswords.DND72MoveEvent, mimes []string) {
	if s.reent.detect("DragMove") {
		return
	}
	s.ptyReplyLocked(func() { s.term.DragMove(ev, mimes) })
}

// DragDrop reports a native drop: the items are held for the client's `t=r` reads.
func (s *Surface) DragDrop(ev crosswords.DND72MoveEvent, items []crosswords.DND72Item) {
	if s.reent.detect("DragDrop") {
		return
	}
	s.ptyReplyLocked(func() { s.term.DragDrop(ev, items) })
}

// DragLeave reports the drag leaving; ignored after a drop (held data survives until conclude).
func (s *Surface) DragLeave() {
	if s.reent.detect("DragLeave") {
		return
	}
	s.ptyReplyLocked(func() { s.term.DragLeave() })
}

// ---- kitty OSC 72 drag & drop: the host arm (native drag -> machine).
// Local additions, the protocol's own reporting contract (ghostty's
// dnd_drop.zig embedder calls): the machine writes its t=r/t=A replies
// through the reply seam, so every arm runs under ptyReplyLocked.

// DndDragMove reports a native drag moving over the terminal; mimes are
// the native offer's own formats.
func (s *Surface) DndDragMove(pixX, pixY int32, ops uint32, mimes []string) {
	if s.reent.detect("DndDragMove") {
		return
	}
	s.ptyReplyLocked(func() {
		s.term.DragMove(crosswords.DND72MoveEvent{PixelX: pixX, PixelY: pixY, Operations: ops}, mimes)
	})
}

// DndDrop reports a native drop; the items are held and served to the
// client's t=r reads.
func (s *Surface) DndDrop(pixX, pixY int32, ops uint32, items []crosswords.DND72Item) {
	if s.reent.detect("DndDrop") {
		return
	}
	s.ptyReplyLocked(func() {
		s.term.DragDrop(crosswords.DND72MoveEvent{PixelX: pixX, PixelY: pixY, Operations: ops}, items)
	})
}

// DndLeave reports the drag leaving.
func (s *Surface) DndLeave() {
	if s.reent.detect("DndLeave") {
		return
	}
	s.ptyReplyLocked(s.term.DragLeave)
}
