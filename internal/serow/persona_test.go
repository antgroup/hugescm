package serow

// persona_test.go pins the foreground-persona mapping and the beat's
// main-thread write-back.

import (
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/term"
	"github.com/antgroup/hugescm/modules/vt"
	"github.com/egoist/mygo/ui"
)

// TestTermTabLabelPrecedence: OSC title, then the running persona, then the
// seat's default name.
func TestTermTabLabelPrecedence(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	tv := &term.View{}
	app.surface = surfaceTerminal
	app.invalidate()
	app.termTabSet = []*termTabState{{label: "Terminal 1", view: tv}}
	app.invalidate()
	app.termTabActive, app.termView = 0, tv

	if got := app.termTabLabel(0); got != "Terminal 1" {
		t.Errorf("resting label = %q, want the seat name", got)
	}
	tv.ApplyTitle(vt.SetTitleAction{Title: "vim main.go"})
	if got := app.termTabLabel(0); got != "vim main.go" {
		t.Errorf("OSC title label = %q", got)
	}
	tv.ApplyTitle(vt.SetTitleAction{})
	app.personas = map[*term.View]personaSnapshot{tv: {Available: true, Program: "vim"}}
	if got := app.termTabLabel(0); got != "Vim" {
		t.Errorf("persona label = %q, want Vim", got)
	}
}

// TestPersonaTargetsAllTermTabs: every session's panes are probed, and a
// window hidden from sight stops the beat.
func TestPersonaTargetsAllTermTabs(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	a1, a2 := &term.View{}, &term.View{}
	p1, p2 := &termPane{tv: a1}, &termPane{tv: a2}
	app.surface = surfaceTerminal
	app.invalidate()
	app.termTabSet = []*termTabState{
		{label: "one", view: a1, root: p1, focus: p1},
		{label: "two", view: a2, root: p2, focus: p2},
	}
	app.termTabActive = 0
	app.invalidate()
	app.termRoot, app.termFocus, app.termView = p1, p1, a1

	got := app.personaTargets()
	if len(got) != 2 || got[0] != a1 || got[1] != a2 {
		t.Fatalf("targets = %v, want both sessions in tree order", got)
	}
	app.winHidden = true
	if got := app.personaTargets(); len(got) != 0 {
		t.Fatalf("a hidden window kept probing: %v", got)
	}
}

// TestViewRecordsWindowHidden pins the beat's occlusion signal: the frame
// stores Context.WindowHidden, and a hidden window yields no targets.
func TestViewRecordsWindowHidden(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	tr := ui.NewTester(app.view, float32(400), float32(300))
	tr.SetWindowHidden(true)
	pump(tr, 2)
	if !app.winHidden {
		t.Fatal("a hidden window did not reach the persona gate")
	}
	if got := app.personaTargets(); len(got) != 0 {
		t.Fatalf("a hidden window still probes: %v", got)
	}
	tr.SetWindowHidden(false)
	pump(tr, 2)
	if app.winHidden {
		t.Fatal("a shown window stayed marked hidden")
	}
}

// TestPersonaFor pins the foreground-persona mapping.
func TestPersonaFor(t *testing.T) {
	cases := []struct {
		name string
		snap personaSnapshot
		icon string
		text string
	}{
		{"agent", personaSnapshot{Available: true, Agent: "claude", Program: "node"}, "claude", "Claude Code"},
		{"unknown agent", personaSnapshot{Available: true, Agent: "mystery"}, "bot", "mystery"},
		{"program", personaSnapshot{Available: true, Program: "vim"}, "vim", "Vim"},
		{"alias", personaSnapshot{Available: true, Program: "vi"}, "vim", "Vim"},
		{"interpreter runtime", personaSnapshot{Available: true, Program: "run.sh", Runtime: "python"}, "python", "Python"},
		{"shell", personaSnapshot{Available: true, Program: "fish"}, "fishshell", "fish"},
		{"shell idle", personaSnapshot{Available: true, Idle: true, Program: "zsh"}, "terminal", "zsh"},
		{"unavailable", personaSnapshot{Available: false, Program: "bash"}, "terminal", "bash"},
		{"unknown program", personaSnapshot{Available: true, Program: "my-tool"}, "terminal", "my-tool"},
		{"empty", personaSnapshot{}, "terminal", ""},
	}
	for _, c := range cases {
		got := personaFor(c.snap)
		if got.icon != c.icon || got.label != c.text {
			t.Errorf("%s: personaFor = {%q %q}, want {%q %q}", c.name, got.icon, got.label, c.icon, c.text)
		}
		if chrome.PersonaIcon(got.icon) == nil {
			t.Errorf("%s: persona icon %q is not in the persona vault", c.name, got.icon)
		}
	}
}

