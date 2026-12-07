// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package git

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/antgroup/hugescm/modules/command"
	"github.com/antgroup/hugescm/modules/strengthen"
	"github.com/antgroup/hugescm/pkg/zeta"
)

// DoctorRemote walks the remote row: absence, fetch state, upstream and
// drift.
func (b *GitBackend) DoctorRemote(ctx context.Context) DoctorCheck {
	out, err := b.gitOut(ctx, "remote")
	if err != nil {
		return DoctorSwallow(DoctorRemote, "The remote list could not be read", err)
	}
	remotes := []string{}
	for name := range strings.SplitSeq(out, "\n") {
		if name = strings.TrimSpace(name); name != "" {
			remotes = append(remotes, name)
		}
	}
	if len(remotes) == 0 {
		return DoctorCheckOK(DoctorRemote, []DoctorFinding{DoctorSays(DoctorInfo,
			"No remote configured",
			"`git remote` is empty",
			"No action if you work locally; git remote add before syncing")})
	}
	remoteNames := strings.Join(remotes, ", ")
	if branch, err := b.Branch(ctx); err == nil && branch == "unborn HEAD" {
		return DoctorCheckOK(DoctorRemote, []DoctorFinding{DoctorSays(DoctorInfo,
			"HEAD has no commit yet; upstream cannot be compared",
			fmt.Sprintf("Remotes: %s", remoteNames),
			"Re-run the check after the first commit")})
	}
	if common, ok := b.gitCommonDir(ctx); ok {
		fetchHead := filepath.Join(common, "FETCH_HEAD")
		if _, statErr := os.Stat(fetchHead); statErr != nil {
			return DoctorCheckOK(DoctorRemote, []DoctorFinding{DoctorAffordSays(DoctorInfo,
				DoctorAction{Kind: DoctorActionFetch},
				"Never fetched (or never succeeded)",
				fmt.Sprintf("Remote %s exists, but %s does not", remoteNames, fetchHead),
				"Run the fetch action below to update the remote-tracking refs, or git fetch --all --prune in a terminal, then re-run the check")})
		}
	}
	if _, err := b.gitOut(ctx, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}"); err != nil {
		return DoctorCheckOK(DoctorRemote, []DoctorFinding{DoctorSays(DoctorInfo,
			"The current branch has no upstream",
			fmt.Sprintf("Remotes: %s; @{upstream} does not resolve", remoteNames),
			"Set git branch --set-upstream-to, then re-run the check")})
	}
	out, err = b.gitOut(ctx, "rev-list", "--left-right", "--count", "HEAD...@{upstream}")
	if err != nil {
		return DoctorSwallow(DoctorRemote, "The upstream comparison could not be read", err)
	}
	cols := strings.Split(out, "\t")
	if len(cols) != 2 {
		return DoctorSwallow(DoctorRemote, "The upstream counts could not be parsed", fmt.Errorf("rev-list %q returned fewer than two columns", out))
	}
	ahead, errA := strconv.Atoi(strings.TrimSpace(cols[0]))
	behind, errB := strconv.Atoi(strings.TrimSpace(cols[1]))
	if errA != nil || errB != nil {
		return DoctorSwallow(DoctorRemote, "The upstream counts could not be parsed", fmt.Errorf("rev-list %q could not be parsed", out))
	}
	if ahead > DoctorRemoteDrift || behind > DoctorRemoteDrift {
		verdict := fmt.Sprintf("%d commits ahead of upstream", ahead)
		if behind > 0 {
			verdict = fmt.Sprintf("%d ahead, %d behind", ahead, behind)
		}
		return DoctorCheckOK(DoctorRemote, []DoctorFinding{DoctorAffordSays(DoctorWarn,
			DoctorAction{Kind: DoctorActionFetch},
			verdict,
			fmt.Sprintf("HEAD and @{upstream} differ: %d local / %d remote", ahead, behind),
			"Run the fetch action below to update the remote-tracking refs, then push or pull this branch back in sync")})
	}
	return DoctorCheckOK(DoctorRemote, nil)
}

// DoctorLFSAvailable probes the lfs binary; a var so tests can pin both
// branches.
var DoctorLFSAvailable = func(ctx context.Context, b *GitBackend) bool {
	_, err := b.gitOut(ctx, "lfs", "version")
	return err == nil
}

// DoctorGitattributesDecls lifts LFS declarations from the root file.
func DoctorGitattributesDecls(root string) (map[string]bool, bool) {
	data, err := os.ReadFile(filepath.Join(root, ".gitattributes"))
	if err != nil {
		return nil, false
	}
	patterns := map[string]bool{}
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		for _, attr := range fields[1:] {
			if attr == "filter=lfs" || attr == "lockable" {
				patterns[fields[0]] = true
				break
			}
		}
	}
	return patterns, len(patterns) > 0
}

// DoctorJoinDeclared renders a declared-pattern set deterministically.
func DoctorJoinDeclared(m map[string]bool) string {
	patterns := make([]string, 0, len(m))
	for p := range m {
		patterns = append(patterns, p)
	}
	sort.Strings(patterns)
	return strings.Join(patterns, ", ")
}

