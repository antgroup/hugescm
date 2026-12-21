// Package worktree owns the Files view's view of the repository's
// working tree: one index of the on-disk listings (untracked files
// included, ignored files hidden) and the file operations the tree's
// menus run (create, rename, move, copy, delete/trash).
//
// The index is built by walking the directories once, so unlike the
// backend's TreeDir it answers every directory without a second round
// trip. Ignore semantics are the repository's own: modules/plumbing's
// ignore package reads the nested .gitignore/.zetaignore files and the
// root .zeta/info/exclude, exactly as git does for a working tree.
package worktree

import (
	"errors"
	"os"
	"path"
	"sort"
	"strings"

	"github.com/antgroup/hugescm/modules/plumbing/format/ignore"
	"github.com/antgroup/hugescm/modules/vfs"
)

// Entry is one directory listing row as the working tree shows it.
type Entry struct {
	Name string
	Dir  bool
}

// Index is one snapshot of the working tree's directory listings.
// It is immutable once built: a refresh replaces the whole index.
type Index struct {
	root string
	dirs map[string][]Entry // directory → its sorted entries
}

// Build walks root and indexes every directory. Unreadable
// subdirectories are reported in the returned error, but the index is
// still usable for everything that could be read; only a root that
// cannot be read at all returns a nil index.
func Build(root string) (*Index, error) {
	fs := vfs.NewVFS(root)
	pats, err := ignore.ReadPatterns(fs, nil)
	if err != nil {
		return nil, err
	}
	ix := &Index{root: root, dirs: make(map[string][]Entry)}
	var errs []error
	if err := ix.walk(fs, "", nil, ignore.NewMatcher(pats), &errs); err != nil {
		return nil, err
	}
	return ix, errors.Join(errs...)
}

// IgnoredDirs compiles the repository's ignore rules into a predicate
// over root-relative directories, for a watcher that must not descend
// into them. nil means the rules could not be read: watch everything.
func IgnoredDirs(root string) func(rel string) bool {
	fs := vfs.NewVFS(root)
	pats, err := ignore.ReadPatterns(fs, nil)
	if err != nil {
		return nil
	}
	m := ignore.NewMatcher(pats)
	return func(rel string) bool {
		if rel == "" {
			return false
		}
		return m.Match(strings.Split(rel, "/"), true)
	}
}

// Root names the directory the index was built from.
func (ix *Index) Root() string {
	if ix == nil {
		return ""
	}
	return ix.root
}

// Paths lists every directory and file path the index holds.
func (ix *Index) Paths() []string {
	if ix == nil {
		return nil
	}
	var out []string
	for dir, entries := range ix.dirs {
		if dir != "" {
			out = append(out, dir)
		}
		for _, e := range entries {
			out = append(out, path.Join(dir, e.Name))
		}
	}
	return out
}

// Entries hands back one directory's listing. loaded is false for a
// directory the walk never saw (or an index not built yet).
func (ix *Index) Entries(dir string) (rows []Entry, loaded bool) {
	if ix == nil {
		return nil, false
	}
	rows, loaded = ix.dirs[dir]
	return rows, loaded
}

// IsDir reports whether a path is one of the indexed directories.
func (ix *Index) IsDir(p string) bool {
	if ix == nil {
		return false
	}
	_, ok := ix.dirs[p]
	return ok
}

// Has reports whether p names an indexed file or directory.
func (ix *Index) Has(p string) bool {
	if ix == nil {
		return false
	}
	dir, name := path.Split(p)
	return ix.hasIn(strings.TrimSuffix(dir, "/"), name)
}

func (ix *Index) hasIn(dir, name string) bool {
	for _, e := range ix.dirs[dir] {
		if e.Name == name {
			return true
		}
	}
	return false
}

// walk indexes dir's listing and recurses into its visible children.
// A subdirectory that cannot be listed is collected in errs and the
// walk carries on: one unreadable corner must not hide the rest.
func (ix *Index) walk(fs vfs.VFS, dir string, segs []string, m ignore.Matcher, errs *[]error) error {
	fis, err := fs.ReadDir(dir)
	if err != nil {
		if dir != "" && os.IsNotExist(err) {
			return nil // raced deletion: the refresh will catch up
		}
		return err
	}
	rows := make([]Entry, 0, len(fis))
	var subdirs []string
	for _, fi := range fis {
		name := fi.Name()
		// Repository internals never show; nested ones (submodules,
		// embedded repositories) are hidden the same way.
		if name == ".git" || name == ".zeta" {
			continue
		}
		isDir := fi.IsDir()
		p := make([]string, 0, len(segs)+1)
		p = append(p, segs...)
		p = append(p, name)
		if m.Match(p, isDir) {
			continue
		}
		rows = append(rows, Entry{Name: name, Dir: isDir})
		if isDir {
			subdirs = append(subdirs, path.Join(dir, name))
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Dir != rows[j].Dir {
			return rows[i].Dir
		}
		return rows[i].Name < rows[j].Name
	})
	ix.dirs[dir] = rows
	for _, sub := range subdirs {
		if err := ix.walk(fs, sub, strings.Split(sub, "/"), m, errs); err != nil {
			*errs = append(*errs, err)
		}
	}
	return nil
}
