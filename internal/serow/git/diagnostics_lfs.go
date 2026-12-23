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
	"sort"
	"strconv"
	"strings"

	"github.com/antgroup/hugescm/modules/command"
	"github.com/antgroup/hugescm/modules/strengthen"
)

// DiagnosticRemote walks the remote row: absence, fetch state, upstream and
// drift.
func (b *GitBackend) DiagnosticRemote(ctx context.Context) DiagnosticCheck {
	out, err := b.gitOut(ctx, "remote")
	if err != nil {
		return DiagnosticSwallow(DiagnosticRemote, "The remote list could not be read", err)
	}
	remotes := []string{}
	for name := range strings.SplitSeq(out, "\n") {
		if name = strings.TrimSpace(name); name != "" {
			remotes = append(remotes, name)
		}
	}
	if len(remotes) == 0 {
		return DiagnosticCheckOK(DiagnosticRemote, []DiagnosticFinding{DiagnosticSays(DiagnosticInfo,
			"No remote configured",
			"`git remote` is empty",
			"No action if you work locally; git remote add before syncing")})
	}
	remoteNames := strings.Join(remotes, ", ")
	if branch, err := b.Branch(ctx); err == nil && branch == "unborn HEAD" {
		return DiagnosticCheckOK(DiagnosticRemote, []DiagnosticFinding{DiagnosticSays(DiagnosticInfo,
			"HEAD has no commit yet; upstream cannot be compared",
			fmt.Sprintf("Remotes: %s", remoteNames),
			"Re-run the check after the first commit")})
	}
	if common, ok := b.gitCommonDir(ctx); ok {
		fetchHead := filepath.Join(common, "FETCH_HEAD")
		if _, statErr := os.Stat(fetchHead); statErr != nil {
			return DiagnosticCheckOK(DiagnosticRemote, []DiagnosticFinding{DiagnosticAffordSays(DiagnosticInfo,
				DiagnosticAction{Kind: DiagnosticActionFetch},
				"Never fetched (or never succeeded)",
				fmt.Sprintf("Remote %s exists, but %s does not", remoteNames, fetchHead),
				"Run the fetch action below to update the remote-tracking refs, or git fetch --all --prune in a terminal, then re-run the check")})
		}
	}
	if _, err := b.gitOut(ctx, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}"); err != nil {
		return DiagnosticCheckOK(DiagnosticRemote, []DiagnosticFinding{DiagnosticSays(DiagnosticInfo,
			"The current branch has no upstream",
			fmt.Sprintf("Remotes: %s; @{upstream} does not resolve", remoteNames),
			"Set git branch --set-upstream-to, then re-run the check")})
	}
	out, err = b.gitOut(ctx, "rev-list", "--left-right", "--count", "HEAD...@{upstream}")
	if err != nil {
		return DiagnosticSwallow(DiagnosticRemote, "The upstream comparison could not be read", err)
	}
	cols := strings.Split(out, "\t")
	if len(cols) != 2 {
		return DiagnosticSwallow(DiagnosticRemote, "The upstream counts could not be parsed", fmt.Errorf("rev-list %q returned fewer than two columns", out))
	}
	ahead, errA := strconv.Atoi(strings.TrimSpace(cols[0]))
	behind, errB := strconv.Atoi(strings.TrimSpace(cols[1]))
	if errA != nil || errB != nil {
		return DiagnosticSwallow(DiagnosticRemote, "The upstream counts could not be parsed", fmt.Errorf("rev-list %q could not be parsed", out))
	}
	if ahead > DiagnosticRemoteDrift || behind > DiagnosticRemoteDrift {
		verdict := fmt.Sprintf("%d commits ahead of upstream", ahead)
		if behind > 0 {
			verdict = fmt.Sprintf("%d ahead, %d behind", ahead, behind)
		}
		return DiagnosticCheckOK(DiagnosticRemote, []DiagnosticFinding{DiagnosticAffordSays(DiagnosticWarn,
			DiagnosticAction{Kind: DiagnosticActionFetch},
			verdict,
			fmt.Sprintf("HEAD and @{upstream} differ: %d local / %d remote", ahead, behind),
			"Run the fetch action below to update the remote-tracking refs, then push or pull this branch back in sync")})
	}
	return DiagnosticCheckOK(DiagnosticRemote, nil)
}

