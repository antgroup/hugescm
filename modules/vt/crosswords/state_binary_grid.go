// Binary state snapshot grid, row, and history-page encoding.

package crosswords

import (
	"github.com/antgroup/hugescm/modules/vt/codec"
	"github.com/antgroup/hugescm/modules/vt/grid"
)

func putColor(w *stateWriter, color grid.Color) {
	w.putByte(byte(color.Kind()))
	switch color.Kind() {
	case grid.ColorSpec:
		w.putByte(color.R())
		w.putByte(color.G())
		w.putByte(color.B())
	case grid.ColorIndexed:
		w.putByte(color.Index())
	case grid.ColorNamed:
		w.putUvarint(uint64(color.Named()))
	}
}

func getColor(r *stateReader) grid.Color {
	switch grid.ColorKind(r.byteVal()) {
	case grid.ColorDefault:
		return 0
	case grid.ColorSpec:
		red, green, blue := r.byteVal(), r.byteVal(), r.byteVal()
		return grid.RGBColor(red, green, blue)
	case grid.ColorIndexed:
		return grid.IndexedColor(r.byteVal())
	case grid.ColorNamed:
		named := r.uvarint()
		if named > uint64(grid.NamedDimForeground) {
			r.fail()
			return 0
		}
		return grid.NamedColorOf(grid.NamedColor(named))
	default:
		r.fail()
		return 0
	}
}

func putStyleState(w *stateWriter, style grid.Style) {
	putColor(w, style.FG)
	putColor(w, style.BG)
	putColor(w, style.UnderlineColor)
	w.putUvarint(uint64(style.Flags))
}

func getStyleState(r *stateReader) grid.Style {
	fg, bg, underline := getColor(r), getColor(r), getColor(r)
	flags := r.uvarint()
	if flags > 0xFFFF {
		r.fail()
	}
	return grid.Style{FG: fg, BG: bg, UnderlineColor: underline, Flags: grid.CellFlags(flags)}
}

func putExtrasState(w *stateWriter, extra grid.CellExtra) {
	var flags byte
	if extra.Hyperlink != nil {
		flags |= 1
	}
	if len(extra.ZeroWidth) > 0 {
		flags |= 2
	}
	if extra.Block().Scale != 0 {
		flags |= 4
	}
	w.putByte(flags)
	if extra.Hyperlink != nil {
		w.putString(extra.Hyperlink.ID())
		w.putString(extra.Hyperlink.URI())
	}
	if len(extra.ZeroWidth) > 0 {
		w.putRunes([]rune(extra.ZeroWidth))
	}
	if extra.Block().Scale != 0 {
		block := extra.Block()
		w.putString(block.Text)
		w.putByte(block.Scale)
		w.putByte(block.Width)
		w.putByte(block.Numerator)
		w.putByte(block.Denominator)
		w.putByte(block.VAlign)
		w.putByte(block.HAlign)
	}
}

func getExtrasState(r *stateReader) grid.CellExtra {
	flags := r.byteVal()
	if flags&^byte(7) != 0 {
		r.fail()
		return grid.CellExtra{}
	}
	var extra grid.CellExtra
	if flags&1 != 0 {
		id := r.string()
		uri := r.string()
		link := grid.NewHyperlink(&id, uri)
		extra.Hyperlink = &link
	}
	if flags&2 != 0 {
		extra.ZeroWidth = string(r.runes())
	}
	if flags&4 != 0 {
		block := grid.TextBlock{
			Text:        r.string(),
			Scale:       r.byteVal(),
			Width:       r.byteVal(),
			Numerator:   r.byteVal(),
			Denominator: r.byteVal(),
			VAlign:      r.byteVal(),
			HAlign:      r.byteVal(),
		}
		if block.Scale > 7 || block.Width > 7 || block.Numerator > 15 || block.Denominator > 15 ||
			block.VAlign > 2 || block.HAlign > 2 {
			r.fail()
			return grid.CellExtra{}
		}
		extra.TextBlock = &block
	}
	return extra
}

// templateMeta is the cursor-template cell payload the style pair doesn't carry.
type templateMeta struct {
	marks  grid.CellMark
	extras uint32
}

func putTemplateMeta(w *stateWriter, c grid.Cell) {
	w.putUvarint(uint64(c.Marks()))
	w.putUvarint(uint64(c.ExtrasID()))
}

