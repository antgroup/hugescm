//go:build windows

package conosta

import (
	"log/slog"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The process-wide hidden pseudo-console HWND returned by GetConsoleWindow; non-NULL is required (cygwin) and WS_POPUP+NULL parent per GH#13066.

// Win32 window styles (winuser.h); WS_VISIBLE is intentionally unset, and WS_EX_NOACTIVATE avoids focus theft.
const (
	wsExToolwindow uintptr = 0x00000080
	wsExNoActivate uintptr = 0x08000000
	wsPopup        uintptr = 0x80000000
)

// wndClassEx is WNDCLASSEXW (winuser.h): 80 bytes on Win64, matching Go's natural alignment.
type wndClassEx struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    uint32
	CbWndExtra    uint32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

// msg is MSG (winuser.h); only its footprint matters to GetMessage/TranslateMessage/DispatchMessage. 48 bytes on Win64.
type msg struct {
	hwnd     uintptr
	message  uint32
	_        uint32
	wParam   uintptr
	lParam   uintptr
	time     uint32
	pt       struct{ x, y int32 }
	lPrivate uint32
}

var (
	user32               = windows.NewLazySystemDLL("user32.dll")
	procRegisterClassExW = user32.NewProc("RegisterClassExW")
	procDefWindowProcW   = user32.NewProc("DefWindowProcW")
	procCreateWindowExW  = user32.NewProc("CreateWindowExW")
	procGetMessageW      = user32.NewProc("GetMessageW")
	procTranslateMessage = user32.NewProc("TranslateMessage")
	procDispatchMessageW = user32.NewProc("DispatchMessageW")
	pseudoWindowOnce     sync.Once
	pseudoHWNDChan       = make(chan uintptr, 1) // pump → first caller (exactly one send)
	pseudoHWNDCached     uintptr                 // set once under Once ordering; read after Once.Do
)

// pseudoWndProc defers everything to DefWindowProcW, so a shell's SetWindowText no-ops silently; returns LRESULT.
func pseudoWndProc(hwnd, message, wParam, lParam uintptr) uintptr {
	r, _, _ := procDefWindowProcW.Call(hwnd, message, wParam, lParam)
	return r
}

// pseudoConsoleWindow returns the process-wide pseudo-console HWND, lazily creating the hidden window + pump on first call; 0 only on RegisterClass/CreateWindow failure.
func pseudoConsoleWindow() uintptr {
	pseudoWindowOnce.Do(func() {
		go pseudoWindowPump()
		pseudoHWNDCached = <-pseudoHWNDChan
		if pseudoHWNDCached == 0 {
			slog.Error("conosta: pseudo-console window creation failed; GetConsoleWindow will return 0")
		}
	})
	return pseudoHWNDCached
}

// pseudoWindowPump registers the class, creates the hidden popup window on this locked thread, hands the HWND to the first waiter, then pumps Win32 messages forever.
func pseudoWindowPump() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	className, _ := windows.UTF16PtrFromString("SerowPseudoConsoleWindow")
	windowClass := wndClassEx{
		CbSize:        uint32(unsafe.Sizeof(wndClassEx{})),
		LpfnWndProc:   syscall.NewCallback(pseudoWndProc),
		LpszClassName: className,
	}
	atom, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&windowClass)))
	if atom == 0 {
		pseudoHWNDChan <- 0
		return
	}

	// CreateWindowExW takes 12 args; lpClassName is the ATOM (raw), with NULL parent + WS_POPUP per GH#13066.
	hwnd, _, _ := procCreateWindowExW.Call(
		wsExToolwindow|wsExNoActivate,
		atom,
		0, // lpWindowName
		wsPopup,
		0, 0, 0, 0, // x, y, w, h
		0,       // hWndParent = NULL
		0, 0, 0, // hMenu, hInstance, lpParam
	)
	if hwnd == 0 {
		pseudoHWNDChan <- 0
		return
	}
	pseudoHWNDChan <- hwnd
	close(pseudoHWNDChan)

	var message msg
	for {
		// GetMessageW(lpMsg, hWnd=0 anyWindow, 0, 0); the raw return is load-bearing (>0 message, 0 WM_QUIT, -1 error).
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		if int32(r) <= 0 {
			slog.Error("conosta: pseudo-window message pump exiting", "r", int32(r))
			return
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&message)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&message)))
	}
}

// East-Asian ACPs: 932/949/936/950; GetLangId succeeds only on these, others get STATUS_NOT_SUPPORTED (errno 50).
const (
	cpJapanese           uint32 = 932
	cpKorean             uint32 = 949
	cpChineseSimplified  uint32 = 936
	cpChineseTraditional uint32 = 950
)

// isEastAsianACP reports whether the system ACP (kernel32!GetACP) is East-Asian.
func isEastAsianACP() bool {
	switch windows.GetACP() {
	case cpJapanese, cpKorean, cpChineseSimplified, cpChineseTraditional:
		return true
	}
	return false
}

// langIDFromOutputCP maps an output console codepage to a LANGID (the primary sublang per East-Asian codepage); unmapped falls back to English-US.
func langIDFromOutputCP(cp uint32) uint16 {
	switch cp {
	case cpJapanese:
		return 0x0411 // MAKELANGID(LANG_JAPANESE, SUBLANG_DEFAULT)
	case cpKorean:
		return 0x0412 // MAKELANGID(LANG_KOREAN, SUBLANG_KOREAN)
	case cpChineseSimplified:
		return 0x0804 // MAKELANGID(LANG_CHINESE, SUBLANG_CHINESE_SIMPLIFIED)
	case cpChineseTraditional:
		return 0x0404 // MAKELANGID(LANG_CHINESE, SUBLANG_CHINESE_TRADITIONAL)
	default:
		return 0x0409 // MAKELANGID(LANG_ENGLISH, SUBLANG_ENGLISH_US)
	}
}

// ansiBytesToUTF16 decodes ANSI bytes (SetConsoleTitleA's payload) to UTF-16 via MultiByteToWideChar on codePage; conversion failure returns nil.
func ansiBytesToUTF16(b []byte, codePage uint32) []uint16 {
	if len(b) == 0 {
		return nil
	}
	n, _ := windows.MultiByteToWideChar(codePage, 0, &b[0], int32(len(b)), nil, 0)
	if n <= 0 {
		return nil
	}
	out := make([]uint16, n)
	written, _ := windows.MultiByteToWideChar(codePage, 0, &b[0], int32(len(b)), &out[0], n)
	if written > 0 {
		return out[:written]
	}
	return nil
}
