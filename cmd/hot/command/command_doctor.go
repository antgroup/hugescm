// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package command

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/antgroup/hugescm/cmd/hot/pkg/doctor"
	"github.com/antgroup/hugescm/cmd/hot/pkg/tr"
	"github.com/antgroup/hugescm/modules/git"
	"github.com/antgroup/hugescm/modules/trace"
	"golang.org/x/term"
)

type Doctor struct {
	Paths []string `arg:"" name:"path" help:"Path to repositories" default:"." type:"path"`
	Limit int64    `short:"L" name:"limit" optional:"" help:"Large file limit size, supported units: KB, MB, GB, K, M, G" default:"20m" type:"size"`
	Top   int      `name:"top" default:"50" help:"Max files per kind; 0 keeps all"`
	JSON  bool     `name:"json" help:"Output the report as JSON"`
	NoTUI bool     `name:"no-tui" help:"Print the report instead of launching the interactive view"`
	TUI   bool     `name:"tui" help:"Force the interactive view"`
}

func (c *Doctor) Run(ctx context.Context, g *Globals) error {
	reports := make([]*doctor.Report, 0, len(c.Paths))
	for _, p := range c.Paths {
		repoPath := git.RevParseRepoPath(ctx, p)
		trace.DbgPrint("inspect repository: %v", repoPath)
		rep, err := doctor.Analyze(ctx, &doctor.Options{RepoPath: repoPath, Limit: c.Limit, Top: c.Top})
		if err != nil {
			fmt.Fprintf(os.Stderr, "inspect repo '%s' error: %v\n", p, err)
			return err
		}
		reports = append(reports, rep)
	}
	if c.JSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(reports); err != nil {
			fmt.Fprintf(os.Stderr, "encode doctor report error: %v\n", err)
			return err
		}
		return nil
	}
	if c.TUI {
		if len(reports) != 1 {
			return fmt.Errorf("%s", tr.W("interactive view supports one repository"))
		}
		if !interactive() {
			return fmt.Errorf("%s", tr.W("interactive view needs a TTY on stdin and stdout"))
		}
		return runDoctorTUI(ctx, reports[0])
	}
	if !c.NoTUI && len(reports) == 1 && interactive() {
		return runDoctorTUI(ctx, reports[0])
	}
	if !c.NoTUI && len(reports) == 1 && term.IsTerminal(int(os.Stdout.Fd())) {
		fmt.Fprintln(os.Stderr, tr.W("interactive view needs a TTY on stdin and stdout; showing text"))
	}
	for i, rep := range reports {
		if i > 0 {
			_, _ = fmt.Fprintln(os.Stdout)
		}
		rep.Render(os.Stdout)
	}
	return nil
}

func runDoctorTUI(ctx context.Context, rep *doctor.Report) error {
	res, err := doctor.RunTUI(ctx, rep)
	if err != nil {
		return err
	}
	if res != nil && res.ExportPath != "" {
		_, _ = fmt.Fprintf(os.Stdout, "%s: %s\n", tr.W("plan exported"), res.ExportPath)
	}
	return nil
}

func interactive() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}
