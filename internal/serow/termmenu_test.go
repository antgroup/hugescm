package serow

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/config"
)

// openTermMenuPanel opens the workbench with the terminal panel up and
// the configured profiles installed. The caller owns resetAppState.
func openTermMenuPanel(t *testing.T, profiles []ProfileConfig, def string) (*ui.Tester, string) {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	dir := newTestRepo(t)
	app.cfg.Terminal.Profiles = profiles
	app.termDefaultProfile = def
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	app.termOpen = true
	app.invalidate()
	pump(tr, 10)
	return tr, dir
}

// TestTerminalMenuPanelHead drives the workbench panel's dropdown:
// the shared actions, the profile submenu and the default-profile pick.
func TestTerminalMenuPanelHead(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	withConfigFile(t, t.TempDir())
	profiles := []ProfileConfig{
		{Name: "Zsh", Shell: "/bin/sh", Icon: "terminal", Color: "#33aa55"},
		{Name: "Bash", Shell: "/bin/sh"},
	}
	tr, dir := openTermMenuPanel(t, profiles, "Bash")

	if err := tr.Click("Terminal menu"); err != nil {
		t.Fatalf("open terminal menu: %v", err)
	}
	pump(tr, 4)
	for _, label := range []string{
		"New terminal window", "Split pane right", "Split pane down",
		"Split with profile", "Select default profile", "Configure terminal settings",
	} {
		if !tr.HasText(label) {
			t.Errorf("panel menu lost %q: %v", label, tr.Texts())
		}
	}
	if tr.HasText("New terminal tab") {
		t.Errorf("the workbench menu offered a terminal-form tab: %v", tr.Texts())
	}
	if os.MkdirAll("../../bin/serow", 0o755) == nil {
		writeShot(t, "../../bin/serow/terminal-menu-panel.png", tr)
	}

	// The profile submenu lists both profiles and marks the default.
	if err := tr.Hover("Split with profile"); err != nil {
		t.Fatalf("hover split with profile: %v", err)
	}
	pump(tr, 2)
	for _, label := range []string{"Zsh", "Bash (Default)"} {
		if !tr.HasText(label) {
			t.Errorf("split profile submenu lost %q: %v", label, tr.Texts())
		}
	}
	if os.MkdirAll("../../bin/serow", 0o755) == nil {
		writeShot(t, "../../bin/serow/terminal-menu-profiles.png", tr)
	}
	if err := tr.Click("Zsh"); err != nil {
		t.Fatalf("pick profile split: %v", err)
	}
	pump(tr, 8)
	leaves := termLeaves(app.termRoot)
	if len(leaves) != 2 {
		t.Fatalf("split with profile leaves = %d, want 2", len(leaves))
	}
	if leaves[1].profile != "Zsh" || leaves[1].tv == nil || leaves[1].tv.ProfileName() != "Zsh" {
		t.Errorf("split leaf profile = %q / view %q, want Zsh", leaves[1].profile, leaves[1].tv.ProfileName())
	}
	if leaves[1].tv.StartDir() != dir {
		t.Errorf("split start dir = %q, want the repo %q", leaves[1].tv.StartDir(), dir)
	}

	// Picking another default writes it to the config.
	if err := tr.Click("Terminal menu"); err != nil {
		t.Fatalf("reopen terminal menu: %v", err)
	}
	pump(tr, 4)
	if err := tr.Hover("Select default profile"); err != nil {
		t.Fatalf("hover select default profile: %v", err)
	}
	pump(tr, 2)
	if err := tr.Click("Zsh"); err != nil {
		t.Fatalf("pick default profile: %v", err)
	}
	pump(tr, 4)
	if app.termDefaultProfile != "Zsh" || app.cfg.Terminal.DefaultProfile != "Zsh" {
		t.Errorf("default profile = %q / %q, want Zsh", app.termDefaultProfile, app.cfg.Terminal.DefaultProfile)
	}
	path, _ := configFilePath()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if !strings.Contains(string(body), "default_profile = 'Zsh'") {
		t.Errorf("config never saved the default profile:\n%s", body)
	}
}

