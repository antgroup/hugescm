package crosswords

import (
	"github.com/antgroup/hugescm/modules/graphemes"
	"github.com/antgroup/hugescm/modules/vt/grid"
)

// PrintSlice drives pre-decoded codepoints; bulkable stretches ride printSliceFast.
func (t *Crosswords) PrintSlice(cps []rune) {
	if len(t.pendingPrepend) != 0 && len(cps) > 0 {
		if t.flushPrependRune(cps[0]) {
			cps = cps[1:]
			if len(cps) == 0 {
				return
			}
		}
	}
	cluster := t.mode.Has(ModeGraphemeCluster)
	i := 0
	if cluster {
		for i < len(cps) && t.continueCluster(cps[i]) {
			i++
		}
	}
	for i < len(cps) {
		if len(t.pendingPrepend) != 0 && t.flushPrependRune(cps[i]) {
			i++
			continue
		}
		i += t.printSliceFast(cps[i:], cluster)
		if i >= len(cps) {
			break
		}
		if cluster && t.continueCluster(cps[i]) {
			i++
			continue
		}
		if cluster {
			if i+1 >= len(cps) || !graphemes.GlueAfter(cps[i], cps[i+1]) {
				t.printClusterUnits(cps[i], nil, t.cpWidth(cps[i]))
				i++
				continue
			}
			i = t.printClusteredTail(cps, i)
		} else {
			t.Print(cps[i])
			i++
		}
	}
}

