package chrome

// fileicons.go paints the Files face's colored file-type glyphs:
// Catppuccin Mocha on dark themes, Latte on light, parsed once per
// (flavor, key) and shown through ui.Image in their own colors.

import (
	"sync"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/icons"
	"github.com/antgroup/hugescm/internal/serow/fileicons"
)

type fileIconDocKey struct {
	flavor fileicons.Flavor
	key    string
}

var fileIconDocs sync.Map // map[fileIconDocKey]*ui.SVG

// FileIconEl resolves a file name to its colored type glyph; unknown
// types fall back to the mono registry slot tinted as before.
func FileIconEl(name string, dark bool, size float32, fallback style.Color) ui.Element {
	flavor := fileicons.Mocha
	if !dark {
		flavor = fileicons.Latte
	}
	if key, ok := fileicons.Icon(name); ok {
		if s := fileIconSVG(key, flavor); s != nil {
			return ui.Image(s).Style(style.Width(size), style.Height(size))
		}
	}
	return IconEl(icons.Slot(name), size, fallback)
}

func fileIconSVG(key string, flavor fileicons.Flavor) *ui.SVG {
	k := fileIconDocKey{flavor: flavor, key: key}
	if v, ok := fileIconDocs.Load(k); ok {
		return v.(*ui.SVG)
	}
	data, ok := fileicons.Asset(key, flavor)
	if !ok {
		return nil
	}
	s, err := ui.ParseSVG(data)
	if err != nil {
		return nil
	}
	fileIconDocs.Store(k, s)
	return s
}
