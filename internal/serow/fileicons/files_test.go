package fileicons

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestIconResolves(t *testing.T) {
	cases := []struct{ name, want string }{
		{"main.go", "go"},
		{"app.test.tsx", "typescript-react"},
		{"App.jsx", "javascript-react"},
		{"component.vue", "vue"},
		{"Dockerfile", "docker"},
		{"Dockerfile.dev", "docker"},
		{"go.mod", "go"},
		{"CMakeLists.txt", "cmake"},
		{"README.md", "readme"},
		{"notes.md", "markdown"},
		{"schema.sql", "database"},
		{"run.sh", "bash"},
		{"styles.scss", "sass"},
		{"lib.rs", "rust"},
	}
	for _, c := range cases {
		got, ok := Icon(c.name)
		if !ok || got != c.want {
			t.Errorf("Icon(%q) = %q, %v; want %q, true", c.name, got, ok, c.want)
		}
	}
	if _, ok := Icon("mystery.xyz"); ok {
		t.Error("unknown extension must miss")
	}
}

// TestAssetsCoverMaps pins both directions for both flavors: every map
// value ships, and every shipped SVG is reachable from a map (no dead
// file icons).
func TestAssetsCoverMaps(t *testing.T) {
	used := map[string]bool{}
	for _, key := range extIcons {
		used[key] = true
	}
	for _, key := range nameIcons {
		used[key] = true
	}
	used[Fallback] = true
	for _, fl := range []Flavor{Mocha, Latte} {
		for key := range used {
			data, ok := Asset(key, fl)
			if !ok || len(data) == 0 || !strings.Contains(string(data), "<svg") {
				t.Errorf("%v icon %q has no embedded SVG", fl, key)
			}
		}
		ents, err := fs.ReadDir(FS(fl), ".")
		if err != nil {
			t.Fatalf("%v ReadDir: %v", fl, err)
		}
		for _, e := range ents {
			if !strings.HasSuffix(e.Name(), ".svg") {
				continue
			}
			key := strings.TrimSuffix(e.Name(), ".svg")
			if !used[key] {
				t.Errorf("%v embedded icon %q is not referenced by any resolution map", fl, key)
			}
		}
	}
}

// TestCatppuccinRendersColor proves the mygo color path: every asset
// parses, Render yields colored pixels, and the two flavors differ.
func TestCatppuccinRendersColor(t *testing.T) {
	used := map[string]bool{}
	for _, key := range extIcons {
		used[key] = true
	}
	for key := range used {
		for _, fl := range []Flavor{Mocha, Latte} {
			data, ok := Asset(key, fl)
			if !ok {
				t.Fatalf("%v: %s asset missing", fl, key)
			}
			if _, err := ui.ParseSVG(data); err != nil {
				t.Fatalf("%v: %s parse: %v", fl, key, err)
			}
		}
	}
	first := map[Flavor][3]byte{}
	for _, fl := range []Flavor{Mocha, Latte} {
		data, ok := Asset("go", fl)
		if !ok {
			t.Fatalf("%v: go asset missing", fl)
		}
		doc, err := ui.ParseSVG(data)
		if err != nil {
			t.Fatalf("%v: parse: %v", fl, err)
		}
		img := doc.Image(32, 32, nil)
		if img == nil || img.Bounds().Empty() {
			t.Fatalf("%v: empty raster", fl)
		}
		colored := 0
		var sample [3]byte
		for i := 0; i < len(img.Pix); i += 4 {
			if img.Pix[i+3] == 0 {
				continue
			}
			r, g, b := img.Pix[i], img.Pix[i+1], img.Pix[i+2]
			if r != g || g != b {
				colored++
				if sample == [3]byte{} {
					sample = [3]byte{r, g, b}
				}
			}
		}
		if colored == 0 {
			t.Fatalf("%v: raster has no colored pixels", fl)
		}
		first[fl] = sample
	}
	if first[Mocha] == first[Latte] {
		t.Fatalf("flavors rendered the same first color %v", first[Mocha])
	}
}