// DiagnosticLFSAvailable probes the lfs binary; a var so tests can pin both
// branches.
var DiagnosticLFSAvailable = func(ctx context.Context, b *GitBackend) bool {
	_, err := b.gitOut(ctx, "lfs", "version")
	return err == nil
}

// DiagnosticGitattributesDecls lifts LFS declarations from the root file.
func DiagnosticGitattributesDecls(root string) (map[string]bool, bool) {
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

// DiagnosticJoinDeclared renders a declared-pattern set deterministically.
func DiagnosticJoinDeclared(m map[string]bool) string {
	patterns := make([]string, 0, len(m))
	for p := range m {
		patterns = append(patterns, p)
	}
	sort.Strings(patterns)
	return strings.Join(patterns, ", ")
}

// DiagnosticTrackedFiles lists tracked paths with their blob oids.
func (b *GitBackend) DiagnosticTrackedFiles(ctx context.Context) (paths []string, oidOf map[string]string, err error) {
	out, err := b.gitOut(ctx, "ls-files", "-s", "-z")
	if err != nil {
		return nil, nil, err
	}
	oidOf = map[string]string{}
	for _, rec := range splitNUL(out) {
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

// DiagnosticPathFilterAttribs runs one authoritative check-attr pass.
func (b *GitBackend) DiagnosticPathFilterAttribs(ctx context.Context, paths []string) (map[string]string, error) {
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
	recs := splitNUL(string(out))
	for i := 0; i+2 < len(recs); i += 3 {
		attrs[recs[i]] = recs[i+2]
	}
	return attrs, nil
}

// DiagnosticHitSizes resolves exact sizes for the LFS-hit set.
func (b *GitBackend) DiagnosticHitSizes(ctx context.Context, hits []string, oidOf map[string]string, scan DiagnosticScan) map[string]int64 {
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
			oid, _, size, ok := DiagnosticParseBatchCheckLine(line)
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

// DiagnosticLFS is the LFS check ladder.
func (b *GitBackend) DiagnosticLFS(ctx context.Context, scan DiagnosticScan) DiagnosticCheck {
	declared, lfsPresent := DiagnosticGitattributesDecls(b.root)
	if !lfsPresent {
		return DiagnosticCheckOK(DiagnosticLFS, nil)
	}
	patterns := DiagnosticJoinDeclared(declared)
	var findings []DiagnosticFinding
	r1 := []string{}
	for p := range declared {
		if p == "*" || p == "**" {
			r1 = append(r1, p)
		}
	}
	if len(r1) > 0 {
		sort.Strings(r1)
		findings = append(findings, DiagnosticSays(DiagnosticWarn,
			fmt.Sprintf("LFS pattern swallows the whole repository: %s", strings.Join(r1, ", ")),
			fmt.Sprintf(".gitattributes declares: %s", patterns),
			"Narrow the pattern to the large-file subtree (use a directory prefix instead of *)"))
	}
	paths, oidOf, err := b.DiagnosticTrackedFiles(ctx)
	if err != nil {
		findings = append(findings, DiagnosticSays(DiagnosticInfo, "The tracked-file list could not be read", err.Error(),
			"Try again later; this check's failure does not affect the others"))
		return DiagnosticCheckOK(DiagnosticLFS, findings)
	}
	attrs, err := b.DiagnosticPathFilterAttribs(ctx, paths)
	if err != nil {
		findings = append(findings, DiagnosticSays(DiagnosticInfo, "Attribute read failed (check-attr)", err.Error(),
			"Try again later; this check's failure does not affect the others"))
		return DiagnosticCheckOK(DiagnosticLFS, findings)
	}
	hits := []string{}
	for _, p := range paths {
		if attrs[p] == "lfs" {
			hits = append(hits, p)
		}
	}
	if len(hits) == 0 {
		findings = append(findings, DiagnosticSays(DiagnosticInfo,
			"LFS patterns are declared but no tracked file matches",
			fmt.Sprintf(".gitattributes declares %s; check-attr matches no file", patterns),
			"The pattern or the repository is lying: confirm the intent, then align .gitattributes with the worktree"))
		return DiagnosticCheckOK(DiagnosticLFS, findings)
	}
	if !DiagnosticLFSAvailable(ctx, b) {
		findings = append(findings, DiagnosticSays(DiagnosticWarn,
			"filter=lfs is declared but git lfs is unavailable",
			fmt.Sprintf("`git lfs version` failed; %d tracked files match, patterns: %s", len(hits), patterns),
			"Install Git LFS; otherwise a clone's smudge filter fails"))
		return DiagnosticCheckOK(DiagnosticLFS, findings)
	}
	sizes := b.DiagnosticHitSizes(ctx, hits, oidOf, scan)
	small := 0
	for _, p := range hits {
		if size, ok := sizes[p]; ok && size < DiagnosticLFSSmallBytes {
			small++
		}
	}
	verdict := fmt.Sprintf("%d files match, %d of them smaller than %s", len(hits), small,
		strengthen.FormatSize(DiagnosticLFSSmallBytes))
	switch {
	case small >= DiagnosticLFSSmallCount:
		findings = append(findings, DiagnosticSays(DiagnosticWarn,
			fmt.Sprintf("LFS matches too many small files (%d)", small), verdict,
			"Move small files out of the LFS pattern; LFS should carry only true large files"))
	case small >= DiagnosticLFSShareHits && 2*small >= len(hits):
		findings = append(findings, DiagnosticSays(DiagnosticWarn,
			fmt.Sprintf("Over half of the LFS matches are small (%d / %d)", small, len(hits)), verdict,
			"Move small files out of the LFS pattern; LFS should carry only true large files"))
	}
	return DiagnosticCheckOK(DiagnosticLFS, findings)
}

// DiagnosticGC runs garbage collection on a zeta store.
func (b *ZetaBackend) DiagnosticGC(ctx context.Context) error {
	return b.repo.Gc(ctx, nil)
}

// DiagnosticIgnore appends the named dirs to the root .gitignore.
func (b *ZetaBackend) DiagnosticIgnore(ctx context.Context, dirs []string) error {
	return DiagnosticAppendIgnore(b.root, dirs)
}

// IgnorePath appends one path rule to the root .gitignore.
func (b *ZetaBackend) IgnorePath(ctx context.Context, path string, dir bool) error {
	return DiagnosticAppendIgnorePath(b.root, path, dir)
}

// DiagnosticFetch fetches the configured remote's HEAD branch; the status
// bar's Fetch verb is the same call.
func (b *ZetaBackend) DiagnosticFetch(ctx context.Context) error {
	return b.Fetch(ctx)
}

// DiagnosticAbort is git-only; zeta has no exported abort verb.
func (b *ZetaBackend) DiagnosticAbort(ctx context.Context) error {
	return errors.New("diagnostics abort: zeta repositories have no abort verb (spec v0.3 §8)")
}

// CanDiagnosticAbort reports that zeta cannot abort.
func (b *ZetaBackend) CanDiagnosticAbort() bool { return false }

func (b *GitBackend) DiagnosticGC(ctx context.Context) error {
	// git gc is long-running; the UI shows busy.
	_, err := b.gitOut(ctx, "gc")
	return err
}

func (b *GitBackend) DiagnosticIgnore(ctx context.Context, dirs []string) error {
	return DiagnosticAppendIgnore(b.root, dirs)
}

// IgnorePath appends one path rule to the root .gitignore.
func (b *GitBackend) IgnorePath(ctx context.Context, path string, dir bool) error {
	return DiagnosticAppendIgnorePath(b.root, path, dir)
}

// DiagnosticFetch refreshes the remote-tracking refs; the status bar's Fetch
// verb is the same call (git fetch --all --prune).
func (b *GitBackend) DiagnosticFetch(ctx context.Context) error {
	return b.Fetch(ctx)
}

// DiagnosticAbort aborts the in-progress state the residue check found.
func (b *GitBackend) DiagnosticAbort(ctx context.Context) error {
	dir, ok := b.gitDirPath(ctx)
	if !ok {
		return errors.New("diagnostics abort: .git could not be located (git rev-parse --git-dir failed)")
	}
	probe := func(name string, wantDir bool) bool {
		st, err := os.Stat(filepath.Join(dir, name))
		if err == nil && st.IsDir() == wantDir {
			return true
		}
		return !wantDir && b.revExists(ctx, name)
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
		return errors.New("diagnostics abort: no operation in progress (no rebase / merge / cherry-pick / bisect)")
	}
	if _, err := b.gitOut(ctx, args...); err != nil {
		return fmt.Errorf("diagnostics abort (%s): %w", what, err)
	}
	return nil
}

// CanDiagnosticAbort reports that git can abort.
func (b *GitBackend) CanDiagnosticAbort() bool { return true }
