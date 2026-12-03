// surface_dnd.go — the host drop-surface arms for the kitty OSC 72 machine: each arm runs under the lock and replays its reply bytes via [Surface.ptyReplyLocked].
package vt

import "github.com/antgroup/hugescm/modules/vt/crosswords"

// DragMove reports a native drag moving over the terminal (OSC 72 t=m).
func (s *Surface) DragMove(ev crosswords.DND72MoveEvent, mimes []string) {
	s.ptyReplyLocked(func() { s.term.DragMove(ev, mimes) })
}

// DragDrop reports a native drop: the items are held for the client's `t=r` reads.
func (s *Surface) DragDrop(ev crosswords.DND72MoveEvent, items []crosswords.DND72Item) {
	s.ptyReplyLocked(func() { s.term.DragDrop(ev, items) })
}

// DragLeave reports the drag leaving; ignored after a drop (held data survives until conclude).
func (s *Surface) DragLeave() {
	s.ptyReplyLocked(func() { s.term.DragLeave() })
}