func getTemplateMeta(r *stateReader) templateMeta {
	const knownCellMarks = grid.FlagWrapLine | grid.FlagHyperlink | grid.FlagGrapheme |
		grid.FlagProtected | grid.FlagTextBlockRow | grid.FlagTextBlockBelow | grid.FlagSemanticNonOutput
	marks := grid.CellMark(r.uvarint())
	if marks&^knownCellMarks != 0 {
		r.fail()
	}
	extras := r.uvarint()
	if extras > 0xFFFF {
		r.fail()
	}
	return templateMeta{marks: marks, extras: uint32(extras)}
}

// putGridState writes a grid and returns the buffer offset after its visible screen rows.
func putGridState(w *stateWriter, g *grid.Grid) int {
	w.putUvarint(uint64(g.Columns()))
	w.putUvarint(uint64(g.ScreenLines()))
	w.putUvarint(uint64(g.MaxScrollLimit()))
	cursor := g.CursorPos()
	w.putVarint(int64(cursor.Row))
	w.putUvarint(uint64(cursor.Col))
	w.putBool(g.CursorShouldWrap())
	savedPos, savedWrap, savedOrigin, savedStyle := g.SavedCursorState()
	w.putVarint(int64(savedPos.Row))
	w.putUvarint(uint64(savedPos.Col))
	w.putBool(savedWrap)
	w.putBool(savedOrigin)
	putStyleState(w, savedStyle)
	putStyleState(w, g.PenStyle())
	putTemplateMeta(w, *g.CursorTemplate())
	putTemplateMeta(w, *g.SavedCursorTemplate())

	styleCount := g.StyleTableLen()
	w.putUvarint(uint64(styleCount))
	for id := 1; id <= styleCount; id++ {
		putStyleState(w, g.StyleContent(uint32(id)))
	}
	extrasCount := g.ExtrasTableLen()
	w.putUvarint(uint64(extrasCount))
	for id := 1; id <= extrasCount; id++ {
		extra := g.ExtrasContent(uint32(id))
		if extra == nil || extra.IsEmpty() {
			w.putByte(0)
			continue
		}
		w.putByte(1)
		putExtrasState(w, *extra)
	}

	total := g.ScreenLines() + g.HistorySize()
	visible := g.ScreenLines()
	if total > stateMaxRows || !gridCellsWithinLimit(g.Columns(), total) {
		w.fail()
		return 0
	}
	w.putUvarint(uint64(total))
	putGridRows(w, g, g.BottommostLine(), visible)
	screenEnd := len(w.buf)
	putHistoryPages(w, g, g.BottommostLine()-grid.Line(visible), total-visible)
	return screenEnd
}

// putHistoryPages writes the scrollback as independent raw (0) or flate (1) page blocks.
func putHistoryPages(w *stateWriter, g *grid.Grid, from grid.Line, remaining int) {
	flateCodec, haveFlate := codec.Get(codec.Flate)
	useCompress := stateHistoryCompress && haveFlate
	var page stateWriter
	for remaining > 0 {
		n := min(remaining, stateHistoryPageRows)
		page.buf = page.buf[:0]
		putGridRows(&page, g, from, n)
		comp, ok := compressHistoryPage(flateCodec, useCompress, page.buf)
		if ok {
			w.putByte(1)
			w.putUvarint(uint64(n))
			w.putUvarint(uint64(len(page.buf)))
			w.putUvarint(uint64(len(comp)))
			w.buf = append(w.buf, comp...)
		} else {
			w.putByte(0)
			w.putUvarint(uint64(n))
			w.buf = append(w.buf, page.buf...)
		}
		from -= grid.Line(n)
		remaining -= n
	}
}

// compressHistoryPage returns a compressed body only when it beats the row encoding.
func compressHistoryPage(c codec.Codec, enabled bool, raw []byte) ([]byte, bool) {
	if !enabled || c.EncodeAll == nil || len(raw) < stateCompressMinRaw || len(raw) > stateMaxPageBytes {
		return nil, false
	}
	out := c.EncodeAll(raw, nil)
	if len(out) == 0 || len(out)+16 >= len(raw) {
		return nil, false
	}
	return out, true
}

// rowMeta is the per-row console/semantic metadata.
type rowMeta struct {
	flags        grid.LineFlag
	exitCode     int
	commandStart bool
}

func putRowMeta(w *stateWriter, m rowMeta) {
	w.putUvarint(uint64(m.flags))
	w.putVarint(int64(m.exitCode))
	w.putBool(m.commandStart)
}

func getRowMeta(r *stateReader) rowMeta {
	const knownLineFlags = 0x7FF | 1<<15
	flags := r.uvarint()
	if flags > 0xFFFF || flags&^uint64(knownLineFlags) != 0 {
		r.fail()
	}
	ec := r.varint()
	if int64(int(ec)) != ec {
		r.fail()
	}
	return rowMeta{flags: grid.LineFlag(flags), exitCode: int(ec), commandStart: r.boolVal()}
}

