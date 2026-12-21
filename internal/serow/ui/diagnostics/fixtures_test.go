package diagnostics

import (
	s "github.com/egoist/mygo/style"

	"github.com/antgroup/hugescm/internal/serow/bubble"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/tokens"
)

// testTheme is the two appearances' voices the label rules read. Only
// the fields the faces touch are populated.
func testTheme(dark bool) tokens.Theme {
	if dark {
		return tokens.Theme{
			Ink:    s.Hex("#E7EAEE"),
			Muted:  s.Hex("#A5ADB8"),
			Faint:  s.Hex("#7C8592"),
			Sunken: s.Hex("#1A1E24"),
			Dark:   true,
		}
	}
	return tokens.Theme{
		Ink:    s.Hex("#1A2028"),
		Muted:  s.Hex("#5C6876"),
		Faint:  s.Hex("#66717E"),
		Sunken: s.Hex("#EEF2F6"),
	}
}

// testMapTheme derives the bubble palette the app injects through
// Chrome.MapTheme.
func testMapTheme(dark bool) bubble.Theme {
	l, c := 0.72, 0.09
	if !dark {
		l, c = 0.79, 0.07
	}
	tk := testTheme(dark)
	return bubble.Theme{
		Families: []bubble.OKColor{
			{L: l, C: c, H: 250},
			{L: l, C: c, H: 220},
			{L: l, C: c - 0.01, H: 180},
			{L: l, C: c, H: 280},
			{L: l, C: c - 0.02, H: 300},
		},
		Hidden: bubble.OKColorFromRGB(tk.Muted.R, tk.Muted.G, tk.Muted.B),
		Small:  bubble.OKColorFromRGB(tk.Faint.R, tk.Faint.G, tk.Faint.B),
	}
}

// mapTree is a small map fixture with families and hidden cells.
func mapTree() *git.DiagnosticMapNode {
	const mb = 1 << 20
	return &git.DiagnosticMapNode{
		Name:  "zeta-fixture",
		Path:  "",
		Bytes: 346 * mb,
		Children: []*git.DiagnosticMapNode{
			{
				Name:  "assets",
				Path:  "assets",
				Bytes: 146 * mb,
				Files: []*git.DiagnosticMapFile{
					{Name: "video.mp4", Path: "assets/video.mp4", Size: 96 * mb},
					{Name: "demo.mov", Path: "assets/demo.mov", Size: 50 * mb, Ignored: true},
				},
			},
			{
				Name:  "src",
				Path:  "src",
				Bytes: 50 * mb,
				Files: []*git.DiagnosticMapFile{
					{Name: "main.go", Path: "src/main.go", Size: 30 * mb},
					{Name: "util.go", Path: "src/util.go", Size: 20 * mb},
				},
			},
			{
				Name:  "build",
				Path:  "build",
				Bytes: 100 * mb,
				Files: []*git.DiagnosticMapFile{
					{Name: "cache.bin", Path: "build/cache.bin", Size: 100 * mb, Ignored: true},
				},
				Ignored: true,
			},
		},
	}
}

// mapRichTree is a realistic nine-directory probe fixture.
func mapRichTree() *git.DiagnosticMapNode {
	const mb = 1 << 20
	dirWith := func(name string, size int64, kids ...*git.DiagnosticMapFile) *git.DiagnosticMapNode {
		n := &git.DiagnosticMapNode{Name: name, Path: name, Bytes: size * mb}
		n.Files = append(n.Files, kids...)
		return n
	}
	f := func(name, dir string, size int64) *git.DiagnosticMapFile {
		return &git.DiagnosticMapFile{Name: name, Path: dir + "/" + name, Size: size * mb}
	}
	return &git.DiagnosticMapNode{
		Name: "repo-fixture", Path: "", Bytes: 1450 * mb,
		Children: []*git.DiagnosticMapNode{
			dirWith("tools", 502, f("heavy.pack", "tools", 380), f("mid.pack", "tools", 70)),
			dirWith("apps", 185, f("app.core", "apps", 92), f("app.ui", "apps", 40)),
			dirWith("go", 157, f("toolchain", "go", 84), f("goroot", "go", 30)),
			dirWith("dev", 134, f("loop.host", "dev", 55)),
			dirWith("downloads", 131, f("sdk.tar", "downloads", 66), f("patch.tar", "downloads", 25)),
			dirWith("private", 90, f("keep.store", "private", 44)),
			dirWith("sysdata", 89, f("pages.db", "sysdata", 41)),
			dirWith("scripts", 61, f("boot.py", "scripts", 18)),
			dirWith("opt", 32, f("runtime", "opt", 12)),
			{
				Name: "cache", Path: "cache", Bytes: 60 * mb, Ignored: true,
				Files: []*git.DiagnosticMapFile{{Name: "cache.bin", Path: "cache/cache.bin", Size: 60 * mb, Ignored: true}},
			}, {
				Name: "dotgen", Path: "dotgen", Bytes: 12 * mb, Ignored: true,
				Files: []*git.DiagnosticMapFile{{Name: "dot.bin", Path: "dotgen/dot.bin", Size: 9 * mb, Ignored: true}},
			},
		},
	}
}
