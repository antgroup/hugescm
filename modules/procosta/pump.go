package procosta

import (
	"log/slog"
	"os"
	"strconv"
)

// Sink is the drain Pump feeds child output into; *vt.Surface satisfies it structurally.
type Sink interface {
	Inject(p []byte)
	FlushSync()
}

// lookupPtyTrace reads SEROW_PTY_TRACE, falling back to the pre-serow
// CRANE_PTY_TRACE when the new variable is absent.
func lookupPtyTrace() (string, bool) {
	if v, ok := os.LookupEnv("SEROW_PTY_TRACE"); ok {
		return v, true
	}
	return os.LookupEnv("CRANE_PTY_TRACE")
}

// ptyTrace is the SEROW_PTY_TRACE byte tap: a path appends raw bytes, "stdout" logs quoted chunks; unset disables and errors never surface.
type ptyTrace struct {
	w    *os.File
	path string // "" ⇒ stderr mode
}

func newPtyTrace() *ptyTrace {
	path, ok := lookupPtyTrace()
	if !ok || path == "" {
		return nil
	}
	if path == "stdout" || path == "-" {
		return &ptyTrace{w: os.Stderr}
	}
	// append: several tabs Pump into the same file in one capture session
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		slog.Warn("serow: pty trace unavailable", "path", path, "err", err)
		return nil
	}
	return &ptyTrace{w: f, path: path}
}

// Write captures one drained chunk: quoted for the stderr lane, raw bytes for the file lane.
func (t *ptyTrace) Write(p []byte) {
	if t == nil {
		return
	}
	if t.path == "" {
		slog.Info("serow: pty trace", "n", len(p), "data", strconv.Quote(string(p)))
		return
	}
	_, _ = t.w.Write(p)
}

func (t *ptyTrace) Close() {
	if t == nil || t.path == "" {
		return
	}
	if err := t.w.Close(); err != nil {
		slog.Warn("serow: pty trace close", "err", err)
	}
}

// Drain reads s to EOF and discards the bytes the backend already applied to the injected model.
func Drain(s *Session, done chan<- struct{}) {
	Pump(s, discardSink{}, done)
}

// discardSink keeps Pump's read/trace loop for the model-owned lane without a second parse.
type discardSink struct{}

func (discardSink) Inject([]byte) {}

func (discardSink) FlushSync() {}

// Pump drains s into sink until Read fails, one 64 KiB Inject per read (smaller chunks would serialize each against the frame's lock), then FlushSync.
func Pump(s *Session, sink Sink, done chan<- struct{}) {
	if done != nil {
		defer close(done)
	}
	if s == nil || sink == nil {
		return
	}
	buf := make([]byte, 65536)
	trace := newPtyTrace()
	defer trace.Close()
	const ptyLogEvery = 256
	var reads, total uint64
	for {
		n, err := s.Read(buf)
		if n > 0 {
			trace.Write(buf[:n])
			sink.Inject(buf[:n])
			reads++
			total += uint64(n)
			if reads%ptyLogEvery == 0 {
				slog.Debug("serow: pty read", "reads", reads, "bytes", total, "last_n", n)
			}
		}
		if err != nil {
			sink.FlushSync()
			slog.Info("serow: pty read end", "err", err, "reads", reads, "bytes", total)
			return
		}
	}
}
