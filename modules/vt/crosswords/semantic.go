package crosswords

import (
	"unicode/utf8"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// CommandOutput is the result of an OSC 133 command-output lookup.
type CommandOutput struct {
	Prompt    grid.Line // prompt's first row; valid when HasPrompt
	HasPrompt bool
	Start     grid.Pos // first output cell; valid when HasOutput
	End       grid.Pos // last output cell; valid when HasOutput
	HasOutput bool
	Running   bool
	Truncated bool
}

// SemanticPromptSeen reports whether OSC 133 shell integration has been seen.
func (t *Crosswords) SemanticPromptSeen() bool { return t.osc133.seen }

// LastCommandOutput returns the current or most recent command's output span.
func (t *Crosswords) LastCommandOutput() (CommandOutput, bool) {
	g := t.grid
	if !t.osc133.seen || t.mode.Has(ModeAltScreen) {
		return CommandOutput{}, false
	}
	cursorLine := g.CursorPos().Row
	current, hasCurrent := t.promptStartAtOrAbove(cursorLine)
	if t.osc133.kind == osc133Output {
		running := t.commandRunningFor(current, hasCurrent)
		return t.commandOutputFrom(current, hasCurrent, cursorLine, running)
	}
	if !hasCurrent {
		return CommandOutput{}, false
	}
	cur := current.line
	for {
		above := cur - 1
		if above < g.TopmostLine() {
			return CommandOutput{}, false
		}
		prompt, hasPrompt := t.promptStartAtOrAbove(above)
		out, ok := t.commandOutputFrom(prompt, hasPrompt, above, false)
		if !ok {
			return CommandOutput{}, false
		}
		ran := out.HasOutput || (hasPrompt && g.RowCommandStart(prompt.line))
		if hasPrompt && !ran {
			cur = prompt.line
			continue
		}
		return out, true
	}
}

// CommandOutputAt returns the command-output span for the command covering line.
func (t *Crosswords) CommandOutputAt(line grid.Line) (CommandOutput, bool) {
	g := t.grid
	if !t.osc133.seen || t.mode.Has(ModeAltScreen) {
		return CommandOutput{}, false
	}
	if line < g.TopmostLine() || line > g.BottommostLine() {
		return CommandOutput{}, false
	}
	prompt, hasPrompt := t.promptStartAtOrAbove(line)
	current, hasCurrent := t.promptStartAtOrAbove(g.CursorPos().Row)
	running := t.osc133.kind == osc133Output &&
		hasPrompt == hasCurrent && (!hasPrompt || prompt.line == current.line) &&
		t.commandRunningFor(current, hasCurrent)
	return t.commandOutputFrom(prompt, hasPrompt, line, running)
}

// CommandOutputText extracts the text of a CommandOutput span.
func (t *Crosswords) CommandOutputText(out CommandOutput) (string, bool) {
	if !out.HasOutput {
		return "", false
	}
	return t.boundsText(out.Start, out.End), true
}

func (t *Crosswords) commandRunningFor(prompt promptStart, hasPrompt bool) bool {
	if !t.commandRunning {
		return false
	}
	if !hasPrompt {
		return true
	}
	return !prompt.complete || t.grid.RowCommandStart(prompt.line)
}

type promptStart struct {
	line     grid.Line
	complete bool
}

func (t *Crosswords) promptStartAtOrAbove(line grid.Line) (promptStart, bool) {
	top := t.grid.TopmostLine()
	mark := func(l grid.Line) grid.SemanticPrompt {
		if r := t.grid.Row(l); r.Valid() {
			return r.SemanticPrompt()
		}
		return grid.SemanticPromptNone
	}
	for line >= top {
		switch mark(line) {
		case grid.SemanticPromptNone:
			line--
		case grid.SemanticPromptPrompt:
			return promptStart{line: line, complete: true}, true
		case grid.SemanticPromptContinuation:
			for line > top {
				switch mark(line - 1) {
				case grid.SemanticPromptNone:
					return promptStart{line: line, complete: true}, true
				case grid.SemanticPromptPrompt:
					return promptStart{line: line - 1, complete: true}, true
				case grid.SemanticPromptContinuation:
					line--
				}
			}
			return promptStart{line: line, complete: t.grid.LinesEvicted() == 0}, true
		}
	}
	return promptStart{}, false
}

func (t *Crosswords) nextPromptStart(line grid.Line) (grid.Line, bool) {
	g := t.grid
	bottom := g.BottommostLine()
	mark := func(l grid.Line) grid.SemanticPrompt {
		if r := g.Row(l); r.Valid() {
			return r.SemanticPrompt()
		}
		return grid.SemanticPromptNone
	}
	if mark(line) != grid.SemanticPromptNone {
		for line < bottom && mark(line+1) == grid.SemanticPromptContinuation {
			line++
		}
	}
	for l := line + 1; l <= bottom; l++ {
		if mark(l) != grid.SemanticPromptNone {
			return l, true
		}
	}
	return 0, false
}

func (t *Crosswords) promptBegin(line grid.Line) grid.Pos {
	g := t.grid
	cols := g.Columns()
	bottom := g.BottommostLine()
	rowLine := line
	for {
		row := g.Row(rowLine)
		if row.Valid() {
			cells := row.All()
			lim := min(cols, len(cells))
			for col := range lim {
				if cells[col].SemanticNonOutput() {
					return grid.NewPos(rowLine, grid.Column(col))
				}
			}
			if rowLine >= bottom || cols == 0 || len(cells) < cols || !cells[cols-1].WrapLine() {
				return grid.NewPos(line, 0)
			}
		} else {
			return grid.NewPos(line, 0)
		}
		rowLine++
	}
}

func (t *Crosswords) commandOutputFrom(prompt promptStart, hasPrompt bool, within grid.Line, running bool) (CommandOutput, bool) {
	g := t.grid
	top := g.TopmostLine()
	var scanFrom grid.Line
	var from grid.Pos
	var promptLine grid.Line
	var truncated bool
	var hasPromptLine bool
	switch {
	case hasPrompt:
		scanFrom = prompt.line
		from = t.promptBegin(prompt.line)
		promptLine = prompt.line
		hasPromptLine = true
		truncated = !prompt.complete
	case g.LinesEvicted() > 0:
		scanFrom = top
		from = grid.NewPos(top, 0)
		truncated = true
	default:
		return CommandOutput{}, false
	}
	limitAt := max(scanFrom, within)
	limitLine, hasLimit := t.nextPromptStart(limitAt)
	var limit *grid.Pos
	if hasLimit {
		p := t.promptBegin(limitLine)
		limit = &p
	}
	out := CommandOutput{
		Prompt:    promptLine,
		HasPrompt: hasPromptLine,
		Running:   running,
		Truncated: truncated,
	}
	if start, end, ok := t.outputBounds(from, limit); ok {
		out.Start, out.End, out.HasOutput = start, end, true
	}
	return out, true
}

func (t *Crosswords) outputBounds(from grid.Pos, limit *grid.Pos) (grid.Pos, grid.Pos, bool) {
	g := t.grid
	cols := g.Columns()
	last := g.BottommostLine()
	if limit != nil {
		last = limit.Row
	}
	var start grid.Pos
	var end grid.Pos
	found := false
rows:
	for line := from.Row; line <= last; line++ {
		row := g.Row(line)
		if !row.Valid() {
			continue
		}
		cells := row.All()
		colStart := 0
		if line == from.Row {
			colStart = int(from.Col)
		}
		for col := colStart; col < cols && col < len(cells); col++ {
			pos := grid.NewPos(line, grid.Column(col))
			if limit != nil && posAtOrAfter(pos, *limit) {
				break rows
			}
			cell := cells[col]
			if cell.SemanticNonOutput() {
				if found {
					break rows
				}
				continue
			}
			if hasTextCell(cell) {
				if !found {
					start, found = pos, true
				}
				end = pos
			}
		}
	}
	if !found {
		return grid.Pos{}, grid.Pos{}, false
	}
	row := g.Row(start.Row)
	if row.Valid() {
		cells := row.All()
		allOutput := true
		for col := 0; col < int(start.Col) && col < len(cells); col++ {
			if cells[col].SemanticNonOutput() {
				allOutput = false
				break
			}
		}
		if allOutput {
			start.Col = 0
		}
	}
	return start, end, true
}

func posAtOrAfter(a, b grid.Pos) bool {
	if a.Row != b.Row {
		return a.Row > b.Row
	}
	return a.Col >= b.Col
}

func hasTextCell(c grid.Cell) bool {
	if c.IsBGOnly() {
		return false
	}
	switch c.Char() {
	case 0, ' ', '\t':
		return false
	}
	return true
}

// boundsText renders grid rows start..end as text, mirroring rio's bounds_to_string.
func (t *Crosswords) boundsText(start, end grid.Pos) string {
	g := t.grid
	cols := g.Columns()
	if cols == 0 || end.Row < start.Row {
		return ""
	}
	top, bottom := g.TopmostLine(), g.BottommostLine()
	start.Row = min(max(start.Row, top), bottom)
	end.Row = min(max(end.Row, top), bottom)
	if end.Row < start.Row {
		return ""
	}
	var b []byte
	blankCells := 0
	lastCol := cols - 1
	for line := start.Row; line <= end.Row; line++ {
		startCol := 0
		if line == start.Row {
			startCol = min(max(int(start.Col), 0), lastCol)
		}
		endCol := lastCol
		if line == end.Row {
			endCol = min(max(int(end.Col), 0), lastCol)
		}
		if line <= start.Row || lastCol < 0 || !cellsHaveWrap(g, line-1, lastCol) {
			blankCells = 0
		}
		hadContent := t.appendCellRange(&b, line, startCol, endCol, line == end.Row, &blankCells)
		if !hadContent {
			b = append(b, '\n')
			continue
		}
		wraps := false
		if row := g.Row(line); row.Valid() && lastCol < row.Len() {
			wraps = row.At(grid.Column(lastCol)).WrapLine()
		}
		if endCol >= lastCol && !wraps {
			b = append(b, '\n')
			blankCells = 0
		}
	}
	for len(b) > 0 && b[len(b)-1] == '\n' {
		b = b[:len(b)-1]
	}
	return string(b)
}

func cellsHaveWrap(g *grid.Grid, line grid.Line, col int) bool {
	row := g.Row(line)
	return row.Valid() && col < row.Len() && row.At(grid.Column(col)).WrapLine()
}

// appendCellRange appends one row range; blank cells are buffered until content follows.
func (t *Crosswords) appendCellRange(b *[]byte, line grid.Line, startCol, endCol int, includeWrappedWide bool, blankCells *int) bool {
	g := t.grid
	row := g.Row(line)
	if !row.Valid() || startCol > endCol {
		return false
	}
	cells := row.All()
	cols := g.Columns()
	lineLen := min(int(row.LineLength()), endCol+1)
	if startCol > 0 && startCol < len(cells) && cells[startCol].Wide() == grid.WideSpacer {
		startCol--
	}
	hadContent := false
	tabMode := false
	for next := startCol; next < lineLen && next < len(cells); next++ {
		cell := cells[next]
		if tabMode {
			if t.tabs.at(next) || cell.Char() != 0 {
				tabMode = false
			} else {
				continue
			}
		}
		if cell.Char() == '\t' {
			tabMode = true
		}
		if cell.Wide() == grid.WideSpacer || cell.Wide() == grid.WideLeadingSpacer {
			continue
		}
		ch := cell.Char()
		extrasID := cell.ExtrasID()
		if cell.IsBGOnly() {
			extrasID = 0
		}
		var zw string
		hasGrapheme := cell.HasGrapheme()
		if extrasID != 0 {
			if ex := g.ExtrasContent(extrasID); ex != nil {
				zw = ex.ZeroWidth
				if ex.Block().Scale != 0 {
					// Text block lead exports its own text.
					*b = append(*b, ex.Block().Text...)
					hadContent = true
					continue
				}
			}
		}
		hasExtras := extrasID != 0 || hasGrapheme
		if !hasExtras && (ch == 0 || ch == ' ') {
			*blankCells++
			continue
		}
		for range *blankCells {
			*b = append(*b, ' ')
		}
		*blankCells = 0
		if ch == 0 {
			ch = ' '
		}
		*b = utf8.AppendRune(*b, ch)
		for _, z := range zw {
			*b = utf8.AppendRune(*b, z)
		}
		hadContent = true
	}
	if lineLen == cols && lineLen >= 2 && lineLen-1 < len(cells) &&
		cells[lineLen-1].Wide() == grid.WideLeadingSpacer &&
		includeWrappedWide && line < g.BottommostLine() {
		for range *blankCells {
			*b = append(*b, ' ')
		}
		*blankCells = 0
		if nextRow := g.Row(line + 1); nextRow.Valid() && nextRow.Len() > 0 {
			ch := nextRow.At(0).Char()
			if ch == 0 {
				ch = ' '
			}
			*b = utf8.AppendRune(*b, ch)
			hadContent = true
		}
	}
	return hadContent
}
