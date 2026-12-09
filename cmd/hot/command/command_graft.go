// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package command

import (
	"context"
	"fmt"
	"os"

	"github.com/antgroup/hugescm/cmd/hot/pkg/replay"
	"github.com/antgroup/hugescm/cmd/hot/pkg/stat"
	"github.com/antgroup/hugescm/cmd/hot/pkg/tr"
	"github.com/antgroup/hugescm/modules/git"
	"github.com/antgroup/hugescm/modules/trace"
)

type Graft struct {
	Paths        []string `arg:"" name:"path" help:"Path to repositories" default:"." type:"path"`
	Limit        int64    `short:"L" name:"limit" optional:"" help:"Large file limit size, supported units: KB, MB, GB, K, M, G" default:"20m" type:"size"`
	Confirm      bool     `short:"Y" name:"confirm" help:"Confirm rewriting local branches and tags"`
	Prune        bool     `short:"P" name:"prune" help:"Prune repository when commits are rewritten"`
	HeadOnly     bool     `short:"H" name:"head-only" help:"Graft only the default branch"`
	FullPath     bool     `short:"F" name:"full-path" help:"Show full path"`
	ALL          bool     `short:"A" name:"all" help:"Remove all large blobs"`
	AllowPartial bool     `name:"allow-partial" help:"Continue even when some references cannot be governed"`
	PurgeReflog  bool     `name:"purge-reflog" help:"Expire all reflogs before pruning (implies --prune)"`
	Refs         string   `name:"refs" default:"heads,tags" help:"References to rewrite: heads,tags,review,notes,original,transient,stash,other or all-local"`
}

func (c *Graft) Run(ctx context.Context, g *Globals) error {
	for _, p := range c.Paths {
		if err := c.doOnce(ctx, g, p); err != nil {
			return err
		}
	}
	return nil
}

func (c *Graft) doOnce(ctx context.Context, g *Globals, p string) error {
	repoPath := git.RevParseRepoPath(ctx, p)
	trace.DbgPrint("check %s size ...", repoPath)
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
		fmt.Fprintf(os.Stderr, "check repo size error: %v\n", err)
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
	r, err := replay.NewReplayer(ctx, repoPath, 4, g.Verbose)
	if err != nil {
		fmt.Fprintf(os.Stderr, "new replayer error: %v\n", err)
		return err
	}
	defer r.Close() // nolint
	r.PurgeReflog(c.PurgeReflog)
	r.SetRefScope(scope)
	if err := r.Graft(rec, c.Confirm, c.Prune, c.HeadOnly); err != nil {
		fmt.Fprintf(os.Stderr, "replay repo error: %v\n", err)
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