// DoctorTrackedFiles lists tracked paths with their blob oids.
func (b *GitBackend) DoctorTrackedFiles(ctx context.Context) (paths []string, oidOf map[string]string, err error) {
	out, err := b.gitOut(ctx, "ls-files", "-s", "-z")
	if err != nil {
		return nil, nil, err
	}
	oidOf = map[string]string{}
	for _, rec := range splitZ(out) {
		// "mode SP oid SP stage TAB path"; the oid is the second field.
		_, rest, ok := strings.Cut(rec, " ") // mode
		if !ok {
			continue
		}
		oid, rest, ok := strings.Cut(rest, " ") // oid
		if !ok {
			continue
		}
		_, p, ok := strings.Cut(rest, "\t") // stage, then path
		if !ok {
			continue
		}
		paths = append(paths, p)
		oidOf[p] = oid
	}
	return paths, oidOf, nil
}

// DoctorPathFilterAttribs runs one authoritative check-attr pass.
func (b *GitBackend) DoctorPathFilterAttribs(ctx context.Context, paths []string) (map[string]string, error) {
	if len(paths) == 0 {
		return map[string]string{}, nil
	}
	stdin := make([]byte, 0, 64)
	for _, p := range paths {
		stdin = append(stdin, p...)
		stdin = append(stdin, 0)
	}
	cmd := command.NewFromOptions(ctx, &command.RunOpts{RepoPath: b.root, Stdin: bytes.NewReader(stdin)},
		"git", "check-attr", "-z", "filter", "--stdin")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git check-attr: %v", command.FromError(err))
	}
	attrs := map[string]string{}
	recs := splitZ(string(out))
	for i := 0; i+2 < len(recs); i += 3 {
		attrs[recs[i]] = recs[i+2]
	}
	return attrs, nil
}

// DoctorHitSizes resolves exact sizes for the LFS-hit set.
func (b *GitBackend) DoctorHitSizes(ctx context.Context, hits []string, oidOf map[string]string, scan DoctorScan) map[string]int64 {
	sizes := make(map[string]int64, len(hits))
	unknown := []string{}
	for _, p := range hits {
		oid, ok := oidOf[p]
		if !ok {
			continue
		}
		if size, ok := scan.sizeOfOID[oid]; ok {
			sizes[p] = size
			continue
		}
		unknown = append(unknown, oid)
	}
	if len(unknown) == 0 {
		return sizes
	}
	stdin := []byte(strings.Join(unknown, "\n") + "\n")
	cmd := command.NewFromOptions(ctx,
		&command.RunOpts{RepoPath: b.root, Stdin: bytes.NewReader(stdin)},
		"git", "cat-file", "--batch-check")
	if out, err := cmd.Output(); err == nil {
		for line := range strings.SplitSeq(string(out), "\n") {
			oid, _, size, ok := DoctorParseBatchCheckLine(line)
			if ok {
				sizes[oid] = size
			}
		}
	}
	for _, p := range hits {
		if _, known := sizes[p]; !known {
			if size, ok := sizes[oidOf[p]]; ok {
				sizes[p] = size
			}
		}
	}
	return sizes
}