func gridRowMeta(g *grid.Grid, line grid.Line) rowMeta {
	flags, exitCode := g.RowLineMeta(line)
	return rowMeta{flags: flags, exitCode: exitCode, commandStart: g.RowCommandStart(line)}
}

// putGridRows writes count rows descending from line, carrying the repeat-row reference.
func putGridRows(w *stateWriter, g *grid.Grid, from grid.Line, count int) {
	var prev grid.RowRef
	var prevMeta rowMeta
	havePrev := false
	for i := range count {
		line := from - grid.Line(i)
		row := g.Row(line)
		meta := gridRowMeta(g, line)
		if havePrev && rowsEqual(prev, row) && meta == prevMeta {
			w.putByte(2) // identical to the previously written row
			continue
		}
		occ := row.Occ()
		cellCount := occ
		if !row.TailZero() {
			cellCount = row.Len()
		}
		cells := row.All()
		if cellCount > len(cells) {
			cellCount = len(cells)
		}
		runs := rowRunCount(row, cellCount)
		if runs*2 >= cellCount {
			w.putByte(0) // raw cells win: RLE metadata would cost more
			w.putByte(byte(row.SemanticPrompt()))
			putRowMeta(w, meta)
			w.putUvarint(uint64(occ))
			w.putUvarint(uint64(cellCount))
			for col := range cellCount {
				w.putUvarint(uint64(cells[col]))
			}
			prev, prevMeta, havePrev = row, meta, true
			continue
		}
		w.putByte(1)
		w.putByte(byte(row.SemanticPrompt()))
		putRowMeta(w, meta)
		w.putUvarint(uint64(occ))
		w.putUvarint(uint64(cellCount))
		w.putUvarint(uint64(runs))
		for col := 0; col < cellCount; {
			cell := cells[col]
			n := 1
			for col+n < cellCount && cells[col+n] == cell {
				n++
			}
			w.putUvarint(uint64(n))
			w.putUvarint(uint64(cell))
			col += n
		}
		prev, prevMeta, havePrev = row, meta, true
	}
}

// rowsEqual reports whether two rows serialize identically (repeat-row tag).
func rowsEqual(a, b grid.RowRef) bool {
	if a.SemanticPrompt() != b.SemanticPrompt() || a.Occ() != b.Occ() || a.TailZero() != b.TailZero() ||
		a.Blank() != b.Blank() || a.Len() != b.Len() {
		return false
	}
	limit := a.Len()
	if a.TailZero() {
		limit = a.Occ()
	}
	cellsA, cellsB := a.All(), b.All()
	limit = min(limit, len(cellsA), len(cellsB))
	for col := range limit {
		if cellsA[col] != cellsB[col] {
			return false
		}
	}
	return true
}

// rowRunCount counts maximal equal-cell runs up to limit.
func rowRunCount(row grid.RowRef, limit int) int {
	cells := row.All()
	limit = min(limit, len(cells))
	runs := 0
	for col := 0; col < limit; {
		cell := cells[col]
		col++
		for col < limit && cells[col] == cell {
			col++
		}
		runs++
	}
	return runs
}

// gridCellsWithinLimit reports a grid shape the snapshot cell budget accepts.
func gridCellsWithinLimit(columns, total int) bool {
	if columns <= 0 || total <= 0 {
		return false
	}
	return int64(columns)*int64(total) <= stateMaxGridCells
}

