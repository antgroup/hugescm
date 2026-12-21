package procosta

// SessionPort is the transport-agnostic session surface the basco server/ws glue consumes.
type SessionPort interface {
	// ID is the session capability token (the Manager-map key).
	ID() string
	// Cols/Rows report the current (last-resized) grid.
	Cols() uint16
	Rows() uint16
	// Title is the spawn-time default tab title ("" = frontend keeps its placeholder).
	Title() string
	Read(p []byte) (int, error)
	Write(p []byte) (int, error)
	Close() error
	Done() <-chan struct{}
	// Resize updates the grid; cellW/cellH are per-cell device pixels (0/0 = none; a remote lane sends only cols/rows).
	Resize(cols, rows, cellW, cellH uint16) error
	// Inspect returns the pane-header snapshot; a lane without a foreground process returns Available=false.
	Inspect() InspectInfo
}
