// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package git

// doctor runs read-only health checks over both backends and never
// mutates the repository.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/antgroup/hugescm/modules/strengthen"
)

// The doctor's size thresholds in one place.
const (
	DoctorLargeInfoBytes = int64(5 << 20)   // largeblobs: listed from 5MB up
	DoctorLargeWarnBytes = int64(100 << 20) // largeblobs: a single file ≥100MB warns
	DoctorLargeTop       = 10               // largeblobs: the info list names at most ten

	DoctorBloatInfoBytes = int64(300 << 20)
	DoctorBloatWarnBytes = int64(1 << 30)
	DoctorBloatPacks     = uint64(50)
	DoctorBloatLoose     = uint64(10000)

	// DoctorMapLimitBytes is the bubble map's per-file visibility floor.
	DoctorMapLimitBytes = int64(1 << 20)

	DoctorIgnoreMinFiles = 20 // ignoredirs: one dir's untracked population floor

	DoctorRemoteDrift = 50 // remote: ahead/behind past 50 warns

	DoctorLFSSmallBytes = int64(1 << 20) // R2: a hit below this counts as small
	DoctorLFSSmallCount = 200            // R2: ≥200 small hits warns outright
	DoctorLFSShareHits  = 10             // R2: the share rule only bites at ≥10 hits

	DoctorZetaWalkDepthCap = 256 // a tree is content-addressed; the cap only seats a corrupt one
)

// DoctorStatus is one finding's voice.
type DoctorStatus int

const (
	DoctorOK DoctorStatus = iota
	DoctorWarn
	DoctorInfo
)

// MarshalJSON spells a status as a word: the CLI contract is read by
// scripts, and an ordinal would hide "ok" behind a zero.
func (s DoctorStatus) MarshalJSON() ([]byte, error) {
	switch s {
	case DoctorOK:
		return []byte(`"ok"`), nil
	case DoctorWarn:
		return []byte(`"warn"`), nil
	case DoctorInfo:
		return []byte(`"info"`), nil
	}
	return []byte(fmt.Sprintf("%d", int(s))), nil
}

// DoctorCheckID names a check; never rendered raw.
type DoctorCheckID string

const (
	DoctorLargeBlobs DoctorCheckID = "largeblobs"
	DoctorBloat      DoctorCheckID = "bloat"
	DoctorResidue    DoctorCheckID = "residue"
	DoctorIgnoreDirs DoctorCheckID = "ignoredirs"
	DoctorIdent      DoctorCheckID = "ident"
	DoctorRemote     DoctorCheckID = "remote"
	DoctorLFS        DoctorCheckID = "lfs" // git backend only
)

// DoctorAction is a finding's execution affordance.
type DoctorActionKind string

const (
	DoctorActionGC     DoctorActionKind = "gc"
	DoctorActionIgnore DoctorActionKind = "ignore" // Target: the dir to ignore
	DoctorActionAbort  DoctorActionKind = "abort"
	DoctorActionFetch  DoctorActionKind = "fetch"
)

type DoctorAction struct {
	Kind   DoctorActionKind `json:"kind"`
	Target string           `json:"target,omitempty"` // ignore's dir; "" for the whole-repo verbs
}

// DoctorVerbEnv is the verb face's rendering environment.
type DoctorVerbEnv struct {
	Acting   bool
	CanAbort bool
}

// DoctorFinding is a finding's three voices and optional action.
type DoctorFinding struct {
	Severity DoctorStatus  `json:"severity"`
	Title    string        `json:"title"`
	Detail   string        `json:"detail"`
	Advice   string        `json:"advice"`
	Action   *DoctorAction `json:"action,omitempty"`
}

// DoctorCheck is one check row with its rolled-up status.
type DoctorCheck struct {
	ID       DoctorCheckID   `json:"id"`
	Status   DoctorStatus    `json:"status"`
	Findings []DoctorFinding `json:"findings,omitempty"`
}

// DoctorSummary carries the ring's du pair and the largest-blob rows.
type DoctorSummary struct {
	StoreBytes    int64        `json:"store_bytes"`     // du of .git / .zeta
	WorktreeBytes int64        `json:"worktree_bytes"`  // du of the worktree (VCS dirs skipped)
	Blobs         []DoctorBlob `json:"blobs,omitempty"` // rows ≥5MB, uncapped (the right panel's "Largest" source)
}

// DoctorMapFile is one direct file of a map folder.
type DoctorMapFile struct {
	Name string `json:"name"`
	Path string `json:"path"` // repository path (slash form), the code tab's open target
	Size int64  `json:"size"`
	// Ignored is retired with the worktree model; always false.
	Ignored bool `json:"ignored,omitempty"`
}

// DoctorMapNode is one folder of the bubble map.
type DoctorMapNode struct {
	Name     string           `json:"name"`
	Path     string           `json:"path"` // repository path (slash form); "" at the root
	Bytes    int64            `json:"bytes"`
	Children []*DoctorMapNode `json:"children,omitempty"` // dirs, size desc
	Files    []*DoctorMapFile `json:"files,omitempty"`    // direct files, size desc
	Ignored  bool             `json:"ignored,omitempty"`  // retired with the worktree shape; always false, see DoctorMapFile
}

// DoctorReport is what Doctor hands the view.
type DoctorReport struct {
	Checks  []DoctorCheck  `json:"checks"`
	Summary *DoctorSummary `json:"summary,omitempty"`
	Map     *DoctorMapNode `json:"map,omitempty"`
}

