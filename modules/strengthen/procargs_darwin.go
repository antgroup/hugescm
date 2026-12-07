//go:build darwin

package strengthen

import (
	"bytes"
	"encoding/binary"

	"golang.org/x/sys/unix"
)

// ProcArgv returns a process's argument vector, read from the sysctl
// kern.procargs2 blob (the frontend's rex pane-header makes ssh-host/codex-style
// judgments off argv[0] + interpreter scripts). argv[0] path + NUL padding, then
// the strings. Ported from GoRex internal/rex/proc_darwin.go inspect(). nil on
// any miss (callers degrade to comm-only).
//
// kern.procargs2 layout: [uint32 argc][int8 signal? pad][path][NULs][argv…] —
// per the GoRex parser: skip to NUL (end of the exec path), strip leading NULs,
// then read argc NUL-terminated strings.
func ProcArgv(pid int) []string {
	if pid <= 0 {
		return nil
	}
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil || len(raw) < 5 {
		return nil
	}
	argc := int(binary.LittleEndian.Uint32(raw))
	rest := raw[4:]
	// The executable's path, then NULs up to the arguments.
	if i := bytes.IndexByte(rest, 0); i >= 0 {
		rest = rest[i:]
	}
	for len(rest) > 0 && rest[0] == 0 {
		rest = rest[1:]
	}
	var argv []string
	for len(argv) < argc && len(rest) > 0 {
		i := bytes.IndexByte(rest, 0)
		if i < 0 {
			argv = append(argv, string(rest))
			break
		}
		argv = append(argv, string(rest[:i]))
		rest = rest[i+1:]
	}
	return argv
}
