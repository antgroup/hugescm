// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package command

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"

	"github.com/antgroup/hugescm/cmd/hot/pkg/replay"
	"github.com/antgroup/hugescm/modules/git"
	"github.com/antgroup/hugescm/modules/trace"
)

type Audit struct {
	CWD      string   `short:"C" name:"cwd" help:"Specify repository location" default:"." type:"path"`
	Paths    []string `name:"path" help:"Target path; repeatable" type:"string"`
	Patterns []string `name:"pattern" help:"Target path pattern; repeatable" type:"string"`
	Blobs    []string `name:"blob" help:"Target blob OID; repeatable" type:"string"`
	Limit    int64    `short:"L" name:"limit" optional:"" help:"Large file limit size, supported units: KB, MB, GB, K, M, G" default:"20m" type:"size"`
	JSON     bool     `name:"json" help:"Output the audit report as JSON"`
	Strict   bool     `name:"strict" help:"Exit non-zero when the audit status is incomplete or error"`
}

// auditReport is the stable machine-readable form of an audit result.
type auditReport struct {
	RepoPath       string         `json:"repo_path"`
	Paths          []string       `json:"paths,omitempty"`
	Patterns       []string       `json:"patterns,omitempty"`
	Blobs          []string       `json:"blobs,omitempty"`
	CheckedL1      bool           `json:"checked_l1"`
	Reachable      []string       `json:"reachable,omitempty"`
	ReflogOnly     []string       `json:"reflog_only,omitempty"`
	ReachableRefs  []string       `json:"reachable_refs,omitempty"`
	Blockers       []string       `json:"blockers,omitempty"`
	CheckedL2      bool           `json:"checked_l2"`
	Physical       []string       `json:"physical_residue,omitempty"`
	KeepPacks      []string       `json:"keep_packs,omitempty"`
	Alternates     bool           `json:"alternates"`
	HasReflog      bool           `json:"has_reflog"`
	DetachedHead   bool           `json:"detached_head"`
	LFSCount       uint64         `json:"lfs_count"`
	LFSBytes       uint64         `json:"lfs_bytes"`
	Submodules     bool           `json:"submodules"`
	ExternalErr    string         `json:"external_error,omitempty"`
	SkippedRemotes []string       `json:"skipped_remotes,omitempty"`
	RefCounts      map[string]int `json:"ref_counts,omitempty"`
	RemainingCount int            `json:"remaining_large_count"`
	RemainingBytes int64          `json:"remaining_large_total"`
	RemainingFiles []string       `json:"remaining_large_files,omitempty"`
	ObjectBytes    int64          `json:"object_bytes"`
	Status         string         `json:"status"`
	Conclusion     string         `json:"conclusion"`
	Errors         []string       `json:"errors,omitempty"`
}

func (c *Audit) Run(ctx context.Context, g *Globals) error {
	repoPath := git.RevParseRepoPath(ctx, c.CWD)
	trace.DbgPrint("repository location: %v", repoPath)
	patterns := append(append([]string{}, c.Paths...), c.Patterns...)
	target := replay.NewTargetFromPatterns(patterns, c.Blobs)
	plan, err := replay.Preflight(ctx, repoPath, target)
	if err != nil {
		fmt.Fprintf(os.Stderr, "governance preflight error: %v\n", err)
		return err
	}
	if !c.JSON {
		plan.Render(g.Verbose)
	}
	res := replay.Audit(ctx, &replay.AuditOptions{
		RepoPath:     repoPath,
		Plan:         plan,
		Target:       target,
		Blobs:        c.Blobs,
		Paths:        c.Paths,
		CheckObjects: len(c.Blobs) > 0,
		Limit:        c.Limit,
	})
	if c.JSON {
		out := buildAuditReport(c, plan, res)
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(out); err != nil {
			fmt.Fprintf(os.Stderr, "encode audit report error: %v\n", err)
			return err
		}
	} else {
		res.Render()
	}
	if c.Strict {
		switch res.Status() {
		case "incomplete":
			fmt.Fprintf(os.Stderr, "audit status: incomplete\n")
			return fmt.Errorf("audit status is incomplete")
		case "error":
			fmt.Fprintf(os.Stderr, "audit status: error\n")
			return fmt.Errorf("audit status is error")
		}
	}
	return nil
}

func buildAuditReport(c *Audit, plan *replay.Plan, res *replay.AuditResult) *auditReport {
	out := &auditReport{
		RepoPath:       res.Plan.RepoPath,
		Paths:          c.Paths,
		Patterns:       c.Patterns,
		Blobs:          c.Blobs,
		CheckedL1:      res.ReachChecked,
		Reachable:      res.Reachable,
		ReflogOnly:     res.ReflogOnly,
		ReachableRefs:  res.ReachableRefs,
		CheckedL2:      res.PhysicalChecked,
		Physical:       res.PhysicalResidue,
		KeepPacks:      res.KeepPacks,
		Alternates:     res.Alternates,
		HasReflog:      plan.HasReflog,
		DetachedHead:   plan.DetachedHead,
		LFSCount:       res.LFSCount,
		LFSBytes:       res.LFSBytes,
		Submodules:     res.HasSubmodules,
		ExternalErr:    res.ExternalErr,
		RemainingCount: res.RemainingLargeCount,
		RemainingBytes: res.RemainingLargeTotal,
		RemainingFiles: res.RemainingLargeTop,
		ObjectBytes:    res.AfterSize,
		Status:         res.Status(),
		Conclusion:     res.Conclusion(),
		RefCounts:      map[string]int{},
	}
	for class, n := range res.RefCounts {
		out.RefCounts[string(class)] = n
	}
	for _, b := range plan.Blockers {
		out.Blockers = append(out.Blockers, b.String())
	}
	for _, rec := range plan.Skipped {
		if rec.Class == replay.RefClassRemotes {
			out.SkippedRemotes = append(out.SkippedRemotes, rec.Name)
		}
	}
	sort.Strings(out.SkippedRemotes)
	for _, err := range []string{res.RefErr, res.ReachErr, res.ReflogErr, res.LargeScanErr} {
		if err != "" {
			out.Errors = append(out.Errors, err)
		}
	}
	return out
}
