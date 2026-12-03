// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package search

import (
	"regexp"
	"unicode"
)

// Replacer rewrites every smart-case literal occurrence of one query in
// a file's bytes, the same match rule Search reports: case-insensitive
// unless the query holds an uppercase rune.
type Replacer struct {
	re          *regexp.Regexp
	replacement []byte
}

// NewReplacer compiles query for Replace. An empty query makes a nil
// Replacer, whose Replace is a no-op.
func NewReplacer(query, replacement string) (*Replacer, error) {
	if query == "" {
		return nil, nil
	}
	pattern := regexp.QuoteMeta(query)
	if !hasUpper(query) {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	return &Replacer{re: re, replacement: []byte(replacement)}, nil
}

// Replace rewrites content and reports how many matches it replaced.
func (r *Replacer) Replace(content []byte) ([]byte, int) {
	if r == nil || r.re == nil {
		return content, 0
	}
	n := 0
	out := r.re.ReplaceAllFunc(content, func([]byte) []byte {
		n++
		return r.replacement
	})
	return out, n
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
