package conosta

import "strings"

// aliases.go holds the pure DOSKEY-alias and command-history math behind the L3 console APIs; handlers own the wire text.

// aliasEntry is one source→target mapping scoped to an executable (empty = every executable).
type aliasEntry struct {
	Source     string
	Target     string
	Executable string
}

// setAlias adds or replaces an alias; an empty target deletes the matching entry (conhost AddConsoleAlias semantics).
func setAlias(aliases []aliasEntry, e aliasEntry) []aliasEntry {
	if e.Source == "" {
		return aliases // callers reject this before reaching here
	}
	if e.Target == "" {
		out := aliases[:0]
		for _, a := range aliases {
			if a.Source != e.Source || a.Executable != e.Executable {
				out = append(out, a)
			}
		}
		return out
	}
	for i := range aliases {
		if aliases[i].Source == e.Source && aliases[i].Executable == e.Executable {
			aliases[i].Target = e.Target
			return aliases
		}
	}
	return append(aliases, e)
}

// findAlias looks up an exact source scoped to executable (empty executable = any).
func findAlias(aliases []aliasEntry, source, executable string) (aliasEntry, bool) {
	for _, a := range aliases {
		if a.Source == source && (executable == "" || a.Executable == executable) {
			return a, true
		}
	}
	return aliasEntry{}, false
}

// expandAlias replaces the first whitespace-delimited word with its alias target (one pass, like corehost).
func expandAlias(aliases []aliasEntry, line string) string {
	if len(aliases) == 0 || line == "" {
		return line
	}
	end := strings.IndexByte(line, ' ')
	if end < 0 {
		end = len(line)
	}
	if end == 0 {
		return line
	}
	a, ok := findAlias(aliases, line[:end], "")
	if !ok {
		return line
	}
	return a.Target + line[end:]
}

// historyWith appends a completed command and trims to limit (oldest dropped first).
func historyWith(history []string, command string, limit int) []string {
	if command == "" || limit <= 0 {
		return history
	}
	history = append(history, command)
	if len(history) > limit {
		history = history[len(history)-limit:]
	}
	return history
}

// trimHistory applies a new limit in place.
func trimHistory(history []string, limit int) []string {
	if limit <= 0 {
		return nil
	}
	if len(history) > limit {
		return history[len(history)-limit:]
	}
	return history
}
