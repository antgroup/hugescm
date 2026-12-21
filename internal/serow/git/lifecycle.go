package git

// lifecycle.go owns the repository lifecycle verbs that run before a
// repository exists — initialization and cloning — plus the capability
// report the welcome page and repo menu read to decide what to offer.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/antgroup/hugescm/modules/command"
	"github.com/antgroup/hugescm/pkg/zeta"
)

// LifecycleCaps reports what one repository kind can do before a
// repository exists.
type LifecycleCaps struct {
	Init  bool
	Clone bool
}

// Lifecycle reports the capabilities of kind ("git" or "zeta"). Both
// initialize and clone: zeta clones through its checkout (zeta.New).
func Lifecycle(kind string) LifecycleCaps {
	switch kind {
	case "git", "zeta":
		return LifecycleCaps{Init: true, Clone: true}
	}
	return LifecycleCaps{}
}

// LifecycleKinds lists the repository kinds in display order.
func LifecycleKinds() []string { return []string{"git", "zeta"} }

// InitKinds lists the kinds that can initialize a repository.
func InitKinds() []string {
	return kindsWhere(func(c LifecycleCaps) bool { return c.Init })
}

// CloneKinds lists the kinds that can clone a remote repository.
func CloneKinds() []string {
	return kindsWhere(func(c LifecycleCaps) bool { return c.Clone })
}

func kindsWhere(ok func(LifecycleCaps) bool) []string {
	var out []string
	for _, kind := range LifecycleKinds() {
		if ok(Lifecycle(kind)) {
			out = append(out, kind)
		}
	}
	return out
}

// resolveLifecycleDir trims, resolves and checks one lifecycle target:
// it must be non-empty, not a regular file, and not already carry a
// repository marker.
func resolveLifecycleDir(raw, what string) (string, error) {
	dir := strings.TrimSpace(raw)
	if dir == "" {
		return "", fmt.Errorf("%s is required", what)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(abs); err == nil {
		if !info.IsDir() {
			return "", fmt.Errorf("%s %q is not a folder", what, abs)
		}
		if repoMarkerPresent(abs) {
			return "", fmt.Errorf("a repository already exists at %q", abs)
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	return abs, nil
}

// repoMarkerPresent reports whether dir itself is a git or zeta root.
func repoMarkerPresent(dir string) bool {
	for _, marker := range []string{".git", ".zeta"} {
		if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
			return true
		}
	}
	return false
}

// InitRepository creates a repository of kind in dir. It works for both
// backends: git writes .git via `git init --initial-branch=main`, zeta
// writes .zeta via zeta.Init with the same unborn branch name. A folder
// already carrying a repository is refused; a missing folder is made.
func InitRepository(ctx context.Context, kind, dir string) error {
	if !Lifecycle(kind).Init {
		return fmt.Errorf("initializing is not supported for %q repositories", kind)
	}
	abs, err := resolveLifecycleDir(dir, "repository folder")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return err
	}
	switch kind {
	case "git":
		cmd := command.New(ctx, abs, "git", "init", "-q", "--initial-branch=main")
		if _, err := cmd.Output(); err != nil {
			return fmt.Errorf("git init: %v", command.FromError(err))
		}
		return nil
	case "zeta":
		repo, err := zeta.Init(ctx, &zeta.InitOptions{Worktree: abs, Branch: "main", Quiet: true})
		if err != nil {
			return fmt.Errorf("zeta init: %w", err)
		}
		_ = repo.Close()
		return nil
	}
	return fmt.Errorf("unknown repository type %q", kind)
}

// CloneRepository clones url into dir with kind. git runs the CLI with
// the non-interactive environment; zeta clones through zeta.New; the
// destination must not be a non-empty folder.
func CloneRepository(ctx context.Context, kind, url, dir string) error {
	if !Lifecycle(kind).Clone {
		return fmt.Errorf("cloning is not supported for %q repositories", kind)
	}
	url = strings.TrimSpace(url)
	if url == "" {
		return errors.New("repository URL is required")
	}
	abs, err := resolveLifecycleDir(dir, "destination folder")
	if err != nil {
		return err
	}
	if entries, rerr := os.ReadDir(abs); rerr == nil && len(entries) > 0 {
		return fmt.Errorf("destination %q is not empty", abs)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return err
	}
	switch kind {
	case "git":
		cmd := command.NewFromOptions(ctx, &command.RunOpts{
			RepoPath: filepath.Dir(abs),
			ExtraEnv: gitNonInteractive,
		}, "git", "clone", "-q", "--", url, abs)
		if _, err := cmd.Output(); err != nil {
			return fmt.Errorf("git clone: %v", command.FromError(err))
		}
		return nil
	case "zeta":
		repo, err := zeta.New(ctx, &zeta.NewOptions{
			Remote:      url,
			Destination: abs,
			SizeLimit:   -1, // zero would skip every blob (no limit = -1)
			Quiet:       true,
		})
		if err != nil {
			return fmt.Errorf("zeta clone: %w", err)
		}
		return repo.Close()
	}
	return fmt.Errorf("unknown repository type %q", kind)
}
