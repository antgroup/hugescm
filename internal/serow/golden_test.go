package serow

// golden_test.go is the full-image alarm (quality.md §4.1): the surfaces
// the pilots name are compared with a committed baseline on the host that
// seeded it. Text rasterizes differently on every host (fonts, hinting),
// so the baselines live under testdata/golden/<GOOS>/ and a run compares
// only when asked:
//
//	SEROW_GOLDEN=1 go test ./internal/serow -run 'Golden'
//	SEROW_GOLDEN=1 MYGO_UPDATE_GOLDEN=1 go test ./internal/serow -run 'Golden'
//
// The first compares: a mismatch names the pixels and leaves name.got.png
// beside the baseline. The second rewrites the baselines. ui/golden owns
// the comparison; a still frame comes from ui.Tester, an animation frame
// from ui.Recorder through plugins/render (golden_recorder_test.go).

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"
)

// goldenEnabled reports whether this run compares images. Baselines are
// font- and platform-keyed, so the default run skips them: a CI host
// without this machine's fonts would only report noise.
func goldenEnabled() bool { return os.Getenv("SEROW_GOLDEN") != "" }

// goldenPath keys a baseline by GOOS, the unit fonts are shared by.
func goldenPath(name string) string {
	return filepath.Join("testdata", "golden", runtime.GOOS, name+".png")
}

// goldenTolerance allows a channel one step of rounding and one pixel in
// a thousand to drift: the CPU renderer is deterministic, so anything
// beyond that is a real move.
var goldenTolerance = golden.Tolerance{Channel: 1, PerMille: 1}

// matchGolden compares the tester's settled frame with its baseline.
func matchGolden(t *testing.T, name string, tr *ui.Tester) {
	t.Helper()
	if !goldenEnabled() {
		t.Skip("set SEROW_GOLDEN=1 to compare golden frames")
	}
	settleShot(tr)
	golden.Match(t, tr, goldenPath(name), goldenTolerance)
}

// matchGoldenImage compares an image a Recorder drew with its baseline.
func matchGoldenImage(t *testing.T, name string, img image.Image) {
	t.Helper()
	if !goldenEnabled() {
		t.Skip("set SEROW_GOLDEN=1 to compare golden frames")
	}
	path := goldenPath(name)
	if os.Getenv("MYGO_UPDATE_GOLDEN") != "" {
		if err := writeGolden(path, img); err != nil {
			t.Fatal(err)
		}
		return
	}
	f, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v: run with SEROW_GOLDEN=1 MYGO_UPDATE_GOLDEN=1 to write it", err)
	}
	want, err := png.Decode(bytes.NewReader(f))
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	n, total := golden.Diff(want, img, goldenTolerance.Channel)
	if n*1000 <= total*goldenTolerance.PerMille {
		return
	}
	got := path[:len(path)-len(filepath.Ext(path))] + ".got.png"
	if err := writeGolden(got, img); err != nil {
		t.Error(err)
	}
	t.Errorf("%s: %d of %d pixels differ; what it drew is in %s", path, n, total, got)
}

// writeGolden writes an image as the baseline, making its directory.
func writeGolden(path string, img image.Image) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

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
			app.settingsPane.Set(pane.idx)
			tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
			tr.SetDark(dark)
			for range 6 {
				tr.Frame()
			}
			name := pane.name
			if !dark {
				name += "-light"
			}
			matchGolden(t, name, tr)
		}
	}
	resetAppState()
}
