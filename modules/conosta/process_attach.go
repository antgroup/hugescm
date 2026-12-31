package conosta

import (
	"slices"
	"sync"
)

// attachList backs GetConsoleProcessList/reapProcessList: real client pids beside the granted Process values that route io.

// processEntry is one attached client: real pid + granted Process value (0 until CONNECT) + console process group.
type processEntry struct {
	granted uintptr
	pid     uint32
	group   uint32
}

// attachList is the fixed-capacity table (cap 64, newest appended); mu guards cross-goroutine snapshots (teardown reads it while the io-loop runs).
type attachList struct {
	mu      sync.Mutex
	entries [64]processEntry
	count   int
}

// seed records the shell's own pid before its CONNECT and never overwrites an already-granted entry.
func (l *attachList) seed(pid uint32) {
	l.add(0, pid, pid)
}

// add records a CONNECTING client idempotently under either seed/CONNECT arrival order; new pids beyond the cap drop.
func (l *attachList) add(granted uintptr, pid, group uint32) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if group == 0 {
		group = pid
	}
	for i := 0; i < l.count; i++ {
		e := &l.entries[i]
		switch {
		case granted != 0 && e.granted == granted: // re-CONNECT keeps one entry
			e.pid = pid
			e.group = group
			return
		case granted != 0 && e.granted == 0 && e.pid == pid: // adopt the seed
			e.granted = granted
			e.group = group
			return
		case granted == 0 && e.pid == pid: // seed sees a live entry (granted or not)
			return
		}
	}
	if l.count < len(l.entries) {
		l.entries[l.count] = processEntry{granted: granted, pid: pid, group: group}
		l.count++
	}
}

// removeByGranted drops the client whose granted Process value matches; not-found is a no-op and the array stays compact.
func (l *attachList) removeByGranted(granted uintptr) (pid uint32, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := 0; i < l.count; i++ {
		if l.entries[i].granted == granted {
			pid = l.entries[i].pid
			copy(l.entries[i:], l.entries[i+1:l.count])
			l.count--
			l.entries[l.count] = processEntry{}
			return pid, true
		}
	}
	return 0, false
}

// pids returns dedup'd client pids in attach order; GetConsoleProcessList reverses for newest-first.
func (l *attachList) pids() []uint32 {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]uint32, 0, l.count)
	for i := 0; i < l.count; i++ {
		pid := l.entries[i].pid
		if !slices.Contains(out, pid) {
			out = append(out, pid)
		}
	}
	return out
}

// pidsInGroup returns the processes of one console process group (0 = every attached client), dedup'd.
func (l *attachList) pidsInGroup(group uint32) []uint32 {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]uint32, 0, l.count)
	for i := 0; i < l.count; i++ {
		e := l.entries[i]
		if group != 0 && e.group != group {
			continue
		}
		if !slices.Contains(out, e.pid) {
			out = append(out, e.pid)
		}
	}
	return out
}

// hasGroup reports whether any attached client belongs to group.
func (l *attachList) hasGroup(group uint32) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := 0; i < l.count; i++ {
		if l.entries[i].group == group {
			return true
		}
	}
	return false
}

// activeCount reports attached clients for trace/logging.
//
//nolint:unused // referenced by build-tagged or assembly code
func (l *attachList) activeCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.count
}
