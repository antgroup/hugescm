//go:build darwin

package strengthen

import (
	"bytes"
	"log/slog"
	"unsafe"

	"github.com/ebitengine/purego"
)

// ProcCwd returns the current working directory of process pid, read live on
// macOS via libproc's proc_pidinfo + PROC_PIDVNODEPATHINFO (the vnode path of
// cwd). Returns "" when libproc is unavailable, the pid is gone, or the read
// doesn't yield an absolute path (a graceful "no inherit" → caller falls back
// to the root [cwd] policy / $HOME). This is the shell-agnostic "inherit the
// active tab's directory" source — no OSC emission required of the shell.
//
// proc_vnodepathinfo = { vnode_info_path pvi_cdir; vnode_info_path pvi_rdir; }
// each vnode_info_path = { vnode_info vi; char vip_path[MAXPATHLEN(1024)]; }.
// cdir.vip_path (the cwd) sits at offset sizeof(vnode_info) within the first
// vnode_info_path. Rather than hard-code sizeof(vnode_info) — which depends on
// the version-dependent struct vnode_attr and has shipped wrong before — we
// DERIVE it from the byte count proc_pidinfo returns:
//   proc_pidinfo writes the WHOLE proc_vnodepathinfo (cdir + rdir; rdir is the
//   root vnode info path, "/" for a non-chrooted process, always present) and
//   returns the number of bytes written n = 2*(sizeof(vnode_info)+1024), so
//   sizeof(vnode_info) = n/2 - 1024 = the cdir.vip_path offset.
// The offset is therefore a function of n, independent of any struct size.

const (
	maxpathlenDarwin        = 1024 // PATH_MAX / MAXPATHLEN on macOS
	procPIDVnodePathInfoFlv = 9    // PROC_PIDVNODEPATHINFO (libproc.h)
)

// bufSize is comfortably larger than sizeof(proc_vnodepathinfo) (sizeof(vnode_info)
// is < ~300, so the struct is < ~3 KB). proc_pidinfo returns the required size
// if the buffer were too small; 8192 leaves a wide margin so it always writes.
const bufSize = 8192

// procPidinfo is libproc's:
//
//	int proc_pidinfo(int pid, int flavor, uint64_t arg,
//	                 void *buffer, int buffersize)
//
// Registered lazily in init(); left nil if libproc can't be opened (graceful
// degradation to "" — mirrors pkg/font/metrics_darwin.go's
// init-guards-leave-it-nil idiom). It is a plain C function writing into a
// caller-supplied buffer (not a struct return), so purego RegisterFunc suffices;
// the purego objc.Send[T] struct-return ABI concerns do not apply.
var procPidinfo func(pid int32, flavor int32, arg uint64, buffer unsafe.Pointer, buffersize int32) int32

func init() {
	lib, err := purego.Dlopen("/usr/lib/libproc.dylib", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		slog.Warn("strengthen: libproc open failed; new-tab cwd-inherit degrades to $HOME", "err", err)
		return
	}
	sym, err := purego.Dlsym(lib, "proc_pidinfo")
	if err != nil || sym == 0 {
		slog.Warn("strengthen: proc_pidinfo symbol not found; new-tab cwd-inherit degrades to $HOME", "err", err)
		return
	}
	purego.RegisterFunc(&procPidinfo, sym)
}

func ProcCwd(pid int) string {
	if pid <= 0 || procPidinfo == nil {
		return ""
	}
	var buf [bufSize]byte
	n := procPidinfo(int32(pid), procPIDVnodePathInfoFlv, 0, unsafe.Pointer(&buf[0]), int32(len(buf)))
	// n > len(buf) means the buffer is too small and proc_pidinfo returned the
	// required size without writing (cannot happen with bufSize=8192). n <= 0 is
	// an outright miss (pid gone / flavor rejected). Either → "" → $HOME.
	if n <= 0 || n > int32(len(buf)) {
		return ""
	}
	// cdir.vip_path offset = sizeof(vnode_info) = n/2 - 1024 (see file header).
	off := int(n)/2 - maxpathlenDarwin
	if off < 0 || off+1 >= len(buf) {
		return ""
	}
	p := buf[off:]
	end := bytes.IndexByte(p, 0)
	if end < 0 {
		end = len(p)
	}
	s := string(p[:end])
	// Sanity: a cwd is an absolute path. A mis-derived offset lands us mid-struct;
	// garbage rarely starts with '/', so this guards a silent wrong cwd (returns ""
	// → caller → $HOME) instead of surfacing a bogus directory.
	if len(s) == 0 || s[0] != '/' {
		return ""
	}
	// Soft cross-check: rdir.vip_path sits at offset n-1024 (sizeof one
	// vnode_info_path past cdir). For a non-chrooted process it is "/". A mismatch
	// is not fatal (a chrooted process still has an absolute rdir), so it does not
	// gate the return — but a hit increases confidence the derivation is right.
	rdirOff := int(n) - maxpathlenDarwin
	if rdirOff > off && rdirOff+1 < len(buf) && buf[rdirOff] != '/' {
		slog.Debug("strengthen: proc_pidinfo rdir not '/' (chrooted?); cdir path kept",
			"pid", pid, "cdir", s, "rdir_byte", buf[rdirOff])
	}
	return s
}
