package vt

import "github.com/antgroup/hugescm/modules/vt/crosswords"

// ShellPhase and ShellStatus alias the crosswords OSC 133 shell-activity model.
type ShellPhase = crosswords.ShellPhase

type ShellStatus = crosswords.ShellStatus

const (
	ShellUnknown = crosswords.ShellUnknown
	ShellIdle    = crosswords.ShellIdle
	ShellRunning = crosswords.ShellRunning
)

// ShellStatus() on Surface returns the last OSC 133 state, guarded by Surface.mu.
