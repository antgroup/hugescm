package crosswords

import (
	"strings"
)

func splitQuoted(text string) []string {
	var out []string
	start := 0
	var quote byte
	escaped := false
	for i := 0; i < len(text); i++ {
		b := text[i]
		if escaped {
			escaped = false
			continue
		}
		switch {
		case quote == '\'' && b == '\'':
			quote = 0
		case quote == '"' && b == '"':
			quote = 0
		case quote == '\'':
		case b == '\\':
			escaped = true
		case quote == 0 && (b == '\'' || b == '"'):
			quote = b
		case quote == 0 && b == ';':
			out = append(out, text[start:i])
			start = i + 1
		}
	}
	return append(out, text[start:])
}

func firstShellWord(text string) string {
	runes := []rune(text)
	i := 0
	for i < len(runes) && isShellSpace(runes[i]) {
		i++
	}
	var out []rune
	var quote rune
	for i < len(runes) {
		c := runes[i]
		i++
		switch {
		case quote == '\'' && c == '\'':
			quote = 0
		case quote == '\'':
			out = append(out, c)
		case quote == '"' && c == '"':
			quote = 0
		case quote == '"' && c == '\\':
			if i < len(runes) {
				out = append(out, runes[i])
				i++
			}
		case quote == '"':
			out = append(out, c)
		case quote == 0 && (c == '\'' || c == '"'):
			quote = c
		case quote == 0 && c == '\\':
			if i < len(runes) && runes[i] == '\n' {
				i++
			} else if i < len(runes) {
				out = append(out, runes[i])
				i++
			}
		default:
			out = append(out, c)
		}
	}
	return string(out)
}

func isShellSpace(r rune) bool {
	switch r {
	case ' ', '\t', '\n', '\r', '\v', '\f':
		return true
	}
	return false
}

func percentDecodeLossy(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			hi, ok1 := hexVal(s[i+1])
			lo, ok2 := hexVal(s[i+2])
			if ok1 && ok2 {
				out = append(out, hi<<4|lo)
				i += 2
				continue
			}
		}
		out = append(out, s[i])
	}
	return lossyString(out)
}

func hexVal(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

func decodeCmdline(text string) string {
	kind, value, _ := strings.Cut(text, "=")
	switch kind {
	case "cmdline":
		return firstShellWord(value)
	case "cmdline_url":
		return percentDecodeLossy(value)
	}
	return ""
}

func commandLines(params string) (string, string, bool) {
	if strings.HasPrefix(params, "cmdline_url=") {
		return decodeCmdline(params), "", false
	}
	typed := ""
	expanded := ""
	hasExpanded := false
	for _, param := range splitQuoted(params) {
		key, value, ok := strings.Cut(param, "=")
		if !ok {
			continue
		}
		switch key {
		case "cmdline_expanded":
			expanded = firstShellWord(value)
			hasExpanded = true
		case "cmdline", "cmdline_url":
			typed = decodeCmdline(param)
		}
	}
	return typed, expanded, hasExpanded
}

func (t *Crosswords) parsePromptOptions(tokens [][]byte) {
	for _, tok := range tokens {
		switch string(tok) {
		case "special_key=1":
			t.promptSpecialKey = true
		case "click_events=1":
			t.promptClickEvents = 1
		case "click_events=2":
			t.promptClickEvents = 2
		}
	}
}
