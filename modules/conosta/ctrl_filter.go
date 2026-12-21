package conosta

import "github.com/antgroup/hugescm/modules/conosta/vtinput"

// Console control event codes (wincon.h); shared with the Windows delivery path.
const (
	ctrlCEvent     uint32 = 0
	ctrlBreakEvent uint32 = 1
	ctrlCloseEvent uint32 = 2
	ctrlNone       uint32 = 0xFF
)

// filterCtrlEvents applies conhost's processed-input rules and returns the survivors plus at most one raised control event.
func filterCtrlEvents(events []vtinput.Event, processed bool) (out []vtinput.Event, raised uint32) {
	raised = ctrlNone
	out = make([]vtinput.Event, 0, len(events))
	for _, ev := range events {
		if ev.Kind == vtinput.EventKey {
			ke := ev.KeyEvent
			ctrl := ke.Mods&(vtinput.LeftCtrlPressed|vtinput.RightCtrlPressed) != 0
			alt := ke.Mods&(vtinput.LeftAltPressed|vtinput.RightAltPressed) != 0
			switch {
			case ctrl && !alt && ke.VKey == 0x03: // VK_CANCEL (Ctrl+Break); its Char is also 0x03
				if ke.Down && raised == ctrlNone {
					raised = ctrlBreakEvent
				}
				continue
			case ctrl && !alt && (ke.VKey == 'C' || ke.Char == 0x03):
				if processed {
					if ke.Down && raised == ctrlNone {
						raised = ctrlCEvent
					}
					continue
				}
			case ctrl && !alt && ke.VKey == vtinput.VKEscape: // Ctrl+Esc
				continue
			case alt && ke.VKey == vtinput.VKEscape: // Alt+Esc
				continue
			}
		}
		out = append(out, ev)
	}
	return out, raised
}
