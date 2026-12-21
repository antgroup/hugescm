//go:build windows

package conosta

import (
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// CONSOLECONTROL enum index for ConsoleEndTask (user32p.h; corehost conwinuserrefs.h).
const consoleEndTask = 7

// consoleEndTaskData is CONSOLEENDTASK {HANDLE ProcessId; HWND hwnd; ULONG ConsoleEventCode; ULONG ConsoleFlags} (24 bytes on Win64).
type consoleEndTaskData struct {
	ProcessID        uintptr
	HWND             uintptr
	ConsoleEventCode uint32
	ConsoleFlags     uint32
}

var (
	procConsoleControl     = windows.NewLazySystemDLL("user32.dll").NewProc("ConsoleControl")
	consoleControlOnce     sync.Once
	consoleControlResolved bool
)

// consoleControlAvailable resolves user32!ConsoleControl once; absence is a no-op, not a panic.
func consoleControlAvailable() bool {
	consoleControlOnce.Do(func() { consoleControlResolved = procConsoleControl.Find() == nil })
	return consoleControlResolved
}

// consoleCtrlFlags maps an event to the CONSOLEENDTASK flags user32 expects.
func consoleCtrlFlags(event uint32) uint32 {
	switch event {
	case ctrlBreakEvent:
		return 0x0002
	case ctrlCloseEvent:
		return 0x0004
	default:
		return 0x0001
	}
}

// deliverConsoleControl sends one ConsoleEndTask event; it can block until the target's handler returns, so callers hold no lock.
func deliverConsoleControl(pid uint32, event uint32) {
	if pid == 0 || !consoleControlAvailable() {
		return
	}
	task := consoleEndTaskData{
		ProcessID:        uintptr(pid),
		ConsoleEventCode: event,
		ConsoleFlags:     consoleCtrlFlags(event),
	}
	_, _, _ = procConsoleControl.Call(consoleEndTask, uintptr(unsafe.Pointer(&task)), unsafe.Sizeof(task))
}
