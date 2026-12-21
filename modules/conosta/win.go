//go:build windows

package conosta

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// procGetSystemMetrics is user32!GetSystemMetrics; console_state reports its SM_CMOUSEBUTTONS value.
var procGetSystemMetrics = windows.NewLazySystemDLL("user32.dll").NewProc("GetSystemMetrics")

func createPipe(inheritable bool) (read, write windows.Handle, err error) {
	var rh, wh windows.Handle
	var sa windows.SecurityAttributes
	sa.Length = uint32(unsafe.Sizeof(sa))
	if inheritable {
		sa.InheritHandle = 1
	}
	if err := windows.CreatePipe(&rh, &wh, &sa, 0); err != nil {
		return 0, 0, err
	}
	return rh, wh, nil
}

// smCmouseButtons is SM_CMOUSEBUTTONS (winuser.h 43).
const smCmouseButtons = 43

// systemMouseButtons returns the system-reported button count conhost's GetNumberOfConsoleMouseButtonsImpl reads.
func systemMouseButtons() uint32 {
	v, _, _ := procGetSystemMetrics.Call(smCmouseButtons)
	if v == 0 {
		return 2 // pre-mouse profile reports the classic count
	}
	return uint32(v)
}
