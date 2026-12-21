//go:build windows

package condrv

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ConDrv NT object names (corehost libconpty.hpp kConDrvServer / kConDrvReference).
const (
	conDrvServer    = `\Device\ConDrv\Server`
	conDrvReference = `\Reference`
)

// Plain-C-ABI bindings hand-rolled for ntdll Nt* procs (x/sys/windows wraps only kernel32/user32/advapi32); no CGO.
var (
	ntdll = windows.NewLazySystemDLL("ntdll.dll")

	procNtCreateFile                 = ntdll.NewProc("NtCreateFile")
	procNtOpenFile                   = ntdll.NewProc("NtOpenFile")
	procNtQueryVolumeInformationFile = ntdll.NewProc("NtQueryVolumeInformationFile")
	procNtSetSystemInformation       = ntdll.NewProc("NtSetSystemInformation")
)

// fileShareAll is kernel32 FILE_SHARE_READ|WRITE|DELETE, the standard ConDrv/NtCreateFile share mode.
const fileShareAll = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE

// ntCreateFile calls ntdll directly; x/sys/windows does not wrap it.
func ntCreateFile(
	desiredAccess uint32,
	objectAttributes *windows.OBJECT_ATTRIBUTES,
	allocationSize *int64,
	fileAttributes uint32,
	shareAccess uint32,
	createDisposition uint32,
	createOptions uint32,
	eaBuffer unsafe.Pointer,
	eaLength uint32,
) (windows.Handle, error) {
	var (
		handle windows.Handle
		iosb   windows.IO_STATUS_BLOCK
	)
	status, _, err := procNtCreateFile.Call(
		uintptr(unsafe.Pointer(&handle)),
		uintptr(desiredAccess),
		uintptr(unsafe.Pointer(objectAttributes)),
		uintptr(unsafe.Pointer(&iosb)),
		uintptr(unsafe.Pointer(allocationSize)),
		uintptr(fileAttributes),
		uintptr(shareAccess),
		uintptr(createDisposition),
		uintptr(createOptions),
		uintptr(eaBuffer),
		uintptr(eaLength),
	)
	if int32(status) < 0 {
		if err != windows.ERROR_SUCCESS {
			return 0, err
		}
		return 0, fmt.Errorf("ntCreateFile: NTSTATUS=0x%X", uint32(status))
	}
	return handle, nil
}

// createHandle opens an NT object with GENERIC_READ|WRITE|SYNCHRONIZE.
func createHandle(name string, rootDir windows.Handle, inheritable bool) (windows.Handle, error) {
	name16, err := windows.UTF16FromString(name)
	if err != nil {
		return 0, err
	}
	objectName := windows.NTUnicodeString{
		Length:        uint16((len(name16) - 1) * 2), // excludes the trailing NUL
		MaximumLength: uint16((len(name16) - 1) * 2),
		Buffer:        &name16[0],
	}
	var flags uint32
	if inheritable {
		flags = windows.OBJ_INHERIT
	}
	objectAttrs := windows.OBJECT_ATTRIBUTES{
		Length:             uint32(unsafe.Sizeof(windows.OBJECT_ATTRIBUTES{})),
		ObjectName:         &objectName,
		Attributes:         flags,
		RootDirectory:      rootDir,
		SecurityDescriptor: nil,
		SecurityQoS:        nil,
	}
	handle, err := ntCreateFile(
		windows.GENERIC_READ|windows.GENERIC_WRITE|windows.SYNCHRONIZE,
		&objectAttrs,
		nil,
		windows.FILE_ATTRIBUTE_NORMAL,
		fileShareAll,
		windows.FILE_OPEN,
		0,
		nil,
		0,
	)
	if err != nil {
		return 0, err
	}
	return handle, nil
}

