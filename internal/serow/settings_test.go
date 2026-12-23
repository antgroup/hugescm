package serow

// settings_test.go covers settings, appearance, zoom and config.

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func clickText(t *testing.T, tr *ui.Tester, label string) {
	t.Helper()
	r, ok := tr.Find(label)
	if !ok {
		t.Fatalf("no %q to click: %v", label, tr.Texts())
	}
	tr.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
}

// revealSettings scrolls the island's card stack until label sits fully
// inside the visible page body, and returns its rect.
func revealSettings(t *testing.T, tr *ui.Tester, label string) ui.Rect {
	return reveal(t, tr, label)
}

func reveal(t *testing.T, tr *ui.Tester, label string) ui.Rect {
	t.Helper()
	pt := ui.Point{X: float32(settingsWinW) - 80, Y: float32(settingsWinH)/2 + 20}
	const top, bottom = float32(settingsIslandBodyTop), float32(settingsWinH) - 12
	for range 24 {
		r, ok := tr.Find(label)
		if ok && r.H > 0 && r.Y >= top && r.Y+r.H <= bottom {
			return r
		}
		delta := float32(260)
		if ok && r.H > 0 && r.Y < top {
			delta = -260
		}
		tr.Scroll(pt, 0, delta)
		pump(tr, 4)
	}
	r, ok := tr.Find(label)
	if !ok {
		t.Fatalf("settings label %q never appeared: %v", label, tr.Texts())
	}
	return r
}

// settingsIslandBodyTop is the top of the scrollable body (title band
// aside): island gap + border + page head + hairline.
const settingsIslandBodyTop = 12 + 1 + 72 + 1

func writePNG(t *testing.T, name string, tr *ui.Tester) {
	t.Helper()
	if !shotsEnabled() {
		return
	}
	settleShot(tr)
	f, err := os.Create("../../bin/serow/" + name + ".png")
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, tr.Image()); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// pixelHex samples one dpr1 image pixel as its #rrggbb ledger entry.
func pixelHex(t *testing.T, tr *ui.Tester, x, y int) string {
	t.Helper()
	img := tr.Image()
	r, g, b, _ := img.RGBAAt(x, y).RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}

// withConfigFile points configFilePath at dir, returning its cleanup.
func withConfigFile(t *testing.T, dir string) {
	t.Helper()
	old := configFilePath
	configFilePath = func() (string, error) { return filepath.Join(dir, "serow.toml"), nil }
	// Keep the legacy-config migration from reading the machine's real
	// ~/.config/zeta/serow.toml when the test's file is missing.
	t.Setenv("XDG_CONFIG_HOME", dir)
	// Tests assert exact profile sets; keep the machine's installed-shell
	// discovery out unless a test asks for it explicitly.
	oldSeed := seedProfiles
	seedProfiles = func(*Config) {}
	t.Cleanup(func() {
		configFilePath = old
		seedProfiles = oldSeed
	})
}
