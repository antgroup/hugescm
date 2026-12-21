//go:build windows || unix

package procosta

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// cleanupPathEnv drops "." entries and duplicate directories, folding case on Windows.
func cleanupPathEnv(p string) string {
	sep := string(os.PathListSeparator)
	entries := filepath.SplitList(p)
	out := make([]string, 0, len(entries))
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		entry = filepath.Clean(entry)
		if entry == "." {
			continue
		}
		key := entry
		if runtime.GOOS == "windows" {
			key = strings.ToLower(entry)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, entry)
	}
	return strings.Join(out, sep)
}
