// Package vtedit is a build-agnostic cooked-input line editor over vtparse events: insert/overtype, history browsing, arrows/Home/End/Delete, Enter, Ctrl-Z, CtrlWakeupMask.
// Every edit appends the VT bytes a host terminal needs to redraw the whole line, so echo sits next to the buffer that drives it.
// Pure Go, table-testable on any host.
package vtedit

import (
	"strconv"

	"github.com/antgroup/hugescm/modules/displaywidth"
	"github.com/antgroup/hugescm/modules/vt/console/vtparse"
)

// History supplies Up/Down command-history browsing; the editor owns no history itself.
type History interface {
	BrowseUp(current []byte) (line []byte, ok bool)
	BrowseDown() (line []byte, ok bool)
	BreakBrowse()
}

// Options carries the request's cooked-read policy bits (CONSOLE_READCONSOLE_MSG).
type Options struct {
	ProcessedInput  bool   // ENABLE_PROCESSED_INPUT: Ctrl-C ends the read
	ProcessControlZ bool   // request.ProcessControlZ: Ctrl-Z submits the line
	WakeupMask      uint32 // CtrlWakeupMask: character 1..26 completes the line
}

// Editor maintains a single editable console line and the echo bytes that redraw it.
type Editor struct {
	line   []byte // committed bytes of the line so far
	cursor int    // byte cursor within [0, len(line)]
	echo   []byte // pending VT redraw bytes

	overtype bool // Insert toggles overwrite mode (corehost line_editor insert_)
	history  History
	options  Options

	done        bool // line finished (Enter, Ctrl-Z, or wakeup key)
	interrupted bool // Ctrl-C under ENABLE_PROCESSED_INPUT

	// originX/originY are the cell the line starts at; width is the terminal column count (0 = no wrap-aware math).
	originX, originY, width int
	prevRow, prevCol        int // cell just past the last rendered line
}

// New returns an editor for an origin-free line.
func New() *Editor { return NewAt(0, 0, 0) }

// NewAt returns an editor for a line starting at (x, y) on a width-wide terminal; width 0 keeps the origin-free behavior.
func NewAt(x, y, width int) *Editor {
	return &Editor{originX: x, originY: y, width: width, prevRow: y, prevCol: x}
}

// Assign seeds the line and parks the cursor at its end without emitting echo.
func (e *Editor) Assign(line []byte) {
	e.line = append(e.line[:0], line...)
	e.cursor = len(e.line)
}

// Line returns the committed line bytes.
func (e *Editor) Line() []byte { return e.line }

// Cursor returns the byte offset of the cursor.
func (e *Editor) Cursor() int { return e.cursor }

// Done reports whether the line finished.
func (e *Editor) Done() bool { return e.done }

// Interrupted reports whether Ctrl-C ended the read.
func (e *Editor) Interrupted() bool { return e.interrupted }

// Finished reports whether the editor is in a terminal state awaiting Reset.
func (e *Editor) Finished() bool { return e.done || e.interrupted }

// Overtype reports whether insert mode is overwrite.
func (e *Editor) Overtype() bool { return e.overtype }

// SetHistory installs the Up/Down history source.
func (e *Editor) SetHistory(h History) { e.history = h }

// SetOptions installs the cooked-read policy bits.
func (e *Editor) SetOptions(o Options) { e.options = o }

// Echo returns and clears pending VT bytes to flush to the host terminal.
func (e *Editor) Echo() []byte {
	out := e.echo
	e.echo = nil
	return out
}

// Reset clears the line, echo, and terminal state.
func (e *Editor) Reset() {
	e.line = e.line[:0]
	e.cursor = 0
	e.echo = nil
	e.done = false
	e.interrupted = false
	e.prevRow, e.prevCol = e.originY, e.originX
}

// Apply feeds one VT event into the editor.
func (e *Editor) Apply(ev vtparse.Event) {
	if e.Finished() {
		return
	}
	switch ev.Kind {
	case vtparse.KindText:
		e.insert(ev.Text, true)
	case vtparse.KindControl:
		e.control(ev.Final)
	case vtparse.KindCSI:
		e.csi(ev.Final, ev.Params)
	}
}

