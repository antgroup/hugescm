package crane

// doctorstate.go groups the Doctor view's per-tab data: the landed
// report and its flags plus the view's UI state (in the extracted
// package). The workspaceTab embeds it so the doctor code keeps its
// field names.

import (
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/ui/doctor"
)

// doctorState is one tab's Doctor report and view state.
type doctorState struct {
	// The report, its flags and once-guard.
	doctorReport git.DoctorReport
	doctorLoaded bool // a landed report is on screen
	doctorRun    bool // the view has shown once
	doctorBusy   bool // a sweep is in flight
	doctorFailed bool // the last sweep failed
	// doctorActing is the verb channel; the skeleton never wipes the report.
	doctorActing bool
	// doctorFocusPath is the bubble map's drilled folder, "" at the root.
	doctorFocusPath string
	// doctorUI is the view's own state: split width, tab pick, hover,
	// crossfade and the scene/raster caches.
	doctorUI doctor.State
}
