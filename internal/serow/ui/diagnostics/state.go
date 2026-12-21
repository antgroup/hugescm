package diagnostics

// state.go holds the view's per-tab UI state. The app owns one State
// per tab and hands it in through Host on every frame. Every field is
// touched on the UI thread only.

import (
	"time"

	"github.com/antgroup/hugescm/internal/serow/bubble"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/egoist/mygo/ui"
)

// The panel's two tab indices; -1 is the unset sentinel.
const (
	TabLargest = 0 // the largest-files tab
	TabCheckup = 1 // the findings tab
)

// sceneKey is the bubble scene cache's key.
type sceneKey struct {
	root  *git.DiagnosticMapNode
	focus string
	w, h  float32
}

// State is one tab's diagnostics view state: the split width, the panel's
// tab pick, the map's hover and focus crossfade, the ring sweep and the
// baked-scene caches.
type State struct {
	// W is the split's stage width in DIPs; the split persists it.
	W float32
	// PanelTab is the segmented pick; -1 means unset (the default is
	// chosen by whether a map landed).
	PanelTab int
	// HoverPath is the bubble cell under the pointer, "" for none.
	HoverPath string
	// FocusAt is the last focus swap's wall-clock stamp; the map's
	// crossfade runs from it.
	FocusAt time.Time
	// RingRatio is the share the ring last swept to, and RingAt is the
	// wall-clock stamp the sweep started at: a changed ratio restarts it,
	// a page rebuild mid-sweep carries on rather than replaying.
	RingRatio float32
	RingAt    time.Time
	// FindingsScroll and LargestScroll keep each panel tab where the user
	// left it across the band's dynamic repaints and page rebuilds.
	FindingsScroll ui.ScrollState
	LargestScroll  ui.ScrollState

	sceneCache map[sceneKey]*bubble.Scene
	raster     *raster
	rasterKey  rasterKey
}

// NewState returns a state with the tab sentinel unset.
func NewState() State {
	return State{
		PanelTab:       -1,
		FindingsScroll: *ui.NewScrollState(),
		LargestScroll:  *ui.NewScrollState(),
	}
}
