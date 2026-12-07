// Package watch follows a repository's working tree and git metadata
// with fsnotify and reports debounced batches, so the window can refresh
// what another process (or the user's shell) changed.
package watch

// watch.go — the recursive worktree watch, the git-metadata watch and
// the debounce that folds a burst of events into one wake.

import (
	"context"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
)

// Event says what a debounced batch touched.
type Event struct {
	Worktree bool // files under the repository root moved
	GitMeta  bool // HEAD, refs, the index or the config moved
	Paths    bool // a path was created, removed or renamed
	// Changed lists the root-relative paths (slash form) a worktree batch
	// touched, so a status refresh can ask for just those. Overflow means
	// the batch outgrew the list and the caller should fall back to a full
	// scan.
	Changed  []string
	Overflow bool
}

// maxChangedPaths caps one batch's path list; past it a full scan is
// cheaper than one giant pathspec.
const maxChangedPaths = 64

// debounce is the quiet time after the last event that fires a wake.
const debounce = 350 * time.Millisecond

// Run watches root until ctx ends. skipDir reports root-relative
// directories whose contents the worktree never shows (ignored paths);
// nil watches every directory. wake gets each debounced batch. A watcher
// that cannot start returns at once: callers fall back to manual refresh.
func Run(ctx context.Context, root string, skipDir func(rel string) bool, wake func(Event)) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		log.Printf("watch: %v", err)
		return
	}
	defer func() { _ = w.Close() }()

	watched := map[string]bool{}
	addDir(w, root, "", skipDir, watched)

	gitDir, commonDir := gitDirs(root)
	gitRoots := []string{}
	for _, dir := range []string{gitDir, commonDir} {
		if dir == "" || gitRootsHas(gitRoots, dir) {
			continue
		}
		gitRoots = append(gitRoots, dir)
		addGitTree(w, dir, watched)
	}
	// A linked worktree's .git is a file that names the real directory;
	// watch it too so a replacement is seen.
	dotGit := filepath.Join(root, ".git")
	if fi, err := os.Stat(dotGit); err == nil && !fi.IsDir() {
		_ = w.Add(dotGit)
		watched[dotGit] = true
	}

	var pending Event
	changed := map[string]bool{}
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	fire := func() {
		if !pending.Worktree && !pending.GitMeta {
			return
		}
		ev := pending
		if pending.Worktree && !pending.Overflow && len(changed) > 0 {
			ev.Changed = slices.Sorted(maps.Keys(changed))
		}
		pending = Event{}
		clear(changed)
		wake(ev)
	}
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-w.Events:
			if !ok {
				return
			}
			// A git command takes .git/index.lock to refresh the index —
			// `git status` does even when nothing changed — and removes it
			// again. Treating that churn as a repository change would make
			// every status refresh ask for the next one.
			if inGit(gitRoots, ev.Name) {
				if strings.HasSuffix(ev.Name, ".lock") {
					continue
				}
				// Reading .git/index updates its atime; fsnotify reports that
				// as a CHMOD. A status read would then wake the watcher, whose
				// status reload touches the index again — a self-sustaining
				// flicker. Real index writes arrive as Create/Rename/Write.
				if ev.Op&fsnotify.Chmod != 0 {
					continue
				}
			}
			switch {
			case inGit(gitRoots, ev.Name):
				pending.GitMeta = true
			case under(root, ev.Name):
				pending.Worktree = true
				if ev.Op&(fsnotify.Create|fsnotify.Remove|fsnotify.Rename) != 0 {
					pending.Paths = true
				}
				if rel, err := filepath.Rel(root, ev.Name); err != nil || rel == "." || rel == ".." ||
					strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
					pending.Overflow = true
					clear(changed)
				} else if !pending.Overflow {
					changed[filepath.ToSlash(rel)] = true
					if len(changed) > maxChangedPaths {
						// One giant pathspec is worse than a full scan.
						pending.Overflow = true
						clear(changed)
					}
				}
				// A new directory joins the watch; its files came with it.
				if ev.Op&fsnotify.Create != 0 {
					if fi, err := os.Stat(ev.Name); err == nil && fi.IsDir() {
						rel, _ := filepath.Rel(root, ev.Name)
						addDir(w, root, filepath.ToSlash(rel), skipDir, watched)
					}
				}
			default:
				continue
			}
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(debounce)
		case <-timer.C:
			fire()
		case err, ok := <-w.Errors:
			if !ok {
				return
			}
			log.Printf("watch: %v", err)
		}
	}
}

