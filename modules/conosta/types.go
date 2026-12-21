//go:build windows

package conosta

import "golang.org/x/sys/windows"

// ConDrv wire types and IOCTL/FXN/error constants, ABI-exact against condrv.h; large structs are handled by pointer, never copied.

// ConDrv IOCTLs: CTL_CODE(FILE_DEVICE_CONSOLE=0x50, Function, Method, FILE_ANY_ACCESS); condrv.h:183-223.
const (
	fileDeviceConsole = 0x00000050
	methodOutDirect   = 2 // METHOD_OUT_DIRECT (condrv.h:184)
	methodNeither     = 3
	fileAnyAccess     = 0
)

// IOCTL codes: (deviceType<<16)|(access<<14)|(function<<2)|method, condrv.h:183-223; untyped for uintptr/uint32 use.
const (
	ioctlReadIO      = (fileDeviceConsole << 16) | (fileAnyAccess << 14) | (1 << 2) | methodOutDirect // IOCTL_CONDRV_READ_IO              = 0x500006
	ioctlCompleteIO  = (fileDeviceConsole << 16) | (fileAnyAccess << 14) | (2 << 2) | methodNeither   // IOCTL_CONDRV_COMPLETE_IO          = 0x50000b
	ioctlReadInput   = (fileDeviceConsole << 16) | (fileAnyAccess << 14) | (3 << 2) | methodNeither   // IOCTL_CONDRV_READ_INPUT           = 0x50000f
	ioctlWriteOutput = (fileDeviceConsole << 16) | (fileAnyAccess << 14) | (4 << 2) | methodNeither   // IOCTL_CONDRV_WRITE_OUTPUT         = 0x500013
	ioctlSetServer   = (fileDeviceConsole << 16) | (fileAnyAccess << 14) | (7 << 2) | methodNeither   // IOCTL_CONDRV_SET_SERVER_INFORMATION = 0x50001f
)

// ConDrv server function codes — CD_IO_DESCRIPTOR::Function (condrv.h:30-39); IoSorter dispatches on these.
const (
	consoleIOConnect      = 0x01
	consoleIODisconnect   = 0x02
	consoleIOCreateObject = 0x03
	consoleIOCloseObject  = 0x04
	consoleIORawWrite     = 0x05
	consoleIORawRead      = 0x06
	consoleIOUserDefined  = 0x07
	consoleIORawFlush     = 0x08
)

// Windows ERROR_* codes; errorPipeNotConnected is THE teardown signal (srvinit.cpp:983), 229 is ERROR_PIPE_LOCAL.
const (
	errorIOPending        = 997 // ERROR_IO_PENDING
	errorPipeNotConnected = 233 // ERROR_PIPE_NOT_CONNECTED
)

// NTSTATUS completion codes as their positive uint32 value (errors are >= 0x80000000); the wire field is 4 bytes either way.
const (
	statusSuccess        uint32 = 0
	statusNotImplemented uint32 = 0xC0000001 // STATUS_UNSUCCESSFUL
)

// luid is a Windows LUID {DWORD LowPart; LONG HighPart}, 8 bytes, passed by value.
type luid struct {
	LowPart  uint32
	HighPart int32
}

// ioStatusBlock mirrors IO_STATUS_BLOCK {NTSTATUS Status; ULONG_PTR Information}; the pad aligns Information to pointer width.
type ioStatusBlock struct {
	Status      uint32
	_           uint32
	Information uintptr
}

// cdIODescriptor is the header of every IO submitted to a ConDrv server (condrv.h:46-54).
type cdIODescriptor struct {
	Identifier luid
	Process    uintptr
	Object     uintptr
	Function   uint32
	InputSize  uint32
	OutputSize uint32
	Reserved   uint32
}

// cdIOBufferDescriptor is {PVOID Data; ULONG Size; ULONG Offset}; METHOD_NEITHER derefs Data at its user-mode address.
type cdIOBufferDescriptor struct {
	Data   uintptr
	Size   uint32
	Offset uint32
}

// cdIOComplete is the IOCTL_CONDRV_COMPLETE_IO block (condrv.h:140-144), always handled by pointer.
type cdIOComplete struct {
	Identifier luid
	IoStatus   ioStatusBlock
	Write      cdIOBufferDescriptor
}

// cdConnectionInformation is returned on CONNECT (condrv.h:100-104); the handles are opaque server-side pointers held in uintptr.
type cdConnectionInformation struct {
	Process windows.Handle
	Input   windows.Handle
	Output  windows.Handle
}

// cdIOOperation is the READ_INPUT / WRITE_OUTPUT payload (condrv.h:146-149).
type cdIOOperation struct {
	Identifier luid
	Buffer     cdIOBufferDescriptor
}

// cdIOServerInformation is {HANDLE InputAvailableEvent} (condrv.h:151-153).
type cdIOServerInformation struct {
	InputAvailableEvent windows.Handle
}

// ioMsg bundles the completion block + descriptor + body the io loop reads/writes (corehost condrv_io.hpp::io_msg); one instance, accessed by pointer.
const ioMsgBodySize = 4096

type ioMsg struct {
	complete   cdIOComplete
	descriptor cdIODescriptor
	body       [ioMsgBodySize]byte
}
