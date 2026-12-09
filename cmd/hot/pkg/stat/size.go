// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package stat

import (
	"bufio"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/antgroup/hugescm/cmd/hot/pkg/tr"
	"github.com/antgroup/hugescm/modules/command"
	"github.com/antgroup/hugescm/modules/git"
	"github.com/antgroup/hugescm/modules/git/gitobj"
	"github.com/antgroup/hugescm/modules/strengthen"
)

type SizeExecutor struct {
	limit    int64
	paths    []string
	objects  map[string]int64
	fullPath bool
	quiet    bool
	report   *SizeReport
}

// SizeReport captures size statistics for machine-readable consumers.
type SizeReport struct {
	RepoPath      string     `json:"repo_path"`
	Limit         int64      `json:"limit"`
	DiskSize      int64      `json:"disk_size"`
	AllRefs       SizeScope  `json:"all_refs"`
	DefaultBranch *SizeScope `json:"default_branch,omitempty"`
}

// SizeScope is a sorted set of large file aggregates within one ref scope.
type SizeScope struct {
	Total int64  `json:"total"`
	Count int    `json:"count"`
	Items []Item `json:"items"`
}

func NewSizeExecutor(size int64, fullPath bool) *SizeExecutor {
	return &SizeExecutor{limit: size, objects: make(map[string]int64), fullPath: fullPath}
}

// Quiet suppresses interactive rendering and per-blob stderr noise so the
// caller can consume Report() instead.
func (e *SizeExecutor) Quiet(quiet bool) *SizeExecutor {
	e.quiet = quiet
	return e
}

// Report returns the structured statistics gathered by the last Run. It is
// only populated when Quiet(true) was used.
func (e *SizeExecutor) Report() *SizeReport {
	return e.report
}

// BLOB filter
func (e *SizeExecutor) Match(entry *gitobj.TreeEntry, absPath string) bool {
	if _, ok := e.objects[hex.EncodeToString(entry.Oid)]; ok {
		return true
	}
	return false
}

// MatchOID reports whether oid is one of the oversized blobs selected by the
// last Run. It lets the governance preflight check other refs without
// re-deriving the size threshold.
func (e *SizeExecutor) MatchOID(oid string) bool {
	_, ok := e.objects[oid]
	return ok
}

func (e *SizeExecutor) Paths() []string {
	return e.paths
}

// git cat-file --batch-check --batch-all-objects
func (e *SizeExecutor) Run(ctx context.Context, repoPath string, extract bool) error {
	if !git.IsGitVersionAtLeast(git.NewVersion(2, 35, 0)) {
		return errors.New("require Git 2.35.0 or later")
	}
	args := []string{"cat-file", "--batch-check", "--batch-all-objects"}
	if git.IsGitVersionAtLeast(git.NewVersion(2, 42, 0)) {
		args = append(args, "--unordered")
	}
	reader, err := git.NewReader(ctx, &command.RunOpts{RepoPath: repoPath}, args...)
	if err != nil {
		return fmt.Errorf("start git cat-file error %w", err)
	}
	defer reader.Close() // nolint
	br := bufio.NewReader(reader)
	for {
		line, err := br.ReadString('\n')
		if errors.Is(err, io.EOF) { // always endswith '\n'
			break
		}
		if err != nil {
			return fmt.Errorf("git cat-file readline error %w", err)
		}
		line = line[:len(line)-1]
		sv := strings.Split(line, " ")
		if len(sv) < 3 {
			continue
		}
		if sv[1] != "blob" {
			continue
		}
		sz, err := strconv.ParseInt(sv[2], 10, 64)
		if err != nil {
			continue
		}
		if sz >= e.limit {
			e.objects[sv[0]] = sz
		}
	}
	su := newSummer(e.fullPath)
	psArgs := []string{"rev-list", "--objects", "--all"}
	printer := su.printName
	if e.quiet {
		printer = nil
	}
	if err := su.resolveName(ctx, repoPath, e.objects, psArgs, printer); err != nil {
		fmt.Fprintf(os.Stderr, "hot size: resolve file name error: %v", err)
		return err
	}
	if !e.quiet {
		if err := su.drawInteractive(fmt.Sprintf("%s - %s", tr.W("Descending order by total size"), tr.W("All Branches and Tags"))); err != nil {
			return err
		}
	}
	if e.quiet {
		e.report = &SizeReport{
			RepoPath: repoPath,
			Limit:    e.limit,
			AllRefs: SizeScope{
				Total: su.total,
				Count: su.count,
				Items: su.snapshot(),
			},
		}
	}
	if extract {
		e.currentCheck(ctx, repoPath, e.objects)
	}
	// COPY to files
	for p := range su.files {
		e.paths = append(e.paths, p)
	}
	diskSize, err := strengthen.Du(filepath.Join(repoPath, "objects"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "hot size: check repo disk usage error: %v", err)
		return err
	}
	if e.report != nil {
		e.report.DiskSize = diskSize
	}
	if !e.quiet {
		fmt.Fprintf(os.Stderr, "%s: %s %s: %s\n", tr.W("Repository"), green2(repoPath), tr.W("size"), blue(strengthen.FormatSize(diskSize)))
	}
	return nil
}

func (e *SizeExecutor) currentCheck(ctx context.Context, repoPath string, objects map[string]int64) {
	su := newSummer(e.fullPath)
	psArgs := []string{"rev-list", "--objects", "HEAD"}
	if err := su.resolveName(ctx, repoPath, objects, psArgs, nil); err != nil {
		fmt.Fprintf(os.Stderr, "hot size: resolve file name error: %v", err)
		return
	}
	if !e.quiet {
		if err := su.drawInteractive(fmt.Sprintf("%s - %s", tr.W("Descending order by total size"), tr.W("Default Branch"))); err != nil {
			return
		}
	}
	if e.report != nil {
		e.report.DefaultBranch = &SizeScope{
			Total: su.total,
			Count: su.count,
			Items: su.snapshot(),
		}
	}
}
