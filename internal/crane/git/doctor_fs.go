// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package git

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/antgroup/hugescm/modules/command"
)

// DoctorExpandUntrackedDirs reopens collapsed untracked directory rows.
func DoctorExpandUntrackedDirs(root string, entries []FileEntry) []FileEntry {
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

// DoctorGitConfigValue reads one git config key with git's semantics.
func DoctorGitConfigValue(ctx context.Context, root, key string) (string, bool, error) {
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

// DoctorAppendIgnore appends dir rules to the root .gitignore
// idempotently.
func DoctorAppendIgnore(root string, dirs []string) error {
	if len(dirs) == 0 {
		return fmt.Errorf("doctor ignore: no directory named")
	}
	p := filepath.Join(root, ".gitignore")
	existing, readErr := os.ReadFile(p)
	if readErr != nil && !os.IsNotExist(readErr) {
		return fmt.Errorf("doctor ignore: %w", readErr)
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
			return fmt.Errorf("doctor ignore: %q is not a top-level directory name", dir)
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
