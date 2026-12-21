// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package git

import (
	"context"
	"errors"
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

// Diagnostic runs the git backend's seven-check report.
func (b *GitBackend) Diagnostics(ctx context.Context) (DiagnosticReport, error) {
	scan := b.DiagnosticHistoryScan(ctx)
	large := b.DiagnosticLargeBlobs(scan)
	bloat, storeBytes := b.DiagnosticBloat(ctx)
	rep := DiagnosticReport{Checks: []DiagnosticCheck{
		large,
		bloat,
		b.DiagnosticResidue(ctx),
		b.DiagnosticIgnoredirs(ctx),
		b.DiagnosticIdent(ctx),
		b.DiagnosticRemote(ctx),
		b.DiagnosticLFS(ctx, scan),
	}}
	// The git side always fills the du pair; a degraded scan keeps Blobs
	// nil.
	sum := &DiagnosticSummary{
		StoreBytes:    storeBytes,
		WorktreeBytes: DiagnosticDuExcluded(b.root, ".git"),
	}
	if scan.err == nil {
		sum.Blobs = scan.rows
	}
	rep.Summary = sum
	// The full object rows aggregate into the bubble map; a degraded scan
	// leaves Map nil.
	if scan.err == nil {
		rep.Map = DiagnosticObjectTree(scan.allRows)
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

// DiagnosticScan carries one full history scan's answers.
type DiagnosticScan struct {
	rows      []DiagnosticBlob
	allRows   []DiagnosticBlob
	sizeOfOID map[string]int64
	err       error
}

// DiagnosticHistoryScan streams the two-pass history scan.
func (b *GitBackend) DiagnosticHistoryScan(ctx context.Context) DiagnosticScan {
	dir, ok := b.gitDirPath(ctx)
	if !ok {
		return DiagnosticScan{err: errors.New("git rev-parse --git-dir failed")}
	}
	if !git.IsGitVersionAtLeast(git.NewVersion(2, 35, 0)) {
		return DiagnosticScan{err: errors.New("--batch-all-objects requires git ≥ 2.35")}
	}
	sizeOfOID := map[string]int64{}
	args := []string{"cat-file", "--batch-check", "--batch-all-objects"}
	if git.IsGitVersionAtLeast(git.NewVersion(2, 42, 0)) {
		args = append(args, "--unordered")
	}
	r, err := git.NewReader(ctx, &command.RunOpts{RepoPath: dir}, args...)
	if err != nil {
		return DiagnosticScan{err: err}
	}
	scanErr := DiagnosticScanLines(r, func(line string) error {
		oid, typ, size, ok := DiagnosticParseBatchCheckLine(line)
		if ok && typ == "blob" {
			sizeOfOID[oid] = size
		}
		return nil
	})
	_ = r.Close() // Wait()s the child; all output was drained above
	if scanErr != nil {
		return DiagnosticScan{err: scanErr}
	}
	var rows []DiagnosticBlob
	byPath := map[string]int64{}
	pr, err := git.NewReader(ctx, &command.RunOpts{RepoPath: dir}, "rev-list", "--objects", "--all")
	if err != nil {
		return DiagnosticScan{err: err}
	}
	seen := map[string]bool{}
	scanErr = DiagnosticScanLines(pr, func(line string) error {
		oid, path, _ := strings.Cut(line, " ")
		size, known := sizeOfOID[oid]
		if !known {
			return nil
		}
		payload := strings.TrimSpace(path)
		if size >= DiagnosticLargeInfoBytes && !seen[oid] {
			seen[oid] = true
			if payload != "" {
				rows = append(rows, DiagnosticBlob{Path: payload, Size: size})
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
		return DiagnosticScan{err: scanErr}
	}
	allRows := make([]DiagnosticBlob, 0, len(byPath))
	for path, size := range byPath {
		allRows = append(allRows, DiagnosticBlob{Path: path, Size: size})
	}
	return DiagnosticScan{rows: rows, allRows: allRows, sizeOfOID: sizeOfOID}
}

// DiagnosticLargeBlobs rides the shared historical scan.
func (b *GitBackend) DiagnosticLargeBlobs(scan DiagnosticScan) DiagnosticCheck {
	if scan.err != nil {
		return DiagnosticSwallow(DiagnosticLargeBlobs, "The history scan for large objects did not run", scan.err)
	}
	return DiagnosticCheckOK(DiagnosticLargeBlobs, DiagnosticLargeFindings(scan.rows, "", DiagnosticLargeAdvice("git")))
}

// DiagnosticBloat sizes .git and counts packfiles and loose objects.
func (b *GitBackend) DiagnosticBloat(ctx context.Context) (DiagnosticCheck, int64) {
	common, ok := b.gitCommonDir(ctx)
	if !ok {
		return DiagnosticSwallow(DiagnosticBloat, ".git could not be located", errors.New("git rev-parse --git-common-dir failed")), 0
	}
	size, err := strengthen.Du(common)
	if err != nil {
		return DiagnosticSwallow(DiagnosticBloat, ".git size could not be measured", err), 0
	}
	packs, err := stats.PackfilesCount(common)
	if err != nil {
		return DiagnosticSwallow(DiagnosticBloat, "packfile count failed", err), size
	}
	loose, err := stats.LooseObjects(common)
	if err != nil {
		return DiagnosticSwallow(DiagnosticBloat, "loose-object count failed", err), size
	}
	detail := fmt.Sprintf("%s · directory size\n%d · packfiles\n%d · loose objects",
		strengthen.FormatSize(size), packs, loose)
	switch {
	case size >= DiagnosticBloatWarnBytes || packs > DiagnosticBloatPacks || loose > DiagnosticBloatLoose:
		return DiagnosticCheckOK(DiagnosticBloat, []DiagnosticFinding{DiagnosticAffordSays(DiagnosticWarn,
			DiagnosticAction{Kind: DiagnosticActionGC},
			fmt.Sprintf(".git takes %s (%d packfiles · %d loose objects)", strengthen.FormatSize(size), packs, loose),
			detail+fmt.Sprintf("\nwarning line: %s / %d packfiles / %d loose objects",
				strengthen.FormatSize(DiagnosticBloatWarnBytes), DiagnosticBloatPacks, DiagnosticBloatLoose),
			"Run the GC action below to pack files and drop loose objects; for a large packfile check the large-file section first")}), size
	case size >= DiagnosticBloatInfoBytes:
		return DiagnosticCheckOK(DiagnosticBloat, []DiagnosticFinding{DiagnosticSays(DiagnosticInfo,
			fmt.Sprintf(".git takes %s", strengthen.FormatSize(size)),
			detail, "No action needed yet")}), size
	}
	return DiagnosticCheckOK(DiagnosticBloat, nil), size
}

// DiagnosticResidue probes git's in-progress markers and detached HEAD.
func (b *GitBackend) DiagnosticResidue(ctx context.Context) DiagnosticCheck {
	dir, ok := b.gitDirPath(ctx)
	if !ok {
		return DiagnosticSwallow(DiagnosticResidue, ".git could not be located", errors.New("git rev-parse --git-dir failed"))
	}
	findings := []DiagnosticFinding{}
	probe := func(name string, wantDir bool, what, advice string) {
		p := filepath.Join(dir, name)
		st, err := os.Stat(p)
		if err != nil || st.IsDir() != wantDir {
			return
		}
		findings = append(findings, DiagnosticAffordSays(DiagnosticWarn,
			DiagnosticAction{Kind: DiagnosticActionAbort}, what, p, advice))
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
		findings = append(findings, DiagnosticSays(DiagnosticWarn, "detached HEAD",
			fmt.Sprintf("HEAD %s is not on any branch", strings.TrimPrefix(branch, "detached ")),
			"git switch - returns to the previous branch, or git switch -c makes a new one"))
	}
	return DiagnosticCheckOK(DiagnosticResidue, findings)
}

// DiagnosticIgnoredirs expands collapsed untracked directories, then runs the
// shared helper.
func (b *GitBackend) DiagnosticIgnoredirs(ctx context.Context) DiagnosticCheck {
	_, unstaged, err := b.Status(ctx)
	if err != nil {
		return DiagnosticSwallow(DiagnosticIgnoreDirs, "Worktree status could not be read", err)
	}
	unstaged = DiagnosticExpandUntrackedDirs(b.root, unstaged)
	return DiagnosticCheckOK(DiagnosticIgnoreDirs, DiagnosticIgnoreFindings(unstaged))
}

// DiagnosticIdent reads identity through git config and flags autocrlf.
func (b *GitBackend) DiagnosticIdent(ctx context.Context) DiagnosticCheck {
	name, _, err := DiagnosticGitConfigValue(ctx, b.root, "user.name")
	if err != nil {
		return DiagnosticSwallow(DiagnosticIdent, "git config could not be read", err)
	}
	email, _, err := DiagnosticGitConfigValue(ctx, b.root, "user.email")
	if err != nil {
		return DiagnosticSwallow(DiagnosticIdent, "git config could not be read", err)
	}
	findings := DiagnosticIdentFindings(name, email)
	if ac, _, acErr := DiagnosticGitConfigValue(ctx, b.root, "core.autocrlf"); acErr == nil &&
		strings.EqualFold(ac, "true") && runtime.GOOS != "windows" {
		findings = append(findings, DiagnosticSays(DiagnosticInfo,
			"core.autocrlf=true on a non-Windows host",
			"checkout rewrites line endings, so cross-platform work produces whole-file noise diffs",
			"Set core.autocrlf=input, or turn it off"))
	}
	return DiagnosticCheckOK(DiagnosticIdent, findings)
}
