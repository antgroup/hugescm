package serow

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/antgroup/hugescm/internal/config"
	toml "github.com/pelletier/go-toml/v2"
)

func TestConfigDefaultsWritten(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()

	if err := app.loadConfig(); err != nil {
		t.Fatalf("first-run load: %v", err)
	}
	// The defaults are beam/steady — the same values the sample
	// declares, which the file write itself asserts.
	if app.termCursor != "beam" || app.termCursorBlink {
		t.Fatalf("defaults = %q/%v", app.termCursor, app.termCursorBlink)
	}
	body, err := os.ReadFile(filepath.Join(dir, "serow.toml"))
	if err != nil {
		t.Fatalf("sample not written: %v", err)
	}
	for _, want := range []string{"[terminal]", `cursor = "beam"`, "blink = false", "# beam | block | underline"} {
		if !strings.Contains(string(body), want) {
			t.Errorf("sample missing %q:\n%s", want, body)
		}
	}
}

// TestConfigSavePreservesComments pins the in-place writer: a settings
// change updates its values without dropping hand-written comments,
// inline comments, blank lines or the untouched profile region.
func TestConfigSavePreservesComments(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	path := filepath.Join(dir, "serow.toml")
	body := `# banner
[appearance]
# ui voice
ui_font = "" # inline note
zoom = 100

# terminal voice
[terminal]
cursor = "beam"
shell = ""

# profiles voice
[[terminal.profiles]]
name = "work"
# profile shell note
shell = "/bin/zsh"
`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := loadConfig()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	c.Appearance.Zoom = 125
	c.Terminal.Cursor = "block"
	if err := saveConfig(c); err != nil {
		t.Fatalf("save: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(raw)
	for _, want := range []string{
		"# banner", "# ui voice", "# inline note", "# terminal voice",
		"# profiles voice", "# profile shell note",
		"zoom = 125", `cursor = 'block'`, `ui_font = "" # inline note`,
		`shell = "/bin/zsh"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("write-back lost %q:\n%s", want, got)
		}
	}
	back, err := loadConfig()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if back.Appearance.Zoom != 125 || back.Terminal.Cursor != "block" {
		t.Errorf("reloaded zoom/cursor = %d/%q", back.Appearance.Zoom, back.Terminal.Cursor)
	}
}

// TestConfigSaveAddsChangedKeyAndSplicesProfiles covers the two write
// shapes beyond value patching: a changed key the file never spelled is
// added (under a section header if needed), and a changed profile set
// re-renders just the profile region.
func TestConfigSaveAddsChangedKeyAndSplicesProfiles(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	path := filepath.Join(dir, "serow.toml")
	body := "[terminal]\n# keep me\ncursor = \"beam\"\nstale = 1\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := loadConfig()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	c.Appearance.Zoom = 150
	c.Terminal.Profiles = []ProfileConfig{{Name: "new", Args: []string{"-l"}}}
	if err := saveConfig(c); err != nil {
		t.Fatalf("save: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(raw)
	for _, want := range []string{
		"# keep me", "stale = 1", "zoom = 150", "[appearance]",
		"[[terminal.profiles]]", `name = 'new'`, `args = ['-l']`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("write-back missing %q:\n%s", want, got)
		}
	}
	back, err := loadConfig()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if back.Appearance.Zoom != 150 || len(back.Terminal.Profiles) != 1 ||
		back.Terminal.Profiles[0].Name != "new" {
		t.Errorf("reloaded = zoom %d, profiles %+v", back.Appearance.Zoom, back.Terminal.Profiles)
	}
}

// TestConfigValuesAreTOMLEncoded pins the writer to the TOML encoder:
// values with quotes, backslashes and tabs must stay valid TOML instead
// of relying on a hand-written quoting rule.
func TestConfigValuesAreTOMLEncoded(t *testing.T) {
	for _, want := range []any{
		`Bob's "Mono"`,
		`C:\Program Files\Font`,
		"two\twords",
		[]string{"-l", `--rcfile=/tmp/a b`, `it's`},
	} {
		enc, err := encodeConfigValue(want)
		if err != nil {
			t.Fatalf("encode %v: %v", want, err)
		}
		var back struct {
			V any `toml:"v"`
		}
		if err := toml.Unmarshal([]byte("v = "+enc), &back); err != nil {
			t.Fatalf("encode %v produced invalid TOML %q: %v", want, enc, err)
		}
		again, err := encodeConfigValue(back.V)
		if err != nil {
			t.Fatalf("re-encode %v: %v", want, err)
		}
		if again != enc {
			t.Errorf("encode %v = %q, round trip = %q", want, enc, again)
		}
	}
}

// TestConfigSaveKeepsMode pins the atomic replace: an existing file keeps
// its permission bits, and the write lands through a temp file + rename.
func TestConfigSaveKeepsMode(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	path := filepath.Join(dir, "serow.toml")
	if err := os.WriteFile(path, []byte("[appearance]\nzoom = 100\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := loadConfig()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	c.Appearance.Zoom = 125
	if err := saveConfig(c); err != nil {
		t.Fatalf("save: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("mode = %o, want 600", got)
	}
	back, err := loadConfig()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if back.Appearance.Zoom != 125 {
		t.Errorf("zoom = %d, want 125", back.Appearance.Zoom)
	}
}

// TestConfigConcurrentSaves drives the read-patch-write cycle from several
// goroutines; the write lock must keep every landing file complete TOML.
func TestConfigConcurrentSaves(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	path := filepath.Join(dir, "serow.toml")
	if err := os.WriteFile(path, []byte("[appearance]\nzoom = 100\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			c, err := loadConfig()
			if err != nil {
				t.Errorf("load: %v", err)
				return
			}
			c.Appearance.Zoom = 100 + i
			if err := saveConfig(c); err != nil {
				t.Errorf("save: %v", err)
			}
		})
	}
	wg.Wait()
	if _, err := loadConfig(); err != nil {
		t.Fatalf("a concurrent save left invalid TOML: %v", err)
	}
}

func TestConfigLoads(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	if err := os.WriteFile(filepath.Join(dir, "serow.toml"), []byte(
		"[terminal]\ncursor = \"underline\"\nblink = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.loadConfig(); err != nil {
		t.Fatalf("load: %v", err)
	}
	if app.termCursor != "underline" || !app.termCursorBlink {
		t.Fatalf("underline/blink did not load: %q/%v", app.termCursor, app.termCursorBlink)
	}
}

// TestConfigThemeClampsCatalog rides the embedded catalog: a ported
// theme name loads as-is, anything outside the themes/*.toml stems
// falls to default.
func TestConfigThemeClampsCatalog(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	for _, word := range []string{"dracula", "nord", "gruvbox-dark"} {
		resetAppState()
		if err := os.WriteFile(filepath.Join(dir, "serow.toml"), []byte(
			"[terminal]\ntheme = \""+word+"\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := app.loadConfig(); err != nil {
			t.Fatalf("load %q: %v", word, err)
		}
		if app.termTheme != word {
			t.Fatalf("theme %q did not load: %q", word, app.termTheme)
		}
	}
	resetAppState()
	if err := os.WriteFile(filepath.Join(dir, "serow.toml"), []byte(
		"[terminal]\ntheme = \"wobbly\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.loadConfig(); err != nil {
		t.Fatalf("load wobbly: %v", err)
	}
	if app.termTheme != "default" {
		t.Fatalf("unknown theme word kept: %q", app.termTheme)
	}
}

func TestConfigClamps(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	for _, word := range []string{"hollow", "", "Beam"} {
		resetAppState()
		if err := os.WriteFile(filepath.Join(dir, "serow.toml"), []byte(
			"[terminal]\ncursor = \""+word+"\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := app.loadConfig(); err != nil {
			t.Fatalf("load %q: %v", word, err)
		}
		if app.termCursor != "beam" {
			t.Errorf("cursor %q clamped to %q, want beam", word, app.termCursor)
		}
	}
}

func TestConfigBrokenFileKeepsDefaults(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	if err := os.WriteFile(filepath.Join(dir, "serow.toml"), []byte(
		"[terminal\ncursor = = = \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.loadConfig(); err == nil {
		t.Fatal("broken TOML should surface its error")
	}
	if app.termCursor != "beam" || app.termCursorBlink {
		t.Fatalf("broken file must not move the defaults: %q/%v", app.termCursor, app.termCursorBlink)
	}
}

// TestConfigTerminalWorld loads every terminal knob.
func TestConfigTerminalWorld(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	body := `[terminal]
font_size = 14
font_family = "JetBrains Mono"
line_height = 1.25
ligatures = true
bold_color = "#FC0"
scrollback = 5000
shell = "/bin/zsh"
cwd = "home"
default_profile = "Work"

[[terminal.profiles]]
name = "Work"
shell = "/bin/bash"
args = ["-l", "-i"]
cwd = "inherit"
env = ["EDITOR=vim"]

[[terminal.profiles]]
name = "Home"
cwd = "~/src"
`
	if err := os.WriteFile(filepath.Join(dir, "serow.toml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	if app.termFontPt != 14 || app.termFontFamily != "JetBrains Mono" ||
		app.termLineHeight != 1.25 || !app.termLigatures || app.termBoldColor.Peek() != "#fc0" {
		t.Errorf("font world = pt %d family %q lh %v lig %v", app.termFontPt, app.termFontFamily, app.termLineHeight, app.termLigatures)
	}
	if app.termScrollback != 5000 || app.termShell != "/bin/zsh" || app.termCWD != "home" {
		t.Errorf("spawn base = sb %d shell %q cwd %q", app.termScrollback, app.termShell, app.termCWD)
	}
	if app.termDefaultProfile != "Work" || len(app.cfg.Terminal.Profiles) != 2 {
		t.Fatalf("profiles = %q / %d", app.termDefaultProfile, len(app.cfg.Terminal.Profiles))
	}
	p := app.cfg.Terminal.Profiles[0]
	if p.Name != "Work" || p.Shell != "/bin/bash" || len(p.Args) != 2 || p.CWD != "inherit" || p.Env[0] != "EDITOR=vim" {
		t.Errorf("profile 0 = %+v", p)
	}
	// The default profile speaks: its shell/args/env win, its cwd rides
	// the policy against the repo root.
	sp := app.termSpawnSpec()
	if sp.Shell != "/bin/bash" || len(sp.Args) != 2 || sp.Env[0] != "EDITOR=vim" {
		t.Errorf("spawn spec = %+v, want the Work profile", sp)
	}
	if sp.Dir == "" || sp.Dir == "inherit" {
		t.Errorf("spawn dir = %q, want the launch dir resolved", sp.Dir)
	}
}

// TestConfigWorldClamps pins the numeric bounds and enum fallbacks.
func TestConfigWorldClamps(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	body := `[terminal]
font_size = 99
line_height = 9
scrollback = -4
cwd = "REPO"
`
	if err := os.WriteFile(filepath.Join(dir, "serow.toml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	if app.termFontPt != int(config.DefaultFontPt) || app.termLineHeight != 1 || app.termScrollback != config.DefaultScrollback || app.termCWD != "" {
		t.Errorf("clamps = pt %d lh %v sb %d cwd %q", app.termFontPt, app.termLineHeight, app.termScrollback, app.termCWD)
	}
}

// TestBuildInfoReleaseStamps pins the linker stamps `make serow-package`
// writes: they win over the toolchain's VCS info, and an unstamped build
// still answers something.
func TestBuildInfoReleaseStamps(t *testing.T) {
	oldV, oldC, oldT := buildVersion, buildCommitStamp, buildTimeStamp
	defer func() { buildVersion, buildCommitStamp, buildTimeStamp = oldV, oldC, oldT }()
	buildVersion, buildCommitStamp, buildTimeStamp = "9.9.9", "deadbeef", "2026-12-04T00:00:00Z"
	v, c, b := buildInfo()
	if v != "9.9.9" || c != "deadbeef" || b != "2026-12-04T00:00:00Z" {
		t.Fatalf("stamped build info = %q/%q/%q", v, c, b)
	}
	buildVersion, buildCommitStamp, buildTimeStamp = "", "", ""
	if v, _, _ := buildInfo(); v == "" {
		t.Fatal("an unstamped build lost its version")
	}
}

// TestConfigPathsUseXDG pins the single ~/.config/zeta namespace on every
// platform: config at <XDG_CONFIG_HOME>/zeta/serow.toml, runtime state
// beside it under zeta/serow, and a relative XDG_CONFIG_HOME ignored.
func TestConfigPathsUseXDG(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	got, err := configFilePath()
	if err != nil {
		t.Fatalf("configFilePath: %v", err)
	}
	if want := filepath.Join(xdg, "zeta", "serow.toml"); got != want {
		t.Errorf("configFilePath = %q, want %q", got, want)
	}
	ud, err := userDataDir()
	if err != nil {
		t.Fatalf("userDataDir: %v", err)
	}
	if want := filepath.Join(xdg, "zeta", "serow"); ud != want {
		t.Errorf("userDataDir = %q, want %q", ud, want)
	}
	// A relative XDG_CONFIG_HOME is invalid per the XDG spec; fall back
	// to ~/.config.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "relative/place")
	if got, err := configFilePath(); err != nil || got != filepath.Join(home, ".config", "zeta", "serow.toml") {
		t.Errorf("relative XDG fallback = %q (%v)", got, err)
	}
}

// TestConfigMigratesLegacyCrane pins the upgrade path: a missing
// serow.toml adopts the older crane.toml beside it and writes the new
// file without deleting the old one.
func TestConfigMigratesLegacyCrane(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	dir := filepath.Join(xdg, "zeta")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(dir, "crane.toml")
	if err := os.WriteFile(legacy, []byte("[terminal]\ncursor = \"block\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldSeed := seedProfiles
	seedProfiles = func(*Config) {}
	t.Cleanup(func() { seedProfiles = oldSeed })
	c, err := loadConfig()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if c.Terminal.Cursor != "block" {
		t.Errorf("legacy cursor = %q, want block", c.Terminal.Cursor)
	}
	path := filepath.Join(dir, "serow.toml")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("migrated file missing: %v", err)
	}
	if !strings.Contains(string(body), `cursor = "block"`) {
		t.Errorf("migrated file lost the legacy value:\n%s", body)
	}
	if _, err := os.Stat(legacy); err != nil {
		t.Errorf("legacy file was removed: %v", err)
	}
}

// TestMigrateLegacyPaths moves the pre-XDG macOS config and the old
// UserConfigDir/serow state into the new namespace, cleans the stale
// copies, and leaves other zeta tools' files alone.
func TestMigrateLegacyPaths(t *testing.T) {
	oldBase, newBase := t.TempDir(), t.TempDir()
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	oldZeta := filepath.Join(oldBase, "zeta")
	write(filepath.Join(oldZeta, "serow.toml"), "cursor = 'block'\n")
	write(filepath.Join(oldZeta, "crane.toml"), "cursor = 'beam'\n")
	write(filepath.Join(oldZeta, "program-resume.json"), "{}")
	write(filepath.Join(oldZeta, "program-resume-jobs", "job.cmd"), "vim\n")
	write(filepath.Join(oldZeta, "burnish.toml"), "keep me\n")
	oldData := filepath.Join(oldBase, "serow")
	write(filepath.Join(oldData, "session.json"), `{"version":4}`)
	write(filepath.Join(oldData, "terminal-history.json"), "{}")
	write(filepath.Join(oldData, "logs", "crash.log"), "boom\n")

	migrateLegacyPathsFrom(oldBase, newBase)

	newZeta := filepath.Join(newBase, "zeta")
	for path, want := range map[string]string{
		filepath.Join(newZeta, "serow.toml"):                     "cursor = 'block'",
		filepath.Join(newZeta, "crane.toml"):                     "cursor = 'beam'",
		filepath.Join(newZeta, "program-resume.json"):            "{}",
		filepath.Join(newZeta, "program-resume-jobs", "job.cmd"): "vim",
		filepath.Join(newZeta, "serow", "session.json"):          `{"version":4}`,
		filepath.Join(newZeta, "serow", "terminal-history.json"): "{}",
		filepath.Join(newZeta, "serow", "logs", "crash.log"):     "boom",
	} {
		body, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(body), want) {
			t.Errorf("%s = %q (%v), want %q", path, body, err, want)
		}
	}
	if _, err := os.Stat(oldData); !os.IsNotExist(err) {
		t.Errorf("old user data dir survived: %v", err)
	}
	if _, err := os.Stat(filepath.Join(oldZeta, "serow.toml")); !os.IsNotExist(err) {
		t.Errorf("old serow.toml survived: %v", err)
	}
	if body, err := os.ReadFile(filepath.Join(oldZeta, "burnish.toml")); err != nil || string(body) != "keep me\n" {
		t.Errorf("another zeta tool's file moved: %q (%v)", body, err)
	}
	// The new copy wins a conflict and the stale old config is dropped;
	// a conflicting old user-data file stays put for safety.
	oldBase2, newBase2 := t.TempDir(), t.TempDir()
	write(filepath.Join(oldBase2, "zeta", "serow.toml"), "old\n")
	write(filepath.Join(newBase2, "zeta", "serow.toml"), "new\n")
	write(filepath.Join(oldBase2, "serow", "session.json"), "old-session\n")
	write(filepath.Join(newBase2, "zeta", "serow", "session.json"), "new-session\n")
	migrateLegacyPathsFrom(oldBase2, newBase2)
	if body, _ := os.ReadFile(filepath.Join(newBase2, "zeta", "serow.toml")); string(body) != "new\n" {
		t.Errorf("conflict replaced the new config: %q", body)
	}
	if _, err := os.Stat(filepath.Join(oldBase2, "zeta", "serow.toml")); !os.IsNotExist(err) {
		t.Errorf("conflicting old config was not cleaned: %v", err)
	}
	if body, _ := os.ReadFile(filepath.Join(newBase2, "zeta", "serow", "session.json")); string(body) != "new-session\n" {
		t.Errorf("conflict replaced the new session: %q", body)
	}
	if _, err := os.Stat(filepath.Join(oldBase2, "serow", "session.json")); err != nil {
		t.Errorf("conflicting old session was removed: %v", err)
	}
}
