// Grid search entry points and match scanning.

package vt

import (
	"bytes"
	"regexp"
	"sort"
	"strings"
	"unicode"
	utf8enc "unicode/utf8"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// SearchEpoch changes whenever scroll or reflow renumbers grid lines, invalidating match tables.
func (s *Surface) SearchEpoch() uint64 {
	if s.reent.detect("SearchEpoch") {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.searchEpochLocked()
}

// searchEpochLocked is the epoch mix, called with mu held.
func (s *Surface) searchEpochLocked() uint64 {
	g := s.term.Grid()
	h := uint64(14695981039346656037)
	mix := func(v uint64) { h ^= v; h *= 1099511628211 }
	mix(g.LinesEvicted())
	mix(uint64(g.HistorySize()))
	mix(uint64(g.Columns()))
	mix(g.RowMoveGen())
	if h == 0 {
		h = 1
	}
	return h
}

// GridMatch is one Ctrl+F hit on a logical line (negative Line is scrollback); EndLine equals Line unless soft-wrapped.
type GridMatch struct {
	Line     int32
	StartCol uint16
	EndLine  int32
	EndCol   uint16
	// endSet marks EndLine as authoritative; false leaves a legacy zero value meaning "same line".
	endSet bool
}

// LastLine is EndLine, clamped up to Line so zero-value single-row matches stay valid.
func (m GridMatch) LastLine() int32 {
	if m.endSet || m.EndLine != 0 {
		if m.EndLine < m.Line {
			return m.Line
		}
		return m.EndLine
	}
	return m.Line
}

// SegmentAt returns the match's inclusive column span on line, clipped to columns; ok is false off the match.
func (m GridMatch) SegmentAt(line int32, columns int) (start, end uint16, ok bool) {
	if columns <= 0 || line < m.Line || line > m.LastLine() {
		return 0, 0, false
	}
	if line == m.Line {
		start = m.StartCol
	}
	end = uint16(columns - 1)
	if line == m.LastLine() {
		end = m.EndCol
	}
	if int(start) >= columns {
		return 0, 0, false
	}
	if int(end) >= columns {
		end = uint16(columns - 1)
	}
	if end < start {
		end = start
	}
	return start, end, true
}

// CommandMark is one command-start row from OSC 133/633 prompt markers,
// in grid Line coordinates (negative values are scrollback).
type CommandMark struct {
	Line        int32
	CommandLine string
	ExitCode    int
}

// CommandMarks scans the buffer for prompt-start rows in line order
// (oldest first); continuation rows are skipped.
func (s *Surface) CommandMarks() []CommandMark {
	if s.reent.detect("CommandMarks") {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.term.Grid()
	var out []CommandMark
	for l := g.TopmostLine(); l <= g.BottommostLine(); l++ {
		prompt, commandLine, exitCode := g.RowPromptMeta(l)
		if prompt != grid.SemanticPromptPrompt {
			continue
		}
		out = append(out, CommandMark{Line: int32(l), CommandLine: commandLine, ExitCode: exitCode})
	}
	return out
}

// SearchOptions tunes [Surface.SearchGrid]; Regex falls back to literal on compile failure.
type SearchOptions struct {
	Regex         bool
	CaseSensitive bool
	WholeWord     bool
}

// SearchGrid scans the full grid for `query` (spacers skipped); runs under [Surface.mu].
func (s *Surface) SearchGrid(query string, opts SearchOptions) []GridMatch {
	if s.reent.detect("SearchGrid") {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scanGrid(query, opts)
}

// SearchGridStamped takes the scan + epoch in ONE locked read, avoiding the scan/stamp TOCTOU.
func (s *Surface) SearchGridStamped(query string, opts SearchOptions) ([]GridMatch, uint64) {
	if s.reent.detect("SearchGridStamped") {
		return nil, 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scanGrid(query, opts), s.searchEpochLocked()
}

// SearchLineRange returns the live line span in one locked read; spent grid reports bot < top.
func (s *Surface) SearchLineRange() (top, bot int32) {
	if s.reent.detect("SearchLineRange") {
		return 0, 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.term.Grid()
	return int32(g.TopmostLine()), int32(g.BottommostLine())
}

// SearchGridSlice scans at most rows physical lines from from, never splitting a wrapped logical line, and returns the epoch under the same lock.
func (s *Surface) SearchGridSlice(query string, opts SearchOptions, from int32, rows int) (matches []GridMatch, next int32, done bool, epoch uint64) {
	if s.reent.detect("SearchGridSlice") {
		return nil, 0, false, 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	epoch = s.searchEpochLocked()
	if rows < 1 {
		rows = 1 // a degenerate budget still advances one line (the crawl's progress guarantee)
	}
	g := s.term.Grid()
	top, bot := int32(g.TopmostLine()), int32(g.BottommostLine())
	from = max(from, top)
	if from > bot {
		return nil, bot + 1, true, epoch
	}
	start := from
	if from > top && lineContinuesFromPrev(g, grid.Line(from)) {
		start = int32(logicalLineEnd(g, grid.Line(from), grid.Line(bot))) + 1
	}
	to := int32(min(int64(from)+int64(rows)-1, int64(bot)))
	if start > to {
		next = min(int32(logicalLineEnd(g, grid.Line(to), grid.Line(bot)))+1, bot+1)
		return nil, next, next > bot, epoch
	}
	end := int32(logicalLineEnd(g, grid.Line(to), grid.Line(bot)))
	next = min(end+1, bot+1)
	return s.scanGridRange(query, opts, start, end), next, next > bot, epoch
}

// scanGrid is SearchGrid's core, called with mu held (searchReFor's memo also expects the lock).
func (s *Surface) scanGrid(query string, opts SearchOptions) []GridMatch {
	g := s.term.Grid()
	return s.scanGridRange(query, opts, int32(g.TopmostLine()), int32(g.BottommostLine()))
}

// searchPos is one kept rune's physical position inside a logical line.
type searchPos struct {
	line int32
	col  int
}

// scanGridRange is the scan core over [from, to] under mu; each soft-wrapped group is one logical line spanning physical rows.
func (s *Surface) scanGridRange(query string, opts SearchOptions, from, to int32) []GridMatch {
	if query == "" {
		return nil
	}
	g := s.term.Grid()
	bot := int32(g.BottommostLine())
	from = max(from, int32(g.TopmostLine()))
	to = min(to, bot)
	if from > to {
		return nil
	}
	re := s.searchReFor(query, opts)
	caseFold := !opts.CaseSensitive && re == nil
	literalNeedle := query
	if caseFold {
		literalNeedle = strings.ToLower(query)
	}
	needle := []byte(literalNeedle)
	n := len(needle)

	var hits []GridMatch
	var buf []byte      // logical-line search text (UTF-8; case-folded for the literal path), reused
	var pos []searchPos // reused per line; buf rune i ↔ pos[i]
	var byteOffs []int  // per-rune start byte in buf (rune-aligned), reused
	var spans [][2]int  // per-match byte spans, reused
	for line := from; line <= to; {
		endLine := int32(logicalLineEnd(g, grid.Line(line), grid.Line(bot)))
		buf = buf[:0]
		pos = pos[:0]
		byteOffs = byteOffs[:0]
		for l := line; l <= endLine; l++ {
			row := g.Row(grid.Line(l))
			if !row.Valid() {
				continue
			}
			hi := row.Len() - 1
			if l < endLine {
				// Padding before a wrap is not text; trimming it keeps the join contiguous.
				for hi >= 0 && row.At(grid.Column(hi)).Char() == 0 {
					hi--
				}
			}
			for c := 0; c <= hi; c++ {
				cell := row.At(grid.Column(c))
				if cell.IsSpacer() || cell.IsLeadingSpacer() {
					continue
				}
				byteOffs = append(byteOffs, len(buf))
				if caseFold {
					buf = utf8enc.AppendRune(buf, foldLower(cell.Char()))
				} else {
					// utf8enc.AppendRune encodes an out-of-range rune as U+FFFD, like the string(runes) form.
					buf = utf8enc.AppendRune(buf, cell.Char())
				}
				pos = append(pos, searchPos{line: l, col: c})
			}
		}

		// spans: per-match [startByte, endByte) into buf.
		spans = spans[:0]
		switch {
		case re != nil:
			// FindAllIndex is FindAllStringIndex's []byte form — same spans, no string materialization of buf.
			for _, m := range re.FindAllIndex(buf, -1) {
				spans = append(spans, [2]int{m[0], m[1]})
			}
		case n > 0:
			off := 0
			for off <= len(buf)-n {
				idx := bytes.Index(buf[off:], needle)
				if idx < 0 {
					break
				}
				idx += off
				spans = append(spans, [2]int{idx, idx + n})
				off = idx + n
			}
		}

		for _, sp := range spans {
			if sp[0] >= sp[1] {
				continue
			}
			if opts.WholeWord && !searchWholeWordBytes(buf, sp[0], sp[1]) {
				continue
			}
			startR := runeIndexAtByte(byteOffs, sp[0])
			lastR := runeIndexAtByte(byteOffs, sp[1]-1) // inclusive last matched byte
			if startR < 0 || lastR < 0 {
				continue
			}
			if startR >= len(pos) || lastR >= len(pos) {
				continue
			}
			first, last := pos[startR], pos[lastR]
			end := last.col
			// A match ending on a wide lead reports through its spacer; consumers count full cells.
			if row := g.Row(grid.Line(last.line)); row.Valid() && end+1 < row.Len() && row.At(grid.Column(end)).IsWide() {
				end++
			}
			hits = append(hits, GridMatch{
				Line:     first.line,
				StartCol: uint16(first.col),
				EndLine:  last.line,
				EndCol:   uint16(end),
				endSet:   true,
			})
		}
		line = endLine + 1
	}
	return hits
}

// searchWholeWordBytes reports whether no word rune adjoins buf[start:end].
func searchWholeWordBytes(buf []byte, start, end int) bool {
	if start > 0 {
		if r, _ := utf8enc.DecodeLastRune(buf[:start]); searchWordRune(r) {
			return false
		}
	}
	if end < len(buf) {
		if r, _ := utf8enc.DecodeRune(buf[end:]); searchWordRune(r) {
			return false
		}
	}
	return true
}

func searchWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r)
}

// lineWraps reports whether line's last cell carries the soft-wrap continuation marker.
func lineWraps(g *grid.Grid, line grid.Line) bool {
	row := g.Row(line)
	if !row.Valid() || row.Len() == 0 {
		return false
	}
	col := row.Len() - 1
	if last := int(g.LastColumn()); col > last {
		col = last
	}
	return row.At(grid.Column(col)).WrapLine()
}

// lineContinuesFromPrev reports whether line starts inside the logical line above it.
func lineContinuesFromPrev(g *grid.Grid, line grid.Line) bool {
	return line > g.TopmostLine() && lineWraps(g, line-1)
}

// logicalLineEnd walks the soft-wrap chain from line, stopping at ceil.
func logicalLineEnd(g *grid.Grid, line, ceil grid.Line) grid.Line {
	for line < ceil && lineWraps(g, line) {
		line++
	}
	return line
}

// searchReFor compiles `query` per SearchOptions, memoizing the last pattern and failures.
func (s *Surface) searchReFor(query string, opts SearchOptions) *regexp.Regexp {
	if !opts.Regex {
		return nil
	}
	pat := query
	if !opts.CaseSensitive {
		pat = "(?i)" + pat
	}
	if s.searchReKey == pat {
		return s.searchReMemo
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		re = nil // memoize the failure too (fall back to the literal path)
	}
	s.searchReKey, s.searchReMemo = pat, re
	return re
}

// foldLower is the literal path's per-rune fold, byte-identical to strings.ToLower of the row.
func foldLower(r rune) rune {
	if r >= 'A' && r <= 'Z' {
		return r + ('a' - 'A')
	}
	return unicode.ToLower(r)
}

// runeIndexAtByte returns the rune index covering byte b in offs; maps match bytes to cell columns.
func runeIndexAtByte(offs []int, b int) int {
	if len(offs) == 0 || b < 0 {
		return -1
	}
	// sort.SearchInts returns the smallest i with offs[i] >= b.
	i := sort.SearchInts(offs, b)
	if i < len(offs) && offs[i] == b {
		return i
	}
	if i > 0 {
		return i - 1
	}
	return 0
}
