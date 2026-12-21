package chrome

// hover.go — the ghost button's animated hover wash.

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/tokens"
)

// WashAnim is the hover wash's settle animation.
var WashAnim = ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}

// HoverFace is a ghost button's hover wash, as a style attribute: the
// element keeps transparent at rest and fades to the hairline on hover.
func HoverFace(tk tokens.Theme) s.Attr {
	return s.Of(
		s.Hover(s.Background(tk.Hairline)),
		ui.Animate(&ui.Transition{Animation: WashAnim, Colors: true}),
	)
}

// HoverFaceOn is HoverFace for a control that is also latched on: the
// wash stays while latched.
func HoverFaceOn(tk tokens.Theme, on bool) s.Attr {
	if on {
		return s.Background(tk.Hairline)
	}
	return HoverFace(tk)
}

// IntentReveal shows a secondary control only on hover or focus. The
// hidden control still takes input: a verb that ignores input can never
// hold the keyboard, so its own focus could never reveal it.
func IntentReveal(e ui.Element, reveal bool) {
	if reveal {
		e.Style(ui.LiveOpacity(float32(1)))
		return
	}
	e.Style(ui.LiveOpacity(float32(0)))
}
