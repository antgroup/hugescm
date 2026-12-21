//go:build windows

package conosta

import (
	"errors"
	"fmt"
	"io"

	"github.com/antgroup/hugescm/modules/vt/console"
)

// ClearMode selects whether Clear preserves the cursor row.
type ClearMode uint8

const (
	// ClearAll wipes scrollback and the visible buffer and homes the cursor.
	ClearAll ClearMode = iota
	// ClearKeepCursorRow keeps the cursor row (pipeless keeps only its column).
	ClearKeepCursorRow
)

// Session is the ConPTY surface a terminal tab holds (byte stream, Resize, Done, Close), named to avoid the Win64 _PseudoConsole ABI struct; both backends satisfy it.
type Session interface {
	io.Reader
	io.Writer
	io.Closer
	Resize(cols, rows uint16) error
	// Clear wipes scrollback and the visible buffer; ClearKeepCursorRow preserves the cursor row.
	Clear(mode ClearMode) error
	Done() <-chan struct{}
	// PID returns the shell's pid (not the conhost's); 0 if unknown.
	PID() int
	// ExitCode returns the reaped shell exit code after Done(); sidecar reports real codes, pipeless returns 0.
	ExitCode() int
}

// Options configures Open: the hosted process plus backend and logging switches.
type Options struct {
	Command  string
	Dir      string
	Env      []string
	Args     []string
	Cols     uint16
	Rows     uint16
	Pipeless bool // true runs the in-process engine; false spawns a conhost child
	Verbose  bool // true enables wcp.* slog traces
	// Model, when set, is the shared model the pipeless io-loop writes and the API read face projects;
	// the caller must then pull its snapshots instead of parsing the emitted byte stream again.
	Model console.Model
}

// Open creates a ConPTY session for the options; callers own the default-shell policy.
func Open(opts *Options) (Session, error) {
	if opts == nil {
		return nil, errors.New("conosta: nil options")
	}
	if opts.Cols == 0 || opts.Rows == 0 {
		return nil, fmt.Errorf("conosta: zero-size console (%dx%d)", opts.Cols, opts.Rows)
	}
	if opts.Pipeless {
		return newPipelessSession(opts)
	}
	return newSidecarSession(opts)
}

var (
	_ Session      = (*pipelessSession)(nil)
	_ Session      = (*sidecarSession)(nil)
	_ StatsSession = (*pipelessSession)(nil)
)
