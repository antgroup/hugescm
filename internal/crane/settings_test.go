package crane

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
	tr.ClickAt(r.X+r.W/2, r.Y+r.H/2)
}

func writePNG(t *testing.T, name string, tr *ui.Tester) {
	t.Helper()
	if !shotsEnabled() {
		return
	}
	settleShot(tr)
	f, err := os.Create("../../bin/crane/" + name + ".png")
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
	configFilePath = func() (string, error) { return filepath.Join(dir, "crane.toml"), nil }
	// Tests assert exact profile sets; keep the machine's installed-shell
	// discovery out unless a test asks for it explicitly.
	oldSeed := seedProfiles
	seedProfiles = func(*Config) {}
	t.Cleanup(func() {
		configFilePath = old
		seedProfiles = oldSeed
	})
}
