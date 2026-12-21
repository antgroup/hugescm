package procosta

import "github.com/antgroup/hugescm/modules/vt/console"

// StartOption adjusts one spawn.
type StartOption func(*startOptions)

type startOptions struct {
	// model is written by a pipeless backend in place of the caller parsing its stream.
	model console.Model
}

// WithConsoleModel hands the spawn the caller's terminal model; the pipeless Windows backend then
// writes it directly and the caller drains Read instead of parsing it again.
func WithConsoleModel(m console.Model) StartOption {
	return func(o *startOptions) { o.model = m }
}
