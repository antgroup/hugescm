package procosta

import "github.com/antgroup/hugescm/modules/vt/console"

// StartOption adjusts one spawn.
type StartOption func(*startOptions)

type startOptions struct {
	// model is written by a pipeless backend in place of the caller parsing its stream.
	model console.Model
	// token preselects the session id so the caller can inject it into the child's environment.
	token string
	// shellDir is the integration script directory; empty leaves shell startup untouched.
	shellDir string
}

// WithToken preselects the session id; empty keeps NewToken's random id.
func WithToken(id string) StartOption {
	return func(o *startOptions) { o.token = id }
}

// WithShellIntegration injects the shell integration scripts installed in dir into supported shells.
func WithShellIntegration(dir string) StartOption {
	return func(o *startOptions) { o.shellDir = dir }
}

// WithConsoleModel hands the spawn the caller's terminal model; the pipeless Windows backend then
// writes it directly and the caller drains Read instead of parsing it again.
func WithConsoleModel(m console.Model) StartOption {
	return func(o *startOptions) { o.model = m }
}
