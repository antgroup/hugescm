// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package search

// globs.go parses the search panel's comma-separated include/exclude
// fields into ripgrep -g patterns. Commas inside braces, brackets or an
// escape stay in the pattern.

import "strings"

// ParseGlobs splits one filter field. A trailing slash means a folder,
// which ripgrep matches as everything under it.
func ParseGlobs(field string) []string {
	var out []string
	start, braces, escaped := 0, 0, false
	bracket := false
	for i, r := range field + "," {
		switch {
		case escaped:
			escaped = false
		case r == '\\':
			escaped = true
		case r == '[':
			bracket = true
		case r == ']':
			bracket = false
		case bracket:
			// commas are literals inside a character class
		case r == '{':
			braces++
		case r == '}' && braces > 0:
			braces--
		case r == ',' && braces == 0:
			pattern := strings.TrimSpace(field[start:i])
			start = i + 1
			if pattern == "" {
				continue
			}
			if strings.HasSuffix(pattern, "/") {
				pattern += "**"
			}
			out = append(out, pattern)
		}
	}
	return out
}
