//go:build windows

package conosta

import "github.com/antgroup/hugescm/modules/conosta/vtinput"

// altScreenActive reports whether either the console API or the app's own ?1049 output owns the alternate screen.
func (d *pipelessDriver) altScreenActive() bool {
	if d.state != nil && d.state.altBufferActive {
		return true
	}
	return d.reader != nil && d.reader.AltActive()
}

// pushInputEvents forwards parsed events to the queue; an alt-screen mouse report becomes its original text so VT apps keep it.
func (d *pipelessDriver) pushInputEvents(events []vtinput.Event) {
	processed := d.state != nil && d.state.inputMode&enableProcessedInput != 0
	events, raised := filterCtrlEvents(events, processed)
	if raised != ctrlNone {
		d.raiseInputCtrl(raised)
	}
	if len(events) == 0 {
		return
	}
	if d.state == nil || !d.altScreenActive() {
		d.input.push(events)
		return
	}
	out := make([]vtinput.Event, 0, len(events))
	for _, ev := range events {
		if ev.Kind != vtinput.EventMouse || ev.Mouse.Raw == "" {
			out = append(out, ev)
			continue
		}
		for i := 0; i < len(ev.Mouse.Raw); i++ {
			ch := uint16(ev.Mouse.Raw[i])
			out = append(out,
				vtinput.Event{Kind: vtinput.EventKey, KeyEvent: vtinput.KeyEvent{Down: true, Char: ch}},
				vtinput.Event{Kind: vtinput.EventKey, KeyEvent: vtinput.KeyEvent{Down: false, Char: ch}})
		}
	}
	d.input.push(out)
}

// raiseInputCtrl delivers a console control event to every attached client; delivery is async.
func (d *pipelessDriver) raiseInputCtrl(event uint32) {
	if d.ctrl != nil {
		d.ctrl.deliverAll(d.state.pidList(), event)
	}
	if event == ctrlCEvent {
		d.ctrlCAlert.Store(true)
	}
}
