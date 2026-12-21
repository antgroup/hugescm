package chrome

// icons.go loads the vendored mono SVGs: hugeicons plus the Codicons
// float-pane glyph (see LICENSE-codicons.md).
// Do not hand-edit an icon; copy the source set's <name>.svg.

import (
	"embed"
	"sync"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// IconFS is the embedded icon vault (tests walk it).
//
//go:embed icons/*.svg
var IconFS embed.FS

// iconCache memoizes the parsed SVGs by slot name.
var iconCache sync.Map // name -> *ui.SVG

// Icon parses one slot's SVG; a missing file yields nil.
func Icon(name string) *ui.SVG {
	if s, ok := iconCache.Load(name); ok {
		return s.(*ui.SVG)
	}
	body, err := IconFS.ReadFile("icons/" + name + ".svg")
	if err != nil {
		return nil
	}
	s, err := ui.ParseSVG(body)
	if err != nil {
		return nil
	}
	iconCache.Store(name, s)
	return s
}

// IconEl builds a sized icon element for one slot.
func IconEl(name string, size float32, color style.Color) ui.Element {
	s := Icon(name)
	if s == nil {
		return ui.Spacer().Style(style.Width(size), style.Height(size))
	}
	return ui.Icon(s).Style(style.Width(size), style.Height(size), style.TextColor(color))
}

// IconElBound is IconEl with a tint a binding follows, for a color that
// changes while the element stays made.
func IconElBound(name string, size float32, color func() style.Color) ui.Element {
	s := Icon(name)
	if s == nil {
		return ui.Spacer().Style(style.Width(size), style.Height(size))
	}
	return ui.Icon(s).Style(style.Width(size), style.Height(size), style.TextColor(color))
}
