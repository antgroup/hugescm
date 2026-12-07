package crane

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
	// Byte offsets become rune offsets before anything is trimmed.
	runeAt := func(off int) int {
		if off <= 0 {
			return 0
		}
		if off >= len(text) {
			return len(runes)
		}
		for off > 0 && !utf8.RuneStart(text[off]) {
			off--
		}
		return utf8.RuneCountInString(text[:off])
	}
	start := 0
	for start < len(runes) && unicode.IsSpace(runes[start]) {
		start++
	}
	// The indentation was trimmed without hiding content; only a window
	// that starts past it earns the leading ellipsis.
	trimmed := start
	first := -1
	for _, s := range spans {
		if r := runeAt(s.Start); first < 0 || r < first {
			first = r
		}
	}
	if first < start {
		first = start
	}
	// Keep the first match in view when the line runs long.
	if first >= 0 && len(runes)-start > maxRunes && first-start > maxRunes*3/4 {
		start = max(start, first-maxRunes/4)
	}
	end := min(len(runes), start+maxRunes)
	shown := string(runes[start:end])
	prefix := 0
	if start > trimmed {
		shown = "…" + shown
		prefix = 1
	}
	if end < len(runes) {
		shown += "…"
	}
	mark := make([]bool, utf8.RuneCountInString(shown))
	// The shown runes start at prefix; a span clipping the window marks
	// the part inside it.
	limit := end - start
	for _, s := range spans {
		a, b := runeAt(s.Start), runeAt(s.End)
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
	return shown, hits
}
