package serow

// cli.go parses the command line into a form plan. Flags, not
// subcommands: "serow <dir>" and "serow <file>" keep their positional
// meaning, so a subcommand would steal the first argument.

import (
	"strings"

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
	surfaceDiagnostics
	surfaceEditor
)

// String names a form for messages and window state keys.
func (f surfaceForm) String() string {
	switch f {
	case surfaceTerminal:
		return "terminal"
	case surfaceDiagnostics:
		return "diagnostics"
	case surfaceEditor:
		return "editor"
	}
	return "full"
}

// CLI is the command line. Terminal/Diagnostics/Editor are mutually exclusive
// with kong's xor group.
type CLI struct {
	Version     kong.VersionFlag `name:"version" short:"v" help:"Print version and exit"`
	Path        string           `arg:"" optional:"" help:"Repository directory or file to open"`
	Terminal    bool             `xor:"form" help:"Open the terminal form only"`
	Diagnostics bool             `xor:"form" help:"Open the repository diagnostics only"`
	Editor      bool             `xor:"form" help:"Open the editor form only"`
	NewWindow   bool             `name:"new-window" help:"Open a new in-process window instead of replacing the active window"`
	Shell       string           `help:"Shell executable for the terminal form"`
	Profile     string           `help:"Terminal profile for the terminal form"`
	CWD         string           `help:"Working directory for the terminal form"`
	JSON        bool             `name:"json" help:"Print the diagnostics report and exit (no window)"`
}

// parseCLI parses args without exiting, so tests can drive every case.
// --help and --version still go through kong's own exit path.
func parseCLI(args []string) (*CLI, error) {
	cli := &CLI{}
	k, err := kong.New(cli,
		kong.Name("serow"),
		kong.Description("Serow: a terminal-first workbench with on-demand UI."),
		kong.Vars{"version": version.GetVersionString()},
	)
	if err != nil {
		return nil, err
	}
	if _, err := k.Parse(legacyArgs(args)); err != nil {
		return nil, err
	}
	return cli, nil
}

// legacyArgs maps renamed flags from the pre-serow CLI so existing
// scripts keep working: --doctor was renamed to --diagnostics.
func legacyArgs(args []string) []string {
	out := make([]string, len(args))
	copy(out, args)
	for i, a := range out {
		if a == "--doctor" {
			out[i] = "--diagnostics"
		} else if strings.HasPrefix(a, "--doctor=") {
			out[i] = "--diagnostics" + a[len("--doctor"):]
		}
	}
	return out
}