// TestTerminalMenuTabStrip drives the terminal form's session-strip
// menu: New terminal with profile creates a tab on that profile, and New
// terminal window launches the --terminal CLI with the current dir.
func TestTerminalMenuTabStrip(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	withConfigFile(t, t.TempDir())
	dir := t.TempDir()
	app.cfg.Terminal.Profiles = []ProfileConfig{
		{Name: "Zsh", Shell: "/bin/sh"},
		{Name: "Work", Shell: "/bin/sh"},
	}
	app.termDefaultProfile = "Zsh"
	if err := app.boot(bootPlan{form: surfaceTerminal, path: dir}); err != nil {
		t.Fatalf("boot: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1000), float32(700))
	pump(tr, 8)
	if tv := app.termView; tv == nil || tv.Exited.Load() {
		t.Skip("no shell on this machine")
	}
	clearTermTitles(t)
	pump(tr, 2)

	if err := tr.Click("Terminal menu"); err != nil {
		t.Fatalf("open tab-strip menu: %v", err)
	}
	pump(tr, 4)
	for _, label := range []string{"New terminal tab", "New terminal with profile", "New terminal window"} {
		if !tr.HasText(label) {
			t.Errorf("tab-strip menu lost %q: %v", label, tr.Texts())
		}
	}
	if os.MkdirAll("../../bin/serow", 0o755) == nil {
		writeShot(t, "../../bin/serow/terminal-menu-tabstrip.png", tr)
	}
	if err := tr.Hover("New terminal with profile"); err != nil {
		t.Fatalf("hover new with profile: %v", err)
	}
	pump(tr, 2)
	if err := tr.Click("Work"); err != nil {
		t.Fatalf("pick Work profile: %v", err)
	}
	pump(tr, 8)
	if len(app.termTabSet) != 2 {
		t.Fatalf("tabs = %d, want 2", len(app.termTabSet))
	}
	if app.termView == nil || app.termView.ProfileName() != "Work" {
		t.Fatalf("new tab profile = %q, want Work", app.termView.ProfileName())
	}
	if got := app.termView.StartDir(); got != dir {
		t.Errorf("new tab start dir = %q, want %q", got, dir)
	}

	// New terminal window passes the directory through the real CLI.
	var launched []*App
	oldPresenter := presentWindow
	presentWindow = func(w *App) { launched = append(launched, w) }
	t.Cleanup(func() { presentWindow = oldPresenter })
	if err := tr.Click("Terminal menu"); err != nil {
		t.Fatalf("reopen tab-strip menu: %v", err)
	}
	pump(tr, 4)
	if err := tr.Click("New terminal window"); err != nil {
		t.Fatalf("click new terminal window: %v", err)
	}
	pump(tr, 4)
	if len(launched) != 1 {
		t.Fatalf("launched %d terminal windows, want 1", len(launched))
	}
	w := launched[0]
	if w.surface != surfaceTerminal || w.surfaceDir != dir {
		t.Errorf("new terminal window = surface %v dir %q, want %q", w.surface, w.surfaceDir, dir)
	}
	if w.Host != app.Host {
		t.Error("new terminal window did not share the host")
	}
}

// TestSplitCWDPolicy pins the three split start policies against a shell
// whose start dir, live cwd and repository root all differ.
func TestSplitCWDPolicy(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	repo := newTestRepo(t)
	if err := app.openTab(repo); err != nil {
		t.Fatalf("open: %v", err)
	}
	start := t.TempDir()
	tv := app.newTermViewWithProfile(start, nil, nil, "")
	if tv == nil || tv.Exited.Load() {
		t.Skip("no shell on this machine")
	}
	tv.Surf.Inject([]byte("\x1b]7;file:///tmp\x07"))
	if got := tv.CWD(); got != "/tmp" {
		t.Fatalf("injected cwd = %q, want /tmp", got)
	}
	p := &termPane{tv: tv}
	for _, tc := range []struct {
		policy string
		want   string
	}{
		{"", "/tmp"},
		{"inherited", "/tmp"},
		{"initial", start},
		{"repo", repo},
	} {
		app.termSplitCWD = tc.policy
		if got := app.splitStartDir(p); got != tc.want {
			t.Errorf("splitStartDir(%q) = %q, want %q", tc.policy, got, tc.want)
		}
	}
}

// TestProfilePersona pins profile icon/color on a shell persona and its
// yield to a running foreground program.
func TestProfilePersona(t *testing.T) {
	prof := &ProfileConfig{Name: "Work", Icon: "git", Color: "#33aa55"}
	base := personaFor(personaSnapshot{Program: "zsh"})
	got := profilePersona(base, personaSnapshot{Program: "zsh", Idle: true, Available: true}, prof)
	if got.icon != "git" {
		t.Errorf("profile icon = %q, want git", got.icon)
	}
	c, err := s.ParseHex("#33aa55")
	if err != nil {
		t.Fatal(err)
	}
	if got.bg != c || got.ink != c {
		t.Errorf("profile color = %v / %v, want %v", got.bg, got.ink, c)
	}
	if got.fg.A == 0 {
		t.Error("profile tile lost its foreground contrast ink")
	}
	// A foreground editor keeps its own persona.
	vim := personaFor(personaSnapshot{Program: "vim", Idle: false, Available: true})
	if out := profilePersona(vim, personaSnapshot{Program: "vim", Idle: false, Available: true}, prof); out != vim {
		t.Errorf("foreground persona was overwritten: %+v, want %+v", out, vim)
	}
}

// TestProfileIconColorSettings drives the profile editor's new fields
// and the split-cwd setting write-back.
func TestProfileIconColorSettings(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	withConfigFile(t, t.TempDir())
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	app.openProfileEditor(-1)
	app.profileName.Set("Styled")
	app.profileShell.Set("/bin/sh")
	app.profileIcon.Set("terminal")
	app.profileColor.Set("#445566")
	app.saveProfileEditor()
	app.mu.Lock()
	got := append([]ProfileConfig(nil), app.cfg.Terminal.Profiles...)
	app.mu.Unlock()
	if len(got) != 1 || got[0].Icon != "terminal" || got[0].Color != "#445566" {
		t.Fatalf("profile = %+v, want terminal/#445566", got)
	}
	path, _ := configFilePath()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, want := range []string{"icon = 'terminal'", "color = '#445566'"} {
		if !strings.Contains(text, want) {
			t.Errorf("config lost %q:\n%s", want, text)
		}
	}

	app.setSettingSplitCWD("initial")
	if app.termSplitCWD != "initial" || app.cfg.Terminal.SplitCWD != "initial" {
		t.Errorf("split cwd = %q / %q, want initial", app.termSplitCWD, app.cfg.Terminal.SplitCWD)
	}
	body, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "split_cwd = 'initial'") {
		t.Errorf("config lost split_cwd:\n%s", body)
	}
	// Bad icon and color drafts are refused before touching the config.
	app.openProfileEditor(-1)
	app.profileName.Set("BadIcon")
	app.profileIcon.Set("no-such-icon")
	app.saveProfileEditor()
	if !app.profileEditOpen.Peek() || app.profileErr != "Unknown icon name." {
		t.Errorf("bad icon draft: open=%v err=%q", app.profileEditOpen.Peek(), app.profileErr)
	}
	app.mu.Lock()
	n := len(app.cfg.Terminal.Profiles)
	app.mu.Unlock()
	if n != 1 {
		t.Errorf("bad icon changed the profiles: %d", n)
	}
	app.profileEditOpen.Set(false)
}

// TestTerminalSessionKeepsProfile pins profile persistence across the
// session tree mapping and the terminal-form snapshot.
func TestTerminalSessionKeepsProfile(t *testing.T) {
	sp := termPaneToSession(&termPane{axis: termAxisLeaf, profile: "Work"})
	if sp == nil || sp.Profile != "Work" {
		t.Fatalf("session leaf profile = %+v, want Work", sp)
	}
	back := termPaneFromSession(sp)
	if back == nil || back.profile != "Work" {
		t.Fatalf("restored leaf profile = %+v, want Work", back)
	}
	// A split keeps each leaf's own profile.
	root := &termPane{
		axis: termAxisCols, ratio: uiSignal(50),
		first:  &termPane{axis: termAxisLeaf, profile: "Work"},
		second: &termPane{axis: termAxisLeaf, profile: "Zsh"},
	}
	tree := termPaneFromSession(termPaneToSession(root))
	if tree == nil || tree.first.profile != "Work" || tree.second.profile != "Zsh" {
		t.Errorf("split profiles = %+v", tree)
	}
}

func TestTerminalWindowArgsRoundTrip(t *testing.T) {
	args := []string{"--terminal", "--profile", "Work", "/tmp/repo"}
	cli, err := parseCLI(args)
	if err != nil {
		t.Fatalf("parseCLI(%v): %v", args, err)
	}
	if !cli.Terminal || cli.Path != "/tmp/repo" || cli.Profile != "Work" {
		t.Errorf("CLI = %+v from %v", cli, args)
	}
	cli, err = parseCLI([]string{"--terminal"})
	if err != nil || !cli.Terminal || cli.Path != "" || cli.Profile != "" {
		t.Errorf("bare terminal args = %+v err %v", cli, err)
	}
}

// uiSignal is the test's ratio signal helper.
func uiSignal(v float32) *ui.Signal[float32] { return ui.NewSignal(v) }

// TestProfileConfigNormalize pins split_cwd and profile identity clamps.
func TestProfileConfigNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "inherited": "", "CURRENT": "", "start": "initial",
		"INITIAL": "initial", "workspace": "repo", "workspaceRoot": "repo",
		"root": "repo", "nonsense": "",
	} {
		if got := config.NormalizeSplitCWD(in); got != want {
			t.Errorf("NormalizeSplitCWD(%q) = %q, want %q", in, got, want)
		}
	}
	c := config.Default()
	c.Terminal.SplitCWD = "initial"
	c.Terminal.Profiles = []ProfileConfig{{Name: " Work ", Icon: " terminal ", Color: " #ABCDEF "}}
	config.Normalize(&c)
	if c.Terminal.SplitCWD != "initial" {
		t.Errorf("split_cwd = %q", c.Terminal.SplitCWD)
	}
	p := c.Terminal.Profiles[0]
	if p.Name != "Work" || p.Icon != "terminal" || p.Color != "#abcdef" {
		t.Errorf("profile normalize = %+v", p)
	}
	p.Color = "red"
	c.Terminal.Profiles[0] = p
	config.Normalize(&c)
	if c.Terminal.Profiles[0].Color != "" {
		t.Errorf("bad profile color kept: %q", c.Terminal.Profiles[0].Color)
	}
}