func TestPersonaTablesHaveArt(t *testing.T) {
	for name, per := range agentPersonas {
		if chrome.PersonaIcon(per.icon) == nil {
			t.Errorf("agent %q names missing persona art %q", name, per.icon)
		}
	}
	for name, per := range programPersonas {
		if chrome.PersonaIcon(per.icon) == nil {
			t.Errorf("program %q names missing persona art %q", name, per.icon)
		}
	}
}

// TestProcessEventCoalescing: a burst of job events becomes one wake.
func TestProcessEventCoalescing(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	app.personaWake = make(chan struct{}, 1)
	events := make(chan struct{}, 4)
	tv := &term.View{}
	go app.processEventLoop(tv, events)
	for range 3 {
		events <- struct{}{}
	}
	select {
	case <-app.personaWake:
	case <-time.After(time.Second):
		t.Fatal("the coalesced burst never woke the beat")
	}
	select {
	case <-app.personaWake:
		t.Fatal("one burst woke the beat twice")
	case <-time.After(120 * time.Millisecond):
	}
	close(events)
}

// TestSamePersonaRender: vi/vim share one painted identity, while a real
// persona or directory move repaints.
func TestSamePersonaRender(t *testing.T) {
	vi := personaSnapshot{Available: true, Program: "vi"}
	vim := personaSnapshot{Available: true, Program: "vim"}
	if !samePersonaRender(vi, vim) {
		t.Error("vi/vim aliases must not repaint")
	}
	if samePersonaRender(vi, personaSnapshot{Available: true, Program: "git"}) {
		t.Error("a program change must repaint")
	}
	if samePersonaRender(vi, personaSnapshot{Available: true, Program: "vi", ProcessDir: "/tmp/x"}) {
		t.Error("a process directory change must repaint")
	}
}

// TestPersonaBeatWritesSnapshot drives one beat against a fake probe: the
// pane's chrome now names the foreground persona and its directory.
func TestPersonaBeatWritesSnapshot(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	oldProbe, oldMain := termInspect, personaOnMain
	t.Cleanup(func() { termInspect, personaOnMain = oldProbe, oldMain })
	personaOnMain = func(fn func()) { fn() }

	tv := &term.View{}
	termInspect = func(*term.View) term.InspectInfo {
		return term.InspectInfo{
			Available: true, ProgramName: "claude", Agent: "claude",
			ProcessDir: "/tmp/work", ShellPID: 1,
		}
	}
	p := &termPane{tv: tv}
	app.surface = surfaceTerminal
	app.invalidate()
	app.termTabSet = []*termTabState{{label: "Terminal 1", root: p, focus: p, view: tv}}
	app.invalidate()
	app.termTabActive = 0
	app.invalidate()
	app.termRoot, app.termFocus, app.termView = p, p, tv

	app.personaBeat()

	per := app.panePersona(tv)
	if per.icon != "claude" || per.label != "Claude Code" {
		t.Fatalf("persona = {%q %q}, want the Claude brand", per.icon, per.label)
	}
	if per.bg.A == 0 || per.fg.A == 0 {
		t.Fatalf("agent persona lost its tile colors: %+v", per)
	}
	if got := app.paneName(tv); got != "Claude Code" {
		t.Errorf("paneName = %q, want Claude Code", got)
	}
	if got := app.paneDir(tv); got != "/tmp/work" {
		t.Errorf("paneDir = %q, want /tmp/work", got)
	}

	// The shell seat is gone once the tab is dropped.
	app.forgetTermTab(tv)
	if got := app.panePersona(tv); got.icon == "claude" {
		t.Errorf("a forgotten shell kept its persona: %+v", got)
	}
}
