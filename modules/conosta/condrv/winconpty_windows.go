//go:build windows

package condrv

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"unsafe"

	"golang.org/x/sys/windows"
)

// PseudoConsole mirrors the Win64 _PseudoConsole struct kernel32 reads from an HPCON: {Signal, Reference, ConPtyProcess} (libconpty.hpp:226-232); Signal is vestigial but must be non-null.
type PseudoConsole struct {
	Signal        windows.Handle
	Reference     windows.Handle
	ConPtyProcess windows.Handle
}

// findConsoleHostPath picks corehost.exe, OpenConsole.exe, or conhost.exe beside the exe, else System32\conhost.exe; isSystem marks the inbox fallback that rejects --textMeasurement.
func findConsoleHostPath() (path string, isSystem bool, err error) {
	exe, exeErr := os.Executable()
	if exeErr == nil {
		dir := filepath.Dir(exe)
		for _, name := range []string{"corehost.exe", "OpenConsole.exe", "conhost.exe"} {
			p := filepath.Join(dir, name)
			if _, statErr := os.Stat(p); statErr == nil {
				return p, false, nil
			}
		}
	}
	sysroot, ok := os.LookupEnv("SystemRoot")
	if !ok || sysroot == "" {
		return "", false, errors.New("SystemRoot env not set")
	}
	return filepath.Join(sysroot, "System32", "conhost.exe"), true, nil
}

// PSEUDOCONSOLE_* creation flags mirror winconpty.h:21-34; they gate the sidecar's conhost command-line flags.
const (
	// pseudoconsoleInheritCursor mirrors PSEUDOCONSOLE_INHERIT_CURSOR (0x1).
	pseudoconsoleInheritCursor uint32 = 0x01

	// pseudoconsoleGlyphWidthMask is 0x18; 0x08=graphemes, 0x10=wcswidth, 0x18=console (0=legacy).
	pseudoconsoleGlyphWidthMask      uint32 = 0x18
	pseudoconsoleGlyphWidthGraphemes uint32 = 0x08
	pseudoconsoleGlyphWidthWcswidth  uint32 = 0x10
	pseudoconsoleGlyphWidthConsole   uint32 = 0x18

	pseudoconsoleAmbiguousIsWide uint32 = 0x20
)

// makeConhostArgs renders the sidecar's conhost child command line.
func makeConhostArgs(coord COORD, signalPipeConhostSide, serverHandle windows.Handle, flags uint32) string {
	argv := make([]string, 0, 10)
	argv = append(argv, "conhost.exe", "--headless")
	if flags&pseudoconsoleInheritCursor != 0 {
		argv = append(argv, "--inheritcursor")
	}
	if flags&pseudoconsoleAmbiguousIsWide != 0 {
		argv = append(argv, "--ambiguousIsWide")
	}
	switch flags & pseudoconsoleGlyphWidthMask {
	case pseudoconsoleGlyphWidthGraphemes:
		argv = append(argv, "--textMeasurement", "graphemes")
	case pseudoconsoleGlyphWidthWcswidth:
		argv = append(argv, "--textMeasurement", "wcswidth")
	case pseudoconsoleGlyphWidthConsole:
		argv = append(argv, "--textMeasurement", "console")
	}
	argv = append(argv, "--width", strconv.Itoa(int(coord.X)), "--height", strconv.Itoa(int(coord.Y)), "--signal", fmt.Sprintf("0x%x", signalPipeConhostSide), "--server", fmt.Sprintf("0x%x", serverHandle))
	return makeArgv(argv)
}

// createServerHandle opens the ConDrv server object, loading the driver first if needed.
func createServerHandle() (windows.Handle, error) {
	if server, err := createHandle(conDrvServer, 0, true); err == nil {
		return server, nil
	}
	ensureDriverLoaded()
	return createHandle(conDrvServer, 0, true)
}

