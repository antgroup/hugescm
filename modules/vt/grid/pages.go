package grid

import (
	"log/slog"

	"github.com/antgroup/hugescm/modules/vt/codec"
)

const (
	pageSlotShift = 10
	pageSlotMask  = (1 << pageSlotShift) - 1
	maxPageSlots  = 1 << pageSlotShift
	rowLocBits    = 25
	maxPageCount  = 1<<(rowLocBits-pageSlotShift) - 1
	noRowLoc      = ^uint32(0)
	// pageGrowSlots is the fallback page size when dynamic growth exhausts free slots.
	pageGrowSlots = 64
)

// rowPage is one fixed-width cell slab; slots are row cells, allocated/freed individually.
type rowPage struct {
	cells     []Cell
	packed    []byte // non-nil while the slab is encoded; cells is nil
	packedID  codec.ID
	slots     int
	next      int
	free      []uint16
	live      int
	available bool
}

// cellPages owns the cell slots rows point at via loc; slots never move across resizes.
type cellPages struct {
	pages  []rowPage
	avail  []int
	width  int
	stride int
}

// strideForWidth keeps one slack cell so reflow prepends and grows reuse the slot.
func strideForWidth(width int) int { return width + 1 }

func (p *cellPages) init(width int) {
	width = max(1, min(width, maxColumns))
	p.width = width
	p.stride = strideForWidth(width)
}

func (p *cellPages) split(loc uint32) (int, int) {
	return int(loc >> pageSlotShift), int(loc & pageSlotMask)
}

func (p *cellPages) slotCells(pg *rowPage, slot int) []Cell {
	base := slot * p.stride
	return pg.cells[base : base+p.stride]
}

func (p *cellPages) cells(loc uint32) []Cell {
	pi, slot := p.split(loc)
	p.materializePage(pi)
	pg := &p.pages[pi]
	base := slot * p.stride
	return pg.cells[base : base+p.width : base+p.width]
}

// reserve makes room for n more slots, sizing pages to the request so small storages do not over-allocate.
func (p *cellPages) reserve(n int) {
	if n <= 0 {
		return
	}
	avail := 0
	for i := range p.pages {
		avail += p.pages[i].slots - p.pages[i].live
	}
	need := n - avail
	for need > 0 {
		if len(p.pages) >= maxPageCount {
			slog.Error("serow: grid: page table exhausted", "pages", len(p.pages))
			return
		}
		slots := min(maxPageSlots, need)
		p.pages = append(p.pages, rowPage{
			cells:     make([]Cell, slots*p.stride),
			slots:     slots,
			available: true,
		})
		p.avail = append(p.avail, len(p.pages)-1)
		need -= slots
	}
}

func (p *cellPages) alloc() uint32 {
	for len(p.avail) > 0 {
		pi := p.avail[len(p.avail)-1]
		pg := &p.pages[pi]
		var slot int
		if n := len(pg.free); n > 0 {
			slot = int(pg.free[n-1])
			pg.free = pg.free[:n-1]
		} else if pg.next < pg.slots {
			slot = pg.next
			pg.next++
		} else {
			pg.available = false
			p.avail = p.avail[:len(p.avail)-1]
			continue
		}
		pg.live++
		if len(pg.free) == 0 && pg.next >= pg.slots {
			pg.available = false
			p.avail = p.avail[:len(p.avail)-1]
		}
		return uint32(pi)<<pageSlotShift | uint32(slot)
	}
	p.reserve(pageGrowSlots)
	if len(p.avail) == 0 {
		return noRowLoc
	}
	return p.alloc()
}

func (p *cellPages) allocBlank() uint32 {
	loc := p.alloc()
	if loc == noRowLoc {
		return noRowLoc
	}
	pi, slot := p.split(loc)
	p.materializePage(pi)
	clear(p.slotCells(&p.pages[pi], slot))
	return loc
}

func (p *cellPages) allocCells(src []Cell) uint32 {
	loc := p.alloc()
	if loc == noRowLoc {
		return noRowLoc
	}
	pi, slot := p.split(loc)
	p.materializePage(pi)
	dst := p.slotCells(&p.pages[pi], slot)[:p.width]
	clear(dst)
	copy(dst, src)
	return loc
}

func (p *cellPages) free(loc uint32) {
	if loc == noRowLoc {
		return
	}
	pi, slot := p.split(loc)
	pg := &p.pages[pi]
	pg.free = append(pg.free, uint16(slot))
	pg.live--
	if !pg.available {
		pg.available = true
		p.avail = append(p.avail, pi)
	}
}

func (p *cellPages) releaseAll() {
	p.avail = p.avail[:0]
	for i := range p.pages {
		pg := &p.pages[i]
		if pg.packed != nil {
			pg.packed = nil
			pg.packedID = codec.Raw
			pg.cells = make([]Cell, pg.slots*p.stride)
		}
		pg.next = 0
		pg.free = pg.free[:0]
		pg.live = 0
		pg.available = true
		p.avail = append(p.avail, i)
	}
}

// trim drops trailing empty pages while keeping room for at least minSlots rows.
func (p *cellPages) trim(minSlots int) {
	total := 0
	for i := range p.pages {
		total += p.pages[i].slots
	}
	n := len(p.pages)
	for n > 0 {
		pg := &p.pages[n-1]
		if pg.live != 0 || total-pg.slots < minSlots {
			break
		}
		total -= pg.slots
		n--
	}
	if n == len(p.pages) {
		return
	}
	clear(p.pages[n:])
	p.pages = p.pages[:n]
	p.avail = p.avail[:0]
	for i := range p.pages {
		if p.pages[i].available {
			p.avail = append(p.avail, i)
		}
	}
}

// ensureStride widens every slot slab to at least stride, preserving the visible width.
func (p *cellPages) ensureStride(stride int) {
	if stride <= p.stride {
		return
	}
	p.materializeAll()
	oldWidth, oldStride := p.width, p.stride
	newStride := strideForWidth(stride)
	for i := range p.pages {
		pg := &p.pages[i]
		cells := make([]Cell, pg.slots*newStride)
		for slot := 0; slot < pg.slots; slot++ {
			copy(cells[slot*newStride:slot*newStride+oldWidth], pg.cells[slot*oldStride:slot*oldStride+oldWidth])
		}
		pg.cells = cells
	}
	p.stride = newStride
}

// setWidth changes the visible row width; newly exposed cells are always zero.
func (p *cellPages) setWidth(width int) {
	width = max(1, min(width, maxColumns))
	if width == p.width {
		return
	}
	p.materializeAll()
	if width >= p.stride {
		oldWidth, oldStride := p.width, p.stride
		newStride := strideForWidth(width)
		for i := range p.pages {
			pg := &p.pages[i]
			cells := make([]Cell, pg.slots*newStride)
			for slot := 0; slot < pg.slots; slot++ {
				src := pg.cells[slot*oldStride : slot*oldStride+oldWidth]
				dst := cells[slot*newStride : slot*newStride+oldWidth]
				copy(dst, src)
			}
			pg.cells = cells
		}
		p.stride = newStride
		p.width = width
		return
	}
	if width > p.width {
		oldWidth := p.width
		for i := range p.pages {
			pg := &p.pages[i]
			for slot := 0; slot < pg.slots; slot++ {
				base := slot * p.stride
				clear(pg.cells[base+oldWidth : base+width])
			}
		}
	}
	p.width = width
}
