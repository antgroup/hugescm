//go:build windows

package procosta

import (
	"log/slog"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// startProcWatch uses the backend's own watch job, or a fresh watch job for a foreign spawn; it never kills.
func (s *Session) startProcWatch() {
	if src, ok := s.ptmx.(interface{ ProcessEvents() <-chan struct{} }); ok {
		if events := src.ProcessEvents(); events != nil {
			s.procEvents = events
			return
		}
	}
	if s.pid <= 0 {
		return
	}
	events, stop, err := startJobWatch(uint32(s.pid))
	if err != nil {
		slog.Debug("pty: job object watch unavailable; polling only", "pid", s.pid, "err", err)
		return
	}
	s.procEvents = events
	s.procStop = stop
}

func startJobWatch(pid uint32) (chan struct{}, func(), error) {
	proc, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return nil, nil, err
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		windows.CloseHandle(proc)
		return nil, nil, err
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(proc)
		windows.CloseHandle(job)
		return nil, nil, err
	}
	port, err := windows.CreateIoCompletionPort(windows.InvalidHandle, 0, 0, 1)
	if err != nil {
		windows.CloseHandle(proc)
		windows.CloseHandle(job)
		return nil, nil, err
	}
	assoc := jobAssociateCompletionPort{CompletionPort: port}
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectAssociateCompletionPortInformation, uintptr(unsafe.Pointer(&assoc)), uint32(unsafe.Sizeof(assoc))); err != nil {
		windows.CloseHandle(port)
		windows.CloseHandle(proc)
		windows.CloseHandle(job)
		return nil, nil, err
	}
	if err := windows.AssignProcessToJobObject(job, proc); err != nil {
		windows.CloseHandle(port)
		windows.CloseHandle(proc)
		windows.CloseHandle(job)
		return nil, nil, err
	}
	windows.CloseHandle(proc)
	events := make(chan struct{}, 1)
	exited := make(chan struct{})
	go jobEventLoop(port, events, exited)
	var once sync.Once
	// stop is non-blocking; a cleanup goroutine releases port/job once the loop exits
	stop := func() {
		once.Do(func() {
			_ = windows.PostQueuedCompletionStatus(port, jobMsgStop, 0, nil) // Win32 call is best-effort here
			go func() {
				select {
				case <-exited:
				case <-time.After(250 * time.Millisecond):
				}
				windows.CloseHandle(port)
				windows.CloseHandle(job)
			}()
		})
	}
	return events, stop, nil
}

// jobEventLoop invalidates the shared snapshot on birth/exit and returns on stop or port error.
func jobEventLoop(port windows.Handle, events chan struct{}, exited chan struct{}) {
	defer close(exited)
	for {
		var qty uint32
		var key uintptr
		var ov *windows.Overlapped
		if err := windows.GetQueuedCompletionStatus(port, &qty, &key, &ov, windows.INFINITE); err != nil {
			return
		}
		if qty == jobMsgStop {
			return
		}
		switch qty {
		case jobMsgNewProcess, jobMsgExitProcess, jobMsgAbnormalExitProcess:
			invalidateProcessSnapshot()
			select {
			case events <- struct{}{}:
			default:
			}
		}
	}
}
