//go:build windows

package procosta

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// Job completion messages the terminal cares about; the pid rides in the completion value.
const (
	jobMsgNewProcess          = 6
	jobMsgExitProcess         = 7
	jobMsgAbnormalExitProcess = 8
	jobMsgStop                = 0xFFFFFFFF
)

// jobAssociateCompletionPort mirrors JOBOBJECT_ASSOCIATE_COMPLETION_PORT; x/sys does not define it.
type jobAssociateCompletionPort struct {
	CompletionKey  uintptr
	CompletionPort windows.Handle
}

// startEvents associates the job with an IO completion port and starts the event loop.
func (t *terminal) startEvents() error {
	port, err := windows.CreateIoCompletionPort(windows.InvalidHandle, 0, 0, 0)
	if err != nil {
		return err
	}
	t.port = port
	assoc := jobAssociateCompletionPort{CompletionPort: port}
	if _, err := windows.SetInformationJobObject(t.job, windows.JobObjectAssociateCompletionPortInformation,
		uintptr(unsafe.Pointer(&assoc)), uint32(unsafe.Sizeof(assoc))); err != nil {
		windows.CloseHandle(port)
		t.port = 0
		return err
	}
	go t.eventLoop()
	return nil
}

// eventLoop translates job completion messages into proc events; sends coalesce by drop.
func (t *terminal) eventLoop() {
	defer close(t.eventsDone)
	var code uint32
	var key uintptr
	var overlapped *windows.Overlapped
	for {
		err := windows.GetQueuedCompletionStatus(t.port, &code, &key, &overlapped, windows.INFINITE)
		if err != nil {
			return
		}
		if code == jobMsgStop {
			return
		}
		pid := int(uint32(key))
		switch code {
		case jobMsgNewProcess:
			t.pushEvent(ProcEvent{Pid: pid, Kind: ProcSpawned})
		case jobMsgExitProcess, jobMsgAbnormalExitProcess:
			t.pushEvent(ProcEvent{Pid: pid, Kind: ProcExited})
		}
	}
}

// pushEvent delivers one event, dropping it when the queue is full.
func (t *terminal) pushEvent(e ProcEvent) {
	select {
	case t.events <- e:
	default:
	}
}

// stopEvents shuts the event loop down and joins it.
func (t *terminal) stopEvents() {
	if t.port == 0 {
		return
	}
	windows.PostQueuedCompletionStatus(t.port, jobMsgStop, 0, nil)
	<-t.eventsDone
	windows.CloseHandle(t.port)
	t.port = 0
}
