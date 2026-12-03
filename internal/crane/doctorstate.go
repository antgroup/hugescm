package crane

// doctorstate.go groups the Doctor view's per-tab cache: the landed
// report, its flags, the heartbeat ring and the bubble map's stage.
// The workspaceTab embeds it so the doctor code keeps its field names.

import (
	"time"

	"github.com/antgroup/hugescm/internal/crane/bubble"
)

// doctorSceneKey is the bubble scene cache's key.
type doctorSceneKey struct {
	root  *doctorMapNode
	focus string
	w, h  float32
}

// doctorState is one tab's Doctor report and map stage.
type doctorState struct {
	// The report, its flags and once-guard.
	doctorReport doctorReport
	doctorLoaded bool // a landed report is on screen
	doctorRun    bool // the view has shown once
	doctorBusy   bool // a sweep is in flight
	doctorFailed bool // the last sweep failed
	// doctorActing is the verb channel; the skeleton never wipes the report.
	doctorActing bool
	// The heartbeat ring's versioned sweep state (UI thread only).
	doctorRingRun   uint64
	doctorRingRatio float32

	// The bubble map stage's state: focus, hover, stage width and scene
	// cache.
	doctorFocusPath  string
	doctorHoverPath  string
	doctorStageW     float32
	doctorFocusAt    time.Time // the focus swap's wall-clock stamp
	doctorSceneCache map[doctorSceneKey]*bubble.Scene
	// doctorRaster is the map's baked bitmap, keyed without the hover.
	doctorRaster    *doctorRaster
	doctorRasterKey doctorRasterKey
	// doctorPanelTab is the panel's segmented tab pick; -1 is unset.
	doctorPanelTab int
}
