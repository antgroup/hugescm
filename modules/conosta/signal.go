//go:build windows

package conosta

import "github.com/antgroup/hugescm/modules/vt/console"

// handleSignal applies one PTY signal on the io-loop; show/hide and reparent are protocol-only because basco owns no console window.
func (d *pipelessDriver) handleSignal(ev signalEvent) {
	switch ev.kind {
	case signalResize:
		d.host.stashSize(ev.cols, ev.rows)
		sz := COORD{X: int16(ev.cols), Y: int16(ev.rows)}
		if d.state != nil {
			d.state.screenBufferSize = sz
			d.state.windowSize = sz
			d.state.maxWindowSize = sz
		}
		if d.controller != nil {
			d.controller.SetBufferSize(console.PageMain, int(sz.X), int(sz.Y))
		}
		d.applyResize(&sz)
		if d.state != nil && d.state.inputMode&enableWindowInput != 0 {
			// Wake a parked ReadConsoleInput (ENABLE_WINDOW_INPUT) like conhost.
			d.input.pushWindowSize(sz)
		}
	case signalClear:
		// CLEAR_WINDOW: wipe scrollback + visible buffer, cursor to (keep ? x : 0, 0).
		d.applyClear(&clearRequest{keepCursor: ev.keepCursor})
	case signalShowHide, signalReparent:
	}
}
