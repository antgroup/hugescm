package conosta

import (
	"github.com/antgroup/hugescm/modules/vt/console"
)

// clearRequest is the PTY_SIGNAL_CLEAR_WINDOW payload handed to the driver-owned grid.
//
//nolint:unused // referenced by build-tagged or assembly code
type clearRequest struct{ keepCursor bool }

// clearVT emits 3J (scrollback) + 2J (visible) + cursor: keep preserves the column, else homes.
func clearVT(keep bool, curX int16) []byte {
	if keep {
		return append([]byte("\x1b[3J\x1b[2J"), console.CUP(int(curX), 0)...)
	}
	return []byte("\x1b[3J\x1b[2J\x1b[H")
}

func curXAfter(keep bool, curX int16) int16 {
	if keep {
		return curX
	}
	return 0
}