// printSliceFast lays a bulkable printable stretch into the rows; returns the consumed count.
func (t *Crosswords) printSliceFast(cps []rune, cluster bool) int {
	if len(cps) == 0 ||
		t.singleShift != ssNone ||
		t.charsets[t.activeCharset] != StdAscii ||
		t.mode.Has(ModeInsert) {
		return 0
	}
	// The pen cannot change inside the run, so the template and its wide/spacer projections hoist per call.
	tmpl := t.cellTemplate()
	base := tmpl.WithoutChar()
	leadBase := tmpl.WithWide(grid.WideWide).WithoutChar()
	spacer := tmpl.WithChar(' ').WithWide(grid.WideSpacer)
	cols := t.grid.Columns()
	marginWidth := int(t.marginRightEx) - int(t.marginLeft)
	wideOK := cols >= 2 && marginWidth >= 2
	i := 0
	for i < len(cps) {
		first := cps[i]
		w0 := t.cpWidth(first)
		if w0 == 0 || (w0 == 2 && !wideOK) {
			return i // mirrors Print's gate ORDER: width-0 and one-wide-slice degrade before a pending wrap
		}
		firstPlainWide := wideOK && plainWide(first)
		if t.grid.CursorShouldWrap() {
			t.wrapline()
			if t.grid.CursorShouldWrap() {
				break // parked (DECAWM off): Print owns the parked overwrites
			}
		}
		pos := t.grid.CursorPos()
		col := int(pos.Col)
		// DECSLRM print limit, recomputed per segment: Print's limit follows the cursor.
		rightEx := cols
		if col < int(t.marginRightEx) {
			rightEx = int(t.marginRightEx)
		}
		avail := rightEx - col
		if avail <= 0 {
			break
		}
		// Scan the units that fit this row's slice; widths are recorded once for the write pass.
		if cap(t.sliceWidths) < avail {
			t.sliceWidths = make([]uint8, avail)
		}
		wbuf := t.sliceWidths[:avail]
		src := cps[i:]
		cellCount := 0
		n := 0
		prefixW := uint8(0)
		held := false
		switch {
		case firstPlainWide:
			// Leading plain wide runes are width 2 and pair glue-free; skip both probes.
			for n < len(src) && n < avail/2 && plainWide(src[n]) {
				n++
			}
			if cluster && n > 0 && n < len(src) && graphemes.GlueAfter(src[n-1], src[n]) {
				n--
				held = true // the held rune starts a cluster; the per-rune path owns it
			}
			prefixW = 2
			cellCount = 2 * n
		case src[0] >= 0x20 && src[0] <= 0x7E:
			// Leading printable ASCII is width 1 and pair glue-free; skip both probes.
			for n < len(src) && n < avail && src[n] >= 0x20 && src[n] <= 0x7E {
				n++
			}
			if cluster && n > 0 && n < len(src) && graphemes.GlueAfter(src[n-1], src[n]) {
				n--
				held = true
			}
			prefixW = 1
			cellCount = n
		}
		prefix := n
		if held {
			src = src[:n] // the held rune starts a cluster; the per-rune path owns it
		}
		for u := n; u < len(src); u++ {
			c := src[u]
			// A printable-ASCII run inside mixed text skips the per-rune probes too.
			if c >= 0x20 && c <= 0x7E {
				limit := avail - cellCount
				if limit == 0 {
					break
				}
				end := u
				for end < len(src) && end-u < limit && src[end] >= 0x20 && src[end] <= 0x7E {
					end++
				}
				glued := false
				if cluster && end < len(src) && graphemes.GlueAfter(src[end-1], src[end]) {
					end--
					glued = true
				}
				if end > u {
					for x := u; x < end; x++ {
						wbuf[x] = 1
					}
					cellCount += end - u
					n = end
					u = end - 1
					if glued || cellCount == avail {
						break
					}
					continue
				}
				if glued {
					break // the cluster at u rides printClusteredTail
				}
			}
			// A plain-wide run inside mixed text skips the per-rune probes too.
			if wideOK && (u > 0 || firstPlainWide) && c >= 0x1100 && plainWide(c) {
				limit := (avail - cellCount) / 2
				if limit == 0 {
					break
				}
				end := u
				for end < len(src) && end-u < limit && plainWide(src[end]) {
					end++
				}
				glued := false
				if cluster && end < len(src) && graphemes.GlueAfter(src[end-1], src[end]) {
					end--
					glued = true
				}
				if end > u {
					for x := u; x < end; x++ {
						wbuf[x] = 2
					}
					cellCount += 2 * (end - u)
					n = end
					u = end - 1
					if glued || cellCount == avail {
						break
					}
					continue
				}
				if glued {
					break // the cluster at u rides printClusteredTail
				}
			}
			w := w0
			if u > 0 {
				w = t.cpWidth(c)
			}
			if w == 0 {
				break // zero-width (combining/VS) rides the attach paths per-rune
			}
			if w == 2 && !wideOK {
				break // the one-wide-slice degrade is a per-unit Print decision
			}
			if cluster && u+1 < len(src) && graphemes.GlueAfter(c, src[u+1]) {
				break // multi-codepoint cluster rides printClusteredTail
			}
			if cellCount+w > avail {
				break // does not fit: Print owns the wrap dance at the fit edge
			}
			wbuf[u] = uint8(w)
			cellCount += w
			n = u + 1
			if cellCount == avail {
				break
			}
		}
		if n == 0 {
			break
		}
		// A mixed segment reads the per-unit widths; a homogeneous one never does.
		if n > prefix {
			for x := range prefix {
				wbuf[x] = prefixW
			}
		}
		row := t.grid.Row(pos.Row)
		// Overwrite rules ②③④ gate the run: bulk only the cells before the first block cell; the block cell itself rides the per-rune gate in writeCursorCharWith.
		if t.anyTextBlocks {
			if off := t.blockCellOffset(pos.Row, col, cellCount); off >= 0 {
				m2, wsum := 0, 0
				for u := range n {
					w := wbuf[u]
					if u < prefix {
						w = prefixW
					}
					if wsum+int(w) > off {
						break
					}
					wsum += int(w)
					m2 = u + 1
				}
				n, cellCount = m2, wsum
			}
		}
		if n == 0 {
			break
		}
		t.printSliceSeams(row, pos.Row, col, col+cellCount)
		seg := row.MutRange(grid.Column(col), grid.Column(col+cellCount))[:cellCount:cellCount]
		run := cps[i : i+n]
		switch cellCount {
		case 2 * n:
			// All wide: the lead holds the codepoint, its spacer is a template blank space.
			k := 0
			for _, c := range run {
				seg[k] = leadBase | grid.Cell(c)
				seg[k+1] = spacer
				k += 2
			}
		case n:
			for k, c := range run {
				seg[k] = base | grid.Cell(c)
			}
		default:
			k := 0
			for u, c := range run {
				if wbuf[u] == 2 {
					seg[k] = leadBase | grid.Cell(c)
					seg[k+1] = spacer
					k += 2
				} else {
					seg[k] = base | grid.Cell(c)
					k++
				}
			}
		}
		// The bypassed Put auto-mark: the interned Extras id is shareable (COW).
		if tmpl.ExtrasID() != 0 {
			t.grid.NoteExtras(pos.Row)
		}
		t.precedingChar = cps[i+n-1]
		i += n
		// Print's advance: the cursor PARKS on the last written cell with shouldWrap set.
		end := col + cellCount
		if end >= rightEx {
			t.grid.SetCursorPos(grid.NewPos(pos.Row, grid.Column(rightEx-1)))
			t.grid.SetCursorShouldWrap(true)
		} else {
			t.grid.SetCursorPos(grid.NewPos(pos.Row, grid.Column(end)))
		}
	}
	return i
}

