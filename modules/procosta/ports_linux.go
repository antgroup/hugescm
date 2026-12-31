//go:build linux

package procosta

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/antgroup/hugescm/modules/strengthen"
)

func sessionListenPorts(shellPID int) ([]ListenPort, error) {
	ppid, err := procPPIDs()
	if err != nil {
		return nil, err
	}
	inodePorts, err := procNetListeners()
	if err != nil {
		return nil, err
	}
	if len(inodePorts) == 0 {
		return nil, nil
	}
	pids := sortedPIDSet(descendantsFromPPID(shellPID, ppid))
	seen := make(map[string]bool, len(inodePorts))
	programs := make(map[int]string)
	var out []ListenPort
	for _, pid := range pids {
		dir := fmt.Sprintf("/proc/%d/fd", pid)
		fds, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, fd := range fds {
			target, err := os.Readlink(filepath.Join(dir, fd.Name()))
			if err != nil {
				continue
			}
			inode, ok := socketInode(target)
			if !ok {
				continue
			}
			port, ok := inodePorts[inode]
			if !ok || seen[inode] {
				continue
			}
			seen[inode] = true
			program, ok := programs[pid]
			if !ok {
				program = procBaseName(strengthen.ProcComm(pid))
				programs[pid] = program
			}
			port.Pid = pid
			port.Program = program
			out = append(out, port)
		}
	}
	return out, nil
}

func socketInode(target string) (string, bool) {
	const prefix = "socket:["
	if !strings.HasPrefix(target, prefix) || !strings.HasSuffix(target, "]") {
		return "", false
	}
	inode := target[len(prefix) : len(target)-1]
	return inode, inode != ""
}

func procNetListeners() (map[string]ListenPort, error) {
	out := make(map[string]ListenPort)
	for _, entry := range []struct {
		path string
		ipv6 bool
	}{
		{"/proc/net/tcp", false},
		{"/proc/net/tcp6", true},
	} {
		data, err := strengthen.ReadFileMax(entry.path, 16<<20)
		if err != nil {
			if os.IsNotExist(err) && entry.ipv6 {
				continue
			}
			return nil, err
		}
		if err := parseProcNetTCP(data, entry.ipv6, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// parseProcNetTCP reads /proc/net/tcp{,6} rows and keeps LISTEN sockets keyed by inode.
func parseProcNetTCP(data []byte, ipv6 bool, out map[string]ListenPort) error {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	first := true
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if first {
			first = false
			continue
		}
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 10 || !strings.EqualFold(fields[3], "0A") {
			continue
		}
		hostHex, portHex, ok := strings.Cut(fields[1], ":")
		if !ok {
			continue
		}
		port, err := strconv.ParseUint(portHex, 16, 16)
		if err != nil {
			continue
		}
		addr, err := parseProcNetAddr(hostHex, ipv6)
		if err != nil {
			continue
		}
		inode := fields[9]
		if inode == "" || inode == "0" {
			continue
		}
		out[inode] = ListenPort{Port: int(port), Address: addr, Protocol: "tcp"}
	}
	return scanner.Err()
}

func parseProcNetAddr(raw string, ipv6 bool) (string, error) {
	b, err := hex.DecodeString(raw)
	if err != nil {
		return "", err
	}
	if !ipv6 && len(b) == net.IPv4len {
		for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
			b[i], b[j] = b[j], b[i]
		}
		return net.IP(b).String(), nil
	}
	if ipv6 && len(b) == net.IPv6len {
		for i := 0; i < len(b); i += 4 {
			b[i], b[i+3] = b[i+3], b[i]
			b[i+1], b[i+2] = b[i+2], b[i+1]
		}
		return net.IP(b).String(), nil
	}
	return "", fmt.Errorf("procosta: invalid proc address %q", raw)
}
