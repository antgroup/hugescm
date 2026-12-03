package chrome

// icons.go loads the vendored hugeicons SVGs.
// Do not hand-edit an icon; copy hugeicons/icons/<name>.svg.

import (
	"embed"
	"sync"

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
func IconEl(c *ui.Context, name string, size float32, color ui.Color) ui.Element {
	s := Icon(name)
	if s == nil {
		return ui.Spacer(c).Size(size, size)
	}
	return ui.Icon(c, s).Size(size, size).TextColor(color)
}
