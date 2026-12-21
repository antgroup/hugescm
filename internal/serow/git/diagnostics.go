// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package git

// diagnostics runs read-only health checks over both backends and never
// mutates the repository.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/antgroup/hugescm/modules/strengthen"
)

// The diagnostics size thresholds in one place.
const (
	DiagnosticLargeInfoBytes = int64(5 << 20)   // largeblobs: listed from 5MB up
	DiagnosticLargeWarnBytes = int64(100 << 20) // largeblobs: a single file ≥100MB warns
	DiagnosticLargeTop       = 10               // largeblobs: the info list names at most ten

	DiagnosticBloatInfoBytes = int64(300 << 20)
	DiagnosticBloatWarnBytes = int64(1 << 30)
	DiagnosticBloatPacks     = uint64(50)
	DiagnosticBloatLoose     = uint64(10000)

	// DiagnosticMapLimitBytes is the bubble map's per-file visibility floor.
	DiagnosticMapLimitBytes = int64(1 << 20)

	DiagnosticIgnoreMinFiles = 20 // ignoredirs: one dir's untracked population floor

	DiagnosticRemoteDrift = 50 // remote: ahead/behind past 50 warns

	DiagnosticLFSSmallBytes = int64(1 << 20) // R2: a hit below this counts as small
	DiagnosticLFSSmallCount = 200            // R2: ≥200 small hits warns outright
	DiagnosticLFSShareHits  = 10             // R2: the share rule only bites at ≥10 hits

	DiagnosticZetaWalkDepthCap = 256 // a tree is content-addressed; the cap only seats a corrupt one
)

// DiagnosticStatus is one finding's voice.
type DiagnosticStatus int

const (
	DiagnosticOK DiagnosticStatus = iota
	DiagnosticWarn
	DiagnosticInfo
)

// MarshalJSON spells a status as a word: the CLI contract is read by
// scripts, and an ordinal would hide "ok" behind a zero.
func (s DiagnosticStatus) MarshalJSON() ([]byte, error) {
	switch s {
	case DiagnosticOK:
		return []byte(`"ok"`), nil
	case DiagnosticWarn:
		return []byte(`"warn"`), nil
	case DiagnosticInfo:
		return []byte(`"info"`), nil
	}
	return []byte(fmt.Sprintf("%d", int(s))), nil
}

// DiagnosticCheckID names a check; never rendered raw.
type DiagnosticCheckID string

const (
	DiagnosticLargeBlobs DiagnosticCheckID = "largeblobs"
	DiagnosticBloat      DiagnosticCheckID = "bloat"
	DiagnosticResidue    DiagnosticCheckID = "residue"
	DiagnosticIgnoreDirs DiagnosticCheckID = "ignoredirs"
	DiagnosticIdent      DiagnosticCheckID = "ident"
	DiagnosticRemote     DiagnosticCheckID = "remote"
	DiagnosticLFS        DiagnosticCheckID = "lfs" // git backend only
)

// DiagnosticActionKind names a finding's execution verb.
type DiagnosticActionKind string

const (
	DiagnosticActionGC     DiagnosticActionKind = "gc"
	DiagnosticActionIgnore DiagnosticActionKind = "ignore" // Target: the dir to ignore
	DiagnosticActionAbort  DiagnosticActionKind = "abort"
	DiagnosticActionFetch  DiagnosticActionKind = "fetch"
)

// DiagnosticAction is a finding's execution affordance.
type DiagnosticAction struct {
	Kind   DiagnosticActionKind `json:"kind"`
	Target string               `json:"target,omitempty"` // ignore's dir; "" for the whole-repo verbs
}

// DiagnosticVerbEnv is the verb face's rendering environment.
type DiagnosticVerbEnv struct {
	Acting   bool
	CanAbort bool
}

// DiagnosticFinding is a finding's three voices and optional action.
type DiagnosticFinding struct {
	Severity DiagnosticStatus  `json:"severity"`
	Title    string            `json:"title"`
	Detail   string            `json:"detail"`
	Advice   string            `json:"advice"`
	Action   *DiagnosticAction `json:"action,omitempty"`
}

