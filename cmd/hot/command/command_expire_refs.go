package command

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/antgroup/hugescm/cmd/hot/pkg/refs"
	"github.com/antgroup/hugescm/modules/fnmatch"
	"github.com/antgroup/hugescm/modules/git"
	"github.com/antgroup/hugescm/modules/trace"
)

type ExpireRefs struct {
	Pattern []string      `arg:"" optional:"" name:"pattern" help:"Matching pattern, all references are displayed by default"`
	CWD     string        `short:"C" name:"cwd" help:"Specify repository location" default:"." type:"path"`
	Merged  bool          `short:"M" name:"merged" help:"Only clean up merged branches, ignoring expiration times"`
	Tag     bool          `short:"T" name:"tag" help:"Clean up expired Tags, off by default"`
	Expires time.Duration `short:"E" name:"expires" help:"Reference expiration time, support: m, h, d, w" type:"expire" default:"90d"`
	DryRun  bool          `short:"n" name:"dry-run" help:"Print expired references without deleting them"`
	JSON    bool          `name:"json" help:"Print expired references as JSON (implies --dry-run)"`
	Raw     bool          `name:"raw" help:"Print expired reference names line by line (implies --dry-run)"`
}

func (c *ExpireRefs) fixup() {
	for i, pattern := range c.Pattern {
		if strings.HasSuffix(pattern, "/") {
			c.Pattern[i] = pattern + "*"
		}
	}
}

func (c *ExpireRefs) Match(name string) bool {
	if len(c.Pattern) == 0 {
		return true
	}
	for _, pattern := range c.Pattern {
		if fnmatch.Match(pattern, name, 0) {
			return true
		}
	}
	return false
}

func (c *ExpireRefs) Expire(ref *refs.Reference) bool {
	if strings.HasPrefix(ref.Name, "refs/tmp/") {
		return true
	}
	if c.Merged {
		return ref.Merged()
	}
	// check ref is tag and cleanup tag
	if ref.IsTag() && !c.Tag {
		return false
	}
	return time.Since(ref.Committer.When) > c.Expires
}

func (c *ExpireRefs) Run(ctx context.Context, g *Globals) error {
	c.fixup()
	repoPath := git.RevParseRepoPath(ctx, c.CWD)
	trace.DbgPrint("repository location: %v expires: %v", repoPath, c.Expires)
	references, err := refs.ScanReferences(ctx, repoPath, c, git.OrderNone)
	if err != nil {
		fmt.Fprintf(os.Stderr, "find repo references error: %v\n", err)
		return err
	}
	if len(references.Items) == 0 {
		return nil
	}

	// --json / --raw imply --dry-run: callers use the output to drive remote
	// API deletion, so we must not touch the local repository.
	dryRun := c.DryRun || c.JSON || c.Raw

	candidates := make([]*refs.Reference, 0, len(references.Items))
	for _, ref := range references.Items {
		if ref.Name == references.Current {
			continue
		}
		if ref.Broken {
			if dryRun {
				candidates = append(candidates, ref)
				continue
			}
			_ = refs.RemoveBrokenRef(repoPath, ref.Name)
			continue
		}
		if !c.Expire(ref) {
			continue
		}
		candidates = append(candidates, ref)
	}

	if dryRun {
		return c.emit(candidates)
	}
	return c.deleteRefs(ctx, repoPath, candidates)
}

func (c *ExpireRefs) emit(candidates []*refs.Reference) error {
	if c.JSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(candidates); err != nil {
			fmt.Fprintf(os.Stderr, "encode expired references error: %v\n", err)
			return err
		}
		return nil
	}
	// Default dry-run / --raw: one reference name per line for pipelines.
	w := bufio.NewWriter(os.Stdout)
	defer w.Flush() // nolint
	for _, ref := range candidates {
		if _, err := fmt.Fprintln(w, ref.Name); err != nil {
			return err
		}
	}
	return nil
}

func (c *ExpireRefs) deleteRefs(ctx context.Context, repoPath string, candidates []*refs.Reference) error {
	target := filepath.Join(repoPath, "logs/expire-refs.log")
	_ = os.MkdirAll(filepath.Dir(target), 0755)
	fd, err := os.OpenFile(target, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0644)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open logs error: %v\n", err)
		return err
	}
	defer fd.Close() // nolint
	_, _ = fmt.Fprintf(fd, "CLEANUP START TIME: %v\n", time.Now().Format(time.RFC3339))

	u, err := git.NewRefUpdater(ctx, repoPath, os.Environ(), false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "RefUpdater: new ref updater error: %v\n", err)
		return err
	}
	defer u.Close() // nolint
	if err := u.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "RefUpdater: Start ref updater error: %v\n", err)
		return err
	}
	var total int
	for _, ref := range candidates {
		if ref.Broken {
			// Already removed in the candidate-collection loop.
			continue
		}
		if err := u.Delete(git.ReferenceName(ref.Name)); err != nil {
			fmt.Fprintf(os.Stderr, "\x1b[2K\rRefUpdater: Delete %s error: %v\n", ref.Name, err)
			return err
		}
		total++
		date := ref.Committer.When.Format(time.RFC3339)
		_, _ = fmt.Fprintf(fd, "%s %s %s removed\n", ref.Hash, date, ref.Name)
		fmt.Fprintf(os.Stderr, "\x1b[2K\rDELETE '%s' (OID: %s)", ref.ShortName, ref.Hash)
	}
	if err := u.Prepare(); err != nil {
		fmt.Fprintf(os.Stderr, "\x1b[2K\rRefUpdater: Prepare error: %v\n", err)
		return err
	}
	if err := u.Commit(); err != nil {
		fmt.Fprintf(os.Stderr, "\x1b[2K\rRefUpdater: Commit error: %v\n", err)
		return err
	}
	if total != 0 {
		fmt.Fprintf(os.Stderr, "\nExpire refs success, total: %d\n", total)
	}
	return nil
}
