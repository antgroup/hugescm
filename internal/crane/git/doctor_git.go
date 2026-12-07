// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/antgroup/hugescm/modules/command"
	"github.com/antgroup/hugescm/modules/git"
	"github.com/antgroup/hugescm/modules/git/stats"
	"github.com/antgroup/hugescm/modules/strengthen"
)

// ---- the git backend ----

// Doctor runs the git backend's seven-check report.
func (b *GitBackend) Doctor(ctx context.Context) (DoctorReport, error) {
	scan := b.DoctorHistoryScan(ctx)
	large := b.DoctorLargeBlobs(scan)
	bloat, storeBytes := b.DoctorBloat(ctx)
	rep := DoctorReport{Checks: []DoctorCheck{
		large,
		bloat,
		b.DoctorResidue(ctx),
		b.DoctorIgnoredirs(ctx),
		b.DoctorIdent(ctx),
		b.DoctorRemote(ctx),
		b.DoctorLFS(ctx, scan),
	}}
	// The git side always fills the du pair; a degraded scan keeps Blobs
	// nil.
	sum := &DoctorSummary{
		StoreBytes:    storeBytes,
		WorktreeBytes: DoctorDuExcluded(b.root, ".git"),
	}
	if scan.err == nil {
		sum.Blobs = scan.rows
	}
	rep.Summary = sum
	// The full object rows aggregate into the bubble map; a degraded scan
	// leaves Map nil.
	if scan.err == nil {
		rep.Map = DoctorObjectTree(scan.allRows)
	}
	return rep, nil
}

// gitDirPath resolves this worktree's own .git directory.
func (b *GitBackend) gitDirPath(ctx context.Context) (string, bool) {
	if out, err := b.gitOut(ctx, "rev-parse", "--absolute-git-dir"); err == nil && out != "" {
		return out, true
	}
	if out, err := b.gitOut(ctx, "rev-parse", "--git-dir"); err == nil && out != "" {
		if filepath.IsAbs(out) {
			return out, true
		}
		return filepath.Join(b.root, out), true
	}
	return "", false
}

// gitCommonDir resolves the shared store beside the private git dir.
func (b *GitBackend) gitCommonDir(ctx context.Context) (string, bool) {
	if out, err := b.gitOut(ctx, "rev-parse", "--git-common-dir"); err == nil && out != "" {
		if filepath.IsAbs(out) {
			return out, true
		}
		return filepath.Join(b.root, out), true
	}
	return "", false
}

// DoctorScan carries one full history scan's answers.
type DoctorScan struct {
	rows      []DoctorBlob
	allRows   []DoctorBlob
	sizeOfOID map[string]int64
	err       error
}

// DoctorHistoryScan streams the two-pass history scan.
func (b *GitBackend) DoctorHistoryScan(ctx context.Context) DoctorScan {
	dir, ok := b.gitDirPath(ctx)
	if !ok {
		return DoctorScan{err: fmt.Errorf("git rev-parse --git-dir failed")}
	}
	if !git.IsGitVersionAtLeast(git.NewVersion(2, 35, 0)) {
		return DoctorScan{err: fmt.Errorf("--batch-all-objects requires git ≥ 2.35")}
	}
	sizeOfOID := map[string]int64{}
	args := []string{"cat-file", "--batch-check", "--batch-all-objects"}
	if git.IsGitVersionAtLeast(git.NewVersion(2, 42, 0)) {
		args = append(args, "--unordered")
	}
	r, err := git.NewReader(ctx, &command.RunOpts{RepoPath: dir}, args...)
	if err != nil {
		return DoctorScan{err: err}
	}
	scanErr := DoctorScanLines(r, func(line string) error {
		oid, typ, size, ok := DoctorParseBatchCheckLine(line)
		if ok && typ == "blob" {
			sizeOfOID[oid] = size
		}
		return nil
	})
	_ = r.Close() // Wait()s the child; all output was drained above
	if scanErr != nil {
		return DoctorScan{err: scanErr}
	}
	var rows []DoctorBlob
	byPath := map[string]int64{}
	pr, err := git.NewReader(ctx, &command.RunOpts{RepoPath: dir}, "rev-list", "--objects", "--all")
	if err != nil {
		return DoctorScan{err: err}
	}
	seen := map[string]bool{}
	scanErr = DoctorScanLines(pr, func(line string) error {
		oid, path, _ := strings.Cut(line, " ")
		size, known := sizeOfOID[oid]
		if !known {
			return nil
		}
		payload := strings.TrimSpace(path)
		if size >= DoctorLargeInfoBytes && !seen[oid] {
			seen[oid] = true
			if payload != "" {
				rows = append(rows, DoctorBlob{Path: payload, Size: size})
			}
		}
		// One row per path, largest wins; repeats are normal history rewrites.
		if payload != "" {
			if old, ok := byPath[payload]; !ok || size > old {
				byPath[payload] = size
			}
		}
		return nil
	})
	_ = pr.Close()
	if scanErr != nil {
		return DoctorScan{err: scanErr}
	}
	allRows := make([]DoctorBlob, 0, len(byPath))
	for path, size := range byPath {
		allRows = append(allRows, DoctorBlob{Path: path, Size: size})
	}
	return DoctorScan{rows: rows, allRows: allRows, sizeOfOID: sizeOfOID}
}

// DoctorLargeBlobs rides the shared historical scan.
func (b *GitBackend) DoctorLargeBlobs(scan DoctorScan) DoctorCheck {
	if scan.err != nil {
		return DoctorSwallow(DoctorLargeBlobs, "The history scan for large objects did not run", scan.err)
	}
	return DoctorCheckOK(DoctorLargeBlobs, DoctorLargeFindings(scan.rows, "", DoctorLargeAdvice("git")))
}

