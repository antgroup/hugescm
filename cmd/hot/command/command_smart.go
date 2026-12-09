// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package command

import (
	"context"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/antgroup/hugescm/cmd/hot/pkg/replay"
	"github.com/antgroup/hugescm/cmd/hot/pkg/stat"
	"github.com/antgroup/hugescm/cmd/hot/pkg/tr"
	"github.com/antgroup/hugescm/modules/git"
	"github.com/antgroup/hugescm/modules/trace"
)

type Smart struct {
	Paths        []string `arg:"" name:"path" help:"Path to repositories" default:"." type:"path"`
	Limit        int64    `short:"L" name:"limit" optional:"" help:"Large file limit size, supported units: KB, MB, GB, K, M, G" default:"20m" type:"size"`
	Confirm      bool     `short:"Y" name:"confirm" help:"Confirm rewriting local branches and tags"`
	Prune        bool     `short:"P" name:"prune" help:"Prune repository when commits are rewritten"`
	FullPath     bool     `short:"F" name:"full-path" help:"Show full path"`
	ALL          bool     `short:"A" name:"all" help:"Remove all large blobs"`
	AllowPartial bool     `name:"allow-partial" help:"Continue even when some references cannot be governed"`
	PurgeReflog  bool     `name:"purge-reflog" help:"Expire all reflogs before pruning (implies --prune)"`
	Refs         string   `name:"refs" default:"heads,tags" help:"References to rewrite: heads,tags,review,notes,original,transient,stash,other or all-local"`
}

func (c *Smart) Run(ctx context.Context, g *Globals) error {
	for _, p := range c.Paths {
		if err := c.doOnce(ctx, g, p); err != nil {
			return err
		}
	}
	return nil
}

func multiSelect(ctx context.Context, i int, totalBatches int, input []string) ([]string, error) {
	var paths []string
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewMultiSelect[string]().
				Title(fmt.Sprintf("%s [%s - %d/%d]:", tr.W("Which files need to be deleted"), tr.W("Batch"), i+1, totalBatches)).
				Height(len(input) + 2).
				Options(huh.NewOptions(input...)...).
				Value(&paths))).
		WithShowHelp(false).
		WithViewHook(func(v tea.View) tea.View {
			v.AltScreen = true
			return v
		})
	if err := form.RunWithContext(ctx); err != nil {
		return nil, err
	}
	return paths, nil
}

func newMatcher(ctx context.Context, sz *stat.SizeExecutor, matchAll bool) replay.Matcher {
	if matchAll {
		return sz
	}
	larges := sz.Paths()
	selected := make([]string, 0, len(larges))
	totalBatches := (len(larges) + 19) / 20
	for i := range totalBatches {
		pathsLen := len(larges)
		if pathsLen == 0 {
			break
		}
		minGroup := min(20, pathsLen)
		paths, err := multiSelect(ctx, i, totalBatches, larges[0:minGroup])
		if err != nil {
			fmt.Fprintf(os.Stderr, "multi select error: %v\n", err)
			return nil
		}
		larges = larges[minGroup:]
		selected = append(selected, paths...)
	}
	if len(selected) == 0 {
		return nil
	}
	fmt.Fprintf(os.Stderr, "%s %d\n", tr.W("The total number of files that will be deleted is:"), len(selected))
	return replay.NewEqualer(selected)
}

func (c *Smart) doOnce(ctx context.Context, g *Globals, p string) error {
	repoPath := git.RevParseRepoPath(ctx, p)
	trace.DbgPrint("check %s size ...", p)
	if c.PurgeReflog {
		c.Prune = true
	}
	scope, err := replay.ParseRefScope(c.Refs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return err
	}
	e := stat.NewSizeExecutor(c.Limit, c.FullPath)
	if err := e.Run(ctx, repoPath, false); err != nil {
		fmt.Fprintf(os.Stderr, "analyze repo size error: %v\n", err)
		return err
	}
	if len(e.Paths()) == 0 {
		return nil
	}
	if len(e.Paths()) > 300 {
		fmt.Fprintf(os.Stderr, "%s %d\n", tr.W("You can increase the file size limit, the number of large files: "), len(e.Paths()))
		return nil
	}
	matcher := newMatcher(ctx, e, c.ALL)
	if matcher == nil {
		return nil
	}
	rec := replay.Record(matcher)
	plan, err := replay.Preflight(ctx, repoPath, rec.Target(), scope)
	if err != nil {
		fmt.Fprintf(os.Stderr, "governance preflight error: %v\n", err)
		return err
	}
	plan.Render(g.Verbose)
	if plan.HardBlocked() {
		return fmt.Errorf("%s", tr.W("refs/replace is present; remove it before rewriting history"))
	}
	if plan.Blocked() && !c.AllowPartial {
		return fmt.Errorf("%s", tr.W("some references cannot be governed; rerun with --allow-partial"))
	}
	r, err := replay.NewReplayer(ctx, repoPath, 3, g.Verbose)
	if err != nil {
		fmt.Fprintf(os.Stderr, "new rewriter error: %v\n", err)
		return err
	}
	defer r.Close() // nolint
	r.PurgeReflog(c.PurgeReflog)
	r.SetRefScope(scope)
	if err := r.Drop(rec, c.Confirm, c.Prune); err != nil {
		fmt.Fprintf(os.Stderr, "rewrite repo error: %v\n", err)
		return err
	}
	replay.Audit(ctx, &replay.AuditOptions{
		RepoPath: repoPath,
		Plan:     plan,
		Target:   rec.Target(),
		Blobs:    rec.Blobs(),
		Paths:    rec.Paths(),
		Prune:    c.Prune,
		Limit:    c.Limit,
	}).Render()
	return nil
}
