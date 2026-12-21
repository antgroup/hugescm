package serow

// search_line.go trims a matched line into the search float's row:
// indentation, the window around the first match and the rune marks.

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// searchLineView trims a matched line to a row: the leading indentation
// goes, a long line keeps a window around its first match, and the spans
// come back as rune indexes into the shown text.
func searchLineView(text string, spans []searchSpan, maxRunes int) (string, []int) {
	if maxRunes <= 0 {
		maxRunes = 160
	}
	text = strings.TrimRight(text, "\r\n")
	runes := []rune(text)
	n := len(runes)
	start := 0
	for start < n && unicode.IsSpace(runes[start]) {
		start++
	}
	// The indentation was trimmed without hiding content; only a window
	// that starts past it earns the leading ellipsis.
	trimmed := start
	first := max(searchFirstSpan(text, n, spans), start)
	// Keep the first match in view when the line runs long.
	if first >= 0 && n-start > maxRunes && first-start > maxRunes*3/4 {
		start = max(start, first-maxRunes/4)
	}
	end := min(n, start+maxRunes)
	shown := string(runes[start:end])
	prefix := 0
	if start > trimmed {
		shown = "…" + shown
		prefix = 1
	}
	if end < n {
		shown += "…"
	}
	hits := searchSpanHits(text, n, spans, start, end-start, prefix, shown)
	return shown, hits
}

// searchRuneAt converts a byte offset to a rune offset.
func searchRuneAt(text string, runeCount, off int) int {
	if off <= 0 {
		return 0
	}
	if off >= len(text) {
		return runeCount
	}
	for off > 0 && !utf8.RuneStart(text[off]) {
		off--
	}
	return utf8.RuneCountInString(text[:off])
}

// searchFirstSpan finds the earliest span's rune start, or -1.
func searchFirstSpan(text string, runeCount int, spans []searchSpan) int {
	first := -1
	for _, s := range spans {
		if r := searchRuneAt(text, runeCount, s.Start); first < 0 || r < first {
			first = r
		}
	}
	return first
}

// searchSpanHits marks the shown runes covered by spans, as indexes with
// the leading ellipsis offset applied.
func searchSpanHits(text string, runeCount int, spans []searchSpan, start, limit, prefix int, shown string) []int {
	mark := make([]bool, utf8.RuneCountInString(shown))
	// The shown runes start at prefix; a span clipping the window marks
	// the part inside it.
	for _, s := range spans {
		a, b := searchRuneAt(text, runeCount, s.Start), searchRuneAt(text, runeCount, s.End)
		a = max(0, min(a-start, limit))
		b = max(0, min(b-start, limit))
		for i := a; i < b; i++ {
			mark[i+prefix] = true
		}
	}
	hits := make([]int, 0, 8)
	for i, on := range mark {
		if on {
			hits = append(hits, i)
		}
	}
	return hits
}