// DoctorBloat sizes .git and counts packfiles and loose objects.
func (b *GitBackend) DoctorBloat(ctx context.Context) (DoctorCheck, int64) {
	common, ok := b.gitCommonDir(ctx)
	if !ok {
		return DoctorSwallow(DoctorBloat, ".git could not be located", fmt.Errorf("git rev-parse --git-common-dir failed")), 0
	}
	size, err := strengthen.Du(common)
	if err != nil {
		return DoctorSwallow(DoctorBloat, ".git size could not be measured", err), 0
	}
	packs, err := stats.PackfilesCount(common)
	if err != nil {
		return DoctorSwallow(DoctorBloat, "packfile count failed", err), size
	}
	loose, err := stats.LooseObjects(common)
	if err != nil {
		return DoctorSwallow(DoctorBloat, "loose-object count failed", err), size
	}
	detail := fmt.Sprintf("%s · directory size\n%d · packfiles\n%d · loose objects",
		strengthen.FormatSize(size), packs, loose)
	switch {
	case size >= DoctorBloatWarnBytes || packs > DoctorBloatPacks || loose > DoctorBloatLoose:
		return DoctorCheckOK(DoctorBloat, []DoctorFinding{DoctorAffordSays(DoctorWarn,
			DoctorAction{Kind: DoctorActionGC},
			fmt.Sprintf(".git takes %s (%d packfiles · %d loose objects)", strengthen.FormatSize(size), packs, loose),
			detail+fmt.Sprintf("\nwarning line: %s / %d packfiles / %d loose objects",
				strengthen.FormatSize(DoctorBloatWarnBytes), DoctorBloatPacks, DoctorBloatLoose),
			"Run the GC action below to pack files and drop loose objects; for a large packfile check the large-file section first")}), size
	case size >= DoctorBloatInfoBytes:
		return DoctorCheckOK(DoctorBloat, []DoctorFinding{DoctorSays(DoctorInfo,
			fmt.Sprintf(".git takes %s", strengthen.FormatSize(size)),
			detail, "No action needed yet")}), size
	}
	return DoctorCheckOK(DoctorBloat, nil), size
}

// DoctorResidue probes git's in-progress markers and detached HEAD.
func (b *GitBackend) DoctorResidue(ctx context.Context) DoctorCheck {
	dir, ok := b.gitDirPath(ctx)
	if !ok {
		return DoctorSwallow(DoctorResidue, ".git could not be located", fmt.Errorf("git rev-parse --git-dir failed"))
	}
	findings := []DoctorFinding{}
	probe := func(name string, wantDir bool, what, advice string) {
		p := filepath.Join(dir, name)
		st, err := os.Stat(p)
		if err != nil || st.IsDir() != wantDir {
			return
		}
		findings = append(findings, DoctorAffordSays(DoctorWarn,
			DoctorAction{Kind: DoctorActionAbort}, what, p, advice))
	}
	probe("MERGE_HEAD", false, "Leftover merge",
		"Run git merge --continue or --abort in a terminal, then re-run the check")
	probe("rebase-merge", true, "Leftover rebase",
		"Run git rebase --continue or --abort in a terminal, then re-run the check")
	probe("rebase-apply", true, "git am (mail patch) in progress",
		"Run git am --abort (or --continue) in a terminal, then re-run the check")
	probe("sequencer", true, "cherry-pick / revert sequence in progress",
		"Run git cherry-pick --continue or --abort in a terminal, then re-run the check")
	probe("BISECT_LOG", false, "bisect in progress",
		"Run git bisect reset in a terminal, then re-run the check")
	if branch, err := b.Branch(ctx); err == nil && strings.HasPrefix(branch, "detached") {
		findings = append(findings, DoctorSays(DoctorWarn, "detached HEAD",
			fmt.Sprintf("HEAD %s is not on any branch", strings.TrimPrefix(branch, "detached ")),
			"git switch - returns to the previous branch, or git switch -c makes a new one"))
	}
	return DoctorCheckOK(DoctorResidue, findings)
}

// DoctorIgnoredirs expands collapsed untracked directories, then runs the
// shared helper.
func (b *GitBackend) DoctorIgnoredirs(ctx context.Context) DoctorCheck {
	_, unstaged, err := b.Status(ctx)
	if err != nil {
		return DoctorSwallow(DoctorIgnoreDirs, "Worktree status could not be read", err)
	}
	unstaged = DoctorExpandUntrackedDirs(b.root, unstaged)
	return DoctorCheckOK(DoctorIgnoreDirs, DoctorIgnoreFindings(unstaged))
}

// DoctorIdent reads identity through git config and flags autocrlf.
func (b *GitBackend) DoctorIdent(ctx context.Context) DoctorCheck {
	name, _, err := DoctorGitConfigValue(ctx, b.root, "user.name")
	if err != nil {
		return DoctorSwallow(DoctorIdent, "git config could not be read", err)
	}
	email, _, err := DoctorGitConfigValue(ctx, b.root, "user.email")
	if err != nil {
		return DoctorSwallow(DoctorIdent, "git config could not be read", err)
	}
	findings := DoctorIdentFindings(name, email)
	if ac, _, acErr := DoctorGitConfigValue(ctx, b.root, "core.autocrlf"); acErr == nil &&
		strings.EqualFold(ac, "true") && runtime.GOOS != "windows" {
		findings = append(findings, DoctorSays(DoctorInfo,
			"core.autocrlf=true on a non-Windows host",
			"checkout rewrites line endings, so cross-platform work produces whole-file noise diffs",
			"Set core.autocrlf=input, or turn it off"))
	}
	return DoctorCheckOK(DoctorIdent, findings)
}
