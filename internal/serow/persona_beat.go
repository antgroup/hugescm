package serow

// persona_beat.go owns the foreground persona beat: off-main 400ms probes
// of the visible terminal's panes, with only changed snapshots written back
// on the main thread. The chrome reads the snapshots; the beat never runs
// on the paint path.

import (
	"time"

	"github.com/antgroup/hugescm/internal/serow/term"
	"github.com/egoist/mygo"
)

// termPersonaEvery is the persona beat (Rex 500ms / kero 400ms). One
// Inspect costs ~40µs (BenchmarkInspectForeground), so even a full set of
// visible panes stays far inside the beat budget.
const termPersonaEvery = 400 * time.Millisecond

// procEventCooldown coalesces a burst of job events into one beat.
const procEventCooldown = 50 * time.Millisecond

// termInspect is the probe seam; tests replace it.
var termInspect = func(tv *term.View) term.InspectInfo { return tv.Inspect() }

// personaOnMain hops to the UI thread; tests run it inline.
var personaOnMain = mygo.RunOnMain

// personaUpdate is one changed pane snapshot ready for the main thread.
type personaUpdate struct {
	tv   *term.View
	snap personaSnapshot
}

// startPersonaBeat spawns the lazy off-main beat; call once after the
// window is ready.
func (a *App) startPersonaBeat() {
	a.personaOnce.Do(func() {
		a.personaStop = make(chan struct{})
		a.personaWake = make(chan struct{}, 1)
		go a.personaLoop(a.personaStop)
	})
}

// wakePersonaBeat asks for an immediate beat; cap-1 so a burst coalesces.
func (a *App) wakePersonaBeat() {
	if a.personaWake == nil {
		return
	}
	select {
	case a.personaWake <- struct{}{}:
	default:
	}
}

// stopPersonaBeat ends the beat at quit.
func (a *App) stopPersonaBeat() {
	if a.personaStop != nil {
		close(a.personaStop)
		a.personaStop = nil
	}
}

// personaLoop beats until stop closes.
func (a *App) personaLoop(stop <-chan struct{}) {
	t := time.NewTicker(termPersonaEvery)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			a.personaBeat()
		case <-a.personaWake:
			a.personaBeat()
		case <-stop:
			return
		}
	}
}

// watchTermProcessEvents subscribes to a shell's platform process hints
// (Windows Job Object events); platforms without one poll on the beat.
func (a *App) watchTermProcessEvents(tv *term.View) {
	events := tv.ProcessEvents()
	if events == nil {
		return
	}
	go a.processEventLoop(tv, events)
}

// processEventLoop coalesces a burst of events into one beat and exits with
// the shell.
func (a *App) processEventLoop(tv *term.View, events <-chan struct{}) {
	var timer *time.Timer
	var timeout <-chan time.Time
	armed := false
	done := tv.Done()
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	for {
		select {
		case _, ok := <-events:
			if !ok {
				return
			}
			if armed {
				continue
			}
			armed = true
			if timer == nil {
				timer = time.NewTimer(procEventCooldown)
			} else {
				timer.Reset(procEventCooldown)
			}
			timeout = timer.C
		case <-timeout:
			armed = false
			timeout = nil
			a.wakePersonaBeat()
		case <-done:
			return
		}
	}
}

// personaBeat runs one round: collect on main, probe off main, apply on main.
func (a *App) personaBeat() {
	var targets []*term.View
	personaOnMain(func() { targets = a.personaTargets() })
	if len(targets) == 0 {
		return
	}
	updates := make([]personaUpdate, 0, len(targets))
	for _, tv := range targets {
		info := termInspect(tv)
		if !info.Available {
			continue
		}
		updates = append(updates, personaUpdate{tv: tv, snap: personaFromInspect(info)})
	}
	if len(updates) == 0 {
		return
	}
	personaOnMain(func() { a.applyPersonas(updates) })
}

