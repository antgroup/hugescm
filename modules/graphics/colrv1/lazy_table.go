package colrv1

import "fmt"

// LazyTable is the leaf-owned lazy COLR reader over raw table bytes: the v0 arrays and the v1
// index constants load at construction, while every paint subtree, layer window and clip box
// parses ON DEMAND from the raw bytes at search time. The copied reader (provenanceTables.go)
// materializes the WHOLE graph eagerly — correct for protocol payloads, but a big installed
// font (Noto Color Emoji: ~4k base glyphs, ~76k layer paints) pays ~10ms of allocation-bound
// graph build on the first glyph, which breaks the terminal slot's cold first-paint budget.
// Lazy decode keeps the identical method surface (ColorTable), so the paint walker cannot tell
// the two apart. All state is fixed at construction — per call it parses — single-goroutine use
// per the renderer contract; a LookPathHit's paint is a benign repeated parse (small subtree).
type LazyTable struct {
	src     []byte // the raw COLR table bytes every lazy parse reads against
	colr0          // the v0 prologue + arrays (eager: tiny, and the v0 fallback lane)
	bglOff  int    // absolute offset of the v1 BaseGlyphList (0 = absent)
	bglN    int    // baseGlyphPaintRecord count (fixed 6-byte stride)
	llOff   int    // absolute offset of the v1 LayerList (0 = absent)
	llN     int    // layer-paint count (fixed 4-byte stride offsets)
	clipOff int    // absolute offset of the v1 ClipList (0 = absent)
	clipN   int    // clip-record count (fixed 7-byte stride)
}

// ColorTable is the reader seam the paint walker consumes: the eager *Table and the lazy
// *LazyTable both satisfy it, so Spec carries either without the walker knowing which.
type ColorTable interface {
	Search(gid GlyphID) (PaintTable, bool)
	LayerPaints(p PaintColrLayers) ([]PaintTable, error)
	ClipBoxFor(gid uint16) (xMin, yMin, xMax, yMax float64, ok bool)
}

// ParseCOLRLazy builds the on-demand reader: the header walk is a handful of fixed-size reads,
// no paint graph nodes are materialized here.
func ParseCOLRLazy(src []byte) (*LazyTable, error) {
	header, _, err := parseColr0(src)
	if err != nil {
		return nil, err
	}
	for _, rec := range header.baseGlyphRecords {
		if end := int(rec.FirstLayerIndex) + int(rec.NumLayers); end > len(header.layerRecords) {
			return nil, fmt.Errorf("invalid COLR base glyph record: layers [%d, %d] out of range (%d)", rec.FirstLayerIndex, end, len(header.layerRecords))
		}
	}
	lt := &LazyTable{src: src, colr0: header}
	if header.Version == 0 {
		return lt, nil
	}
	if header.Version != 1 {
		return nil, fmt.Errorf("unsupported version for COLR: %d", header.Version)
	}
	const v1Fields = 14 // the five Offset32s start here (bgl / layerList / clipList / varIndexMap / IVS)
	if len(src) < v1Fields+20 {
		return nil, fmt.Errorf("reading COLR1: EOF: expected length: %d, got %d", v1Fields+20, len(src))
	}
	lt.bglOff = u32At(src, v1Fields)
	lt.llOff = u32At(src, v1Fields+4)
	lt.clipOff = u32At(src, v1Fields+8)
	// varIndexMap / ItemVariationStore offsets stay unread: the protocol resolves at the default instance.
	if nt := lt.bglOff; nt != 0 {
		if len(src) < nt+4 {
			return nil, fmt.Errorf("reading BaseGlyphList: EOF at %d (len %d)", nt+4, len(src))
		}
		lt.bglN = u32At(src, nt)
		if len(src) < nt+4+lt.bglN*6 {
			return nil, fmt.Errorf("reading BaseGlyphList: records out of range (%d)", lt.bglN)
		}
	}
	if nt := lt.llOff; nt != 0 {
		if len(src) < nt+4 {
			return nil, fmt.Errorf("reading LayerList: EOF at %d (len %d)", nt+4, len(src))
		}
		lt.llN = u32At(src, nt)
		if len(src) < nt+4+lt.llN*4 {
			return nil, fmt.Errorf("reading LayerList: offsets out of range (%d)", lt.llN)
		}
	}
	if nt := lt.clipOff; nt != 0 {
		if len(src) < nt+5 {
			return nil, fmt.Errorf("reading ClipList: EOF at %d (len %d)", nt+5, len(src))
		}
		lt.clipN = u32At(src, nt+1)
		if len(src) < nt+5+lt.clipN*7 {
			return nil, fmt.Errorf("reading ClipList: records out of range (%d)", lt.clipN)
		}
	}
	return lt, nil
}

