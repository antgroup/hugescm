//go:build windows

package conosta

import (
	"strings"
	"testing"
	"unsafe"

	"github.com/antgroup/hugescm/modules/conosta/vtinput"
)

func downText(events []vtinput.Event) string {
	out := make([]byte, 0, len(events)/2)
	for _, ev := range events {
		if ev.Kind == vtinput.EventKey && ev.Down && ev.Win32 == false {
			out = append(out, byte(ev.Char))
		}
	}
	return string(out)
}

func TestInputModeSyncAndValidation(t *testing.T) {
	h := newAPIHarness(t, 80, 25)
	h.d.input = newInputQueue(nil, nil)
	h.d.state.inputMode = 0

	invalid, ir := apiMsg(20, consoleModeMsg{Mode: 0x4000})
	before := h.d.state.inputMode
	h.d.apiSetMode(invalid, true)
	if invalid.complete.IoStatus.Status != statusInvalidParameter || h.d.state.inputMode != before {
		t.Fatalf("invalid mode status=%#x inputMode=%#x", invalid.complete.IoStatus.Status, h.d.state.inputMode)
	}
	_ = ir

	mouse, mr := apiMsg(21, consoleModeMsg{Mode: enableMouseInput})
	h.d.apiSetMode(mouse, true)
	if mouse.complete.IoStatus.Status != statusSuccess || mr.Mode != enableMouseInput {
		t.Fatalf("mouse mode status=%#x", mouse.complete.IoStatus.Status)
	}
	if wire := h.drain(); wire != "\x1b[?1003;1006h" {
		t.Fatalf("mouse enable wire = %q", wire)
	}
	get, gr := apiMsg(22, consoleModeMsg{})
	h.d.apiGetMode(get, true)
	if get.complete.IoStatus.Status != statusSuccess || gr.Mode&enableExtendedFlags == 0 || gr.Mode&enableMouseInput == 0 {
		t.Fatalf("GetMode = %#x", gr.Mode)
	}
	off, _ := apiMsg(23, consoleModeMsg{Mode: enableExtendedFlags})
	h.d.apiSetMode(off, true)
	if wire := h.drain(); wire != "\x1b[?1003;1006l" {
		t.Fatalf("mouse disable wire = %q", wire)
	}
	quick, _ := apiMsg(24, consoleModeMsg{Mode: enableMouseInput | enableQuickEditMode | enableExtendedFlags})
	h.d.apiSetMode(quick, true)
	if wire := h.drain(); wire != "" {
		t.Fatalf("quick edit should suppress mouse sync, got %q", wire)
	}
	getQuick, gqr := apiMsg(25, consoleModeMsg{})
	h.d.apiGetMode(getQuick, true)
	if getQuick.complete.IoStatus.Status != statusSuccess || gqr.Mode&enableQuickEditMode == 0 {
		t.Fatalf("quick edit GetMode = %#x", gqr.Mode)
	}
	quickOff, _ := apiMsg(26, consoleModeMsg{Mode: enableMouseInput | enableExtendedFlags})
	h.d.apiSetMode(quickOff, true)
	if wire := h.drain(); wire != "\x1b[?1003;1006h" {
		t.Fatalf("quick edit off should re-enable mouse sync, got %q", wire)
	}
	quickOn, _ := apiMsg(27, consoleModeMsg{Mode: enableMouseInput | enableQuickEditMode | enableExtendedFlags})
	h.d.apiSetMode(quickOn, true)
	if wire := h.drain(); wire != "\x1b[?1003;1006l" {
		t.Fatalf("quick edit on should suppress mouse sync, got %q", wire)
	}
}

