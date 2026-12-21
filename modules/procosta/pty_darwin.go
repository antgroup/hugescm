package procosta

import (
	"bytes"
	"errors"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// openMaster opens a new terminal and returns its master and the slave's path.
func openMaster() (int, string, error) {
	fd, err := openRetry("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC)
	if err != nil {
		return -1, "", err
	}
	var name [128]byte // the size TIOCPTYGNAME encodes
	for _, req := range []struct {
		n   uintptr
		arg unsafe.Pointer
	}{
		{unix.TIOCPTYGRANT, nil},
		{unix.TIOCPTYUNLK, nil},
		{unix.TIOCPTYGNAME, unsafe.Pointer(&name[0])},
	} {
		if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), req.n, uintptr(req.arg)); e != 0 {
			_ = unix.Close(fd)
			return -1, "", e
		}
	}
	i := bytes.IndexByte(name[:], 0)
	if i <= 0 {
		_ = unix.Close(fd)
		return -1, "", errors.New("terminal has no name")
	}
	return fd, string(name[:i]), nil
}

// retryOpen reports whether an open failed with EREDRIVEOPEN, which can reach programs opening /dev/ptmx concurrently.
func retryOpen(err error) bool {
	var e syscall.Errno
	return errors.As(err, &e) && int32(e) == -6
}

// siginfo is the start of siginfo_t.
type siginfo struct {
	signo, errno, code, pid, uid, status int32
	_                                    [128]byte
}

func waitNoReap(pid int) (code, status int32, err error) {
	const (
		pPID    = 1
		wExited = 0x4
		wNoWait = 0x20
	)
	var si siginfo
	for {
		_, _, e := syscall.Syscall6(syscall.SYS_WAITID, pPID, uintptr(pid),
			uintptr(unsafe.Pointer(&si)), wExited|wNoWait, 0, 0)
		if e == 0 {
			return si.code, si.status, nil
		}
		if e != syscall.EINTR {
			return 0, 0, e
		}
	}
}

// killSession kills a session's live processes; membership is read per process because macOS has no session list.
func killSession(sid int) (int, error) {
	const zombie = 5 // SZOMB
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return 0, err
	}
	found := 0
	var errs []error
	for i := range procs {
		pid := int(procs[i].Proc.P_pid)
		if pid <= 1 || procs[i].Proc.P_stat == zombie {
			continue
		}
		if s, err := unix.Getsid(pid); err != nil || s != sid {
			continue
		}
		found++
		if err := unix.Kill(pid, unix.SIGKILL); err != nil && err != unix.ESRCH {
			errs = append(errs, err)
		}
	}
	return found, errors.Join(errs...)
}

type cgroup struct{}

func openCgroup(path string) (*cgroup, error) {
	if path != "" {
		return nil, errors.ErrUnsupported
	}
	return nil, nil
}

func (*cgroup) apply(*syscall.SysProcAttr) {}
func (*cgroup) kill() (int, error)         { return 0, nil }
func (*cgroup) close()                     {}
