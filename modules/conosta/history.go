package conosta

import "github.com/antgroup/hugescm/modules/vt/console"

// HistoryLine is one console row that scrolled off the top, with its line flags and OSC 133 exit code.
type HistoryLine struct {
	Cells    []console.Cell
	Flags    console.LineFlag
	ExitCode int
}

// HistorySession is implemented by backends that retain console-side scrollback (pipeless projects the model's; sidecar conhost owns its own).
type HistorySession interface {
	// History returns a snapshot of the scrollback, oldest line first.
	History() []HistoryLine
	// HistoryLen returns the current scrollback line count.
	HistoryLen() int
}

// defaultHistoryLines caps engine scrollback; the terminal frontend keeps its own larger copy.
//
//nolint:unused // referenced by build-tagged or assembly code
const defaultHistoryLines = 1000
