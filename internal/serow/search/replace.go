// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package search

import (
	"regexp"
	"regexp/syntax"
	"slices"
	"unicode"
	"unicode/utf8"
)

// Replacer rewrites every occurrence of one query in a file's bytes with
// the same rule Search reports: the query grammar (literal or regex,
// smart case unless forced) and whole-word bounds travel together, so a
// replace never writes a match the search would not show.
type Replacer struct {
	re          *regexp.Regexp
	replacement []byte
	whole       bool
}

// CaseSensitiveFor is the smart-case rule Search and Replace share: an
// uppercase rune the query matches literally turns it sensitive. In a
// regex only literal nodes count — \x41 and [A] fold to the literal "A",
// while \S and \B are syntax — so both sides read the pattern the same
// way.
func CaseSensitiveFor(query string, regexMode bool) bool {
	if !regexMode {
		return hasUpper(query)
	}
	re, err := syntax.Parse(query, syntax.Perl)
	if err != nil {
		return hasUpper(query) // an invalid pattern is rg's to refuse
	}
	return hasUpperLiteral(re)
}

// hasUpperLiteral reports an uppercase rune in the pattern's literals.
// Classes stay out: a negated or ranged class (\S, [A-Z]) is syntax, not
// a word the user typed in a case.
func hasUpperLiteral(re *syntax.Regexp) bool {
	if re.Op == syntax.OpLiteral {
		if slices.ContainsFunc(re.Rune, unicode.IsUpper) {
			return true
		}
	}
	return slices.ContainsFunc(re.Sub, hasUpperLiteral)
}

// NewReplacer compiles query for Replace under the search's match rule.
// An empty query makes a nil Replacer, whose Replace is a no-op.
func NewReplacer(query, replacement string, m MatchOptions) (*Replacer, error) {
	if query == "" {
		return nil, nil
	}
	pattern := query
	if !m.Regex {
		pattern = regexp.QuoteMeta(query)
	}
	// Smart case, the same reading Search gives the query.
	if !m.CaseSensitive && !CaseSensitiveFor(query, m.Regex) {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	return &Replacer{re: re, replacement: []byte(replacement), whole: m.WholeWord}, nil
}

// Replace rewrites content and reports how many matches it replaced.
func (r *Replacer) Replace(content []byte) ([]byte, int) {
	if r == nil || r.re == nil {
		return content, 0
	}
	locs := r.re.FindAllIndex(content, -1)
	if len(locs) == 0 {
		return content, 0
	}
	out := make([]byte, 0, len(content))
	last, n := 0, 0
	for _, loc := range locs {
		if loc[0] == loc[1] || !r.inWordBounds(content, loc[0], loc[1]) {
			continue
		}
		out = append(out, content[last:loc[0]]...)
		out = append(out, r.replacement...)
		last = loc[1]
		n++
	}
	if n == 0 {
		return content, 0
	}
	out = append(out, content[last:]...)
	return out, n
}

// ReplaceAt rewrites exactly the match starting at byte offset at. It
// reports false when the text there no longer matches, so a single
// replace never writes through a stale result.
func (r *Replacer) ReplaceAt(content []byte, at int) ([]byte, int, bool) {
	if r == nil || r.re == nil || at < 0 || at > len(content) {
		return content, 0, false
	}
	loc := r.re.FindIndex(content[at:])
	if loc == nil || loc[0] != 0 || loc[1] == 0 {
		return content, 0, false
	}
	end := at + loc[1]
	if !r.inWordBounds(content, at, end) {
		return content, 0, false
	}
	out := make([]byte, 0, len(content)+len(r.replacement)-loc[1])
	out = append(out, content[:at]...)
	out = append(out, r.replacement...)
	out = append(out, content[end:]...)
	return out, 1, true
}

// inWordBounds applies ripgrep's --word-regexp rule: the character just
// before the match and the character just after must both be non-word
// (or the bytes' edge), whatever the match's own first and last
// characters are. rg reads -w as (?:^|\W)pattern(?:$|\W), so a pattern
// that starts or ends on punctuation still needs clear space around it:
// "a-" matches in "x a- y" but not in "a-b". The word class mirrors
// Rust's Unicode \w closely enough that search and replace agree on real
// text.
func (r *Replacer) inWordBounds(content []byte, start, end int) bool {
	if !r.whole {
		return true
	}
	return !wordBefore(content, start) && !wordAfter(content, end)
}

// wordBefore reports a word character just before pos.
func wordBefore(content []byte, pos int) bool {
	if pos <= 0 {
		return false
	}
	r, _ := utf8.DecodeLastRune(content[:pos])
	return regexWordRune(r)
}

// wordAfter reports a word character just after pos.
func wordAfter(content []byte, pos int) bool {
	if pos >= len(content) {
		return false
	}
	r, _ := utf8.DecodeRune(content[pos:])
	return regexWordRune(r)
}

// regexWordRune is Rust regex's Unicode \w: letters, digits, marks,
// connector punctuation and the two zero-width join controls.
func regexWordRune(r rune) bool {
	return r == '_' || r == '\u200c' || r == '\u200d' ||
		unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) ||
		unicode.Is(unicode.Pc, r)
}

// hasUpper reports whether s holds an uppercase rune, which turns the
// smart case sensitive.
func hasUpper(s string) bool {
	for _, r := range s {
		if unicode.IsUpper(r) {
			return true
		}
	}
	return false
}
