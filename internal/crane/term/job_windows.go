//go:build windows

package term

// job_windows.go accelerates foreground identity on Windows: the shell is
// bound to a Job Object whose process events (new child, exit, abnormal
// exit) invalidate the shared process snapshot and nudge the persona beat.
// A failed job setup is silent — the 400ms beat keeps polling.

import (
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	jobMsgNewProcess          = 6
	jobMsgExitProcess         = 7
	jobMsgAbnormalExitProcess = 8
	jobStopSentinel           = 0xFFFFFFFF
)

// jobAssociateCompletionPort mirrors JOBOBJECT_ASSOCIATE_COMPLETION_PORT
// (winnt.h field order).
type jobAssociateCompletionPort struct {
	CompletionKey  uintptr
	CompletionPort windows.Handle
}

// startProcWatch binds the shell to a job object whose process events feed
// p.procEvents; failures leave the watcher absent.
func (p *PTY) startProcWatch(pid int) {
	if pid <= 0 {
		return
	}
	events, stop, err := startJobWatch(uint32(pid))
	if err != nil {
		// Silent fallback to the 400ms poll; the debug line is the only
		// trace a real machine leaves when the job lane degrades.
		debugLog("job watch unavailable for pid %d: %v (polling only)", pid, err)
		return
	}
	p.procEvents = events
	p.procStop = stop
}

// stopProcWatch tears the watcher down; safe when none started.
func (p *PTY) stopProcWatch() {
	if p.procStop != nil {
		p.procStop()
		p.procStop = nil
	}
}

// ProcessEvents returns hints that the process tree changed; nil = poll only.
func (p *PTY) ProcessEvents() <-chan struct{} { return p.procEvents }

// startJobWatch creates the job + completion port, assigns pid, and starts
// the event loop.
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
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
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
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectAssociateCompletionPortInformation,
		uintptr(unsafe.Pointer(&assoc)), uint32(unsafe.Sizeof(assoc))); err != nil {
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
	// stop is non-blocking; a cleanup goroutine releases the port/job
	// handles once the loop exits.
	stop := func() {
		once.Do(func() {
			_ = windows.PostQueuedCompletionStatus(port, jobStopSentinel, 0, nil)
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

// jobEventLoop invalidates the shared snapshot on birth/exit and returns on
// stop or port error.
func jobEventLoop(port windows.Handle, events chan struct{}, exited chan struct{}) {
	defer close(exited)
	for {
		var qty uint32
		var key uintptr
		var ov *windows.Overlapped
		if err := windows.GetQueuedCompletionStatus(port, &qty, &key, &ov, windows.INFINITE); err != nil {
			return
		}
		if qty == jobStopSentinel {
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
