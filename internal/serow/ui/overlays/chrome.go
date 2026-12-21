package overlays

// chrome.go defines the shared rendering and the display rows the
// panels draw. The app builds the rows (matching, filtering, trimming)
// and this package paints them.

import (
	s "github.com/egoist/mygo/style"

	"github.com/antgroup/hugescm/internal/serow/tokens"
)

// Chrome is the app-side rendering every float rides on.
type Chrome struct {
	Theme    tokens.Theme
	Metrics  tokens.Metrics
	MonoFont string
	Scrim    s.Color
}

// Row is one Command Center row: a file path in file mode or a command
// in command mode (ID identifies it, Group titles its section, Key is
// its chord hint).
type Row struct {
	Path  string
	Name  string
	Dir   string
	Hits  []int // matched rune indexes into Path (file) or Name (command)
	ID    string
	Group string
	Key   string
}

// SearchRow is one search result's display line: the app has already
// trimmed it and mapped the matches into rune indexes.
type SearchRow struct {
	Path     string
	Line     int
	Col      int
	Text     string
	Hits     []int
	Location string // the row's right-hand path:line hint
}

// SymbolRow is one Go to Symbol row.
type SymbolRow struct {
	Name     string
	Detail   string
	Kind     string
	Line     int
	Col      int
	Depth    int
	Path     string
	UTF16    bool
	External bool
	Meta     string
}

// The row viewports keep the Command Center's ten-row budget.
const (
	CommandCenterRows = 10
)

// Sync is a branch picker's upstream drift.
type Sync struct {
	Upstream string
	Ahead    int
	Behind   int
	OK       bool
}

// Recent is one repository row: its root and the parent hint the picker
// shows after the name.
type Recent struct {
	Root   string
	Name   string
	Parent string
}
