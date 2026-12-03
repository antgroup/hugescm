package crane

// term_alias.go keeps the terminal widget's old unqualified names alive for
// the app while the implementation lives in internal/crane/term. Types and
// constants alias cleanly; functions are re-exported as vars; mutable test
// seams are qualified at use (they must reach the term package's own copy).

import (
	"github.com/antgroup/hugescm/internal/crane/term"
	"github.com/antgroup/hugescm/internal/palette"
)

type (
	// TermView is the terminal shell widget.
	TermView = term.View
	// Look is the shell's appearance contract.
	Look = term.Look
	// Spawn is the PTY construction contract.
	Spawn = term.Spawn
	// History is a shell's persisted display.
	History = term.History
	// Delegate fans a Surface's events into the widget.
	Delegate = term.Delegate
	// Run is one painted text run.
	Run = term.Run
	// ProcKey is the procedural sprite cache key.
	ProcKey = term.ProcKey

	// terminalTheme is the terminal palette.
	terminalTheme = palette.Theme
)

// NewTermView spawns the user's shell and drives it through a VT surface.
func NewTermView(spawn Spawn, look Look, scrollback int, clipboard func() string, setClipboard func(string)) *TermView {
	return term.NewTermView(spawn, look, scrollback, clipboard, setClipboard)
}

// ThemeByName resolves a terminal theme name, falling back to default.
func ThemeByName(name string) palette.Theme { return term.ThemeByName(name) }

// ThemeNames lists the terminal theme names.
func ThemeNames() []string { return term.ThemeNames() }

// Rendering helpers still shared with the app's white-box probes.
var (
	BuildRuns      = term.BuildRuns
	ResolveColorTh = term.ResolveColorTh
	PaletteSpecial = term.PaletteSpecial
)
