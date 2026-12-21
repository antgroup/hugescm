package procosta

import (
	"slices"
	"strings"
)

// dedupEnv keeps the last value of each key in order of last appearance; entries without a key drop except Windows' "=C:=C:\dir" form.
func dedupEnv(env []string, foldCase bool) []string {
	seen := make(map[string]bool, len(env))
	out := make([]string, 0, len(env))
	for _, kv := range slices.Backward(env) {
		j := strings.IndexByte(kv, '=')
		if j == 0 && foldCase {
			if k := strings.IndexByte(kv[1:], '='); k >= 0 {
				j = k + 1
			}
		}
		if j <= 0 {
			continue
		}
		key := kv[:j]
		if foldCase {
			key = strings.ToUpper(key)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, kv)
	}
	slices.Reverse(out)
	return out
}