// OpenHost opens ConDrv, creates the signal pipe, and CreateProcess'es conhost with whitelisted inheritable handles; returns the HPCON shard and conhost pid.
func OpenHost(coord COORD, inR, outW windows.Handle, job windows.Handle) (*PseudoConsole, uint32, error) {
	conhostPath, isSystemConhost, err := findConsoleHostPath()
	if err != nil {
		return nil, 0, fmt.Errorf("find conhost error: %w", err)
	}
	serverHandle, err := createServerHandle()
	if err != nil {
		return nil, 0, fmt.Errorf("conosta: open \\Server: %w", err)
	}
	// \Reference: not inheritable, relative to server (libconpty.hpp:245); kept open so conhost stays up.
	referenceHandle, err := createHandle(conDrvReference, serverHandle, false)
	if err != nil {
		close0(serverHandle)
		return nil, 0, fmt.Errorf("conosta: open \\Reference: %w", err)
	}
	signalPipeRead, signalPipeWrite, err := createInheritedSignalPipe()
	if err != nil {
		close0(serverHandle, referenceHandle)
		return nil, 0, fmt.Errorf("create signal pipe error: %w", err)
	}

	attrList, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		close0(serverHandle, referenceHandle, signalPipeRead, signalPipeWrite)
		return nil, 0, err
	}
	defer attrList.Delete()
	// Only these 4 handles are visible to conhost despite bInheritHandles=TRUE (winconpty.cpp:215-219).
	inherited := [4]windows.Handle{serverHandle, inR, outW, signalPipeRead}
	if err := attrList.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&inherited[0]), unsafe.Sizeof(inherited)); err != nil {
		close0(serverHandle, referenceHandle, signalPipeRead, signalPipeWrite)
		return nil, 0, err
	}
	// The inbox conhost does not recognize --textMeasurement and FAIL_FASTs, so emit it only for side-by-side hosts.
	glyphFlags := uint32(pseudoconsoleGlyphWidthGraphemes)
	if isSystemConhost {
		glyphFlags = 0
	}
	command := makeConhostArgs(coord, signalPipeRead, serverHandle, glyphFlags)
	sex := windows.StartupInfoEx{
		Cb:                      uint32(unsafe.Sizeof(windows.StartupInfoEx{})),
		StdInput:                inherited[1],
		StdOutput:               inherited[2],
		StdErr:                  inherited[2],
		Flags:                   windows.STARTF_USESTDHANDLES,
		ProcThreadAttributeList: attrList.List(),
	}
	sex.Cb = uint32(unsafe.Sizeof(sex))
	appNamePtr := windows.StringToUTF16Ptr(conhostPath)
	commandPtr := windows.StringToUTF16Ptr(command)
	var pi windows.ProcessInformation
	if err := windows.CreateProcess(appNamePtr, commandPtr, nil, nil, true, windows.EXTENDED_STARTUPINFO_PRESENT, nil, nil, &sex.StartupInfo, &pi); err != nil {
		close0(serverHandle, referenceHandle, signalPipeRead, signalPipeWrite)
		return nil, 0, err
	}
	close0(pi.Thread)
	if job != 0 {
		// The conhost joins the caller's job object when one is given.
		if err := windows.AssignProcessToJobObject(job, pi.Process); err != nil {
			_ = windows.TerminateProcess(pi.Process, 1)
			close0(pi.Process, serverHandle, referenceHandle, signalPipeRead, signalPipeWrite)
			return nil, 0, err
		}
	}
	return &PseudoConsole{
		Signal:        signalPipeWrite,
		Reference:     referenceHandle,
		ConPtyProcess: pi.Process,
	}, pi.ProcessId, nil
}

// ResizePseudoConsole writes a 6-byte PTY_SIGNAL_RESIZE_WINDOW packet (conhost reshapes into COORD).
func ResizePseudoConsole(p *PseudoConsole, cols, rows uint16) error {
	pkt := EncodeResizePacket(cols, rows)
	buf := unsafe.Slice((*byte)(unsafe.Pointer(&pkt)), 6)
	var n uint32
	return windows.WriteFile(p.Signal, buf, &n, nil)
}

// close0 closes any number of handles, ignoring errors.
func close0(handles ...windows.Handle) {
	for _, h := range handles {
		if h != windows.InvalidHandle && h != 0 {
			_ = windows.CloseHandle(h) // best-effort close
		}
	}
}

func createInheritedSignalPipe() (readPipe windows.Handle, writePipe windows.Handle, err error) {
	sa := windows.SecurityAttributes{SecurityDescriptor: nil, InheritHandle: 1}
	sa.Length = uint32(unsafe.Sizeof(sa))
	if err = windows.CreatePipe(&readPipe, &writePipe, &sa, 0); err != nil {
		return
	}
	if err = windows.SetHandleInformation(writePipe, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
		close0(readPipe, writePipe)
		return
	}
	return
}