// addDir watches one directory and, recursively, the directories the
// worktree shows under it. Failures stop that branch quietly: a deep
// tree that outgrows the kernel's watch budget still watches its top.
func addDir(w *fsnotify.Watcher, root, rel string, skipDir func(string) bool, watched map[string]bool) {
	abs := root
	if rel != "" {
		abs = filepath.Join(root, filepath.FromSlash(rel))
	}
	if watched[abs] {
		return
	}
	if err := w.Add(abs); err != nil {
		return
	}
	watched[abs] = true
	entries, err := os.ReadDir(abs)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() || e.Type()&os.ModeSymlink != 0 {
			continue
		}
		name := e.Name()
		if name == ".git" || name == ".zeta" {
			continue // repository internals ride their own watch
		}
		sub := name
		if rel != "" {
			sub = rel + "/" + name
		}
		if skipDir != nil && skipDir(sub) {
			continue
		}
		addDir(w, root, sub, skipDir, watched)
	}
}

// addGitTree watches a git directory and its refs subtree.
func addGitTree(w *fsnotify.Watcher, dir string, watched map[string]bool) {
	if watched[dir] {
		return
	}
	if err := w.Add(dir); err != nil {
		return
	}
	watched[dir] = true
	refs := filepath.Join(dir, "refs")
	addRefTree(w, refs, watched)
}

// addRefTree watches a refs directory and its subdirectories.
func addRefTree(w *fsnotify.Watcher, dir string, watched map[string]bool) {
	if watched[dir] {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	if err := w.Add(dir); err != nil {
		return
	}
	watched[dir] = true
	for _, e := range entries {
		if e.IsDir() && e.Type()&os.ModeSymlink == 0 {
			addRefTree(w, filepath.Join(dir, e.Name()), watched)
		}
	}
}

// gitDirs resolves the repository's own git directory and its common
// directory (a linked worktree's refs live in the common one).
func gitDirs(root string) (gitDir, commonDir string) {
	dot := filepath.Join(root, ".git")
	if fi, err := os.Stat(dot); err == nil && fi.IsDir() {
		gitDir = dot
	} else if data, rerr := os.ReadFile(dot); rerr == nil {
		text := strings.TrimSpace(string(data))
		if line, ok := strings.CutPrefix(text, "gitdir:"); ok {
			line = strings.TrimSpace(line)
			if line != "" {
				if filepath.IsAbs(line) {
					gitDir = line
				} else {
					gitDir = filepath.Join(root, line)
				}
			}
		}
	}
	if gitDir == "" {
		return "", ""
	}
	commonDir = gitDir
	if data, err := os.ReadFile(filepath.Join(gitDir, "commondir")); err == nil {
		line := strings.TrimSpace(string(data))
		if line != "" {
			if filepath.IsAbs(line) {
				commonDir = line
			} else {
				commonDir = filepath.Join(gitDir, line)
			}
		}
	}
	return gitDir, commonDir
}

// under reports whether name is root or inside it.
func under(root, name string) bool {
	rel, err := filepath.Rel(root, name)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// inGit reports whether name is one of the watched git directories.
func inGit(dirs []string, name string) bool {
	for _, dir := range dirs {
		if name == dir || strings.HasPrefix(name, dir+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// gitRootsHas reports whether dir is already among roots.
func gitRootsHas(roots []string, dir string) bool {
	return slices.Contains(roots, dir)
}
