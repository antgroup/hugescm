package conosta

import (
	"testing"

	"github.com/antgroup/hugescm/modules/conosta/vtinput"
)

func keyEvent(vk, ch uint16, mods uint32, down bool) vtinput.Event {
	return vtinput.Event{Kind: vtinput.EventKey,
		Down: down, VKey: vk, Char: ch, Mods: mods}
}

func ctrlC() []vtinput.Event {
	return []vtinput.Event{
		keyEvent('C', 0x03, vtinput.LeftCtrlPressed, true),
		keyEvent('C', 0x03, vtinput.LeftCtrlPressed, false),
	}
}

func TestFilterCtrlEventsProcessedCtrlC(t *testing.T) {
	out, raised := filterCtrlEvents(ctrlC(), true)
	if len(out) != 0 || raised != ctrlCEvent {
		t.Fatalf("processed Ctrl+C: out=%d raised=%d, want dropped + CTRL_C", len(out), raised)
	}
}

func TestFilterCtrlEventsRawCtrlCStaysKey(t *testing.T) {
	out, raised := filterCtrlEvents(ctrlC(), false)
	if len(out) != 2 || raised != ctrlNone {
		t.Fatalf("raw Ctrl+C: out=%d raised=%d, want key pair + none", len(out), raised)
	}
}

func TestFilterCtrlEventsBreakAlwaysRaised(t *testing.T) {
	events := []vtinput.Event{
		keyEvent(0x03, 0x03, vtinput.LeftCtrlPressed, true), // VK_CANCEL
		keyEvent(0x03, 0x03, vtinput.LeftCtrlPressed, false),
	}
	out, raised := filterCtrlEvents(events, false)
	if len(out) != 0 || raised != ctrlBreakEvent {
		t.Fatalf("Ctrl+Break: out=%d raised=%d, want dropped + CTRL_BREAK", len(out), raised)
	}
}

func TestFilterCtrlEventsEscapesDropped(t *testing.T) {
	events := []vtinput.Event{
		keyEvent(vtinput.VKEscape, 0, vtinput.LeftCtrlPressed, true),
		keyEvent(vtinput.VKEscape, 0, vtinput.LeftAltPressed, true),
	}
	out, raised := filterCtrlEvents(events, true)
	if len(out) != 0 || raised != ctrlNone {
		t.Fatalf("Ctrl+Esc/Alt+Esc: out=%d raised=%d, want dropped", len(out), raised)
	}
}

func TestFilterCtrlEventsAltSuppressesControl(t *testing.T) {
	events := []vtinput.Event{keyEvent('C', 0x03, vtinput.LeftCtrlPressed|vtinput.LeftAltPressed, true)}
	out, raised := filterCtrlEvents(events, true)
	if len(out) != 1 || raised != ctrlNone {
		t.Fatalf("Ctrl+Alt+C: out=%d raised=%d, want kept", len(out), raised)
	}
}

func TestFilterCtrlEventsPlainKeysSurvive(t *testing.T) {
	events := []vtinput.Event{keyEvent('C', 'c', 0, true), keyEvent(vtinput.VKReturn, 0x0d, 0, true)}
	out, raised := filterCtrlEvents(events, true)
	if len(out) != 2 || raised != ctrlNone {
		t.Fatalf("plain keys: out=%d raised=%d, want kept", len(out), raised)
	}
}
