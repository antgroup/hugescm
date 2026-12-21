package conosta

import "sync/atomic"

// outputStats counts the pipeless output path: shell bytes in, emitted bytes out, and pre-spawn bytes.
type outputStats struct {
	shellBytes atomic.Uint64
	emitted    atomic.Uint64
	preSpawn   atomic.Uint64
}

// OutputStats is a snapshot of the pipeless output path; counters are safe to poll while the session runs.
type OutputStats struct {
	ShellBytes   uint64
	EmittedBytes uint64
	PreSpawn     uint64
}

// StatsSession is implemented by the pipeless backend; the sidecar owns no in-process engine.
type StatsSession interface {
	OutputStats() OutputStats
}

func (s *outputStats) snapshot() OutputStats {
	return OutputStats{
		ShellBytes:   s.shellBytes.Load(),
		EmittedBytes: s.emitted.Load(),
		PreSpawn:     s.preSpawn.Load(),
	}
}
