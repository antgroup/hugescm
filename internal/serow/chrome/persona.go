package chrome

// persona.go loads the tab and pane identity marks: basco's persona art
// (hugeicons' terminal glyphs plus the fish shell's SimpleIcons silhouette).
// They are a separate vault from the hugeicons stroke family in icons/ —
// these assets carry their own fills and provenance.

import (
	"embed"
	"sync"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// PersonaFS is the embedded persona vault (tests walk it).
//
//go:embed persona/*.svg
var PersonaFS embed.FS

// personaCache memoizes the parsed SVGs by slot name.
var personaCache sync.Map // name -> *ui.SVG

// PersonaIcon parses one persona's SVG; a missing file yields nil.
func PersonaIcon(name string) *ui.SVG {
	if s, ok := personaCache.Load(name); ok {
		return s.(*ui.SVG)
	}
	body, err := PersonaFS.ReadFile("persona/" + name + ".svg")
	if err != nil {
		return nil
	}
	s, err := ui.ParseSVG(body)
	if err != nil {
		return nil
	}
	personaCache.Store(name, s)
	return s
}

// PersonaEl builds a sized persona mark in one color.
func PersonaEl(name string, size float32, color style.Color) ui.Element {
	s := PersonaIcon(name)
	if s == nil {
		return ui.Spacer().Style(style.Width(size), style.Height(size))
	}
	return ui.Icon(s).Style(style.Width(size), style.Height(size), style.TextColor(color))
}
