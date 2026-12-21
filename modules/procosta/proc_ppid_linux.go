package procosta

import (
	"bytes"
	"errors"
	"os"
	"strconv"
	"strings"
)

// procPPIDs snapshots pid → ppid for every live process with one read of /proc.
func procPPIDs() (map[int]int, error) {
	dir, err := os.Open("/proc")
	if err != nil {
		return nil, err
	}
	names, err := dir.Readdirnames(-1)
	_ = dir.Close()
	if err != nil {
		return nil, err
	}
	m := make(map[int]int, len(names))
	for _, name := range names {
		pid, err := strconv.Atoi(name)
		if err != nil || pid <= 1 {
			continue
		}
		if ppid, ok := ppidOf(pid); ok {
			m[pid] = ppid
		}
	}
	return m, nil
}

// statFields parses the fields after the command name in /proc/<pid>/stat: state, ppid, pgrp, session, ….
func statFields(pid int) ([]string, error) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return nil, err
	}
	i := bytes.LastIndexByte(b, ')')
	if i < 0 {
		return nil, errors.New("proc entry gone")
	}
	return strings.Fields(string(b[i+1:])), nil
}

// ppidOf returns the parent pid of a live process.
func ppidOf(pid int) (int, bool) {
	f, err := statFields(pid)
	if err != nil || len(f) < 2 {
		return 0, false
	}
	ppid, err := strconv.Atoi(f[1])
	if err != nil {
		return 0, false
	}
	return ppid, true
}

// killEdge kills one descendant only if the pid is still parent's child when the kill lands.
func killEdge(pid, parent int) error {
	return killIf(pid, func() bool {
		p, ok := ppidOf(pid)
		return ok && p == parent
	})
}