func TestInputTranslationRules(t *testing.T) {
	d := &pipelessDriver{state: newConsoleState()}
	// Non-VT focus is gated by ENABLE_WINDOW_INPUT.
	out := d.translateInputEvents([]vtinput.Event{{Kind: vtinput.EventFocus, Focus: true}})
	if len(out) != 0 {
		t.Fatalf("non-VT focus without ENABLE_WINDOW_INPUT = %+v, want dropped", out)
	}
	d.state.inputMode |= enableWindowInput
	out = d.translateInputEvents([]vtinput.Event{{Kind: vtinput.EventFocus, Focus: true}})
	if len(out) != 1 || out[0].Kind != vtinput.EventFocus || !out[0].Focus {
		t.Fatalf("non-VT focus with ENABLE_WINDOW_INPUT = %+v", out)
	}
	// VT input focus is gated by local mode 1004 and delivered as CSI I/O text.
	d.state.inputMode = enableVirtualTerminalInput
	out = d.translateInputEvents([]vtinput.Event{{Kind: vtinput.EventFocus, Focus: true}})
	if len(out) != 0 {
		t.Fatalf("VT focus without 1004 = %+v, want dropped", out)
	}
	d.state.modes.focusEvents = true
	out = d.translateInputEvents([]vtinput.Event{{Kind: vtinput.EventFocus, Focus: false}})
	if got := downText(out); got != "\x1b[O" {
		t.Fatalf("VT focus out = %q", got)
	}
	// Mouse reports: VT input takes raw bytes; non-VT takes MOUSE_EVENT regardless of alternate screen.
	d.state.modes.focusEvents = false
	out = d.translateInputEvents([]vtinput.Event{{Kind: vtinput.EventMouse, Mouse: vtinput.MouseEvent{Raw: "\x1b[<0;2;3M"}}})
	if got := downText(out); got != "\x1b[<0;2;3M" {
		t.Fatalf("VT mouse = %q", got)
	}
	d.state.inputMode = 0
	out = d.translateInputEvents([]vtinput.Event{{Kind: vtinput.EventMouse, Mouse: vtinput.MouseEvent{Raw: "\x1b[<0;2;3M"}}})
	if len(out) != 1 || out[0].Kind != vtinput.EventMouse {
		t.Fatalf("non-VT mouse = %+v", out)
	}
}

func TestVTSyntheticWin32Reencoding(t *testing.T) {
	d := &pipelessDriver{state: newConsoleState()}
	d.state.inputMode = enableVirtualTerminalInput
	upRecord := func() vtinput.Event {
		return vtinput.Event{Kind: vtinput.EventKey, Win32: true, KeyEvent: vtinput.KeyEvent{
			Down: true, VKey: vtinput.VKUp, Scan: 72, Repeat: 1,
		}}
	}
	if got := downText(d.translateInputEvents([]vtinput.Event{upRecord()})); got != "\x1b[A" {
		t.Fatalf("normal Up = %q", got)
	}
	d.state.modes.cursorKeys = true
	if got := downText(d.translateInputEvents([]vtinput.Event{upRecord()})); got != "\x1bOA" {
		t.Fatalf("DECCKM Up = %q", got)
	}
	d.state.modes.win32Input = true
	if got := downText(d.translateInputEvents([]vtinput.Event{upRecord()})); got != "\x1b[38;72;0;1;0;1_" {
		t.Fatalf("Win32 Up = %q", got)
	}
	d.state.modes.win32Input = false
	d.state.modes.autoRepeat = false
	d.hasLastWin32VKey = false
	if got := downText(d.translateInputEvents([]vtinput.Event{upRecord()})); got != "\x1bOA" {
		t.Fatalf("first Up = %q", got)
	}
	if got := downText(d.translateInputEvents([]vtinput.Event{upRecord()})); got != "" {
		t.Fatalf("DECARM repeat = %q, want dropped", got)
	}
}

func TestVTSyntheticWin32RepeatExpansion(t *testing.T) {
	d := &pipelessDriver{state: newConsoleState()}
	d.state.inputMode = enableVirtualTerminalInput
	repeat := func() vtinput.Event {
		return vtinput.Event{Kind: vtinput.EventKey, Win32: true, KeyEvent: vtinput.KeyEvent{
			Down: true, VKey: 'A', Scan: 30, Char: 'a', Repeat: 3,
		}}
	}
	if got := downText(d.translateInputEvents([]vtinput.Event{repeat()})); got != "aaa" {
		t.Fatalf("VT repeat = %q, want aaa", got)
	}
	d.state.modes.win32Input = true
	if got := downText(d.translateInputEvents([]vtinput.Event{repeat()})); got != "\x1b[65;30;97;1;0;3_" {
		t.Fatalf("Win32 repeat = %q, want one record with Rc=3", got)
	}
}

