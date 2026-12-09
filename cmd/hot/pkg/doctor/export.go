// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package doctor

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/antgroup/hugescm/cmd/hot/pkg/replay"
)

// Export is the machine-readable governance plan written by `e` in the TUI.
type Export struct {
	RepoPath string      `json:"repo_path"`
	Selected []string    `json:"selected"`
	Command  string      `json:"command"`
	Plan     *PlanExport `json:"plan,omitempty"`
}

// PlanExport is the stable subset of replay.Plan a consumer needs.
type PlanExport struct {
	WillRewrite map[string]int `json:"will_rewrite"`
	Blockers    []string       `json:"blockers,omitempty"`
	ReplaceRefs []string       `json:"replace_refs,omitempty"`
	KeepPacks   []string       `json:"keep_packs,omitempty"`
	HasReflog   bool           `json:"has_reflog"`
	Alternates  bool           `json:"alternates"`
	Shallow     bool           `json:"shallow"`
}

// commandFor builds the suggested shell command for the selected paths.
func commandFor(paths []string, plan *replay.Plan) string {
	if len(paths) == 0 {
		return ""
	}
	args := make([]string, 0, len(paths))
	for _, p := range paths {
		args = append(args, shellQuote(p))
	}
	cmd := "hot remove " + strings.Join(args, " ") + " --prune"
	if plan != nil && plan.Blocked() {
		cmd += " --allow-partial"
	}
	return cmd
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// writeExport writes the export document to a temp file and returns its path.
func writeExport(repoPath string, paths []string, command string, plan *replay.Plan) (string, error) {
	doc := Export{RepoPath: repoPath, Selected: append([]string(nil), paths...), Command: command}
	if plan != nil {
		doc.Plan = &PlanExport{
			WillRewrite: make(map[string]int, len(plan.Rewrite)),
			HasReflog:   plan.HasReflog,
			Alternates:  plan.Alternates,
			Shallow:     plan.Shallow,
		}
		for class, n := range plan.Rewrite {
			doc.Plan.WillRewrite[string(class)] = n
		}
		for _, b := range plan.Blockers {
			doc.Plan.Blockers = append(doc.Plan.Blockers, b.String())
		}
		doc.Plan.ReplaceRefs = append(doc.Plan.ReplaceRefs, plan.ReplaceRefs...)
		for _, p := range plan.KeepPacks {
			doc.Plan.KeepPacks = append(doc.Plan.KeepPacks, filepath.Base(p))
		}
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp("", "hot-doctor-*.json")
	if err != nil {
		return "", err
	}
	name := f.Name()
	if _, err := f.Write(append(data, '\n')); err != nil {
		_ = f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return name, nil
}