// DiagnosticCheck is one check row with its rolled-up status.
type DiagnosticCheck struct {
	ID       DiagnosticCheckID   `json:"id"`
	Status   DiagnosticStatus    `json:"status"`
	Findings []DiagnosticFinding `json:"findings,omitempty"`
}

// DiagnosticSummary carries the ring's du pair and the largest-blob rows.
type DiagnosticSummary struct {
	StoreBytes    int64            `json:"store_bytes"`     // du of .git / .zeta
	WorktreeBytes int64            `json:"worktree_bytes"`  // du of the worktree (VCS dirs skipped)
	Blobs         []DiagnosticBlob `json:"blobs,omitempty"` // rows ≥5MB, uncapped (the right panel's "Largest" source)
}

// DiagnosticMapFile is one direct file of a map folder.
type DiagnosticMapFile struct {
	Name string `json:"name"`
	Path string `json:"path"` // repository path (slash form), the code tab's open target
	Size int64  `json:"size"`
	// Ignored is retired with the worktree model; always false.
	Ignored bool `json:"ignored,omitempty"`
}

// DiagnosticMapNode is one folder of the bubble map.
type DiagnosticMapNode struct {
	Name     string               `json:"name"`
	Path     string               `json:"path"` // repository path (slash form); "" at the root
	Bytes    int64                `json:"bytes"`
	Children []*DiagnosticMapNode `json:"children,omitempty"` // dirs, size desc
	Files    []*DiagnosticMapFile `json:"files,omitempty"`    // direct files, size desc
	Ignored  bool                 `json:"ignored,omitempty"`  // retired with the worktree shape; always false, see DiagnosticMapFile
}

// DiagnosticReport is what Diagnostic hands the view.
type DiagnosticReport struct {
	Checks  []DiagnosticCheck  `json:"checks"`
	Summary *DiagnosticSummary `json:"summary,omitempty"`
	Map     *DiagnosticMapNode `json:"map,omitempty"`
}

// DiagnosticCheckOK folds a check's findings into its status.
func DiagnosticCheckOK(id DiagnosticCheckID, findings []DiagnosticFinding) DiagnosticCheck {
	st := DiagnosticOK
	for _, f := range findings {
		if f.Severity > st {
			st = f.Severity
		}
	}
	return DiagnosticCheck{ID: id, Status: st, Findings: findings}
}

// DiagnosticSays stamps one finding so the three voices stay consistent.
func DiagnosticSays(sev DiagnosticStatus, title, detail, advice string) DiagnosticFinding {
	return DiagnosticFinding{Severity: sev, Title: title, Detail: detail, Advice: advice}
}

// DiagnosticSwallow turns a probe error into an info finding.
func DiagnosticSwallow(id DiagnosticCheckID, title string, err error) DiagnosticCheck {
	return DiagnosticCheckOK(id, []DiagnosticFinding{
		DiagnosticSays(DiagnosticInfo, title, err.Error(), "Try again later; this check's failure does not affect the others")})
}

// DiagnosticAffordSays is DiagnosticSays with an execution affordance.
func DiagnosticAffordSays(sev DiagnosticStatus, action DiagnosticAction, title, detail, advice string) DiagnosticFinding {
	f := DiagnosticSays(sev, title, detail, advice)
	f.Action = &action
	return f
}

// ---- shared helpers ----

// DiagnosticBlob is one oversized object the largeblobs check reports.
type DiagnosticBlob struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// DiagnosticSortBlobs orders a blob report biggest-first, ties by path.
func DiagnosticSortBlobs(rows []DiagnosticBlob) {
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Size != rows[j].Size {
			return rows[i].Size > rows[j].Size
		}
		return rows[i].Path < rows[j].Path
	})
}

// DiagnosticLargeAdvice returns the backend's advice string.
func DiagnosticLargeAdvice(kind string) string {
	if kind == "git" {
		return "Move these files into Git LFS (see the LFS check), or remove them from history and rewrite the refs"
	}
	return "Move these files into Fragments (docs/design.md), or remove them from history and rewrite the refs"
}

// DiagnosticOverFiles names a "files exceed" count with a singular form.
func DiagnosticOverFiles(n int, limit, total string) string {
	if n == 1 {
		return fmt.Sprintf("1 file exceeds %s (%s total)", limit, total)
	}
	return fmt.Sprintf("%d files exceed %s (%s total)", n, limit, total)
}