func getGridState(r *stateReader, screenOnly, prefix bool) (*grid.Grid, error) {
	columns := int(r.uvarint())
	visible := int(r.uvarint())
	maxScroll := int(r.uvarint())
	if columns < 1 || columns > 65535 || visible < 1 || visible > 65535 || maxScroll < 0 || maxScroll > stateMaxRows {
		return nil, r.bad()
	}
	if !gridCellsWithinLimit(columns, visible) {
		return nil, r.bad()
	}
	cursorRow := r.lineVal()
	cursorCol := int(r.uint32Val())
	cursorWrap := r.boolVal()
	savedRow := r.lineVal()
	savedCol := int(r.uint32Val())
	savedWrap := r.boolVal()
	savedOrigin := r.boolVal()
	savedStyle := getStyleState(r)
	pen := getStyleState(r)
	curTemplate := getTemplateMeta(r)
	savedTemplate := getTemplateMeta(r)

	styleCount := int(r.uvarint())
	if styleCount < 0 || styleCount > stateMaxTable {
		return nil, r.bad()
	}
	styles := make([]grid.Style, styleCount+1)
	for id := 1; id <= styleCount; id++ {
		styles[id] = getStyleState(r)
	}
	extrasCount := int(r.uvarint())
	if extrasCount < 0 || extrasCount > stateMaxTable {
		return nil, r.bad()
	}
	extras := make([]grid.CellExtra, extrasCount+1)
	for id := 1; id <= extrasCount; id++ {
		if r.byteVal() == 0 {
			continue
		}
		extras[id] = getExtrasState(r)
	}
	total := int(r.uvarint())
	if total < visible || total > stateMaxRows || !gridCellsWithinLimit(columns, total) {
		return nil, r.bad()
	}
	if curTemplate.extras >= uint32(len(extras)) || savedTemplate.extras >= uint32(len(extras)) {
		return nil, r.bad()
	}
	if r.err {
		return nil, r.bad()
	}

	g := grid.New(visible, columns, maxScroll)
	g.LoadStyleTable(styles)
	g.LoadExtrasTable(extras)
	count := total
	if screenOnly || prefix {
		count = visible
	}
	rows := make([]grid.RowBuf, count)
	var coldPages []grid.ColdPage
	for line := range visible {
		var prev *grid.RowBuf
		if line > 0 {
			prev = &rows[line-1]
		}
		row, err := readGridRow(r, columns, styles, extras, prev, line > 0)
		if err != nil {
			return nil, err
		}
		rows[line] = row
	}
	if screenOnly || prefix {
		if screenOnly && !prefix && visible < total {
			if _, err := readHistoryPages(r, columns, styles, extras, visible, total, false); err != nil {
				return nil, err
			}
		}
	} else {
		cold, err := readHistoryPages(r, columns, styles, extras, visible, total, true)
		if err != nil {
			return nil, err
		}
		coldPages = cold
	}
	if r.err {
		return nil, r.bad()
	}
	g.Raw().ReplaceInner(rows)
	if len(coldPages) != 0 {
		g.Raw().SetColdPages(coldPages)
	}
	if cursorRow < 0 || int(cursorRow) >= visible || cursorCol < 0 || cursorCol >= columns {
		return nil, r.bad()
	}
	if savedCol < 0 || savedCol >= columns || savedRow < 0 || int(savedRow) >= visible {
		return nil, r.bad()
	}
	g.SetCursorPos(grid.NewPos(cursorRow, grid.Column(cursorCol)))
	g.SetCursorShouldWrap(cursorWrap)
	g.RestoreSavedCursor(grid.NewPos(savedRow, grid.Column(savedCol)), savedWrap, savedOrigin, savedStyle)
	g.SetPenStyle(pen)
	g.SyncPenStyle()
	cur := g.CursorTemplate()
	*cur = cur.WithExtrasID(curTemplate.extras).WithMarks(curTemplate.marks)
	saved := g.SavedCursorTemplate()
	*saved = saved.WithExtrasID(savedTemplate.extras).WithMarks(savedTemplate.marks)
	return g, nil
}

// readGridRow decodes one row tag and body; tag 2 repeats prev.
func readGridRow(r *stateReader, columns int, styles []grid.Style, extras []grid.CellExtra, prev *grid.RowBuf, havePrev bool) (grid.RowBuf, error) {
	tag := r.byteVal()
	if tag == 2 {
		if !havePrev || len(prev.Cells) != columns {
			return grid.RowBuf{}, r.bad()
		}
		row := grid.NewRow(columns)
		row.CopyFrom(prev)
		return row, nil
	}
	if tag > 2 {
		return grid.RowBuf{}, r.bad()
	}
	prompt := grid.SemanticPrompt(r.byteVal())
	meta := getRowMeta(r)
	occ := int(r.uvarint())
	cellCount := int(r.uvarint())
	if occ < 0 || occ > columns || cellCount < occ || cellCount > columns {
		return grid.RowBuf{}, r.bad()
	}
	row := grid.NewRow(columns)
	row.SetSemanticPrompt(prompt)
	row.SetLineFlags(meta.flags)
	row.SetCommandExitCode(meta.exitCode)
	row.SetCommandStart(meta.commandStart)
	switch tag {
	case 0:
		for col := range cellCount {
			cell := grid.Cell(r.uvarint())
			if !cell.IsBGOnly() && (int(cell.StyleID()) >= len(styles) || int(cell.ExtrasID()) >= len(extras)) {
				return grid.RowBuf{}, r.bad()
			}
			row.Put(grid.Column(col), cell)
		}
	case 1:
		runCount := int(r.uvarint())
		if runCount < 0 || runCount > cellCount {
			return grid.RowBuf{}, r.bad()
		}
		col := 0
		for range runCount {
			n := int(r.uvarint())
			cell := grid.Cell(r.uvarint())
			if n < 1 || n > cellCount-col {
				return grid.RowBuf{}, r.bad()
			}
			if !cell.IsBGOnly() && (int(cell.StyleID()) >= len(styles) || int(cell.ExtrasID()) >= len(extras)) {
				return grid.RowBuf{}, r.bad()
			}
			for range n {
				row.Put(grid.Column(col), cell)
				col++
			}
		}
		if col != cellCount {
			return grid.RowBuf{}, r.bad()
		}
	}
	row.SetOcc(occ)
	row.SetTailZero(cellCount == occ)
	return row, nil
}

