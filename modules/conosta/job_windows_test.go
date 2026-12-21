//go:build windows

package conosta

import (
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// TestSessionJobFlags pins the watch-job policy: no kill-on-close, breakaway allowed.
func TestSessionJobFlags(t *testing.T) {
	job, err := newSessionJob()
	if err != nil {
		t.Fatalf("newSessionJob: %v", err)
	}
	defer job.close()
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	if err := windows.QueryInformationJobObject(job.handle, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil); err != nil {
		t.Fatalf("QueryInformationJobObject: %v", err)
	}
	flags := info.BasicLimitInformation.LimitFlags
	if flags&windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK == 0 {
		t.Fatalf("limit flags %#x lack BREAKAWAY_OK", flags)
	}
	if flags&windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE != 0 {
		t.Fatalf("limit flags %#x set KILL_ON_JOB_CLOSE; tab close must leave background children", flags)
	}
}

// TestPipelessShellJoinsJob proves the pipeless session owns a watch job containing the shell pid.
func TestPipelessShellJoinsJob(t *testing.T) {
	c := shellCandidates(t)[0]
	pc, err := Open(&Options{Command: c.path, Args: c.args, Cols: 80, Rows: 24, Pipeless: true})
	if err != nil {
		t.Fatalf("Open(pipeless) %q: %v", c.label(), err)
	}
	defer func() { _ = pc.Close() }()
	ps, ok := pc.(*pipelessSession)
	if !ok {
		t.Fatalf("Open(pipeless) returned %T", pc)
	}
	if ps.job == nil {
		t.Fatal("pipeless session has no watch job (newSessionJob failed at Open)")
	}
	if ps.ProcessEvents() == nil {
		t.Fatal("pipeless session exposes no process events")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if pids := jobProcessIDs(t, ps.job.handle); containsPID(pids, uint32(ps.PID())) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("shell pid %d absent from watch job", ps.PID())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestSessionJobEventsClose proves Close stops the watcher and closes its channel.
func TestSessionJobEventsClose(t *testing.T) {
	c := shellCandidates(t)[0]
	pc, err := Open(&Options{Command: c.path, Args: c.args, Cols: 80, Rows: 24, Pipeless: true})
	if err != nil {
		t.Fatalf("Open(pipeless) %q: %v", c.label(), err)
	}
	ps := pc.(*pipelessSession)
	events := ps.ProcessEvents()
	if events == nil {
		t.Fatal("no process events channel")
	}
	if err := pc.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	deadline := time.After(2 * time.Second)
	for {
		select {
		case _, ok := <-events:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("process events channel still open after Close")
		}
	}
}

// jobBasicProcessIDList mirrors JOBOBJECT_BASIC_PROCESS_ID_LIST.
type jobBasicProcessIDList struct {
	NumberOfAssignedProcesses uint32
	NumberOfProcessIDsInList  uint32
	ProcessIDList             [256]uintptr
}

// jobProcessIDs returns the processes currently assigned to job.
func jobProcessIDs(t *testing.T, job windows.Handle) []uintptr {
	t.Helper()
	var list jobBasicProcessIDList
	if err := windows.QueryInformationJobObject(job, windows.JobObjectBasicProcessIdList,
		uintptr(unsafe.Pointer(&list)), uint32(unsafe.Sizeof(list)), nil); err != nil {
		t.Fatalf("QueryInformationJobObject(pid list): %v", err)
	}
	return list.ProcessIDList[:list.NumberOfProcessIDsInList]
}

// containsPID reports whether pid is in pids.
func containsPID(pids []uintptr, pid uint32) bool {
	for _, p := range pids {
		if uint32(p) == pid {
			return true
		}
	}
	return false
}
