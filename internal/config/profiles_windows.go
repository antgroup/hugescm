//go:build windows

package config

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"

	"golang.org/x/sys/windows/registry"
)

// SearchProfiles returns the built-in profile set a fresh config is
// seeded with on Windows: PATH-resolved fixed shells (both PowerShells
// with -NoLogo, bare cmd), one profile per installed WSL distribution,
// and Git Bash when its installer registered an install path. Only shells
// that resolve make it in, so an absent pwsh never appears.
func SearchProfiles() []ProfileConfig {
	fixed := []struct {
		name string
		cmd  string
		args []string
	}{
		{"PowerShell", "pwsh", []string{"-NoLogo"}},
		{"Windows PowerShell", "powershell", []string{"-NoLogo"}},
		{"Command Prompt", "cmd", nil},
	}
	out := make([]ProfileConfig, 0, len(fixed)+4)
	for _, c := range fixed {
		path, err := exec.LookPath(c.cmd)
		if err != nil {
			continue
		}
		out = append(out, ProfileConfig{Name: c.name, Shell: path, Args: c.args})
	}
	out = append(out, wslProfiles()...)
	if p, ok := gitBashProfile(); ok {
		out = append(out, p)
	}
	return out
}

// gitForWindowsInstallPath locates Git for Windows through the
// InstallPath registry value, trying HKLM/HKCU in both registry views so
// per-user and 32-bit installs are found too. Empty means no install.
func gitForWindowsInstallPath() string {
	keys := []struct {
		root   registry.Key
		access uint32
	}{
		{registry.LOCAL_MACHINE, registry.QUERY_VALUE},
		{registry.LOCAL_MACHINE, registry.QUERY_VALUE | registry.WOW64_32KEY},
		{registry.CURRENT_USER, registry.QUERY_VALUE},
		{registry.CURRENT_USER, registry.QUERY_VALUE | registry.WOW64_32KEY},
	}
	for _, k := range keys {
		hk, err := registry.OpenKey(k.root, `SOFTWARE\GitForWindows`, k.access)
		if err != nil {
			continue
		}
		path, _, err := hk.GetStringValue("InstallPath")
		_ = hk.Close()
		if err == nil && path != "" {
			return path
		}
	}
	return ""
}

// gitBashProfile seeds Git Bash from a registered install. bash.exe is
// launched as a login interactive shell (mintty/git-bash's own mode), and
// its existence is stat-checked so a stale InstallPath seeds nothing.
func gitBashProfile() (ProfileConfig, bool) {
	installPath := gitForWindowsInstallPath()
	if installPath == "" {
		return ProfileConfig{}, false
	}
	bashExe := filepath.Join(installPath, "bin", "bash.exe")
	if info, err := os.Stat(bashExe); err != nil || info.IsDir() {
		return ProfileConfig{}, false
	}
	return ProfileConfig{Name: "Git Bash", Shell: bashExe, Args: []string{"--login", "-i"}}, true
}

// wslProfiles enumerates installed WSL distributions from the Lxss
// registry, one "WSL: <distro>" profile each running `wsl.exe -d <distro>`.
// The registry is read instead of `wsl --list` (UTF-16 output), and distros
// are sorted for a stable dropdown order. Nil when WSL or wsl.exe is absent.
func wslProfiles() []ProfileConfig {
	wslExe, err := exec.LookPath("wsl.exe")
	if err != nil {
		return nil
	}
	lxss, err := registry.OpenKey(registry.CURRENT_USER,
		`SOFTWARE\Microsoft\Windows\CurrentVersion\Lxss`,
		registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer lxss.Close()

	subs, err := lxss.ReadSubKeyNames(-1)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(subs))
	for _, sub := range subs {
		if name, ok := readLxssDistroName(lxss, sub); ok {
			names = append(names, name)
		}
	}
	sort.Strings(names)

	out := make([]ProfileConfig, 0, len(names))
	for _, name := range names {
		out = append(out, ProfileConfig{
			Name:  "WSL: " + name,
			Shell: wslExe,
			Args:  []string{"-d", name},
		})
	}
	return out
}

// readLxssDistroName reads one Lxss subkey's DistributionName value.
func readLxssDistroName(parent registry.Key, sub string) (string, bool) {
	k, err := registry.OpenKey(parent, sub, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	defer k.Close()
	name, _, err := k.GetStringValue("DistributionName")
	if err != nil || name == "" {
		return "", false
	}
	return name, true
}
