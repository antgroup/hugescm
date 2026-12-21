// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/antgroup/hugescm/modules/command"
)

// DiagnosticExpandUntrackedDirs reopens collapsed untracked directory rows.
func DiagnosticExpandUntrackedDirs(root string, entries []FileEntry) []FileEntry {
	expanded := make([]FileEntry, 0, len(entries))
	for _, e := range entries {
		if !strings.HasSuffix(e.Path, "/") || !strings.Contains(e.Marks, "?") {
			expanded = append(expanded, e)
			continue
		}
		dir := strings.TrimSuffix(e.Path, "/")
		_ = filepath.WalkDir(filepath.Join(root, filepath.FromSlash(dir)),
			func(p string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return nil // unreadable fragments silently shrink the fan
				}
				rel, err := filepath.Rel(root, p)
				if err != nil {
					return nil
				}
				expanded = append(expanded, FileEntry{
					Path:  filepath.ToSlash(rel),
					Marks: "??",
				})
				return nil
			})
	}
	return expanded
}

// DiagnosticGitConfigValue reads one git config key with git's semantics.
func DiagnosticGitConfigValue(ctx context.Context, root, key string) (string, bool, error) {
	cmd := command.New(ctx, root, "git", "config", "--get", key)
	out, err := cmd.Output()
	if err == nil {
		return strings.TrimSpace(string(out)), true, nil
	}
	if command.FromErrorCode(err) == 1 {
		return "", false, nil
	}
	return "", false, fmt.Errorf("git config --get %s: %v", key, command.FromError(err))
}

// The action face: one executor per finding affordance behind a confirm.

// DiagnosticValidateIgnorePath reports whether rel is a valid
// repository-relative path for a .gitignore rule.
func DiagnosticValidateIgnorePath(rel string, dir bool) error {
	_, _, err := ignorePathRule(rel, dir)
	return err
}

// ignorePathRule validates one repository-relative path and returns its
// anchored, literal .gitignore rule plus the canonical key used for
// duplicate detection.
func ignorePathRule(rel string, dir bool) (rule, key string, err error) {
	rel = strings.TrimPrefix(filepath.ToSlash(rel), "./")
	rel = strings.TrimSuffix(rel, "/")
	if rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") ||
		strings.HasPrefix(rel, "/") || strings.ContainsRune(rel, 0) || strings.ContainsAny(rel, "\r\n") {
		return "", "", fmt.Errorf("ignore: %q is not a repository path", rel)
	}
	rule = "/" + escapeIgnorePath(rel)
	if dir {
		rule += "/"
	}
	key = strings.TrimSuffix(strings.TrimPrefix(rule, "/"), "/")
	return rule, key, nil
}

// escapeIgnorePath renders rel as a literal gitignore pattern: wildcard
// and comment/negation characters are backslash-escaped, and leading or
// trailing spaces are escaped so git never trims them.
func escapeIgnorePath(rel string) string {
	lead, trail := 0, len(rel)
	for lead < len(rel) && rel[lead] == ' ' {
		lead++
	}
	for trail > lead && rel[trail-1] == ' ' {
		trail--
	}
	var b strings.Builder
	b.Grow(len(rel) + 8)
	for i := 0; i < len(rel); i++ {
		c := rel[i]
		if c == ' ' && (i < lead || i >= trail) {
			b.WriteByte('\\')
		}
		switch c {
		case '\\', '*', '?', '[', ']', '#', '!':
			b.WriteByte('\\')
		}
		b.WriteByte(c)
	}
	return b.String()
}

// trimIgnoreLine removes git's unescaped trailing spaces from one
// .gitignore line.
func trimIgnoreLine(line string) string {
	line = strings.TrimSuffix(line, "\r")
	end := len(line)
	for end > 0 {
		c := line[end-1]
		if c != ' ' && c != '\t' {
			break
		}
		bs := 0
		for j := end - 2; j >= 0 && line[j] == '\\'; j-- {
			bs++
		}
		if bs%2 == 1 {
			break
		}
		end--
	}
	return line[:end]
}

// ignoreRuleKey canonicalizes one .gitignore line for duplicate checks:
// an anchoring slash or a directory slash does not make a new rule.
func ignoreRuleKey(line string) string {
	line = trimIgnoreLine(line)
	if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
		return ""
	}
	line = strings.TrimPrefix(line, "./")
	line = strings.TrimPrefix(line, "/")
	line = strings.TrimSuffix(line, "/")
	line = strings.TrimPrefix(line, "./")
	return line
}

// DiagnosticAppendIgnorePath appends one repository-relative path rule
// to the root .gitignore idempotently. The rule is anchored at the
// repository root and escaped as a literal; directories take a trailing
// slash.
func DiagnosticAppendIgnorePath(root, rel string, dir bool) error {
	rule, want, err := ignorePathRule(rel, dir)
	if err != nil {
		return err
	}
	p := filepath.Join(root, ".gitignore")
	existing, readErr := os.ReadFile(p)
	if readErr != nil && !os.IsNotExist(readErr) {
		return fmt.Errorf("ignore: %w", readErr)
	}
	// Compare on canonical keys so an existing /foo, ./foo or foo/ rule
	// in any spelling is never written twice.
	for line := range strings.SplitSeq(string(existing), "\n") {
		if ignoreRuleKey(line) == want {
			return nil
		}
	}
	out := bytes.NewBuffer(existing)
	if n := len(existing); n > 0 && existing[n-1] != '\n' {
		out.WriteByte('\n')
	}
	out.WriteString(rule)
	out.WriteByte('\n')
	if err := os.WriteFile(p, out.Bytes(), 0o644); err != nil {
		return fmt.Errorf("ignore: %w", err)
	}
	return nil
}

// DiagnosticAppendIgnore appends dir rules to the root .gitignore
// idempotently.
func DiagnosticAppendIgnore(root string, dirs []string) error {
	if len(dirs) == 0 {
		return errors.New("diagnostics ignore: no directory named")
	}
	p := filepath.Join(root, ".gitignore")
	existing, readErr := os.ReadFile(p)
	if readErr != nil && !os.IsNotExist(readErr) {
		return fmt.Errorf("diagnostics ignore: %w", readErr)
	}
	rules := map[string]bool{}
	for line := range strings.SplitSeq(string(existing), "\n") {
		rule := strings.TrimSpace(line)
		if rule == "" || strings.HasPrefix(rule, "#") {
			continue
		}
		rules[strings.TrimSuffix(rule, "/")] = true
	}
	add := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		dir = strings.TrimSpace(dir)
		if dir == "" || dir == "." || dir == ".." ||
			strings.ContainsAny(dir, `/\`) || strings.ContainsRune(dir, 0) {
			return fmt.Errorf("diagnostics ignore: %q is not a top-level directory name", dir)
		}
		if rules[dir] {
			continue
		}
		rules[dir] = true
		add = append(add, dir)
	}
	if len(add) == 0 {
		return nil
	}
	out := bytes.NewBuffer(existing)
	if n := len(existing); n > 0 && existing[n-1] != '\n' {
		out.WriteByte('\n')
	}
	for _, dir := range add {
		out.WriteString(dir)
		out.WriteString("/\n")
	}
	return os.WriteFile(p, out.Bytes(), 0o644)
}
