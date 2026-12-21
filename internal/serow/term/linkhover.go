package term

// linkhover.go detects plain-text links below the OSC 8 layer.

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/antgroup/hugescm/modules/vt"
)

// HyperlinkAt returns the link target under a viewport cell.
func HyperlinkAt(rs *vt.RenderState, row, col int) (string, bool) {
	if rs == nil {
		return "", false
	}
	cell := rs.Cell(row, col)
	if cell.HasHyperlink() && cell.Extra != nil && cell.Extra.Hyperlink != nil {
		return cell.Extra.Hyperlink.URI(), true
	}
	return plainLinkAt(rs, row, col)
}

// plain-text link patterns: URLs and file paths, with an optional :line
var (
	plainURLPattern  = regexp.MustCompile(`(?:https?|ftp|file)://[^\s"'<>` + "`" + `\x00-\x1f]+|mailto:[^\s"'<>` + "`" + `]+`)
	plainPathPattern = regexp.MustCompile(`(?:(?:~|\.{1,2})?/[^\s"'<>` + "`" + `\x00-\x1f:]+|[\w.@+-]+(?:/[\w.@+-]+)+/?)(?::\d+(?::\d+)?)?|[\w@+-][\w.@+-]*\.\w+:\d+(?::\d+)?`)
)

// plainLinkAt returns the plain-text link under a viewport cell.
func plainLinkAt(rs *vt.RenderState, row, col int) (string, bool) {
	u, _, _, ok := PlainLinkSpanAt(rs, row, col)
	return u, ok
}

// PlainLinkSpanAt is plainLinkAt plus the match's column span.
func PlainLinkSpanAt(rs *vt.RenderState, row, col int) (string, int, int, bool) {
	if rs == nil || row < 0 || col < 0 {
		return "", 0, 0, false
	}
	text := rs.TextRow(row)
	if text == "" {
		return "", 0, 0, false
	}
	if u, c0, c1, ok := plainLinkMatchSpan(plainURLPattern, text, col); ok {
		return u, c0, c1, true
	}
	return plainLinkMatchSpan(plainPathPattern, text, col)
}

// plainLinkMatchSpan returns the first trimmed match covering col.
func plainLinkMatchSpan(re *regexp.Regexp, text string, col int) (string, int, int, bool) {
	for _, m := range re.FindAllStringIndex(text, -1) {
		u := TrimLinkTail(text[m[0]:m[1]])
		if u == "" {
			continue
		}
		start := utf8.RuneCountInString(text[:m[0]])
		end := start + utf8.RuneCountInString(u)
		if col >= start && col < end {
			return u, start, end, true
		}
	}
	return "", 0, 0, false
}

// TrimLinkTail trims sentence punctuation from a match's tail.
func TrimLinkTail(u string) string {
	for len(u) > 0 {
		switch last := u[len(u)-1]; last {
		case '.', ',', ';', ':', '!', '?':
			u = u[:len(u)-1]
			continue
		case ')', ']', '}':
			open := map[byte]string{')': "(", ']': "[", '}': "{"}[last]
			if strings.Count(u, open) < strings.Count(u, string(last)) {
				u = u[:len(u)-1]
				continue
			}
		}
		return u
	}
	return u
}

// LinkOpenable reports whether a URI opens in the browser.
func LinkOpenable(uri string) bool {
	return strings.HasPrefix(uri, "http://") || strings.HasPrefix(uri, "https://")
}
