//go:build windows

package conosta

import "github.com/antgroup/hugescm/modules/conosta/vtinput"

// textUnitsEvents expands Unicode code units into down/up key records, preserving stream order.
func textUnitsEvents(units []uint16) []vtinput.Event {
	out := make([]vtinput.Event, 0, 2*len(units))
	for _, ch := range units {
		out = append(out,
			vtinput.Event{Kind: vtinput.EventKey, KeyEvent: vtinput.KeyEvent{Down: true, Char: ch}},
			vtinput.Event{Kind: vtinput.EventKey, KeyEvent: vtinput.KeyEvent{Down: false, Char: ch}})
	}
	return out
}

func asciiUnitEvents(s string) []vtinput.Event {
	units := make([]uint16, len(s))
	for i := 0; i < len(s); i++ {
		units[i] = uint16(s[i])
	}
	return textUnitsEvents(units)
}

// pushInputEvents translates terminal input according to the application's input and private modes.
func (d *pipelessDriver) pushInputEvents(events []vtinput.Event) {
	processed := d.state != nil && d.state.inputMode&enableProcessedInput != 0
	events, raised := filterCtrlEvents(events, processed)
	if raised != ctrlNone {
		d.raiseInputCtrl(raised)
	}
	if len(events) == 0 {
		return
	}
	d.input.push(d.translateInputEvents(events))
}

// translateInputEvents applies focus/mouse/VT-input delivery rules for the current console state.
func (d *pipelessDriver) translateInputEvents(events []vtinput.Event) []vtinput.Event {
	modes := defaultPrivateModes()
	inputMode := uint32(0)
	if d.state != nil {
		modes = d.state.modes
		inputMode = d.state.inputMode
	}
	vti := inputMode&enableVirtualTerminalInput != 0
	out := make([]vtinput.Event, 0, len(events))
	for _, ev := range events {
		switch ev.Kind {
		case vtinput.EventFocus:
			if !vti {
				if inputMode&enableWindowInput != 0 {
					out = append(out, ev)
				}
				continue
			}
			if modes.focusEvents {
				seq := "\x1b[O"
				if ev.Focus {
					seq = "\x1b[I"
				}
				out = append(out, asciiUnitEvents(seq)...)
			}
		case vtinput.EventMouse:
			if vti {
				if ev.Mouse.Raw != "" {
					out = append(out, asciiUnitEvents(ev.Mouse.Raw)...)
				}
				continue
			}
			out = append(out, ev)
		case vtinput.EventKey:
			if vti && ev.Win32 {
				keyRepeat := false
				if !modes.win32Input {
					if ev.Down {
						keyRepeat = d.hasLastWin32VKey && d.lastWin32VKey == ev.VKey
						d.hasLastWin32VKey = true
						d.lastWin32VKey = ev.VKey
					} else {
						d.hasLastWin32VKey = false
					}
				}
				k := ev.KeyEvent
				k.Scan &= 0xff
				out = append(out, textUnitsEvents(encodeHostKey(modes, k, keyRepeat))...)
				continue
			}
			out = append(out, ev)
		default:
			out = append(out, ev)
		}
	}
	return out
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