// ntOpenFile opens an existing NT object relative to rootDir and surfaces the raw NTSTATUS on failure (OpenConDrvHandle recipe).
func ntOpenFile(name string, rootDir windows.Handle, access, share, openOptions uint32) (windows.Handle, error) {
	name16, err := windows.UTF16FromString(name)
	if err != nil {
		return 0, err
	}
	n := len(name16) - 1 // excludes the trailing NUL
	objectName := windows.NTUnicodeString{
		Length:        uint16(n * 2),
		MaximumLength: uint16((n + 1) * 2),
		Buffer:        &name16[0],
	}
	objectAttrs := windows.OBJECT_ATTRIBUTES{
		Length:        uint32(unsafe.Sizeof(windows.OBJECT_ATTRIBUTES{})),
		RootDirectory: rootDir,
		ObjectName:    &objectName,
		Attributes:    windows.OBJ_CASE_INSENSITIVE,
	}
	var iosb windows.IO_STATUS_BLOCK
	var handle windows.Handle
	// NtOpenFile(FileHandle*, DesiredAccess, ObjectAttributes*, IoStatusBlock*, ShareAccess, OpenOptions) — 6 args.
	r, _, _ := procNtOpenFile.Call(
		uintptr(unsafe.Pointer(&handle)),
		uintptr(access),
		uintptr(unsafe.Pointer(&objectAttrs)),
		uintptr(unsafe.Pointer(&iosb)),
		uintptr(share),
		uintptr(openOptions),
	)
	if r != 0 { // NTSTATUS != 0 = error; surface the raw value, not an opaque LastError
		return 0, fmt.Errorf("ntstatus=0x%x", uint32(r))
	}
	return handle, nil
}

// OpenServer opens \Device\ConDrv\Server (non-inheritable, synchronous), the pipeless host's ConDrv anchor.
func OpenServer() (windows.Handle, error) {
	return ntOpenFile(conDrvServer, 0, windows.GENERIC_READ|windows.GENERIC_WRITE|windows.SYNCHRONIZE, fileShareAll, windows.FILE_SYNCHRONOUS_IO_NONALERT)
}

// OpenReference opens \Reference relative to server so the ConDrv pairing stays attached.
func OpenReference(server windows.Handle) (windows.Handle, error) {
	return ntOpenFile(conDrvReference, server, windows.GENERIC_READ|windows.GENERIC_WRITE|windows.SYNCHRONIZE, fileShareAll, windows.FILE_SYNCHRONOUS_IO_NONALERT)
}

// OpenClient opens a console object (\Input, \Output, or a numbered new-buffer object) relative to server.
func OpenClient(server windows.Handle, name string) (windows.Handle, error) {
	return ntOpenFile(name, server, windows.GENERIC_READ|windows.GENERIC_WRITE|windows.SYNCHRONIZE, fileShareAll, windows.FILE_SYNCHRONOUS_IO_NONALERT)
}

// ensureDriverLoaded brings ConDrv online via NtSetSystemInformation SystemConsoleInformation with DriverLoaded=1 (winconpty _EnsureDriverIsLoaded).
func ensureDriverLoaded() {
	info := struct { // SYSTEM_CONSOLE_INFORMATION; DriverLoaded is a ULONG, so any nonzero works
		driverLoaded uint32
		spare        uint32
	}{driverLoaded: 1}
	_, _, _ = procNtSetSystemInformation.Call(
		uintptr(windows.SystemConsoleInformation),
		uintptr(unsafe.Pointer(&info)),
		uintptr(unsafe.Sizeof(info)),
	)
}

// fileFsDeviceInformationClass is the FILE_FS_DEVICE_INFORMATION info class (4); conhost ValidateServerHandle expects FILE_DEVICE_CONSOLE = 0x50 (conddkrefs.h:101), not 0x1c.
const fileFsDeviceInformationClass = 4

// fileFsDeviceInformation is FILE_FS_DEVICE_INFORMATION {DEVICE_TYPE; ULONG}.
type fileFsDeviceInformation struct {
	DeviceType      uint32
	Characteristics uint32
}

// QueryDeviceType returns the driver-reported DeviceType (NtQueryVolumeInformationFile, FileFsDeviceInformation); want = 0x50.
func QueryDeviceType(handle windows.Handle) (uint32, error) {
	var info fileFsDeviceInformation
	var iosb windows.IO_STATUS_BLOCK
	r, _, _ := procNtQueryVolumeInformationFile.Call(
		uintptr(handle),
		uintptr(unsafe.Pointer(&iosb)),
		uintptr(unsafe.Pointer(&info)),
		uintptr(unsafe.Sizeof(info)),
		uintptr(fileFsDeviceInformationClass),
	)
	if r != 0 {
		return 0, fmt.Errorf("ntstatus=0x%x", uint32(r))
	}
	return info.DeviceType, nil
}
