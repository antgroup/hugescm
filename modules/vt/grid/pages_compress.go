package grid

import (
	"encoding/binary"
	"errors"
	"log/slog"

	"github.com/antgroup/hugescm/modules/vt/codec"
)

// Idle scrollback page packing: byte planes + the registered codec, decoded on first row access.

const (
	packPlaneSame byte = iota
	packPlaneCoded
	packPlaneRaw
)

var errPackedPage = errors.New("grid: corrupt packed page")

// packPage encodes one page's cells (byte planes, then the preferred registered codec) and releases the raw slab.
func (p *cellPages) packPage(pi int) (rawBytes, storedBytes int, ok bool) {
	pg := &p.pages[pi]
	enc, haveCodec := codec.Best()
	if !haveCodec || pg.packed != nil || pg.live == 0 || len(pg.cells) == 0 || p.stride <= 0 || pg.slots <= 0 {
		return 0, 0, false
	}
	// Zero never-allocated or freed slots so their planes compress to a constant.
	live := make([]bool, pg.slots)
	for slot := 0; slot < pg.next && slot < pg.slots; slot++ {
		live[slot] = true
	}
	for _, slot := range pg.free {
		if int(slot) < len(live) {
			live[slot] = false
		}
	}
	for slot := 0; slot < pg.slots; slot++ {
		if !live[slot] {
			base := slot * p.stride
			if base+p.stride <= len(pg.cells) {
				clear(pg.cells[base : base+p.stride])
			}
		}
	}
	data, err := encodePackedPage(pg.cells, enc)
	if err != nil {
		return 0, 0, false
	}
	rawBytes = len(pg.cells) * 8
	pg.packed = data
	pg.packedID = enc.ID
	pg.cells = nil
	return rawBytes, len(data), true
}

func (p *cellPages) materializePage(pi int) {
	if pi < 0 || pi >= len(p.pages) {
		return
	}
	pg := &p.pages[pi]
	if pg.packed == nil {
		return
	}
	var cells []Cell
	if c, ok := codec.Get(pg.packedID); !ok {
		slog.Error("serow: grid: packed page codec missing", "id", pg.packedID)
		cells = make([]Cell, pg.slots*p.stride)
	} else {
		var err error
		cells, err = decodePackedPage(pg.packed, pg.slots, p.stride, c)
		if err != nil {
			slog.Error("serow: grid: packed page decode failed", "err", err)
			cells = make([]Cell, pg.slots*p.stride)
		}
	}
	pg.cells = cells
	pg.packed = nil
	pg.packedID = codec.Raw
}

func (p *cellPages) materializeAll() {
	for pi := range p.pages {
		if p.pages[pi].packed != nil {
			p.materializePage(pi)
		}
	}
}

func encodePackedPage(cells []Cell, enc codec.Codec) ([]byte, error) {
	n := len(cells)
	if n == 0 {
		return nil, nil
	}
	planes := make([]byte, 8*n)
	for i, c := range cells {
		planes[i] = byte(c)
		planes[n+i] = byte(c >> 8)
		planes[2*n+i] = byte(c >> 16)
		planes[3*n+i] = byte(c >> 24)
		planes[4*n+i] = byte(c >> 32)
		planes[5*n+i] = byte(c >> 40)
		planes[6*n+i] = byte(c >> 48)
		planes[7*n+i] = byte(c >> 56)
	}
	out := make([]byte, 0, 8*(n/4+8))
	var scratch []byte
	var varint [binary.MaxVarintLen64]byte
	appendLen := func(v uint64) {
		k := binary.PutUvarint(varint[:], v)
		out = append(out, varint[:k]...)
	}
	for b := range 8 {
		plane := planes[b*n : (b+1)*n]
		first := plane[0]
		same := true
		for _, v := range plane[1:] {
			if v != first {
				same = false
				break
			}
		}
		if same {
			out = append(out, packPlaneSame, first)
			continue
		}
		if enc.EncodeAll != nil {
			scratch = enc.EncodeAll(plane, scratch[:0])
			if len(scratch) > 0 && len(scratch) < n {
				out = append(out, packPlaneCoded)
				appendLen(uint64(len(scratch)))
				out = append(out, scratch...)
				continue
			}
		}
		out = append(out, packPlaneRaw)
		appendLen(uint64(n))
		out = append(out, plane...)
	}
	return out, nil
}