func TestHandleRegistryValidation(t *testing.T) {
	d := &pipelessDriver{state: newConsoleState()}
	d.state.registerInputHandle(0x20, 0x200)
	d.state.registerOutputHandle(0x30, 0x200)
	d.controller = nil
	if d.state.kindFromObject(0x20) != kindInput || d.state.kindFromObject(0x30) != kindOutput {
		t.Fatalf("handle kinds = %d/%d", d.state.kindFromObject(0x20), d.state.kindFromObject(0x30))
	}
	bad := &ioMsg{}
	bad.descriptor.Object = 0x99
	bad.descriptor.InputSize = uint32(headerSize + 4)
	bad.descriptor.OutputSize = 4096
	pending := &parkedRead{}
	_ = d.dispatchL1(pending, bad, consoleL1GetMode)
	if bad.complete.IoStatus.Status != statusInvalidHandle {
		t.Fatalf("unknown handle status = %#x", bad.complete.IoStatus.Status)
	}
	bad2 := &ioMsg{}
	bad2.descriptor.Object = 0x20
	bad2.descriptor.InputSize = uint32(headerSize + 4)
	bad2.descriptor.OutputSize = 4096
	_ = d.dispatchL1(pending, bad2, consoleL1GetMode)
	if bad2.complete.IoStatus.Status != statusSuccess {
		t.Fatalf("known input handle status = %#x", bad2.complete.IoStatus.Status)
	}
	zero := &ioMsg{}
	zero.descriptor.InputSize = uint32(headerSize + 4)
	zero.descriptor.OutputSize = 4096
	_ = d.dispatchL1(pending, zero, consoleL1GetMode)
	if zero.complete.IoStatus.Status != statusSuccess || (*consoleModeMsg)(unsafe.Pointer(&zero.body[headerSize])).Mode&enableLineInput == 0 {
		t.Fatalf("zero handle GetMode = %#x status=%#x", (*consoleModeMsg)(unsafe.Pointer(&zero.body[headerSize])).Mode, zero.complete.IoStatus.Status)
	}
	d.state.removeHandle(0x30)
	if d.state.kindFromObject(0x30) != kindUnknown {
		t.Fatal("closed output handle still registered")
	}
}

func TestWriteConsoleInputDispatchUsesInputHandle(t *testing.T) {
	h, _ := newPayloadHarness(t, 20, 5)
	h.d.state.registerInputHandle(0x20, 0x100)
	msg, _ := apiMsg(30, consoleWriteConsoleInputMsg{Unicode: 1, Append: 1})
	msg.descriptor.Object = 0x20
	if err := h.d.dispatchL2(msg, consoleL2WriteConsoleInput); err != nil {
		t.Fatal(err)
	}
	if msg.complete.IoStatus.Status != statusSuccess {
		t.Fatalf("WriteConsoleInput status = %#x, want success", msg.complete.IoStatus.Status)
	}
	bad, _ := apiMsg(31, consoleWriteConsoleInputMsg{Unicode: 1, Append: 1})
	bad.descriptor.Object = 0x21
	if err := h.d.dispatchL2(bad, consoleL2WriteConsoleInput); err != nil {
		t.Fatal(err)
	}
	if bad.complete.IoStatus.Status != statusInvalidHandle {
		t.Fatalf("unknown WriteConsoleInput handle status = %#x, want INVALID_HANDLE", bad.complete.IoStatus.Status)
	}
}

func TestSeedTransportModesEnablesMouseTracking(t *testing.T) {
	state := newConsoleState()
	var got []byte
	emit := func(b []byte) { got = append(got, b...) }
	seedTransportModes(emit, state)
	if want := "\x1b[2J\x1b[1;1H\x1b[?1004h\x1b[?9001h\x1b[?1003;1006h"; string(got) != want {
		t.Fatalf("seed wire = %q, want %q", got, want)
	}
	state.inputPrivateMode = enableQuickEditMode
	got = nil
	seedTransportModes(emit, state)
	if !strings.HasSuffix(string(got), "\x1b[?1003;1006l") {
		t.Fatalf("quick edit seed wire = %q, want mouse tracking off", got)
	}
}
