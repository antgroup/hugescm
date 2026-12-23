package serow

// testutil_test.go holds shared test fixtures and UI dump helpers.

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/term"
)

// slowWait stretches an in-test deadline under the race build: the
// detector makes rendering and backend calls several times slower, and
// a fixed 6s budget turns ordinary loads into flakes.
func slowWait(d time.Duration) time.Duration {
	if raceEnabled {
		return 4 * d
	}
	return d
}

// testTrashDir isolates the platform trash for one test and returns the
// directory a trashed basename lands in.
func testTrashDir(t *testing.T) string {
	t.Helper()
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	if runtime.GOOS == "darwin" {
		home := t.TempDir()
		t.Setenv("HOME", home)
		return filepath.Join(home, ".Trash")
	}
	return filepath.Join(data, "Trash", "files")
}

// blockTestTrash makes the platform trash unavailable for one test.
func blockTestTrash(t *testing.T) {
	t.Helper()
	blocked := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(blocked, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_DATA_HOME", filepath.Join(blocked, "data"))
	if runtime.GOOS == "darwin" {
		t.Setenv("HOME", blocked)
	}
}

// isolateGoplsHome gives gopls a writable cache directory on Darwin,
// where UserCacheDir is $HOME/Library/Caches.
func isolateGoplsHome(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "darwin" {
		t.Setenv("HOME", t.TempDir())
	}
}

// waitTermText polls the shell's grid until text lands.
func waitTermText(t *testing.T, tv *term.View, want string) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if strings.Contains(tv.GridText(), want) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("the shell never showed %q:\n%s", want, tv.GridText())
}

// testPNG makes a w×h checker/gradient PNG the media loader can really
// decode.
func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			r := uint8(40 + 200*x/max(w-1, 1))
			g := uint8(40 + 200*y/max(h-1, 1))
			b := uint8(80)
			if (x/8+y/8)%2 == 0 {
				r, g, b = 220, 90, 60
			}
			img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode test png: %v", err)
	}
	return buf.Bytes()
}

// clickWith presses and releases on a label with modifiers held.
func clickWith(tr *ui.Tester, mods ui.Modifiers, label string) error {
	// Hold first: the frame it runs may land a pending rebuild, so the
	// rect is found after it.
	tr.HoldModifiers(mods)
	r, ok := tr.Find(label)
	if !ok {
		tr.HoldModifiers(0)
		return fmt.Errorf("no element labeled %q", label)
	}
	p := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	// Press and release in one frame: the retained engine folds them into
	// a click only while the row stays mounted, and a page rebuild between
	// the two events (a landing load) would eat it.
	tr.ClickAt(p)
	tr.HoldModifiers(0)
	return nil
}

// clickAtWith presses and releases at a point with modifiers held.
func clickAtWith(tr *ui.Tester, mods ui.Modifiers, x, y float32) {
	p := ui.Point{X: x, Y: y}
	tr.HoldModifiers(mods)
	tr.Press(p, mods)
	tr.Release(p)
	tr.HoldModifiers(0)
}

// chooseMenu chooses a menu item whether the menu is the system's or
// drawn in the window: the app's popover menus (PopoverMenu) are drawn,
// so their items are elements a click reaches, not system menu items.
func chooseMenu(tr *ui.Tester, label string) error {
	if err := tr.ChooseMenuItem(label); err == nil {
		return nil
	}
	if !tr.HasText(label) {
		return fmt.Errorf("ui: menu item %q does not show", label)
	}
	return tr.Click(label)
}

// menuShows reports whether a menu item shows, in the system menu or a
// drawn one.
func menuShows(tr *ui.Tester, label string) bool {
	return slices.Contains(tr.Menu(), label) || tr.HasText(label)
}
