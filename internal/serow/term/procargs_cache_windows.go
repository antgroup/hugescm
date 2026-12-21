//go:build windows

package term

import "sync"

// procArgCache memoizes pid→argv reads for one process-snapshot generation.
type procArgCache struct {
	mu   sync.Mutex
	gen  uint64
	m    map[uint32][]string
	load func(uint32) []string
}

// newProcArgCache builds an empty cache over the given loader.
func newProcArgCache(load func(uint32) []string) *procArgCache {
	return &procArgCache{m: make(map[uint32][]string), load: load}
}

// reset starts a new generation, dropping every memoized command line.
func (c *procArgCache) reset() {
	c.mu.Lock()
	c.gen++
	clear(c.m)
	c.mu.Unlock()
}

// get returns the memoized argv, loading outside the lock on a miss.
func (c *procArgCache) get(pid uint32) []string {
	c.mu.Lock()
	args, ok := c.m[pid]
	gen := c.gen
	c.mu.Unlock()
	if ok {
		return args
	}
	args = c.load(pid)
	c.mu.Lock()
	if c.gen == gen {
		c.m[pid] = args
	}
	c.mu.Unlock()
	return args
}
