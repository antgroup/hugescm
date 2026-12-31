package procosta

import (
	"errors"
	"sort"
	"strconv"
)

// ErrPortsUnsupported reports a platform or host where listening-port inspection is unavailable.
var ErrPortsUnsupported = errors.New("procosta: listening ports unsupported")

// ListenPort is one TCP listener owned by a process in a session's process tree.
type ListenPort struct {
	Port     int
	Address  string
	Protocol string
	Pid      int
	Program  string
}

// PortScan is one bounded snapshot of a session's TCP listeners.
type PortScan struct {
	Ports     []ListenPort
	Truncated bool
}

// MaxListenPorts bounds one session's reported listener set.
const MaxListenPorts = 128

// ListenPorts scans the TCP listeners owned by this session's process tree.
func (s *Session) ListenPorts() (PortScan, error) {
	if s == nil || s.pid <= 0 {
		return PortScan{}, nil
	}
	ports, err := sessionListenPorts(s.pid)
	if err != nil {
		return PortScan{}, err
	}
	return normalizePorts(ports), nil
}

func normalizePorts(ports []ListenPort) PortScan {
	seen := make(map[string]struct{}, len(ports))
	out := make([]ListenPort, 0, len(ports))
	for _, port := range ports {
		if port.Port <= 0 || port.Port > 65535 {
			continue
		}
		if port.Protocol == "" {
			port.Protocol = "tcp"
		}
		key := port.Protocol + "|" + port.Address + "|" + strconv.Itoa(port.Port) + "|" + strconv.Itoa(port.Pid)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, port)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Port != out[j].Port {
			return out[i].Port < out[j].Port
		}
		if out[i].Address != out[j].Address {
			return out[i].Address < out[j].Address
		}
		if out[i].Pid != out[j].Pid {
			return out[i].Pid < out[j].Pid
		}
		return out[i].Protocol < out[j].Protocol
	})
	truncated := false
	if len(out) > MaxListenPorts {
		out = out[:MaxListenPorts]
		truncated = true
	}
	return PortScan{Ports: out, Truncated: truncated}
}

func descendantsFromPPID(root int, ppid map[int]int) map[int]bool {
	children := make(map[int][]int, len(ppid))
	for pid, parent := range ppid {
		if pid != parent && parent > 0 {
			children[parent] = append(children[parent], pid)
		}
	}
	return descendantsFromChildren(root, children)
}

func descendantsFromChildren(root int, children map[int][]int) map[int]bool {
	out := map[int]bool{root: true}
	stack := []int{root}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, child := range children[cur] {
			if out[child] {
				continue
			}
			out[child] = true
			stack = append(stack, child)
		}
	}
	return out
}

func sortedPIDSet(set map[int]bool) []int {
	pids := make([]int, 0, len(set))
	for pid := range set {
		pids = append(pids, pid)
	}
	sort.Ints(pids)
	return pids
}
