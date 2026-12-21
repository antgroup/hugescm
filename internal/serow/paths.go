package serow

// paths.go resolves serow's config and runtime-state directories: one
// ~/.config/zeta namespace on every platform ($XDG_CONFIG_HOME when
// set).

import (
	"os"
	"path/filepath"
	"slices"
)

// xdgConfigDir returns the per-user configuration base: an absolute
// $XDG_CONFIG_HOME when set, else ~/.config. The app follows XDG on
// every platform so its files share one documented path on Linux and
// macOS.
func xdgConfigDir() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" && filepath.IsAbs(dir) {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config"), nil
}

// appConfigDir returns the zeta namespace under the config base.
func appConfigDir() (string, error) {
	base, err := xdgConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "zeta"), nil
}

// userDataDir returns serow's runtime-state directory inside the zeta
// namespace, beside the config file.
func userDataDir() (string, error) {
	dir, err := appConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "serow"), nil
}

// configFilePath returns the path of serow.toml.
var configFilePath = func() (string, error) {
	dir, err := appConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "serow.toml"), nil
}

// legacyConfigPaths lists the older places serow.toml and crane.toml
// may sit: the crane name beside the new config, and the pre-XDG macOS
// Application Support location.
func legacyConfigPaths(path string) []string {
	var out []string
	add := func(p string) {
		if p == "" || p == path {
			return
		}
		if slices.Contains(out, p) {
			return
		}
		out = append(out, p)
	}
	if dir, err := appConfigDir(); err == nil {
		add(filepath.Join(dir, "crane.toml"))
	}
	if base, err := os.UserConfigDir(); err == nil {
		add(filepath.Join(base, "zeta", "serow.toml"))
		add(filepath.Join(base, "zeta", "crane.toml"))
	}
	return out
}

// migrateLegacyPaths moves pre-XDG macOS config and the old
// UserConfigDir/serow state into the ~/.config/zeta namespace and
// removes the stale copies.
func migrateLegacyPaths() {
	oldBase, err := os.UserConfigDir()
	if err != nil {
		return
	}
	newBase, err := xdgConfigDir()
	if err != nil {
		return
	}
	migrateLegacyPathsFrom(oldBase, newBase)
}

// migrateLegacyPathsFrom is migrateLegacyPaths over explicit bases.
func migrateLegacyPathsFrom(oldBase, newBase string) {
	oldConfig := filepath.Join(oldBase, "zeta")
	newConfig := filepath.Join(newBase, "zeta")
	if !samePath(oldConfig, newConfig) {
		migrateLegacyConfigFiles(oldConfig, newConfig)
	}
	migrateUserData(filepath.Join(oldBase, "serow"), filepath.Join(newConfig, "serow"))
}

// legacyConfigNames are the serow-owned entries of the old zeta config
// directory; other zeta tools' files are left alone.
var legacyConfigNames = []string{"serow.toml", "crane.toml", "program-resume.json", "program-resume-jobs"}

// migrateLegacyConfigFiles moves serow's old config entries into the
// new directory and drops the stale copies; the old directory goes when
// nothing else remains.
func migrateLegacyConfigFiles(oldDir, newDir string) {
	for _, name := range legacyConfigNames {
		src := filepath.Join(oldDir, name)
		if _, err := os.Stat(src); err != nil {
			continue
		}
		dst := filepath.Join(newDir, name)
		if _, err := os.Stat(dst); err == nil {
			_ = os.RemoveAll(src) // the new copy wins
			continue
		}
		if err := mkdirAndMove(src, dst); err != nil {
			continue
		}
	}
	_ = os.Remove(oldDir) // only succeeds when empty
}

// migrateUserData moves the old app state files into the new directory;
// conflicting files keep the new copy and leave the old one in place.
func migrateUserData(oldDir, newDir string) {
	entries, err := os.ReadDir(oldDir)
	if err != nil {
		return
	}
	if err := os.MkdirAll(newDir, 0o755); err != nil {
		return
	}
	for _, e := range entries {
		src := filepath.Join(oldDir, e.Name())
		dst := filepath.Join(newDir, e.Name())
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		_ = mkdirAndMove(src, dst)
	}
	_ = os.Remove(oldDir) // only succeeds when empty
}

// samePath reports whether two cleaned absolute paths name one place.
func samePath(a, b string) bool {
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	return errA == nil && errB == nil && aa == bb
}

// mkdirAndMove renames src to dst, falling back to copy-and-remove for
// cross-device moves.
func mkdirAndMove(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if info.IsDir() {
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := mkdirAndMove(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
				return err
			}
		}
		return os.Remove(src)
	}
	body, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.WriteFile(dst, body, info.Mode().Perm()); err != nil {
		return err
	}
	return os.Remove(src)
}
