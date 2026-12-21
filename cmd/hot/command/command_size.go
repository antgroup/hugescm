// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package command

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/antgroup/hugescm/cmd/hot/pkg/stat"
	"github.com/antgroup/hugescm/modules/git"
	"github.com/antgroup/hugescm/modules/trace"
)

type Size struct {
	Paths    []string `arg:"" name:"path" help:"Path to repositories" default:"." type:"path"`
	Limit    int64    `short:"L" name:"limit" optional:"" help:"Large file limit size, supported units: KB, MB, GB, K, M, G" default:"20m" type:"size"`
	Extract  bool     `short:"E" name:"extract" optional:"" help:"Whether large files exist in the default branch"`
	FullPath bool     `short:"F" name:"full-path" help:"Show full path"`
	JSON     bool     `name:"json" help:"Output size statistics in JSON format"`
}

func (c *Size) Run(ctx context.Context, g *Globals) error {
	reports := make([]*stat.SizeReport, 0, len(c.Paths))
	for _, p := range c.Paths {
		report, err := c.sizeOnce(ctx, p)
		if err != nil {
			fmt.Fprintf(os.Stderr, "show repo '%s' size error: %v\n", p, err)
			return err
		}
		if report != nil {
			reports = append(reports, report)
		}
	}
	if c.JSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(reports); err != nil {
			fmt.Fprintf(os.Stderr, "encode size report error: %v\n", err)
			return err
		}
	}
	return nil
}

func (c *Size) sizeOnce(ctx context.Context, p string) (*stat.SizeReport, error) {
	repoPath := git.RevParseRepoPath(ctx, p)
	trace.DbgPrint("check %s size ...", repoPath)
	e := stat.NewSizeExecutor(c.Limit, c.FullPath).Quiet(c.JSON)
	if err := e.Run(ctx, repoPath, c.Extract); err != nil {
		return nil, err
	}
	return e.Report(), nil
}
