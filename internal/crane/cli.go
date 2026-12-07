package crane

// cli.go parses the command line into a form plan. Flags, not
// subcommands: "crane <dir>" and "crane <file>" keep their positional
// meaning, so a subcommand would steal the first argument.

import (
	"github.com/antgroup/hugescm/pkg/kong"
	"github.com/antgroup/hugescm/pkg/version"
)

// surfaceForm names the window a launch opens.
type surfaceForm uint8

const (
	// surfaceFull is the complete workbench; the zero value keeps every
	// caller that predates the forms on the full window.
	surfaceFull surfaceForm = iota
	surfaceTerminal
	surfaceDoctor
	surfaceEditor
)

// String names a form for messages and window state keys.
func (f surfaceForm) String() string {
	switch f {
	case surfaceTerminal:
		return "terminal"
	case surfaceDoctor:
		return "doctor"
	case surfaceEditor:
		return "editor"
	}
	return "full"
}

// CLI is the command line. Terminal/Doctor/Editor are mutually exclusive
// with kong's xor group.
type CLI struct {
	Version  kong.VersionFlag `name:"version" short:"v" help:"Print version and exit"`
	Path     string           `arg:"" optional:"" help:"Repository directory or file to open"`
	Terminal bool             `xor:"form" help:"Open the terminal form only"`
	Doctor   bool             `xor:"form" help:"Open the repository doctor only"`
	Editor   bool             `xor:"form" help:"Open the editor form only"`
	Shell    string           `help:"Shell executable for the terminal form"`
	Profile  string           `help:"Terminal profile for the terminal form"`
	Cwd      string           `help:"Working directory for the terminal form"`
	JSON     bool             `name:"json" help:"Print the doctor report and exit (no window)"`
	Quiet    bool             `help:"Suppress the launch line on stderr"`
	Wait     bool             `help:"Block until the form's window closes"`
}

// parseCLI parses args without exiting, so tests can drive every case.
// --help and --version still go through kong's own exit path.
func parseCLI(args []string) (*CLI, error) {
	cli := &CLI{}
	k, err := kong.New(cli,
		kong.Name("crane"),
		kong.Description("Crane: a terminal-first workbench with on-demand UI."),
		kong.Vars{"version": version.GetVersionString()},
	)
	if err != nil {
		return nil, err
	}
	if _, err := k.Parse(args); err != nil {
		return nil, err
	}
	return cli, nil
}
