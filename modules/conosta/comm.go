//go:build windows

package conosta

import (
	"errors"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// deviceComm is the IOCTL transport to a ConDrv server (= conhost IDeviceComm); its only impl is conDrvComm (= ConDrvDeviceComm).
type deviceComm interface {
	// readIO submits IOCTL_CONDRV_READ_IO with prev's completion piggy-backed as lpInBuffer; prev may point into the other buffer.
	readIO(prev *cdIOComplete, msg *ioMsg) (readResult, error)
	// completeIO submits IOCTL_CONDRV_COMPLETE_IO for a prepared completion block.
	completeIO(comp *cdIOComplete) error
	// readInput fetches a payload that overflowed the 4 KB ioMsg body (IOCTL_CONDRV_READ_INPUT, condrv.h:189).
	readInput(op *cdIOOperation) error
	// writeOutput is IOCTL_CONDRV_WRITE_OUTPUT (condrv.h:192).
	writeOutput(op *cdIOOperation) error
	// setServerInfo registers the InputAvailableEvent (IOCTL_CONDRV_SET_SERVER_INFORMATION, condrv.h:201).
	setServerInfo(info *cdIOServerInformation) error
}

// conDrvComm is conhost's ConDrvDeviceComm: a synchronous DeviceIoControl wrapper over the \Device\ConDrv\Server handle.
type conDrvComm struct {
	server windows.Handle
}

func newConDrvComm(server windows.Handle) *conDrvComm {
	return &conDrvComm{server: server}
}

// readResult is one IOCTL_READ_IO outcome (ConsoleIoThread, srvinit.cpp:952): message, client gone, or transient retry.
type readResult uint8

const (
	readGotMessage   readResult = iota // dispatch the descriptor
	readDisconnected                   // client gone — tear down
	readRetry                          // transient IOCTL error — log + continue
)

// errnoNumber extracts the Windows ERROR_* number from a syscall.Errno, or -1.
func errnoNumber(err error) int {
	if errno, ok := errors.AsType[syscall.Errno](err); ok {
		return int(uint32(errno))
	}
	return -1
}

// readIO mirrors ConDrvDeviceComm::ReadIo + corehost read_io_try's prev_comp piggy-back: prev travels as lpInBuffer.
func (c *conDrvComm) readIO(prev *cdIOComplete, msg *ioMsg) (readResult, error) {
	// prev.Write.Data may point into the other buffer, which stays valid while the kernel copies the reply.
	var inBuf *byte
	var inLen uint32
	if prev != nil {
		inBuf = (*byte)(unsafe.Pointer(prev))
		inLen = uint32(unsafe.Sizeof(cdIOComplete{}))
	}
	msg.descriptor = cdIODescriptor{}
	const outLen = unsafe.Sizeof(cdIODescriptor{}) + ioMsgBodySize
	var returned uint32
	e := windows.DeviceIoControl(
		windows.Handle(c.server), ioctlReadIO,
		inBuf, inLen,
		(*byte)(unsafe.Pointer(&msg.descriptor)), uint32(outLen),
		&returned, nil,
	)
	if e == nil {
		return readGotMessage, nil
	}
	errno, _ := errors.AsType[syscall.Errno](e)
	switch uint32(errno) {
	case errorIOPending:
		// ERROR_IO_PENDING is success: a possibly-empty message is in the out buffer (ConDrvDeviceComm.cpp:51).
		_, _ = windows.WaitForSingleObject(windows.Handle(c.server), 0)
		return readGotMessage, nil
	case errorPipeNotConnected:
		// ERROR_PIPE_NOT_CONNECTED is the one failure that ends the loop (srvinit.cpp:983-989).
		return readDisconnected, nil
	}
	// Every other IOCTL error is logged and retried (conhost LOG_HR_MSG + continue).
	return readRetry, e
}

// completeIO submits IOCTL_CONDRV_COMPLETE_IO; METHOD_NEITHER: the kernel derefs comp (and comp.Write.Data) during this synchronous call.
func (c *conDrvComm) completeIO(comp *cdIOComplete) error {
	var returned uint32
	return windows.DeviceIoControl(c.server, ioctlCompleteIO, (*byte)(unsafe.Pointer(comp)), uint32(unsafe.Sizeof(cdIOComplete{})), nil, 0, &returned, nil)
}

// readInput issues IOCTL_CONDRV_READ_INPUT; METHOD_NEITHER: the kernel derefs op.Buffer.Data during this synchronous call.
func (c *conDrvComm) readInput(op *cdIOOperation) error {
	var returned uint32
	return windows.DeviceIoControl(c.server, ioctlReadInput, (*byte)(unsafe.Pointer(op)), uint32(unsafe.Sizeof(cdIOOperation{})), nil, 0, &returned, nil)
}

// writeOutput is IOCTL_CONDRV_WRITE_OUTPUT (ConDrvDeviceComm.cpp:95), used for reply tails over 4 KB.
func (c *conDrvComm) writeOutput(op *cdIOOperation) error {
	var returned uint32
	return windows.DeviceIoControl(
		windows.Handle(c.server),
		ioctlWriteOutput, // = 0x500013, condrv.h:192
		(*byte)(unsafe.Pointer(op)), uint32(unsafe.Sizeof(cdIOOperation{})),
		nil, 0,
		&returned, nil,
	)
}

// setServerInfo registers event as the InputAvailableEvent (ConDrvDeviceComm.cpp:23, srvinit.cpp:335-339); rejects are best-effort and logged by the caller.
func (c *conDrvComm) setServerInfo(info *cdIOServerInformation) error {
	if info == nil {
		return errors.New("conosta: setServerInfo: nil info")
	}
	var returned uint32
	return windows.DeviceIoControl(
		windows.Handle(c.server), ioctlSetServer,
		(*byte)(unsafe.Pointer(info)), uint32(unsafe.Sizeof(cdIOServerInformation{})),
		nil, 0,
		&returned, nil,
	)
}
