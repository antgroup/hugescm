//go:build windows

package conosta

import (
	"testing"
	"unsafe"
)

// TestConMsgSizes pins CONSOLE_MSG payload sizes against conmsgl1/2/3.h so a field reorder or pad drift cannot change the ConDrv ABI.
func TestConMsgSizes(t *testing.T) {
	for _, tt := range []struct {
		name string
		got  uintptr
		want uintptr
	}{
		{"consoleGetCPMsg", unsafe.Sizeof(consoleGetCPMsg{}), 8},
		{"consoleModeMsg", unsafe.Sizeof(consoleModeMsg{}), 4},
		{"consoleGetNumInputEventsMsg", unsafe.Sizeof(consoleGetNumInputEventsMsg{}), 4},
		{"consoleGetConsoleInputMsg", unsafe.Sizeof(consoleGetConsoleInputMsg{}), 8},
		{"consoleReadConsoleMsg", unsafe.Sizeof(consoleReadConsoleMsg{}), 20},
		{"consoleWriteConsoleMsg", unsafe.Sizeof(consoleWriteConsoleMsg{}), 8},
		{"consoleSetTitleMsg", unsafe.Sizeof(consoleSetTitleMsg{}), 1},
		{"consoleGetTitleMsg", unsafe.Sizeof(consoleGetTitleMsg{}), 8},
		{"consoleCursorInfoMsg", unsafe.Sizeof(consoleCursorInfoMsg{}), 8},
		{"consoleScreenBufferInfoMsg", unsafe.Sizeof(consoleScreenBufferInfoMsg{}), 92},
		{"consoleSetCursorPositionMsg", unsafe.Sizeof(consoleSetCursorPositionMsg{}), 4},
		{"consoleGetLargestWindowSizeMsg", unsafe.Sizeof(consoleGetLargestWindowSizeMsg{}), 4},
		{"consoleSetTextAttributeMsg", unsafe.Sizeof(consoleSetTextAttributeMsg{}), 2},
		{"consoleSetCPMsg", unsafe.Sizeof(consoleSetCPMsg{}), 8},
		{"consoleWriteConsoleInputMsg", unsafe.Sizeof(consoleWriteConsoleInputMsg{}), 8},
		{"consoleRegionMsg", unsafe.Sizeof(consoleRegionMsg{}), 10},
		{"consoleSetWindowInfoMsg", unsafe.Sizeof(consoleSetWindowInfoMsg{}), 10},
		{"consoleScrollMsg", unsafe.Sizeof(consoleScrollMsg{}), 26},
		{"consoleMouseMsg", unsafe.Sizeof(consoleMouseMsg{}), 4},
		{"consoleSelectionInfoMsg", unsafe.Sizeof(consoleSelectionInfoMsg{}), 16},
		{"charInfoMsg", unsafe.Sizeof(charInfoMsg{}), 4},
		{"consoleStringMsg", unsafe.Sizeof(consoleStringMsg{}), 12},
		{"consoleFillOutputMsg", unsafe.Sizeof(consoleFillOutputMsg{}), 16},
		{"consoleCtrlEventMsg", unsafe.Sizeof(consoleCtrlEventMsg{}), 8},
		{"consoleGetFontSizeMsg", unsafe.Sizeof(consoleGetFontSizeMsg{}), 8},
		{"consoleCurrentFontMsg", unsafe.Sizeof(consoleCurrentFontMsg{}), 84},
		{"consoleGetDisplayModeMsg", unsafe.Sizeof(consoleGetDisplayModeMsg{}), 4},
		{"consoleSetDisplayModeMsg", unsafe.Sizeof(consoleSetDisplayModeMsg{}), 8},
		{"consoleAddAliasMsg", unsafe.Sizeof(consoleAddAliasMsg{}), 8},
		{"consoleGetAliasMsg", unsafe.Sizeof(consoleGetAliasMsg{}), 8},
		{"consoleAliasesLengthMsg", unsafe.Sizeof(consoleAliasesLengthMsg{}), 8},
		{"consoleAliasExesLengthMsg", unsafe.Sizeof(consoleAliasExesLengthMsg{}), 8},
		{"consoleAliasesMsg", unsafe.Sizeof(consoleAliasesMsg{}), 8},
		{"consoleAliasExesMsg", unsafe.Sizeof(consoleAliasExesMsg{}), 8},
		{"consoleSetNumCommandsMsg", unsafe.Sizeof(consoleSetNumCommandsMsg{}), 8},
		{"consoleHistoryLengthMsg", unsafe.Sizeof(consoleHistoryLengthMsg{}), 8},
		{"consoleCommandHistoryMsg", unsafe.Sizeof(consoleCommandHistoryMsg{}), 8},
		{"consoleHistoryInfoMsg", unsafe.Sizeof(consoleHistoryInfoMsg{}), 12},
		{"consoleLangIDMsg", unsafe.Sizeof(consoleLangIDMsg{}), 2},
		{"consoleGetConsoleWindowMsg", unsafe.Sizeof(consoleGetConsoleWindowMsg{}), 8},
		{"consoleGetConsoleProcessListMsg", unsafe.Sizeof(consoleGetConsoleProcessListMsg{}), 4},
		{"consoleServerMsgPrefix", unsafe.Sizeof(consoleServerMsgPrefix{}), 32},
		{"consoleEndTaskData", unsafe.Sizeof(consoleEndTaskData{}), 24},
		{"cdCreateObjectInformation", unsafe.Sizeof(cdCreateObjectInformation{}), 12},
	} {
		if tt.got != tt.want {
			t.Errorf("%s size = %d, want %d (conmsgl*.h ABI drift)", tt.name, tt.got, tt.want)
		}
	}
}

