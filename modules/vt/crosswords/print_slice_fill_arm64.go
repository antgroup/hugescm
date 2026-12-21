//go:build arm64

package crosswords

import (
	"unsafe"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// asciiStoreEnabled selects the NEON cell store (baseline on arm64).
const asciiStoreEnabled = true

// storeASCII writes base|src[i] into dst[i] through NEON, with a scalar tail.
func storeASCII(dst *grid.Cell, src string, base grid.Cell) {
	n := len(src) &^ 15
	storeASCIIArm64(dst, unsafe.StringData(src), n, uint64(base))
	cells := unsafe.Slice(dst, len(src))
	for i := n; i < len(src); i++ {
		cells[i] = base | grid.Cell(src[i])
	}
}

//go:noescape
func storeASCIIArm64(dst *grid.Cell, src *byte, n int, base uint64)