// blockCellOffset returns the first block cell's offset in row l's [col, col+n) span, or -1 when block-free (markers directly, leads via extras), so bulk stops where the overwrite rules own the write.
func (t *Crosswords) blockCellOffset(l grid.Line, col, n int) int {
	end := min(col+n, t.grid.Columns())
	for c := col; c < end; c++ {
		cell := t.grid.Cell(grid.NewPos(l, grid.Column(c)))
		if cell.HasTextBlockRow() || cell.HasTextBlockBelow() {
			return c - col
		}
		if id := cell.ExtrasID(); id != 0 {
			if e := t.grid.ExtrasContent(id); e != nil && e.Block().Scale != 0 {
				return c - col
			}
		}
	}
	return -1
}

// printSliceSeams repairs wide pairs straddling [a, b), mirroring cleanWideSeam.
func (t *Crosswords) printSliceSeams(row grid.RowRef, l grid.Line, a, b int) {
	cols := t.grid.Columns()
	if a >= cols || b <= a {
		return
	}
	// Cross-row LeadingSpacer: any write at col ≤ 1 severs it.
	if a <= 1 && l != t.grid.TopmostLine() {
		prev := t.grid.CellMut(grid.NewPos(l-1, t.grid.LastColumn()))
		if prev.Wide() == grid.WideLeadingSpacer {
			*prev = prev.WithWide(grid.WideNarrow)
			t.markLineDirty(int(l) - 1)
		}
	}
	left := row.At(grid.Column(a))
	switch left.Wide() {
	case grid.WideWide:
		// Old lead at a: its spacer at a+1 drops the wide bits, unless this segment replaces it.
		if a+1 >= b && a+1 < cols {
			p := t.grid.CellMut(grid.NewPos(l, grid.Column(a+1)))
			*p = p.WithWide(grid.WideNarrow)
		}
	case grid.WideSpacer:
		// A write over the spacer blanks its lead at a-1 (WRAPLINE survives for reflow).
		if a > 0 {
			lead := t.grid.CellMut(grid.NewPos(l, grid.Column(a-1)))
			*lead = grid.MakeCell(0, 0, 0, lead.RebuildMarks(), grid.WideNarrow)
		}
	}
	if b-1 == a {
		return
	}
	switch row.At(grid.Column(b - 1)).Wide() {
	case grid.WideWide:
		// The segment's last cell was an old lead; its spacer at b drops the wide bits.
		if b < cols {
			p := t.grid.CellMut(grid.NewPos(l, grid.Column(b)))
			*p = p.WithWide(grid.WideNarrow)
		}
	}
}