// TestConMsgOffsets pins the fields that a trailing payload is computed from, where alignment 2 vs 4 decided the layout.
func TestConMsgOffsets(t *testing.T) {
	for _, tt := range []struct {
		name string
		got  uintptr
		want uintptr
	}{
		{"region.Unicode", unsafe.Offsetof(consoleRegionMsg{}.Unicode), 8},
		{"windowInfo.Window", unsafe.Offsetof(consoleSetWindowInfoMsg{}.Window), 2},
		{"scroll.Clip", unsafe.Offsetof(consoleScrollMsg{}.Clip), 16},
		{"scroll.Unicode", unsafe.Offsetof(consoleScrollMsg{}.Unicode), 17},
		{"scroll.DestinationOrigin", unsafe.Offsetof(consoleScrollMsg{}.DestinationOrigin), 18},
		{"scroll.Fill", unsafe.Offsetof(consoleScrollMsg{}.Fill), 22},
		{"screenBufferInfo.Attributes", unsafe.Offsetof(consoleScreenBufferInfoMsg{}.Attributes), 12},
		{"screenBufferInfo.CurrentWindowSize", unsafe.Offsetof(consoleScreenBufferInfoMsg{}.CurrentWindowSize), 14},
		{"screenBufferInfo.MaximumWindowSize", unsafe.Offsetof(consoleScreenBufferInfoMsg{}.MaximumWindowSize), 18},
		{"screenBufferInfo.PopupAttributes", unsafe.Offsetof(consoleScreenBufferInfoMsg{}.PopupAttributes), 22},
		{"screenBufferInfo.FullscreenSupported", unsafe.Offsetof(consoleScreenBufferInfoMsg{}.FullscreenSupported), 24},
		{"screenBufferInfo.ColorTable", unsafe.Offsetof(consoleScreenBufferInfoMsg{}.ColorTable), 28},
		{"fill.Element", unsafe.Offsetof(consoleFillOutputMsg{}.Element), 8},
		{"fill.Length", unsafe.Offsetof(consoleFillOutputMsg{}.Length), 12},
		{"getTitle.Unicode", unsafe.Offsetof(consoleGetTitleMsg{}.Unicode), 4},
		{"getTitle.Original", unsafe.Offsetof(consoleGetTitleMsg{}.Original), 5},
	} {
		if tt.got != tt.want {
			t.Errorf("%s offset = %d, want %d (conmsgl*.h ABI drift)", tt.name, tt.got, tt.want)
		}
	}
}
