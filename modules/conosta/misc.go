//go:build windows

package conosta

import (
	"bytes"
	"slices"
	"strings"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

func envSorted(envv []string) []string {
	if len(envv) < 2 {
		return envv
	}

	lowerKeyCache := map[string][]byte{}
	lowerKey := func(kv string) []byte {
		k, _, _ := strings.Cut(kv, "=")
		v, ok := lowerKeyCache[k]
		if !ok {
			v = []byte(k)
			for i, b := range v {
				// ASCII-only uppercase compare; env-var order does not actually matter.
				if 'a' <= b && b <= 'z' {
					v[i] -= 'a' - 'A'
				}
			}
			lowerKeyCache[k] = v
		}
		return v
	}

	cmpEnv := func(a, b string) int {
		return bytes.Compare(lowerKey(a), lowerKey(b))
	}

	if !slices.IsSortedFunc(envv, cmpEnv) {
		envv = slices.Clone(envv)
		slices.SortFunc(envv, cmpEnv)
	}
	return envv
}

// foreignTerminalEnv is the parent terminal's session identity: this host is not Windows Terminal,
// and a shell that believes it is emits WT-only OSC (cmd's OSC 9001 command-not-found) that a
// legacy output mode would render as glyph text.
var foreignTerminalEnv = map[string]bool{"WT_SESSION": true, "WT_PROFILE_ID": true}

// dropForeignTerminalEnv removes inherited Windows Terminal identity entries (names compare case-insensitively).
func dropForeignTerminalEnv(envv []string) []string {
	out := make([]string, 0, len(envv))
	for _, e := range envv {
		k, _, _ := strings.Cut(e, "=")
		if foreignTerminalEnv[strings.ToUpper(k)] {
			continue
		}
		out = append(out, e)
	}
	return out
}

// createEnvBlock builds CreateProcess's env block: sorted NUL-terminated strings followed by a nil; a NUL inside a string returns EINVAL.
func createEnvBlock(envv []string) ([]uint16, error) {
	envv = dropForeignTerminalEnv(envv)
	if len(envv) == 0 {
		return utf16.Encode([]rune("\x00\x00")), nil
	}

	// All strings in the environment block must be sorted alphabetically by name.
	envv = envSorted(envv)

	var length int
	for _, s := range envv {
		if strings.IndexByte(s, 0) != -1 {
			return nil, windows.ERROR_INVALID_PARAMETER
		}
		length += len(s) + 1
	}
	length++

	b := make([]uint16, 0, length)
	for _, s := range envv {
		for _, c := range s {
			b = utf16.AppendRune(b, c)
		}
		b = utf16.AppendRune(b, 0)
	}
	b = utf16.AppendRune(b, 0)
	return b, nil
}