// DoctorCheckOK folds a check's findings into its status.
func DoctorCheckOK(id DoctorCheckID, findings []DoctorFinding) DoctorCheck {
	st := DoctorOK
	for _, f := range findings {
		if f.Severity > st {
			st = f.Severity
		}
	}
	return DoctorCheck{ID: id, Status: st, Findings: findings}
}

// DoctorSays stamps one finding so the three voices stay consistent.
func DoctorSays(sev DoctorStatus, title, detail, advice string) DoctorFinding {
	return DoctorFinding{Severity: sev, Title: title, Detail: detail, Advice: advice}
}

// DoctorSwallow turns a probe error into an info finding.
func DoctorSwallow(id DoctorCheckID, title string, err error) DoctorCheck {
	return DoctorCheckOK(id, []DoctorFinding{
		DoctorSays(DoctorInfo, title, err.Error(), "Try again later; this check's failure does not affect the others")})
}

// DoctorAffordSays is DoctorSays with an execution affordance.
func DoctorAffordSays(sev DoctorStatus, action DoctorAction, title, detail, advice string) DoctorFinding {
	f := DoctorSays(sev, title, detail, advice)
	f.Action = &action
	return f
}

// ---- shared helpers ----

// DoctorBlob is one oversized object the largeblobs check reports.
type DoctorBlob struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// DoctorSortBlobs orders a blob report biggest-first, ties by path.
func DoctorSortBlobs(rows []DoctorBlob) {
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Size != rows[j].Size {
			return rows[i].Size > rows[j].Size
		}
		return rows[i].Path < rows[j].Path
	})
}

// DoctorLargeAdvice returns the backend's advice string.
func DoctorLargeAdvice(kind string) string {
	if kind == "git" {
		return "Move these files into Git LFS (see the LFS check), or remove them from history and rewrite the refs"
	}
	return "Move these files into Fragments (docs/design.md), or remove them from history and rewrite the refs"
}

// DoctorOverFiles names a "files exceed" count with a singular form.
func DoctorOverFiles(n int, limit, total string) string {
	if n == 1 {
		return fmt.Sprintf("1 file exceeds %s (%s total)", limit, total)
	}
	return fmt.Sprintf("%d files exceed %s (%s total)", n, limit, total)
}

// DoctorLargeFindings builds the largeblobs findings.
func DoctorLargeFindings(rows []DoctorBlob, detailMark, advice string) []DoctorFinding {
	DoctorSortBlobs(rows)
	var warnRows []DoctorBlob
	for _, r := range rows {
		if r.Size >= DoctorLargeWarnBytes {
			warnRows = append(warnRows, r)
		}
	}
	var findings []DoctorFinding
	if len(warnRows) > 0 {
		total := int64(0)
		lines := make([]string, 0, len(warnRows))
		for _, r := range warnRows {
			total += r.Size
			lines = append(lines, fmt.Sprintf("%s · %s", r.Path, strengthen.FormatSize(r.Size)))
		}
		findings = append(findings, DoctorSays(DoctorWarn,
			DoctorOverFiles(len(warnRows), strengthen.FormatSize(DoctorLargeWarnBytes), strengthen.FormatSize(total)),
			strings.Join(lines, "\n"), advice))
	}
	if len(rows) > 0 {
		total := int64(0)
		for _, r := range rows {
			total += r.Size
		}
		lines := make([]string, 0, len(rows))
		for i, r := range rows {
			if i >= DoctorLargeTop {
				lines = append(lines, fmt.Sprintf("…%d more not listed", len(rows)-DoctorLargeTop))
				break
			}
			lines = append(lines, fmt.Sprintf("%s · %s%s", r.Path, strengthen.FormatSize(r.Size), detailMark))
		}
		findings = append(findings, DoctorSays(DoctorInfo,
			DoctorOverFiles(len(rows), strengthen.FormatSize(DoctorLargeInfoBytes), strengthen.FormatSize(total)),
			strings.Join(lines, "\n"), advice))
	}
	return findings
}

// DoctorIdentFindings warns when name or email is missing.
func DoctorIdentFindings(name, email string) []DoctorFinding {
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
	return []DoctorFinding{DoctorSays(DoctorWarn,
		fmt.Sprintf("Commit identity missing: %s", strings.Join(missing, " and ")),
		strings.Join([]string{"user.name = " + name, "user.email = " + email}, "\n"),
		"Run git config --global user.name / user.email in a terminal")}
}

// DoctorIgnoreFindings reports untracked crowds per top-level directory.
func DoctorIgnoreFindings(entries []FileEntry) []DoctorFinding {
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
		if n >= DoctorIgnoreMinFiles {
			dirs = append(dirs, dir)
		}
	}
	if len(dirs) == 0 {
		return nil
	}
	sort.Strings(dirs)
	findings := make([]DoctorFinding, 0, len(dirs))
	for _, dir := range dirs {
		findings = append(findings, DoctorFinding{
			Severity: DoctorInfo,
			Title:    fmt.Sprintf("%d untracked files clustered in %s/", counts[dir], dir),
			Detail:   fmt.Sprintf("%s/ · %d files", dir, counts[dir]),
			Advice:   "Keep them on purpose: add the directory to .gitignore (the row's Ignore action); otherwise review and clean it",
			Action:   &DoctorAction{Kind: DoctorActionIgnore, Target: dir},
		})
	}
	return findings
}

// DoctorDuExcluded sums regular files under root, skipping the named
// VCS directory.
func DoctorDuExcluded(root, excluded string) int64 {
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