// DiagnosticLargeFindings builds the largeblobs findings.
func DiagnosticLargeFindings(rows []DiagnosticBlob, detailMark, advice string) []DiagnosticFinding {
	DiagnosticSortBlobs(rows)
	var warnRows []DiagnosticBlob
	for _, r := range rows {
		if r.Size >= DiagnosticLargeWarnBytes {
			warnRows = append(warnRows, r)
		}
	}
	var findings []DiagnosticFinding
	if len(warnRows) > 0 {
		total := int64(0)
		lines := make([]string, 0, len(warnRows))
		for _, r := range warnRows {
			total += r.Size
			lines = append(lines, fmt.Sprintf("%s · %s", r.Path, strengthen.FormatSize(r.Size)))
		}
		findings = append(findings, DiagnosticSays(DiagnosticWarn,
			DiagnosticOverFiles(len(warnRows), strengthen.FormatSize(DiagnosticLargeWarnBytes), strengthen.FormatSize(total)),
			strings.Join(lines, "\n"), advice))
	}
	if len(rows) > 0 {
		total := int64(0)
		for _, r := range rows {
			total += r.Size
		}
		lines := make([]string, 0, len(rows))
		for i, r := range rows {
			if i >= DiagnosticLargeTop {
				lines = append(lines, fmt.Sprintf("…%d more not listed", len(rows)-DiagnosticLargeTop))
				break
			}
			lines = append(lines, fmt.Sprintf("%s · %s%s", r.Path, strengthen.FormatSize(r.Size), detailMark))
		}
		findings = append(findings, DiagnosticSays(DiagnosticInfo,
			DiagnosticOverFiles(len(rows), strengthen.FormatSize(DiagnosticLargeInfoBytes), strengthen.FormatSize(total)),
			strings.Join(lines, "\n"), advice))
	}
	return findings
}

// DiagnosticIdentFindings warns when name or email is missing.
func DiagnosticIdentFindings(name, email string) []DiagnosticFinding {
	var missing []string
	if name == "" {
		missing = append(missing, "user.name")
	}
	if email == "" {
		missing = append(missing, "user.email")
	}
	if len(missing) == 0 {
		return nil
	}
	return []DiagnosticFinding{DiagnosticSays(DiagnosticWarn,
		fmt.Sprintf("Commit identity missing: %s", strings.Join(missing, " and ")),
		strings.Join([]string{"user.name = " + name, "user.email = " + email}, "\n"),
		"Run git config --global user.name / user.email in a terminal")}
}

// DiagnosticIgnoreFindings reports untracked crowds per top-level directory.
func DiagnosticIgnoreFindings(entries []FileEntry) []DiagnosticFinding {
	counts := map[string]int{}
	for _, e := range entries {
		if !strings.Contains(e.Marks, "?") {
			continue
		}
		dir, _, ok := strings.Cut(e.Path, "/")
		if !ok {
			continue
		}
		counts[dir]++
	}
	var dirs []string
	for dir, n := range counts {
		if n >= DiagnosticIgnoreMinFiles {
			dirs = append(dirs, dir)
		}
	}
	if len(dirs) == 0 {
		return nil
	}
	sort.Strings(dirs)
	findings := make([]DiagnosticFinding, 0, len(dirs))
	for _, dir := range dirs {
		findings = append(findings, DiagnosticFinding{
			Severity: DiagnosticInfo,
			Title:    fmt.Sprintf("%d untracked files clustered in %s/", counts[dir], dir),
			Detail:   fmt.Sprintf("%s/ · %d files", dir, counts[dir]),
			Advice:   "Keep them on purpose: add the directory to .gitignore (the row's Ignore action); otherwise review and clean it",
			Action:   &DiagnosticAction{Kind: DiagnosticActionIgnore, Target: dir},
		})
	}
	return findings
}

// DiagnosticDuExcluded sums regular files under root, skipping the named
// VCS directory.
func DiagnosticDuExcluded(root, excluded string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == excluded {
				return filepath.SkipDir
			}
			return nil
		}
		if info, ierr := d.Info(); ierr == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total
}
