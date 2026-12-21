//go:build darwin || linux

package procosta

import "errors"

// killDescendants SIGKILLs every live process whose ancestry still reaches leader; a re-parented orphan needs the caller's cgroup (Linux).
func killDescendants(leader int) (int, error) {
	ppids, err := procPPIDs()
	if err != nil {
		return 0, err
	}
	children := make(map[int][]int, len(ppids))
	for pid, ppid := range ppids {
		children[ppid] = append(children[ppid], pid)
	}
	found := 0
	var errs []error
	queue := []int{leader}
	for len(queue) > 0 {
		var next []int
		for _, parent := range queue {
			for _, pid := range children[parent] {
				found++
				if err := killEdge(pid, parent); err != nil {
					errs = append(errs, err)
				}
				next = append(next, pid)
			}
		}
		queue = next
	}
	return found, errors.Join(errs...)
}
