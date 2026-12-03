package crosswords

import (
	"fmt"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// writeTTYf formats and writes a PTY reply.
func (t *Crosswords) writeTTYf(format string, args ...any) {
	t.writePTY(fmt.Appendf(nil, format, args...))
}

// itoaU16 renders a uint16 in decimal (strconv-free to keep the behavior files import-light).
func itoaU16(v uint16) string {
	if v == 0 {
		return "0"
	}
	var buf [5]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

// gridBottom returns the grid's bottommost viewport Line (exclusive-end argument form).
func gridBottom(t *Crosswords) grid.Line { return grid.Line(int32(t.grid.ScreenLines())) }