func decodePackedPage(data []byte, slots, stride int, dec codec.Codec) ([]Cell, error) {
	n := slots * stride
	if n <= 0 {
		return make([]Cell, 0), nil
	}
	cells := make([]Cell, n)
	fillBuf := make([]byte, n)
	var decoded []byte
	ip := 0
	for b := range 8 {
		if ip >= len(data) {
			return nil, errPackedPage
		}
		kind := data[ip]
		ip++
		var plane []byte
		switch kind {
		case packPlaneSame:
			if ip >= len(data) {
				return nil, errPackedPage
			}
			fill(fillBuf, data[ip])
			ip++
			plane = fillBuf
		case packPlaneCoded:
			clen, m := binary.Uvarint(data[ip:])
			if m <= 0 || clen > uint64(len(data)-ip-m) {
				return nil, errPackedPage
			}
			ip += m
			src := data[ip : ip+int(clen)]
			ip += int(clen)
			if dec.DecodeAll == nil && dec.DecodeAllBounded == nil {
				return nil, errPackedPage
			}
			out, err := codec.DecodeBounded(dec, src, decoded[:0], n)
			if err != nil || len(out) != n {
				return nil, errPackedPage
			}
			decoded = out
			plane = out
		case packPlaneRaw:
			clen, m := binary.Uvarint(data[ip:])
			if m <= 0 || clen != uint64(n) || int(clen) > len(data)-ip-m {
				return nil, errPackedPage
			}
			ip += m
			plane = data[ip : ip+n]
			ip += n
		default:
			return nil, errPackedPage
		}
		shift := uint(8 * b)
		if shift == 0 {
			for i, v := range plane {
				if v != 0 {
					cells[i] = Cell(v)
				}
			}
			continue
		}
		for i, v := range plane {
			if v != 0 {
				cells[i] |= Cell(v) << shift
			}
		}
	}
	if ip != len(data) {
		return nil, errPackedPage
	}
	return cells, nil
}

func fill(dst []byte, v byte) {
	for i := range dst {
		dst[i] = v
	}
}

// PackColdPages compresses idle scrollback into byte-plane pages through the preferred registered codec; without a
// registered codec it leaves every page raw. cellPages with no visible row pack whole; a page mixing visible and
// history rows gets its history rows moved to a fresh packed page first.
func (s *Storage) PackColdPages() (packed, rawBytes, storedBytes int) {
	if _, ok := codec.Best(); !ok {
		return 0, 0, 0
	}
	n := len(s.rows)
	if n == 0 || len(s.pages.pages) == 0 {
		return 0, 0, 0
	}
	hot := make([]bool, len(s.pages.pages))
	visible := make([]bool, n)
	vis := min(s.visibleLines, n)
	for i := range vis {
		phys := (int(s.bottom) + i) % n
		visible[phys] = true
		loc := s.rows[phys].loc()
		if loc == noRowLoc {
			continue
		}
		pi := int(loc >> pageSlotShift)
		if pi >= 0 && pi < len(hot) {
			hot[pi] = true
		}
	}
	// Whole-cold pages pack in place.
	hotPages := make([]int, 0, len(s.pages.pages))
	for pi := range s.pages.pages {
		if hot[pi] {
			hotPages = append(hotPages, pi)
			continue
		}
		raw, stored, ok := s.pages.packPage(pi)
		if ok {
			packed++
			rawBytes += raw
			storedBytes += stored
		}
	}
	// Hot pages: relocate their non-visible rows to new packed pages, leaving the visible rows raw.
	type movedRow struct {
		phys  int
		cells []Cell
		ext   rowExtra
		loc   uint32
	}
	byPage := make(map[int][]movedRow)
	for phys := range n {
		if visible[phys] {
			continue
		}
		loc := s.rows[phys].loc()
		if loc == noRowLoc {
			continue
		}
		pi := int(loc >> pageSlotShift)
		if pi < 0 || pi >= len(hot) || !hot[pi] {
			continue
		}
		byPage[pi] = append(byPage[pi], movedRow{phys: phys, loc: loc, ext: s.rowExtras.get(loc)})
	}
	if len(byPage) == 0 {
		return packed, rawBytes, storedBytes
	}
	stride := s.pages.stride
	width := s.pages.width
	for _, pi := range hotPages {
		rows := byPage[pi]
		if len(rows) == 0 {
			continue
		}
		s.pages.materializePage(pi)
		pg := &s.pages.pages[pi]
		if pg.packed != nil || len(pg.cells) == 0 {
			continue
		}
		for i := range rows {
			slot := int(rows[i].loc & pageSlotMask)
			base := slot * stride
			if base+width > len(pg.cells) {
				rows[i].cells = nil
				continue
			}
			cells := make([]Cell, stride)
			copy(cells, pg.cells[base:base+width])
			rows[i].cells = cells
		}
		for start := 0; start < len(rows); {
			count := min(len(rows)-start, maxPageSlots)
			chunk := rows[start : start+count]
			valid := 0
			for i := range chunk {
				if chunk[i].cells != nil {
					valid++
				}
			}
			if valid == 0 {
				start += count
				continue
			}
			if len(s.pages.pages) >= maxPageCount {
				break
			}
			newCells := make([]Cell, count*stride)
			slot := 0
			newPI := len(s.pages.pages)
			for i := range chunk {
				if chunk[i].cells == nil {
					continue
				}
				copy(newCells[slot*stride:(slot+1)*stride], chunk[i].cells)
				newLoc := uint32(newPI)<<pageSlotShift | uint32(slot)
				s.rows[chunk[i].phys].setLoc(newLoc)
				if chunk[i].ext != (rowExtra{}) {
					s.rowExtras.del(chunk[i].loc)
					s.rowExtras.set(newLoc, chunk[i].ext)
				}
				s.pages.free(chunk[i].loc)
				slot++
			}
			s.pages.pages = append(s.pages.pages, rowPage{
				cells: newCells[:slot*stride], slots: slot, next: slot, live: slot,
			})
			raw, stored, ok := s.pages.packPage(newPI)
			if ok {
				packed++
				rawBytes += raw
				storedBytes += stored
			}
			start += count
		}
	}
	if packed != 0 {
		s.memoIdx = -1
	}
	return packed, rawBytes, storedBytes
}
