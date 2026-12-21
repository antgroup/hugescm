package worktree

// ops.go is the file-operation layer: every mutation runs through an
// os.Root opened on the repository, so no path – however typed – can
// step outside it, follow a symlink out, or touch the repository's own
// .git/.zeta storage. Overwrites are refused rather than silently
// replacing a file the user did not name.

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// Rel validates and normalizes a repository-relative path. It rejects
// absolute paths, empty or dot segments, paths that climb above the
// root, and anything entering the repository internals.
func Rel(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", errors.New("enter a path")
	}
	if runtime.GOOS == "windows" {
		p = strings.ReplaceAll(p, `\`, "/")
	}
	if strings.ContainsRune(p, 0) || strings.HasPrefix(p, "/") ||
		path.IsAbs(p) || filepath.IsAbs(p) {
		return "", errors.New("the path must be relative to the repository")
	}
	segs := strings.Split(p, "/")
	for _, s := range segs {
		switch s {
		case "":
			return "", errors.New("the path has an empty segment")
		case ".", "..":
			return "", errors.New("the path may not step outside the repository")
		case ".git", ".zeta":
			return "", fmt.Errorf("the path may not enter %s", s)
		}
	}
	return strings.Join(segs, "/"), nil
}

// Root fences mutations to one repository worktree.
type Root struct {
	r *os.Root
}

// Open fences root (the worktree's top directory).
func Open(root string) (*Root, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	return &Root{r: r}, nil
}

// Close releases the directory handle.
func (r *Root) Close() error { return r.r.Close() }

// CreateFile makes an empty file; an existing path is an error.
func (r *Root) CreateFile(rel string) error {
	rel, err := Rel(rel)
	if err != nil {
		return err
	}
	f, err := r.r.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("%s already exists", rel)
		}
		return err
	}
	return f.Close()
}

// CreateDir makes one directory; an existing path is an error.
func (r *Root) CreateDir(rel string) error {
	rel, err := Rel(rel)
	if err != nil {
		return err
	}
	if err := r.r.Mkdir(rel, 0o777); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("%s already exists", rel)
		}
		return err
	}
	return nil
}

// Rename renames oldRel to newRel in place (the same directory in the
// UI's use of it). An existing destination is refused.
func (r *Root) Rename(oldRel, newRel string) error { return r.move(oldRel, newRel) }

// Move moves oldRel to newRel, which may name another directory.
func (r *Root) Move(oldRel, newRel string) error { return r.move(oldRel, newRel) }

func (r *Root) move(oldRel, newRel string) error {
	oldRel, err := Rel(oldRel)
	if err != nil {
		return err
	}
	newRel, err = Rel(newRel)
	if err != nil {
		return err
	}
	if oldRel == newRel {
		return errors.New("the path is unchanged")
	}
	if within(newRel, oldRel) {
		return errors.New("cannot move a directory into itself")
	}
	src, err := r.r.Lstat(oldRel)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%s does not exist", oldRel)
		}
		return err
	}
	if dst, err := r.r.Lstat(newRel); err == nil {
		// A case-only rename on a case-insensitive filesystem names the
		// same file; every other existing target is refused.
		if !os.SameFile(src, dst) {
			return fmt.Errorf("%s already exists", newRel)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := r.requireParent(newRel); err != nil {
		return err
	}
	return r.r.Rename(oldRel, newRel)
}

// Copy duplicates srcRel at dstRel, recursively for directories.
func (r *Root) Copy(srcRel, dstRel string) error {
	srcRel, err := Rel(srcRel)
	if err != nil {
		return err
	}
	dstRel, err = Rel(dstRel)
	if err != nil {
		return err
	}
	if srcRel == dstRel {
		return errors.New("source and destination are the same path")
	}
	if within(dstRel, srcRel) {
		return errors.New("cannot copy a directory into itself")
	}
	if _, err := r.r.Lstat(dstRel); err == nil {
		return fmt.Errorf("%s already exists", dstRel)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := r.requireParent(dstRel); err != nil {
		return err
	}
	return r.copyNode(srcRel, dstRel)
}

func (r *Root) copyNode(src, dst string) error {
	fi, err := r.r.Lstat(src)
	if err != nil {
		return err
	}
	perm := fi.Mode().Perm()
	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		target, err := r.r.Readlink(src)
		if err != nil {
			return err
		}
		return r.r.Symlink(target, dst)
	case fi.IsDir():
		if err := r.r.Mkdir(dst, perm); err != nil {
			return err
		}
		// Mkdir applies the umask; restore the source's own bits.
		if err := r.r.Chmod(dst, perm); err != nil {
			return err
		}
		f, err := r.r.Open(src)
		if err != nil {
			return err
		}
		names, err := f.Readdirnames(-1)
		_ = f.Close()
		if err != nil {
			return err
		}
		for _, name := range names {
			if err := r.copyNode(path.Join(src, name), path.Join(dst, name)); err != nil {
				return err
			}
		}
		return nil
	default:
		in, err := r.r.Open(src)
		if err != nil {
			return err
		}
		defer in.Close() //nolint:errcheck
		out, err := r.r.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			_ = out.Close()
			return err
		}
		if err := out.Close(); err != nil {
			return err
		}
		return r.r.Chmod(dst, perm)
	}
}

// Delete removes rel and, for a directory, its whole subtree. It is
// the permanent verb; Trash moves the node aside instead.
func (r *Root) Delete(rel string) error {
	rel, err := Rel(rel)
	if err != nil {
		return err
	}
	if _, err := r.r.Lstat(rel); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%s does not exist", rel)
		}
		return err
	}
	return r.r.RemoveAll(rel)
}

// Delete permanently removes root/rel; see Root.Delete.
func Delete(root, rel string) error {
	r, err := Open(root)
	if err != nil {
		return err
	}
	defer r.Close() //nolint:errcheck
	return r.Delete(rel)
}

// requireParent refuses a destination whose directory does not exist.
func (r *Root) requireParent(rel string) error {
	parent := path.Dir(rel)
	if parent == "." {
		return nil
	}
	fi, err := r.r.Lstat(parent)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("destination directory %s does not exist", parent)
		}
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s is not a directory", parent)
	}
	return nil
}

// within reports whether p is strictly inside dir.
func within(p, dir string) bool {
	return dir != "" && strings.HasPrefix(p, dir+"/")
}