// DoctorLFS is the LFS check ladder.
func (b *GitBackend) DoctorLFS(ctx context.Context, scan DoctorScan) DoctorCheck {
	declared, lfsPresent := DoctorGitattributesDecls(b.root)
	if !lfsPresent {
		return DoctorCheckOK(DoctorLFS, nil)
	}
	patterns := DoctorJoinDeclared(declared)
	var findings []DoctorFinding
	r1 := []string{}
	for p := range declared {
		if p == "*" || p == "**" {
			r1 = append(r1, p)
		}
	}
	if len(r1) > 0 {
		sort.Strings(r1)
		findings = append(findings, DoctorSays(DoctorWarn,
			fmt.Sprintf("LFS pattern swallows the whole repository: %s", strings.Join(r1, ", ")),
			fmt.Sprintf(".gitattributes declares: %s", patterns),
			"Narrow the pattern to the large-file subtree (use a directory prefix instead of *)"))
	}
	paths, oidOf, err := b.DoctorTrackedFiles(ctx)
	if err != nil {
		findings = append(findings, DoctorSays(DoctorInfo, "The tracked-file list could not be read", err.Error(),
			"Try again later; this check's failure does not affect the others"))
		return DoctorCheckOK(DoctorLFS, findings)
	}
	attrs, err := b.DoctorPathFilterAttribs(ctx, paths)
	if err != nil {
		findings = append(findings, DoctorSays(DoctorInfo, "Attribute read failed (check-attr)", err.Error(),
			"Try again later; this check's failure does not affect the others"))
		return DoctorCheckOK(DoctorLFS, findings)
	}
	hits := []string{}
	for _, p := range paths {
		if attrs[p] == "lfs" {
			hits = append(hits, p)
		}
	}
	if len(hits) == 0 {
		findings = append(findings, DoctorSays(DoctorInfo,
			"LFS patterns are declared but no tracked file matches",
			fmt.Sprintf(".gitattributes declares %s; check-attr matches no file", patterns),
			"The pattern or the repository is lying: confirm the intent, then align .gitattributes with the worktree"))
		return DoctorCheckOK(DoctorLFS, findings)
	}
	if !DoctorLFSAvailable(ctx, b) {
		findings = append(findings, DoctorSays(DoctorWarn,
			"filter=lfs is declared but git lfs is unavailable",
			fmt.Sprintf("`git lfs version` failed; %d tracked files match, patterns: %s", len(hits), patterns),
			"Install Git LFS; otherwise a clone's smudge filter fails"))
		return DoctorCheckOK(DoctorLFS, findings)
	}
	sizes := b.DoctorHitSizes(ctx, hits, oidOf, scan)
	small := 0
	for _, p := range hits {
		if size, ok := sizes[p]; ok && size < DoctorLFSSmallBytes {
			small++
		}
	}
	verdict := fmt.Sprintf("%d files match, %d of them smaller than %s", len(hits), small,
		strengthen.FormatSize(DoctorLFSSmallBytes))
	switch {
	case small >= DoctorLFSSmallCount:
		findings = append(findings, DoctorSays(DoctorWarn,
			fmt.Sprintf("LFS matches too many small files (%d)", small), verdict,
			"Move small files out of the LFS pattern; LFS should carry only true large files"))
	case small >= DoctorLFSShareHits && 2*small >= len(hits):
		findings = append(findings, DoctorSays(DoctorWarn,
			fmt.Sprintf("Over half of the LFS matches are small (%d / %d)", small, len(hits)), verdict,
			"Move small files out of the LFS pattern; LFS should carry only true large files"))
	}
	return DoctorCheckOK(DoctorLFS, findings)
}

// DoctorGC runs garbage collection on a zeta store.
func (b *ZetaBackend) DoctorGC(ctx context.Context) error {
	return b.repo.Gc(ctx, nil)
}

// DoctorIgnore appends the named dirs to the root .gitignore.
func (b *ZetaBackend) DoctorIgnore(ctx context.Context, dirs []string) error {
	return DoctorAppendIgnore(b.root, dirs)
}

// DoctorFetch fetches the configured remote's HEAD branch.
func (b *ZetaBackend) DoctorFetch(ctx context.Context) error {
	_, err := b.repo.DoFetch(ctx, &zeta.DoFetchOptions{FetchAlways: true})
	return err
}

// DoctorAbort is git-only; zeta has no exported abort verb.
func (b *ZetaBackend) DoctorAbort(ctx context.Context) error {
	return fmt.Errorf("doctor abort: zeta repositories have no abort verb (spec v0.3 §8)")
}

// CanDoctorAbort reports that zeta cannot abort.
func (b *ZetaBackend) CanDoctorAbort() bool { return false }

func (b *GitBackend) DoctorGC(ctx context.Context) error {
	// git gc is long-running; the UI shows busy.
	_, err := b.gitOut(ctx, "gc")
	return err
}

func (b *GitBackend) DoctorIgnore(ctx context.Context, dirs []string) error {
	return DoctorAppendIgnore(b.root, dirs)
}

// DoctorFetch is git fetch --all --prune.
func (b *GitBackend) DoctorFetch(ctx context.Context) error {
	_, err := b.gitOut(ctx, "fetch", "--all", "--prune")
	return err
}

// DoctorAbort aborts the in-progress state the residue check found.
func (b *GitBackend) DoctorAbort(ctx context.Context) error {
	dir, ok := b.gitDirPath(ctx)
	if !ok {
		return fmt.Errorf("doctor abort: .git could not be located (git rev-parse --git-dir failed)")
	}
	probe := func(name string, wantDir bool) bool {
		st, err := os.Stat(filepath.Join(dir, name))
		return err == nil && st.IsDir() == wantDir
	}
	what, args := "", ([]string)(nil)
	switch {
	case probe("rebase-merge", true), probe("rebase-apply", true):
		what, args = "rebase", []string{"rebase", "--abort"}
	case probe("MERGE_HEAD", false):
		what, args = "merge", []string{"merge", "--abort"}
	case probe("CHERRY_PICK_HEAD", false):
		what, args = "cherry-pick", []string{"cherry-pick", "--abort"}
	case probe("BISECT_LOG", false):
		what, args = "bisect", []string{"bisect", "reset"}
	}
	if args == nil {
		return fmt.Errorf("doctor abort: no operation in progress (no rebase / merge / cherry-pick / bisect)")
	}
	if _, err := b.gitOut(ctx, args...); err != nil {
		return fmt.Errorf("doctor abort (%s): %w", what, err)
	}
	return nil
}

// CanDoctorAbort reports that git can abort.
func (b *GitBackend) CanDoctorAbort() bool { return true }
