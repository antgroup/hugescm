package serow

// config_test.go pins config load, normalization, write-back and migration.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

// withConfigFile points configFilePath at dir and keeps the host's
// legacy files and shell discovery out of the test.
func withConfigFile(t *testing.T, dir string) {
	t.Helper()
	oldPath := configFilePath
	configFilePath = func() (string, error) { return filepath.Join(dir, "serow.toml"), nil }
	t.Setenv("XDG_CONFIG_HOME", dir)
	oldSeed := seedProfiles
	seedProfiles = func(*Config) {}
	t.Cleanup(func() {
		configFilePath = oldPath
		seedProfiles = oldSeed
	})
}

func TestConfigDefaultsWritten(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	c, err := loadConfig()
	if err != nil {
		t.Fatalf("first-run load: %v", err)
	}
	if c.Terminal.Cursor != "beam" || c.Terminal.Blink {
		t.Fatalf("defaults = %q/%v", c.Terminal.Cursor, c.Terminal.Blink)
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

func TestConfigLoadNormalizes(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	body := `[appearance]
language = "zh"
ui_size = 14
code_size = 99
zoom = 125

[terminal]
cursor = "hollow"
theme = "wobbly"
font_size = 99
line_height = 9
scrollback = -1
clipboard_osc52 = "nope"

[window]
cols = 2
rows = 9999
`
	if err := os.WriteFile(filepath.Join(dir, "serow.toml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := loadConfig()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if c.Terminal.Cursor != "beam" || c.Terminal.Theme != "default" {
		t.Errorf("terminal words = %q/%q", c.Terminal.Cursor, c.Terminal.Theme)
	}
	if c.Terminal.FontSize != 11 || c.Terminal.LineHeight != 1.0 || c.Terminal.Scrollback != 10000 {
		t.Errorf("terminal numbers = %v/%v/%v", c.Terminal.FontSize, c.Terminal.LineHeight, c.Terminal.Scrollback)
	}
	if c.Terminal.ClipboardOSC52 != "off" {
		t.Errorf("unknown clipboard policy = %q, want the closed default off", c.Terminal.ClipboardOSC52)
	}
	if c.Appearance.Language != "zh-CN" || c.Appearance.UISize != 15 || c.Appearance.CodeSize != 32 || c.Appearance.Zoom != 125 {
		t.Errorf("appearance = %q/%v/%v/zoom=%d", c.Appearance.Language, c.Appearance.UISize, c.Appearance.CodeSize, c.Appearance.Zoom)
	}
	if c.Window.Cols == 2 || c.Window.Rows == 9999 {
		t.Errorf("window clamps did not apply: %+v", c.Window)
	}
}

func TestConfigBrokenFileKeepsDefaults(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "serow.toml"), []byte("[terminal\ncursor = = = \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := loadConfig()
	if err == nil {
		t.Fatal("broken TOML parsed without an error")
	}
	if c.Terminal.Cursor != "beam" || c.Terminal.Blink {
		t.Fatalf("broken file moved the defaults: %q/%v", c.Terminal.Cursor, c.Terminal.Blink)
	}
}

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

func TestConfigSaveAddsMissingKeyAndSplicesProfiles(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	path := filepath.Join(dir, "serow.toml")
	body := "[terminal]\n# keep me\ncursor = \"beam\"\nstale = 1\n\n[keymap]\ncommand_center = 'Ctrl+Alt+K'\nclose_tab = ''\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := loadConfig()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	c.Appearance.Zoom = 150
	c.Terminal.Profiles = []ProfileConfig{{Name: "new", Args: []string{"-l"}}}
	c.Keymap["command_center"] = "Ctrl+Alt+J"
	c.Keymap["close_tab"] = ""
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
		`command_center = 'Ctrl+Alt+J'`, "close_tab = ''",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("write-back missing %q:\n%s", want, got)
		}
	}
	back, err := loadConfig()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if back.Appearance.Zoom != 150 || len(back.Terminal.Profiles) != 1 || back.Terminal.Profiles[0].Name != "new" {
		t.Errorf("reloaded = zoom %d, profiles %+v", back.Appearance.Zoom, back.Terminal.Profiles)
	}
	if back.Keymap["command_center"] != "Ctrl+Alt+J" || back.Keymap["close_tab"] != "" {
		t.Errorf("reloaded keymap = %v", back.Keymap)
	}
}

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
}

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
	body, err := os.ReadFile(filepath.Join(dir, "serow.toml"))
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

func TestEncodeConfigValue(t *testing.T) {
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
