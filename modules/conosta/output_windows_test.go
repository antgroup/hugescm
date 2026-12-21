//go:build windows

package conosta

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/console"
)

// TestConsoleTextVTLFTranslation pins the WriteConsole newline gate: processed or VT output translates bare LF to CRLF unless DISABLE_NEWLINE_AUTO_RETURN is set (VtIo.cpp:620, _stream.cpp:397-422).
func TestConsoleTextVTLFTranslation(t *testing.T) {
	d := &pipelessDriver{state: &consoleState{mainOutputMode: defaultOutputMode}}
	if got := string(d.consoleTextVT(0, []byte("a\nb"), 0)); got != "a\r\nb" {
		t.Fatalf("default output mode: %q", got)
	}
	d.state.mainOutputMode |= enableVirtualTerminalProcessing
	if got := string(d.consoleTextVT(0, []byte("a\nb"), 0)); got != "a\r\nb" {
		t.Fatalf("VT output mode: %q", got)
	}
	d.state.mainOutputMode |= disableNewlineAutoReturn
	if got := string(d.consoleTextVT(0, []byte("a\nb"), 0)); got != "a\nb" {
		t.Fatalf("DISABLE_NEWLINE_AUTO_RETURN: %q", got)
	}
	d.state.mainOutputMode = enableWrapAtEolOutput
	if got := string(d.consoleTextVT(0, []byte("a\nb"), 0)); got != "a◙b" {
		t.Fatalf("unprocessed output: %q", got)
	}
	if got := string(d.consoleTextVT(0, []byte("a\x1bb"), 0)); got != "a←b" {
		t.Fatalf("legacy ESC: %q", got)
	}
}

// TestConsoleTextVTPerBuffer pins that the LF gate reads the addressed buffer's mode, not a console-wide word.
func TestConsoleTextVTPerBuffer(t *testing.T) {
	d := &pipelessDriver{state: newConsoleState()}
	d.state.addBuffer(0x1234, console.Page(2), COORD{})
	d.state.setOutputModeFor(0x1234, defaultOutputMode|disableNewlineAutoReturn)
	if got := string(d.consoleTextVT(0, []byte("a\nb"), 0)); got != "a\r\nb" {
		t.Fatalf("main: %q", got)
	}
	if got := string(d.consoleTextVT(0x1234, []byte("a\nb"), 0)); got != "a\nb" {
		t.Fatalf("alt: %q", got)
	}
}

// TestConsoleTextVTLegacyStripsCommandNotFound pins the cmd OSC 9001 guard: a legacy write drops
// the Windows Terminal notification instead of rendering its ESC as glyph text; VT mode passes it raw.
func TestConsoleTextVTLegacyStripsCommandNotFound(t *testing.T) {
	d := &pipelessDriver{state: &consoleState{mainOutputMode: defaultOutputMode}}
	seq := "\x1b]9001;CmdNotFound;www\x1b\\"
	if got := string(d.consoleTextVT(0, []byte("a"+seq+"b"), 0)); got != "ab" {
		t.Fatalf("legacy output = %q, want ab", got)
	}
	d.state.mainOutputMode |= enableVirtualTerminalProcessing | disableNewlineAutoReturn
	if got := string(d.consoleTextVT(0, []byte(seq), 0)); got != seq {
		t.Fatalf("VT output = %q, want the sequence untouched", got)
	}
}

// TestHostVirtualTerminalDefaults pins the VirtualTerminalLevel fold: the session default and new
// API buffers gain ENABLE_VIRTUAL_TERMINAL_PROCESSING when the per-user opt-in is on.
func TestHostVirtualTerminalDefaults(t *testing.T) {
	on := newConsoleState()
	on.applyHostDefaults(true)
	if on.mainOutputMode&enableVirtualTerminalProcessing == 0 {
		t.Fatal("main output mode lacks VT processing")
	}
	if mode := on.newBufferOutputMode(); mode&enableVirtualTerminalProcessing == 0 {
		t.Fatal("new buffer mode lacks VT processing")
	}
	off := newConsoleState()
	off.applyHostDefaults(false)
	if off.mainOutputMode&enableVirtualTerminalProcessing != 0 || off.newBufferOutputMode()&enableVirtualTerminalProcessing != 0 {
		t.Fatal("VT processing leaked without the opt-in")
	}
}
