package serow

// golden_recorder_test.go is the animation half of the image net: a
// ui.Recorder draws frames at explicit times through plugins/render, so
// a transition's pixels do not depend on how fast the machine makes
// them. The still-frame pilots live in golden_test.go.

import (
	"fmt"
	"image"
	"testing"

	"github.com/egoist/mygo/plugins/render"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"

	"github.com/antgroup/hugescm/internal/serow/chrome"
)

// TestGoldenRecorderHoverFrames records the ghost button's wash with the
// frame clock: frame 0 at rest, frame 5 mid-fade and frame 11 settled.
// Rendering the same frame twice must give the same pixels, which is the
// recorder's promise and what lets these goldens stand (SEROW_GOLDEN=1).
func TestGoldenRecorderHoverFrames(t *testing.T) {
	tk := tokens(true)
	comp := render.Composition{
		Width: 240, Height: 120, Scale: 1, FPS: 60, Frames: 12, Dark: true,
		Background: tk.Sunken,
		View: func(f render.Frame) {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24)).Children(func() {
				ui.Box().Style(
					s.Width(120), s.Height(40), s.Radius(8),
					ui.Animate(&ui.Transition{Animation: chrome.WashAnim, Colors: true}),
					s.Dynamic(func() s.Attr {
						if f.Index() >= 2 {
							return s.Background(tk.Hairline)
						}
						return s.Background(tk.Surface)
					}),
				)
			})
		},
	}
	still := func(frame int) *image.RGBA {
		t.Helper()
		img, err := render.Still(comp, frame, render.Options{Renderer: render.CPU})
		if err != nil {
			t.Fatalf("frame %d: %v", frame, err)
		}
		return img
	}
	for _, frame := range []int{0, 5, 11} {
		matchGoldenImage(t, fmt.Sprintf("recorder-hover-%02d", frame), still(frame))
	}
	if goldenEnabled() {
		if n, _ := golden.Diff(still(5), still(5), 0); n != 0 {
			t.Errorf("the same frame drawn twice moved %d pixels", n)
		}
	}
}
