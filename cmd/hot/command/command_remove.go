// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package command

import (
	"context"
	"fmt"
	"os"

	"github.com/antgroup/hugescm/cmd/hot/pkg/replay"
	"github.com/antgroup/hugescm/cmd/hot/pkg/tr"
	"github.com/antgroup/hugescm/modules/git"
	"github.com/antgroup/hugescm/modules/trace"
)

type Remove struct {
	CWD          string   `short:"C" name:"cwd" help:"Specify repository location" default:"." type:"path"`
	Paths        []string `arg:"" name:"Paths" help:"Path to remove in repository, support wildcards" type:"string"`
	Confirm      bool     `short:"Y" name:"confirm" help:"Confirm rewriting local branches and tags"`
	Prune        bool     `short:"P" name:"prune" help:"Prune repository when commits are rewritten"`
	Graft        bool     `short:"G" name:"graft" help:"Grafting mode"`
	HeadOnly     bool     `short:"H" name:"head-only" help:"Graft only the default branch"`
	AllowPartial bool     `name:"allow-partial" help:"Continue even when some references cannot be governed"`
	PurgeReflog  bool     `name:"purge-reflog" help:"Expire all reflogs before pruning (implies --prune)"`
	Refs         string   `name:"refs" default:"heads,tags" help:"References to rewrite: heads,tags,review,notes,original,transient,stash,other or all-local"`
}

func (c *Remove) Run(ctx context.Context, g *Globals) error {
	repoPath := git.RevParseRepoPath(ctx, c.CWD)
	trace.DbgPrint("repository location: %v", repoPath)
	if c.PurgeReflog {
		c.Prune = true
	}
	scope, err := replay.ParseRefScope(c.Refs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return err
	}
	rec := replay.Record(replay.NewMatcher(c.Paths))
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
	if c.Graft {
		r, err := replay.NewReplayer(ctx, repoPath, 4, g.Verbose)
		if err != nil {
			fmt.Fprintf(os.Stderr, "new replayer error: %v\n", err)
			return err
		}
		defer r.Close() // nolint
		r.PurgeReflog(c.PurgeReflog)
		r.SetRefScope(scope)
		if err := r.Graft(rec, c.Confirm, c.Prune, c.HeadOnly); err != nil {
			fmt.Fprintf(os.Stderr, "graft repo error: %v\n", err)
			return err
		}
	} else {
		r, err := replay.NewReplayer(ctx, repoPath, 3, g.Verbose)
		if err != nil {
			fmt.Fprintf(os.Stderr, "new replayer error: %v\n", err)
			return err
		}
		defer r.Close() // nolint
		r.PurgeReflog(c.PurgeReflog)
		r.SetRefScope(scope)
		if err := r.Drop(rec, c.Confirm, c.Prune); err != nil {
			fmt.Fprintf(os.Stderr, "replay repo error: %v\n", err)
			return err
		}
	}
	replay.Audit(ctx, &replay.AuditOptions{
		RepoPath: repoPath,
		Plan:     plan,
		Target:   rec.Target(),
		Blobs:    rec.Blobs(),
		Paths:    rec.Paths(),
		Prune:    c.Prune,
	}).Render()
	return nil
}