// personaTargets gates the beat to a visible terminal's live panes: every
// terminal-form session (their tiles stay in view), or the workbench's
// open terminal panel.
func (a *App) personaTargets() []*term.View {
	if a.winHidden {
		return nil
	}
	if a.mainWin != nil && (!a.mainWin.IsFocused() || a.mainWin.IsMinimized()) {
		return nil
	}
	switch a.surface {
	case surfaceTerminal:
		seen := make(map[*term.View]bool, 4)
		var out []*term.View
		for i := range a.termTabSet {
			for _, tv := range a.termTabPanes(i) {
				if tv != nil && !seen[tv] {
					seen[tv] = true
					out = append(out, tv)
				}
			}
		}
		return out
	default:
		if !a.termOpen || a.termCollapsed {
			return nil
		}
	}
	if a.termRoot == nil {
		return nil
	}
	leaves := termLeaves(a.termRoot)
	out := make([]*term.View, 0, len(leaves))
	for _, p := range leaves {
		if p.tv != nil {
			out = append(out, p.tv)
		}
	}
	return out
}

// personaFromInspect maps the probe onto the chrome snapshot (argv is
// deliberately dropped).
func personaFromInspect(info term.InspectInfo) personaSnapshot {
	return personaSnapshot{
		Program:    info.ProgramName,
		Agent:      info.Agent,
		Runtime:    info.Runtime,
		Dir:        info.Dir,
		ProcessDir: info.ProcessDir,
		Idle:       info.Idle,
		Exited:     info.Exited,
		Available:  info.Available,
	}
}

// applyPersonas writes only changed snapshots and wakes the frame when the
// painted identity moved.
func (a *App) applyPersonas(updates []personaUpdate) {
	changed := false
	a.personaMu.Lock()
	if a.personas == nil {
		a.personas = make(map[*term.View]personaSnapshot, len(updates))
	}
	for _, u := range updates {
		prev, had := a.personas[u.tv]
		if had && prev == u.snap {
			continue
		}
		a.personas[u.tv] = u.snap
		if !had || !samePersonaRender(prev, u.snap) {
			changed = true
		}
	}
	a.personaMu.Unlock()
	if changed {
		a.invalidate()
	}
}

// samePersonaRender reports whether two snapshots paint the same tiles and
// pane header (a dir or persona change; vi↔vim aliases do not repaint).
func samePersonaRender(a, b personaSnapshot) bool {
	return a.Dir == b.Dir && a.ProcessDir == b.ProcessDir && personaFor(a) == personaFor(b)
}

// personaSnap returns a shell's last snapshot; a shell that has not been
// probed yet reads as the shell identity so the chrome still names it.
func (a *App) personaSnap(tv *term.View) personaSnapshot {
	a.personaMu.Lock()
	snap := a.personas[tv]
	a.personaMu.Unlock()
	if !snap.Available && snap.Program == "" && tv != nil {
		snap.Program = tv.ShellName()
	}
	return snap
}

// panePersona is a pane's display identity; a nil view reads as the
// terminal glyph.
func (a *App) panePersona(tv *term.View) persona {
	if tv == nil {
		return persona{icon: "terminal"}
	}
	snap := a.personaSnap(tv)
	return profilePersona(personaFor(snap), snap, a.profileOfView(tv))
}

// paneName is the pane header's title: the foreground program's label
// while it runs, else the shell's basename.
func (a *App) paneName(tv *term.View) string {
	if tv == nil {
		return ""
	}
	snap := a.personaSnap(tv)
	if snap.Available && !snap.Idle {
		if per := personaFor(snap); per.label != "" {
			return per.label
		}
	}
	return tv.ShellName()
}

// paneDir is the pane header's directory: the foreground process's cwd
// when it moved, else the shell's reported cwd.
func (a *App) paneDir(tv *term.View) string {
	if tv == nil {
		return ""
	}
	if snap := a.personaSnap(tv); snap.ProcessDir != "" {
		return foldHome(snap.ProcessDir)
	}
	return paneDirLabel(tv)
}