// redraw rewrites the line from its origin, erases any longer previous rendering, and parks the cursor.
func (e *Editor) redraw() {
	b := appendCUP(e.echo, e.originY, e.originX)
	b = append(b, visibleLine(e.line)...)
	endRow, endCol := e.cellAfter(e.line)
	if e.width <= 0 {
		end := e.originX + displaywidth.Bytes(e.line)
		prev := e.prevCol
		if end < prev {
			b = append(b, "\x1b[K"...)
		}
		row, col := e.originY, e.originX+displaywidth.Bytes(e.line[:e.cursor])
		e.echo = appendCUP(b, row, col)
		e.prevCol = end
		return
	}
	b = e.appendErase(b, endRow, endCol)
	row, col := e.cellAfter(e.line[:e.cursor])
	e.echo = appendCUP(b, row, col)
	e.prevRow, e.prevCol = endRow, endCol
}

// appendErase clears the previous rendering's cells past (row, col), row-major.
func (e *Editor) appendErase(b []byte, row, col int) []byte {
	endRow, endCol := e.prevRow, e.prevCol
	if row*e.width+col >= endRow*e.width+endCol {
		return b
	}
	b = appendCUP(b, row, col)
	b = append(b, "\x1b[K"...)
	for r := row + 1; r < endRow; r++ {
		b = appendCUP(b, r, 0)
		b = append(b, "\x1b[K"...)
	}
	if endRow > row && endCol > 0 {
		b = appendCUP(b, endRow, 0)
		b = append(b, "\x1b["...)
		b = strconv.AppendInt(b, int64(endCol), 10)
		b = append(b, 'X')
	}
	return b
}

// cellAfter walks the UTF-8 prefix and returns the terminal cell after it, wrapping a wide cluster that does not fit.
func (e *Editor) cellAfter(prefix []byte) (row, col int) {
	if e.width <= 0 {
		return e.originY, e.originX + displaywidth.Bytes(prefix)
	}
	x, y := e.originX, e.originY
	g := displaywidth.BytesGraphemes(prefix)
	for g.Next() {
		w := displaywidth.Bytes(g.Value())
		if w <= 0 {
			continue
		}
		if x+w > e.width {
			x, y = 0, y+1
		}
		x += w
		if x >= e.width {
			x, y = 0, y+1
		}
	}
	return y, x
}

// visibleLine strips zero-width graphemes so they never reach the terminal as control actions.
func visibleLine(line []byte) []byte {
	out := make([]byte, 0, len(line))
	g := displaywidth.BytesGraphemes(line)
	for g.Next() {
		v := g.Value()
		if displaywidth.Bytes(v) > 0 {
			out = append(out, v...)
		}
	}
	return out
}

func appendCUP(b []byte, row, col int) []byte {
	b = append(b, "\x1b["...)
	b = strconv.AppendInt(b, int64(row+1), 10)
	b = append(b, ';')
	b = strconv.AppendInt(b, int64(col+1), 10)
	return append(b, 'H')
}

// insert appends a UTF-8 run; overtype replaces one grapheme per inserted grapheme.
func (e *Editor) insert(p []byte, breakBrowse bool) {
	if len(p) == 0 {
		return
	}
	if breakBrowse && e.history != nil {
		e.history.BreakBrowse()
	}
	g := displaywidth.BytesGraphemes(p)
	for g.Next() {
		v := g.Value()
		if len(v) == 0 {
			continue
		}
		if e.overtype && e.cursor < len(e.line) {
			e.line = append(e.line[:e.cursor], e.line[nextGraphemeEnd(e.line, e.cursor):]...)
		}
		tail := append([]byte(nil), e.line[e.cursor:]...)
		e.line = append(e.line[:e.cursor], v...)
		e.line = append(e.line, tail...)
		e.cursor += len(v)
	}
	e.redraw()
}

// assign replaces the line with a browsed history entry and parks the cursor at its end.
func (e *Editor) assign(p []byte) {
	e.line = append(e.line[:0], p...)
	e.cursor = len(e.line)
	e.redraw()
}

