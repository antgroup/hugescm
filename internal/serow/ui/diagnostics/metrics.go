package diagnostics

// metrics.go holds the view's geometry and motion constants.

import "time"

const (
	ringSize      float32 = 64                      // ring diameter
	ringWidth     float32 = 6                       // the ring band's thickness (track and arc share one band)
	ringSweep             = 600 * time.Millisecond  // the arc's mount sweep
	landAnim              = 180 * time.Millisecond  // map and ring crossfade on first landing
	shimmerPeriod         = 1200 * time.Millisecond // the highlight wave's period
	shimmerStep           = shimmerPeriod / 12      // per-bar phase: 100ms steps walk the wave down the rows

	// The breadcrumb band height and the focus crossfade duration.
	crumbH    float32 = 26
	focusAnim         = 180 * time.Millisecond

	// The panel's file cap.
	panelFileCap = 100

	// The size column fits the widest FormatSize word ("787.6 KiB")
	// without wrapping the unit onto a second line.
	sizeCol float32 = 68

	// The severity dot's size and the shared Detail/Advice indent.
	dotSize float32 = 6
)
