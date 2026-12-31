package procosta

import (
	"strconv"
	"strings"
)

// parseLsofListeners parses `lsof -nP -iTCP -sTCP:LISTEN -F pcn` output for the selected pids.
func parseLsofListeners(data []byte, pids map[int]bool) []ListenPort {
	var out []ListenPort
	pid := 0
	program := ""
	for line := range strings.SplitSeq(string(data), "\n") {
		if len(line) < 2 {
			continue
		}
		value := line[1:]
		switch line[0] {
		case 'p':
			pid, _ = strconv.Atoi(strings.TrimSpace(value))
			program = ""
		case 'c':
			program = strings.TrimSpace(value)
		case 'n':
			if pid == 0 || !pids[pid] {
				continue
			}
			address, port, ok := parseLsofAddress(strings.TrimSpace(value))
			if !ok {
				continue
			}
			out = append(out, ListenPort{Port: port, Address: address, Protocol: "tcp", Pid: pid, Program: program})
		}
	}
	return out
}

func parseLsofAddress(raw string) (string, int, bool) {
	i := strings.LastIndexByte(raw, ':')
	if i <= 0 || i+1 >= len(raw) {
		return "", 0, false
	}
	host := raw[:i]
	port, err := strconv.Atoi(raw[i+1:])
	if err != nil || port <= 0 || port > 65535 {
		return "", 0, false
	}
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	if host == "" || host == "*" {
		host = "0.0.0.0"
	}
	return host, port, true
}
