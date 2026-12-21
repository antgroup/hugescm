//go:build amd64

package crosswords

import (
	"unsafe"

	"github.com/antgroup/hugescm/modules/vt/grid"
	"github.com/antgroup/hugescm/modules/vt/internal/cpu"
)

// asciiStoreEnabled selects the SSE4.1 cell store at runtime.
var asciiStoreEnabled = cpu.SSE41()

// storeASCII writes base|src[i] into dst[i] through SSE4.1, with a scalar tail.
func storeASCII(dst *grid.Cell, src string, base grid.Cell) {
	n := len(src) &^ 7
	storeASCIISSE41(dst, unsafe.StringData(src), n, uint64(base))
	cells := unsafe.Slice(dst, len(src))
	for i := n; i < len(src); i++ {
		cells[i] = base | grid.Cell(src[i])
	}
}

//go:noescape
func storeASCIISSE41(dst *grid.Cell, src *byte, n int, base uint64)
