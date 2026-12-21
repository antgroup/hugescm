package procosta

import (
	"sync"
	"sync/atomic"
	"testing"
)

// TestProcArgCacheReusesAndResets pins the generation discipline: repeated reads hit the loader once, a snapshot refresh reloads.
func TestProcArgCacheReusesAndResets(t *testing.T) {
	var loads atomic.Int64
	c := newProcArgCache(func(pid uint32) []string {
		loads.Add(1)
		return []string{"argv", string(rune('0' + pid%10))}
	})
	first := c.get(200)
	if len(first) != 2 || first[0] != "argv" {
		t.Fatalf("get(200) = %q", first)
	}
	if got := c.get(200); len(got) != len(first) {
		t.Fatalf("cached get(200) = %q", got)
	}
	if n := loads.Load(); n != 1 {
		t.Fatalf("loads = %d, want 1", n)
	}
	c.reset()
	c.get(200)
	if n := loads.Load(); n != 2 {
		t.Fatalf("post-reset loads = %d, want 2", n)
	}
}

// TestProcArgCacheStaleMissNotWritten pins that a load racing a refresh is not cached.
func TestProcArgCacheStaleMissNotWritten(t *testing.T) {
	var loads atomic.Int64
	var c *procArgCache
	c = newProcArgCache(func(uint32) []string {
		if loads.Add(1) == 1 {
			c.reset()
		}
		return []string{"loaded"}
	})
	c.get(1)
	if n := loads.Load(); n != 1 {
		t.Fatalf("loads = %d, want 1", n)
	}
	c.get(1)
	if n := loads.Load(); n != 2 {
		t.Fatalf("stale miss was cached: loads = %d, want 2", n)
	}
	c.get(1)
	if n := loads.Load(); n != 2 {
		t.Fatalf("fresh miss not cached: loads = %d, want 2", n)
	}
}

// TestProcArgCacheConcurrent pins that concurrent first reads stay race-free.
func TestProcArgCacheConcurrent(t *testing.T) {
	c := newProcArgCache(func(pid uint32) []string { return []string{"p"} })
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for pid := uint32(1); pid <= 100; pid++ {
				if got := c.get(pid); len(got) != 1 {
					t.Errorf("get(%d) = %q", pid, got)
					return
				}
			}
		})
	}
	wg.Wait()
}
