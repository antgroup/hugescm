//go:build linux

package strengthen

import (
	"bytes"
	"os"
	"strconv"
	"strings"
)

// groupProcsFor has no Linux equivalent; ok=false keeps the /proc full scan.
func groupProcsFor(pgid int) ([]groupProc, bool) { return nil, false }

// scanGroupProcs reads /proc/<pid>/stat for every numeric pid entry.
func scanGroupProcs() []groupProc {
	es, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	procs := make([]groupProc, 0, len(es))
	for _, e := range es {
		n := e.Name()
		if !e.IsDir() || n[0] < '0' || n[0] > '9' {
			continue
		}
		b, err := os.ReadFile("/proc/" + n + "/stat")
		if err != nil {
			continue
		}
		pid, ppid, pgrp, start, zombie, ok := parseProcStatRow(b)
		if !ok {
			continue
		}
		procs = append(procs, groupProc{pid: pid, ppid: ppid, pgid: pgrp, start: start, zombie: zombie})
	}
	return procs
}

// parseProcStatRow extracts (pid, ppid, pgrp, starttime, zombie) from /proc/<pid>/stat.
// comm (field 2) may carry spaces and parens, so fields split after the LAST ')'.
func parseProcStatRow(b []byte) (pid, ppid, pgrp int, start int64, zombie, ok bool) {
	pid, fields, ok := splitProcStat(b)
	if !ok || len(fields) < 20 {
		return 0, 0, 0, 0, false, false
	}
	ppid, err := strconv.Atoi(fields[1])
	if err != nil {
		return 0, 0, 0, 0, false, false
	}
	pgrp, err = strconv.Atoi(fields[2])
	if err != nil {
		return 0, 0, 0, 0, false, false
	}
	start, err = strconv.ParseInt(fields[19], 10, 64)
	if err != nil {
		return 0, 0, 0, 0, false, false
	}
	return pid, ppid, pgrp, start, fields[0] == "Z", true
}

// parseProcStat extracts (pid, pgrp, starttime) from a /proc/<pid>/stat body.
func parseProcStat(b []byte) (pid, pgrp int, start int64, ok bool) {
	pid, _, pgrp, start, _, ok = parseProcStatRow(b)
	return
}

// splitProcStat returns the pid and the whitespace fields after comm.
func splitProcStat(b []byte) (int, []string, bool) {
	l := bytes.IndexByte(b, '(')
	r := bytes.LastIndexByte(b, ')')
	if l <= 0 || r < l {
		return 0, nil, false
	}
	pid, err := strconv.Atoi(string(bytes.TrimSpace(b[:l])))
	if err != nil {
		return 0, nil, false
	}
	return pid, strings.Fields(string(b[r+1:])), true
}
