package procosta

import (
	"bytes"
	"errors"
	"os"
	"strconv"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

func openMaster() (int, string, error) {
	fd, err := openRetry("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC)
	if err != nil {
		return -1, "", err
	}
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err == nil {
		err = unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0)
	}
	if err != nil {
		_ = unix.Close(fd)
		return -1, "", err
	}
	return fd, "/dev/pts/" + strconv.Itoa(n), nil
}

func retryOpen(error) bool { return false }

func waitNoReap(pid int) (code, status int32, err error) {
	var si unix.Siginfo
	for {
		err := unix.Waitid(unix.P_PID, pid, &si, unix.WEXITED|unix.WNOWAIT, nil)
		if err == nil {
			break
		}
		if err != unix.EINTR {
			return 0, 0, err
		}
	}
	// si_pid, si_uid, and si_status follow three ints, padded to pointer size on 64-bit
	off := uintptr(12)
	if unsafe.Sizeof(off) == 8 {
		off = 16
	}
	status = *(*int32)(unsafe.Add(unsafe.Pointer(&si), off+8))
	return si.Code, status, nil
}

func killSession(sid int) (int, error) {
	dir, err := os.Open("/proc")
	if err != nil {
		return 0, err
	}
	names, err := dir.Readdirnames(-1)
	_ = dir.Close()
	if err != nil {
		return 0, err
	}
	found := 0
	var errs []error
	for _, name := range names {
		pid, err := strconv.Atoi(name)
		if err != nil || pid <= 1 || !liveInSession(pid, sid) {
			continue
		}
		found++
		err = killIf(pid, func() bool { return liveInSession(pid, sid) })
		if err != nil {
			errs = append(errs, err)
		}
	}
	return found, errors.Join(errs...)
}

// liveInSession reports whether a process is in a session and not a zombie.
func liveInSession(pid, sid int) bool {
	f, err := statFields(pid)
	if err != nil || len(f) < 4 || f[0][0] == 'Z' || f[0][0] == 'X' || f[0][0] == 'x' {
		return false
	}
	s, err := strconv.Atoi(f[3])
	return err == nil && s == sid
}

// killIf kills a process if cond still holds; a pidfd makes sure the checked and killed processes are the same.
func killIf(pid int, cond func() bool) error {
	fd, err := unix.PidfdOpen(pid, 0)
	if err != nil {
		if err == unix.ESRCH {
			return nil
		}
		// no pidfd support, or it is blocked by a sandbox
		if !cond() {
			return nil
		}
		return ignoreGone(unix.Kill(pid, unix.SIGKILL))
	}
	defer unix.Close(fd) // nolint:errcheck // best-effort cleanup
	if !cond() {
		return nil
	}
	err = unix.PidfdSendSignal(fd, unix.SIGKILL, nil, 0)
	if err == unix.ENOSYS || err == unix.EPERM {
		err = unix.Kill(pid, unix.SIGKILL)
	}
	return ignoreGone(err)
}

func ignoreGone(err error) error {
	if errors.Is(err, unix.ESRCH) {
		return nil
	}
	return err
}

// cgroup is an open cgroup v2 directory. A nil cgroup does nothing.
type cgroup struct {
	dir *os.Root
	fd  *os.File
}

func openCgroup(path string) (*cgroup, error) {
	if path == "" {
		return nil, nil
	}
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return nil, err
	}
	if st.Type != unix.CGROUP2_SUPER_MAGIC {
		return nil, errors.New("not a cgroup v2 directory")
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, cause(err)
	}
	if _, err := root.Stat("cgroup.kill"); err != nil {
		_ = root.Close()
		return nil, errors.Join(errors.ErrUnsupported, errors.New("cgroup.kill is not available"))
	}
	fd, err := root.Open(".")
	if err != nil {
		_ = root.Close()
		return nil, cause(err)
	}
	return &cgroup{dir: root, fd: fd}, nil
}

func (c *cgroup) apply(attr *syscall.SysProcAttr) {
	if c != nil {
		attr.UseCgroupFD = true
		attr.CgroupFD = int(c.fd.Fd())
	}
}

func (c *cgroup) kill() (int, error) {
	if c == nil {
		return 0, nil
	}
	events, err := c.dir.ReadFile("cgroup.events")
	if err != nil {
		return 0, err
	}
	if bytes.Contains(events, []byte("populated 0")) {
		return 0, nil
	}
	return 1, c.dir.WriteFile("cgroup.kill", []byte("1"), 0)
}

func (c *cgroup) close() {
	if c != nil {
		_ = c.fd.Close()
		_ = c.dir.Close()
	}
}