func (e *Editor) control(c byte) {
	// Masked control characters win over Enter (corehost checks the mask first).
	if c >= 1 && c <= 26 {
		if c == 3 && e.options.ProcessedInput {
			e.interrupted = true
			return
		}
		if c == 26 && e.options.ProcessedInput && e.options.ProcessControlZ {
			e.finish()
			return
		}
		if e.options.WakeupMask&(1<<(c-1)) != 0 {
			e.insert([]byte{c}, false)
			e.done = true
			return
		}
	}
	switch c {
	case '\r', '\n', 0x0b, 0x0c: // CR/LF/VT/FF finalize the line
		e.finish()
	case '\b', 0x7f: // BS; DEL is the tty spelling
		e.backspace()
	case '\t': // HT advances to the next 8-column tab stop with spaces
		e.tab()
	}
}

func (e *Editor) finish() {
	e.echo = append(e.echo, '\r', '\n')
	e.done = true
}

func (e *Editor) tab() {
	col := displaywidth.Bytes(e.line[:e.cursor])
	target := (col/8 + 1) * 8
	pad := make([]byte, 0, target-col)
	for i := col; i < target; i++ {
		pad = append(pad, ' ')
	}
	e.insert(pad, false)
}

func (e *Editor) backspace() {
	if e.cursor == 0 {
		return
	}
	start := prevGraphemeStart(e.line, e.cursor)
	e.line = append(e.line[:start], e.line[e.cursor:]...)
	e.cursor = start
	if e.history != nil {
		e.history.BreakBrowse()
	}
	e.redraw()
}

// prevGraphemeStart returns the start of the grapheme cluster ending at cursor.
func prevGraphemeStart(b []byte, cursor int) int {
	pos, start := 0, 0
	for g := displaywidth.BytesGraphemes(b[:cursor]); g.Next(); {
		start = pos
		pos += len(g.Value())
	}
	return start
}

// nextGraphemeEnd returns the end of the grapheme cluster starting at cursor.
func nextGraphemeEnd(b []byte, cursor int) int {
	g := displaywidth.BytesGraphemes(b[cursor:])
	if !g.Next() || len(g.Value()) == 0 {
		return cursor
	}
	return cursor + len(g.Value())
}

func (e *Editor) csi(final byte, params []int) {
	param := func(i, def int) int {
		if i >= len(params) {
			return def
		}
		return params[i]
	}
	switch final {
	case 'A': // Up: previous history entry
		e.browseUp()
	case 'B': // Down: next history entry, then the saved input
		e.browseDown()
	case 'C': // cursor right
		for n := max(param(0, 1), 1); n > 0 && e.cursor < len(e.line); n-- {
			end := nextGraphemeEnd(e.line, e.cursor)
			if end == e.cursor {
				break
			}
			e.cursor = end
		}
		e.redraw()
	case 'D': // cursor left
		for n := max(param(0, 1), 1); n > 0 && e.cursor > 0; n-- {
			e.cursor = prevGraphemeStart(e.line, e.cursor)
		}
		e.redraw()
	case 'H', 'f': // Home
		e.cursor = 0
		e.redraw()
	case 'F': // End (xterm)
		e.cursor = len(e.line)
		e.redraw()
	case '~': // xterm PC keys
		switch param(0, 0) {
		case 1, 7: // Home
			e.cursor = 0
			e.redraw()
		case 4, 8: // End
			e.cursor = len(e.line)
			e.redraw()
		case 3: // Delete
			e.delete()
		case 2: // Insert toggles overtype
			e.overtype = !e.overtype
		}
	}
}

func (e *Editor) browseUp() {
	if e.history == nil {
		return
	}
	if line, ok := e.history.BrowseUp(e.line); ok {
		e.assign(line)
	}
}

func (e *Editor) browseDown() {
	if e.history == nil {
		return
	}
	if line, ok := e.history.BrowseDown(); ok {
		e.assign(line)
	}
}

func (e *Editor) delete() {
	if e.cursor >= len(e.line) {
		return
	}
	e.line = append(e.line[:e.cursor], e.line[nextGraphemeEnd(e.line, e.cursor):]...)
	e.redraw()
}
