package command

import (
	"context"
	"path/filepath"

	"github.com/antgroup/hugescm/cmd/hot/pkg/replay"
	"github.com/antgroup/hugescm/cmd/hot/pkg/stat"
	"github.com/antgroup/hugescm/modules/git"
	"github.com/antgroup/hugescm/modules/trace"
)

type Stat struct {
	CWD   string `short:"C" name:"cwd" help:"Specify repository location" default:"." type:"path"`
	Limit int64  `short:"L" name:"limit" optional:"" help:"Large file limit size, supported units: KB, MB, GB, K, M, G" default:"20m" type:"size"`
}

func (c *Stat) Run(ctx context.Context, g *Globals) error {
	repoPath := git.RevParseRepoPath(ctx, c.CWD)
	trace.DbgPrint("repository location: %v", repoPath)
	opts := &stat.StatOptions{RepoPath: repoPath, Limit: c.Limit}
	if plan, err := replay.Preflight(ctx, repoPath, replay.Target{}); err == nil {
		opts.Governance = statGovernance(plan)
	}
	return stat.Stat(ctx, opts)
}

// statGovernance converts the replay plan into the stat package's
// dependency-free governance view.
func statGovernance(plan *replay.Plan) *stat.GovernanceSummary {
	g := &stat.GovernanceSummary{
		Refs:         map[string]int{},
		Total:        len(plan.Refs),
		DetachedHead: plan.DetachedHead,
		HasReflog:    plan.HasReflog,
		Alternates:   plan.Alternates,
		Shallow:      plan.Shallow,
	}
	for class, n := range plan.Rewrite {
		g.Refs[string(class)] = n
	}
	for _, rec := range plan.Skipped {
		if rec.Class == replay.RefClassRemotes {
			g.SkippedRemotes = append(g.SkippedRemotes, rec.Name)
		}
	}
	for _, rec := range plan.Refs {
		switch rec.Class {
		case replay.RefClassHeads, replay.RefClassTags, replay.RefClassRemotes, replay.RefClassReplace:
		default:
			g.NonHistoryRefs = append(g.NonHistoryRefs, rec.Name)
		}
	}
	g.ReplaceRefs = append(g.ReplaceRefs, plan.ReplaceRefs...)
	for _, p := range plan.KeepPacks {
		g.KeepPacks = append(g.KeepPacks, filepath.Base(p))
	}
	return g
}
