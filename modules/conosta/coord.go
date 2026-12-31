package conosta

import (
	"github.com/antgroup/hugescm/modules/conosta/condrv"
	"github.com/antgroup/hugescm/modules/vt/console"
)

// COORD is Win32 COORD {SHORT X; SHORT Y}, the Resize + screen-buffer size axis (shared with condrv).
type COORD = condrv.COORD

// consoleCoord converts the model read face's coordinate into the Win32 COORD.
//
//nolint:unused // referenced by build-tagged or assembly code
func consoleCoord(c console.Coord) COORD { return COORD{X: c.X, Y: c.Y} }
