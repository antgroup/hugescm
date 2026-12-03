package chrome

// hover.go — the ghost button's animated hover wash.

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/tokens"
)

// WashAnim is the hover wash's settle animation.
var WashAnim = ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}

// HoverFace animates a ghost button's hover wash.
func HoverFace(e ui.Element, hovered bool, tk tokens.Theme) ui.Color {
	target := ui.Transparent
	if hovered {
		target = tk.Hairline
	}
	return e.AnimateColor("wash", target, WashAnim)
}
