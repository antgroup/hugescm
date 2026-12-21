//go:build windows

package conosta

import (
	"log/slog"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Job completion messages (JOB_OBJECT_MSG_*) and the struct x/sys omits.
const (
	jobMsgNewProcess          = 6
	jobMsgExitProcess         = 7
	jobMsgAbnormalExitProcess = 8
	jobMsgStop                = 0xFFFFFFFF
)

type jobAssociateCompletionPort struct {
	CompletionKey  uintptr
	CompletionPort windows.Handle
}

// sessionJob is the per-session watch job; it never kills, so Close leaves background children running (Windows Terminal semantics).
type sessionJob struct {
	handle windows.Handle
	port   windows.Handle
	events chan struct{}
	done   chan struct{}
	once   sync.Once
}

func newSessionJob() (*sessionJob, error) {
	handle, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	// An inherited job handle would keep the job alive past this process.
	if err := windows.SetHandleInformation(handle, windows.HANDLE_FLAG_INHERIT, 0); err != nil {
		_ = windows.CloseHandle(handle)
		return nil, err
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	// BREAKAWAY_OK lets explicit CREATE_BREAKAWAY_FROM_JOB launches escape; ordinary children stay in the job.
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK
	if _, err := windows.SetInformationJobObject(handle, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		_ = windows.CloseHandle(handle)
		return nil, err
	}
	port, err := windows.CreateIoCompletionPort(windows.InvalidHandle, 0, 0, 1)
	if err != nil {
		_ = windows.CloseHandle(handle)
		return nil, err
	}
	assoc := jobAssociateCompletionPort{CompletionPort: port}
	if _, err := windows.SetInformationJobObject(handle, windows.JobObjectAssociateCompletionPortInformation,
		uintptr(unsafe.Pointer(&assoc)), uint32(unsafe.Sizeof(assoc))); err != nil {
		_ = windows.CloseHandle(port)
		_ = windows.CloseHandle(handle)
		return nil, err
	}
	j := &sessionJob{
		handle: handle,
		port:   port,
		events: make(chan struct{}, 1),
		done:   make(chan struct{}),
	}
	go j.run()
	return j, nil
}

func (j *sessionJob) run() {
	defer close(j.done)
	defer close(j.events)
	for {
		var code uint32
		var key uintptr
		var ov *windows.Overlapped
		if err := windows.GetQueuedCompletionStatus(j.port, &code, &key, &ov, windows.INFINITE); err != nil {
			return
		}
		if code == jobMsgStop {
			return
		}
		switch code {
		case jobMsgNewProcess, jobMsgExitProcess, jobMsgAbnormalExitProcess:
			select {
			case j.events <- struct{}{}:
			default:
			}
		}
	}
}

func (j *sessionJob) close() {
	j.once.Do(func() {
		_ = windows.PostQueuedCompletionStatus(j.port, jobMsgStop, 0, nil)
		<-j.done
		// Detach the port so a surviving background child does not keep it alive.
		var zero jobAssociateCompletionPort
		_, _ = windows.SetInformationJobObject(j.handle, windows.JobObjectAssociateCompletionPortInformation,
			uintptr(unsafe.Pointer(&zero)), uint32(unsafe.Sizeof(zero)))
		_ = windows.CloseHandle(j.port)
		_ = windows.CloseHandle(j.handle)
	})
}

// assignToJob adds the suspended shell to the job before it can fork, then resumes it; an MSIX app-execution alias is skipped (it already lives in the app-model job, so Windows refuses the nesting — events fall back to polling), a failed assign is reported, a failed resume is fatal.
func assignToJob(job *sessionJob, pi *windows.ProcessInformation, shell string) (assigned bool, err error) {
	if job != nil {
		if link, ok := AppExecLink(shell); ok {
			slog.Info("conosta: app-execution-alias shell; process events fall back to polling",
				"shell", shell, "package", link.PackageFamily, "entry", link.EntryPoint)
		} else if aerr := windows.AssignProcessToJobObject(job.handle, pi.Process); aerr != nil {
			slog.Warn("conosta: job assign failed; process events fall back", "pid", pi.ProcessId, "err", aerr)
		} else {
			assigned = true
		}
	}
	_, err = windows.ResumeThread(pi.Thread)
	return assigned, err
}