func u32At(b []byte, off int) int {
	return int(uint32(b[off])<<24 | uint32(b[off+1])<<16 | uint32(b[off+2])<<8 | uint32(b[off+3]))
}

func u16At(b []byte, off int) int { return int(uint16(b[off])<<8 | uint16(b[off+1])) }

// Search answers the base glyph's paint: v1 records first (fixed-stride bisect over the raw region,
// each hit parses its subtree from the bytes at the record's absolute offset), then the v0 lane.
func (lt *LazyTable) Search(gid GlyphID) (PaintTable, bool) {
	if lt == nil {
		return nil, false
	}
	if lt.bglOff != 0 {
		lo, n := 0, lt.bglN
		recs := lt.bglOff + 4
		for lo < n {
			mid := lo + (n-lo)/2
			mg := u16At(lt.src, recs+mid*6)
			if gid < GlyphID(mg) {
				n = mid
			} else if gid > GlyphID(mg) {
				lo = mid + 1
			} else {
				off := u32At(lt.src, recs+mid*6+2) // relative to the BaseGlyphList table start
				abs := lt.bglOff + off
				if off == 0 || abs >= len(lt.src) {
					return nil, false
				}
				p, _, err := parsePaintTableN(lt.src[abs:], 0)
				if err != nil {
					return nil, false
				}
				return p, true
			}
		}
	}
	p, ok := lt.colr0.paintForGlyph(gid)
	if !ok {
		return nil, false
	}
	return PaintColrLayersResolved(p), true
}

// LayerPaints resolves a PaintColrLayers window by parsing exactly the referenced layer paints.
func (lt *LazyTable) LayerPaints(p PaintColrLayers) ([]PaintTable, error) {
	first := int(p.FirstLayerIndex)
	last := first + int(p.NumLayers)
	if last > lt.llN {
		return nil, fmt.Errorf("out of bounds PaintColrLayers: expected %d, got %d", last, lt.llN)
	}
	out := make([]PaintTable, 0, int(p.NumLayers))
	offs := lt.llOff + 4
	for i := first; i < last; i++ {
		off := u32At(lt.src, offs+i*4)
		// ignore null offsets exactly as the eager reader does: the slot stays nil in the window
		if off == 0 {
			out = append(out, nil)
			continue
		}
		abs := lt.llOff + off
		if abs >= len(lt.src) {
			return nil, fmt.Errorf("out of bounds LayerList offset %d", abs)
		}
		pt, _, err := parsePaintTableN(lt.src[abs:], 0)
		if err != nil {
			return nil, err
		}
		out = append(out, pt)
	}
	return out, nil
}

// ClipBoxFor answers the base glyph's clip rectangle: bisect the raw 7-byte clip records,
// then parse only the matching record's ClipBox.
func (lt *LazyTable) ClipBoxFor(gid uint16) (xMin, yMin, xMax, yMax float64, ok bool) {
	if lt == nil || lt.clipOff == 0 {
		return 0, 0, 0, 0, false
	}
	recs := lt.clipOff + 5
	lo, n := 0, lt.clipN
	for lo < n {
		mid := lo + (n-lo)/2
		start, end := u16At(lt.src, recs+mid*7), u16At(lt.src, recs+mid*7+2)
		if gid < uint16(start) {
			n = mid
		} else if gid > uint16(end) {
			lo = mid + 1
		} else {
			abs := lt.clipOff + int(readUint24(lt.src[recs+mid*7+4:]))
			if abs > 0 && abs < len(lt.src) {
				box, _, err := ParseClipBox(lt.src[abs:])
				if err == nil {
					switch b := box.(type) {
					case ClipBoxFormat1:
						return float64(b.XMin), float64(b.YMin), float64(b.XMax), float64(b.YMax), true
					case ClipBoxFormat2:
						return float64(b.XMin), float64(b.YMin), float64(b.XMax), float64(b.YMax), true
					}
				}
			}
			return 0, 0, 0, 0, false
		}
	}
	return 0, 0, 0, 0, false
}