// readHistoryPages validates page blocks and keeps them encoded for lazy row materialization when keep is true.
func readHistoryPages(r *stateReader, columns int, styles []grid.Style, extras []grid.CellExtra, filled, total int, keep bool) ([]grid.ColdPage, error) {
	var pages []grid.ColdPage
	if keep {
		pages = make([]grid.ColdPage, 0, (total-filled+stateHistoryPageRows-1)/stateHistoryPageRows)
	}
	var scratch []byte
	for filled < total {
		tag := r.byteVal()
		n := int(r.uvarint())
		if n < 1 || n > total-filled || n > stateHistoryPageRows {
			return nil, r.bad()
		}
		switch tag {
		case 0:
			start := r.off
			if err := validatePageRows(r, n, columns, styles, extras, false); err != nil {
				return nil, err
			}
			if keep {
				body := append([]byte(nil), r.buf[start:r.off]...)
				pages = append(pages, coldPage(filled, n, columns, styles, extras, body, 0, codec.Codec{}))
			}
		case 1:
			rawLen := int(r.uvarint())
			compLen := int(r.uvarint())
			if rawLen < 1 || rawLen > stateMaxPageBytes || compLen < 0 || compLen > stateMaxPageBytes {
				return nil, r.bad()
			}
			body := r.raw(compLen)
			if r.err {
				return nil, r.bad()
			}
			c, ok := codecGet(codec.Flate)
			if !ok {
				return nil, r.bad()
			}
			out, err := codec.DecodeBounded(c, body, scratch[:0], rawLen)
			if err != nil || len(out) != rawLen {
				return nil, r.bad()
			}
			if err := validatePageRows(&stateReader{buf: out}, n, columns, styles, extras, true); err != nil {
				return nil, err
			}
			scratch = out[:0]
			if keep {
				pages = append(pages, coldPage(filled, n, columns, styles, extras, append([]byte(nil), body...), rawLen, c))
			}
		default:
			return nil, r.bad()
		}
		filled += n
	}
	return pages, nil
}

// validatePageRows decodes n rows from r, optionally requiring exact consumption.
func validatePageRows(r *stateReader, n, columns int, styles []grid.Style, extras []grid.CellExtra, exact bool) error {
	var last grid.RowBuf
	haveLast := false
	for range n {
		row, err := readGridRow(r, columns, styles, extras, &last, haveLast)
		if err != nil {
			return err
		}
		last, haveLast = row, true
	}
	if r.err || (exact && r.off != len(r.buf)) {
		return r.bad()
	}
	return nil
}

// coldPage builds one independently decoded page; rawLen 0 marks an uncompressed body.
func coldPage(start, count, columns int, styles []grid.Style, extras []grid.CellExtra, body []byte, rawLen int, c codec.Codec) grid.ColdPage {
	return grid.ColdPage{
		Start: start,
		Count: count,
		Decode: func() []grid.RowBuf {
			raw := body
			if rawLen != 0 {
				out, err := codec.DecodeBounded(c, body, nil, rawLen)
				if err != nil || len(out) != rawLen {
					return nil
				}
				raw = out
			}
			return decodePageRows(raw, count, columns, styles, extras)
		},
	}
}

// decodePageRows decodes count rows in page order (newest first).
func decodePageRows(raw []byte, count, columns int, styles []grid.Style, extras []grid.CellExtra) []grid.RowBuf {
	page := &stateReader{buf: raw}
	rows := make([]grid.RowBuf, count)
	var last grid.RowBuf
	haveLast := false
	for i := range count {
		row, err := readGridRow(page, columns, styles, extras, &last, haveLast)
		if err != nil {
			return nil
		}
		rows[i] = row
		last, haveLast = row, true
	}
	if page.err || page.off != len(raw) {
		return nil
	}
	return rows
}
