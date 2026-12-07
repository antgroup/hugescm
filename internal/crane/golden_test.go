package crane

// golden_test.go is the full-image alarm (quality.md §4.1): the settings
// surfaces are compared with a committed baseline, a mismatch is logged
// with a diff PNG for a human, and -update-golden rewrites the baseline.
// Fonts rasterize differently across hosts, so a mismatch alarms; it
// never fails the build.

import (
	"flag"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite the golden frame baselines")

func goldenDir() string { return filepath.Join("testdata", "golden") }

// TestGoldenFrames records the settings surfaces in both appearances.
func TestGoldenFrames(t *testing.T) {
	for _, dark := range []bool{true, false} {
		for _, pane := range []struct {
			idx  int
			name string
		}{
			{0, "settings-appearance"},
			{2, "settings-keyboard"},
		} {
			resetAppState()
			app.settingsPane = pane.idx
			tr := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
			tr.SetDark(dark)
			for range 6 {
				tr.Frame()
			}
			name := pane.name
			if !dark {
				name += "-light"
			}
			goldenShot(t, name, tr)
		}
	}
	resetAppState()
}

// goldenShot compares one frame with its baseline. A missing baseline
// only asks for -update-golden; a difference is an alarm with a diff.
func goldenShot(t *testing.T, name string, tr *ui.Tester) {
	t.Helper()
	img := tr.Image()
	path := filepath.Join(goldenDir(), name+".png")
	if *updateGolden {
		if err := os.MkdirAll(goldenDir(), 0o755); err != nil {
			t.Fatal(err)
		}
		var f *os.File
		var err error
		if f, err = os.Create(path); err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			_ = f.Close()
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		t.Logf("golden %s written", name)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			t.Logf("golden %s: no baseline (run -update-golden)", name)
			return
		}
		t.Fatal(err)
	}
	defer f.Close() // nolint
	base, err := png.Decode(f)
	if err != nil {
		t.Fatalf("golden %s: bad baseline: %v", name, err)
	}
	diff, changed, total := goldenDiff(base, img)
	if changed == 0 {
		return
	}
	// The alarm's evidence lands beside the other shot probes.
	out := filepath.Join("..", "..", "bin", "crane", "golden-"+name+"-diff.png")
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err == nil {
		if of, err := os.Create(out); err == nil {
			_ = png.Encode(of, diff)
			_ = of.Close()
		}
	}
	t.Logf("golden %s: %d of %d pixels differ (%.2f%%); see %s",
		name, changed, total, 100*float64(changed)/float64(total), out)
}

// goldenDiff draws the baseline, the frame and the differing pixels in
// red, and reports how many pixels moved beyond the channel tolerance.
func goldenDiff(base, got image.Image) (image.Image, int, int) {
	b := base.Bounds()
	g := got.Bounds()
	out := image.NewRGBA(b)
	draw.Draw(out, b, base, b.Min, draw.Src)
	changed, total := 0, 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if x >= g.Max.X || y >= g.Max.Y {
				changed++
				out.Set(x, y, color.RGBA{R: 255, A: 255})
				continue
			}
			total++
			br, bg, bb, _ := base.At(x, y).RGBA()
			gr, gg, gb, _ := got.At(x, y).RGBA()
			if channelDiff(br, gr) > 2 || channelDiff(bg, gg) > 2 || channelDiff(bb, gb) > 2 {
				changed++
				out.Set(x, y, color.RGBA{R: 255, A: 255})
			}
		}
	}
	return out, changed, total
}

// channelDiff returns the 8-bit distance of two 16-bit channels.
func channelDiff(a, b uint32) int {
	d := int(a>>8) - int(b>>8)
	if d < 0 {
		d = -d
	}
	return d
}
