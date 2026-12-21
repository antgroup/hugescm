package serow

// diagnosticsstate.go groups the Diagnostic view's per-tab data: the landed
// report and its flags plus the view's UI state (in the extracted
// package). The workspaceTab embeds it so the diagnostics code keeps its
// field names.

import (
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/ui/diagnostics"
)

// diagnosticsTabState is one tab's Diagnostic report and view state.
type diagnosticsTabState struct {
	// The report, its flags and once-guard.
	diagnosticsReport git.DiagnosticReport
	diagnosticsLoaded bool // a landed report is on screen
	diagnosticsRun    bool // the view has shown once
	diagnosticsBusy   bool // a sweep is in flight
	diagnosticsFailed bool // the last sweep failed
	// diagnosticsActing is the verb channel; the skeleton never wipes the report.
	diagnosticsActing bool
	// diagnosticsFocusPath is the bubble map's drilled folder, "" at the root.
	diagnosticsFocusPath string
	// diagnosticsUI is the view's own state: split width, tab pick, hover,
	// crossfade and the scene/raster caches.
	diagnosticsUI diagnostics.State

	// diagnosticsVer stamps every sweep landing (and the busy flip). The diagnostics
	// faces key a DynamicOn on it, so a landing repaints the band in place
	// instead of remaking the page; the report itself is read under the
	// tab's lock when the band rebuilds.
	diagnosticsVer *ui.Signal[int]
}
