package serow

// termtabs.go owns the terminal form's sessions: one tab per pane tree.
// Only the active tab's tree/focus/view live in the app's termRoot/
// termFocus/termView fields; switching swaps them with the saved state.
// The workbench never creates tabs.

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/term"
)

// saveActiveTermTab copies the live tree into the active tab's seat.
func (a *App) saveActiveTermTab() {
	if a.termTabActive < 0 || a.termTabActive >= len(a.termTabSet) {
		return
	}
	for _, f := range append([]*termFloat(nil), a.termFloats...) {
		if f != nil && f.docking {
			a.dockTermFloatNow(f)
		}
	}
	st := a.termTabSet[a.termTabActive]
	st.root, st.focus, st.view, st.floats, st.zoom = a.termRoot, a.termFocus, a.termView, a.termFloats, a.termPaneZoom
}

// loadActiveTermTab installs the active tab's seat, building its shell if
// the tab has not painted yet.
func (a *App) loadActiveTermTab() {
	if a.termTabActive < 0 || a.termTabActive >= len(a.termTabSet) {
		return
	}
	st := a.termTabSet[a.termTabActive]
	a.termRoot, a.termFocus, a.termView, a.termFloats, a.termPaneZoom = st.root, st.focus, st.view, st.floats, st.zoom
	if a.termRoot == nil && len(a.termFloats) == 0 {
		a.ensureTermTree()
	}
	if a.termView != nil {
		a.termView.FocusCanvas()
	}
}

// newTermTab appends a fresh session using the default profile and
// makes it active.
func (a *App) newTermTab() { a.newTermTabWithProfile("") }

// newTermTabWithProfile appends a fresh session from a named profile.
func (a *App) newTermTabWithProfile(profile string) {
	a.newTermTabIn(profile, "")
}

// newTermTabAtDir appends a fresh session in dir.
func (a *App) newTermTabAtDir(dir string) {
	a.newTermTabIn("", dir)
}

// newTermTabIn appends a fresh session from profile, starting in dir
// when dir names one.
func (a *App) newTermTabIn(profile, dir string) {
	if a.surface != surfaceTerminal {
		return
	}
	a.finishTermTabRename()
	a.saveActiveTermTab()
	a.termTabSeq++
	a.termTabSet = append(a.termTabSet, &termTabState{
		label: fmt.Sprintf("Terminal %d", a.termTabSeq),
	})
	a.termTabActive = len(a.termTabSet) - 1
	a.termRoot, a.termFocus, a.termView, a.termFloats, a.termPaneZoom = nil, nil, nil, nil, nil
	// Seed the root with the chosen profile and directory so
	// ensureTermTree spawns it with those presets.
	a.termRoot = &termPane{id: a.nextTermPaneID(), profile: profile, startDir: dir}
	a.termFocus = a.termRoot
	a.ensureTermTree()
	if a.termView != nil {
		a.termView.FocusCanvas()
	}
	a.wakePersonaBeat()
	a.invalidate()
}

// activateTermTab switches to tab i, saving the current tree first.
func (a *App) activateTermTab(i int) {
	if a.surface != surfaceTerminal || i < 0 || i >= len(a.termTabSet) || i == a.termTabActive {
		return
	}
	a.finishTermTabRename()
	a.saveActiveTermTab()
	a.termTabActive = i
	a.loadActiveTermTab()
	a.wakePersonaBeat()
	a.invalidate()
}

// moveTermTab reorders the session strip, keeping the active index on the
// same session.
func (a *App) moveTermTab(from, to int) {
	if from == to || from < 0 || to < 0 || from >= len(a.termTabSet) || to >= len(a.termTabSet) {
		return
	}
	t := a.termTabSet[from]
	a.termTabSet = append(a.termTabSet[:from], a.termTabSet[from+1:]...)
	a.termTabSet = append(a.termTabSet, nil)
	copy(a.termTabSet[to+1:], a.termTabSet[to:])
	a.termTabSet[to] = t
	switch {
	case a.termTabActive == from:
		a.termTabActive = to
	case from < a.termTabActive && a.termTabActive <= to:
		a.termTabActive--
	case to <= a.termTabActive && a.termTabActive < from:
		a.termTabActive++
	}
	a.moveTermTabEdit(from, to)
	a.invalidate()
}

// moveTermTabEdit keeps the inline rename pointed at its tab across a
// strip reorder.
func (a *App) moveTermTabEdit(from, to int) {
	if a.termTabEdit == 0 {
		return
	}
	idx := a.termTabEdit - 1
	switch {
	case idx == from:
		a.termTabEdit = to + 1
	case from < idx && idx <= to:
		a.termTabEdit--
	case to <= idx && idx < from:
		a.termTabEdit++
	}
}

// cycleTermTab walks the terminal tabs as a ring.
func (a *App) cycleTermTab(dir int) {
	n := len(a.termTabSet)
	if n < 2 {
		return
	}
	a.activateTermTab((a.termTabActive + dir + n) % n)
}

// closeTermTab ends one session; the last tab closes the window.
func (a *App) closeTermTab(i int) {
	if a.surface != surfaceTerminal || i < 0 || i >= len(a.termTabSet) {
		return
	}
	a.dropTermTabEditForClose(i)
	if i == a.termTabActive {
		a.saveActiveTermTab()
	}
	if a.termTabSet[i] == a.taskTab {
		a.clearTaskState()
	}
	a.closeTermTabViews(a.termTabSet[i])
	a.termTabSet = append(a.termTabSet[:i], a.termTabSet[i+1:]...)
	if len(a.termTabSet) == 0 {
		a.termRoot, a.termFocus, a.termView, a.termFloats, a.termPaneZoom = nil, nil, nil, nil, nil
		a.invalidate()
		if a.mainWin != nil {
			a.mainWin.Close()
		}
		return
	}
	switch {
	case a.termTabActive > i:
		a.termTabActive--
	case a.termTabActive == i:
		a.termTabActive = min(i, len(a.termTabSet)-1)
		a.termRoot, a.termFocus, a.termView, a.termFloats, a.termPaneZoom = nil, nil, nil, nil, nil
		a.loadActiveTermTab()
	}
	a.wakePersonaBeat()
	a.invalidate()
}

// dropTermTabEditForClose drops or shifts the inline rename when its tab
// goes away.
func (a *App) dropTermTabEditForClose(i int) {
	if a.termTabEdit == 0 {
		return
	}
	idx := a.termTabEdit - 1
	switch {
	case i == idx:
		a.termTabEdit, a.termTabEditOrig, a.termTabEditFocus = 0, "", false
	case i < idx:
		a.termTabEdit--
	}
}

// startTermTabRename opens the inline name editor on tab i.
func (a *App) startTermTabRename(i int) {
	if a.surface != surfaceTerminal || i < 0 || i >= len(a.termTabSet) || a.termTabEditText == nil {
		return
	}
	a.termTabEdit = i + 1
	a.termTabEditOrig = a.termTabLabel(i)
	a.termTabEditText.Set(a.termTabEditOrig)
	a.termTabEditFocus = true
	a.invalidate()
}

// commitTermTabRename applies the typed name to tab i; unchanged text
// keeps the tab's automatic naming and an empty name clears a custom
// name. With no inline editor open it is a no-op (a late blur).
func (a *App) commitTermTabRename(i int, text string) {
	if a.termTabEdit != i+1 || i < 0 || i >= len(a.termTabSet) {
		return
	}
	st := a.termTabSet[i]
	name := shortTabTitle(strings.TrimSpace(text))
	switch {
	case name == a.termTabEditOrig:
		// Unchanged: keep the automatic naming (or the old custom name).
	case name == "":
		st.name = ""
	default:
		st.name = name
	}
	a.termTabEdit, a.termTabEditOrig, a.termTabEditFocus = 0, "", false
	a.focusTermCanvas()
	a.invalidate()
}

// cancelTermTabRename abandons the inline editor without changing the name.
func (a *App) cancelTermTabRename() {
	if a.termTabEdit == 0 {
		return
	}
	a.termTabEdit, a.termTabEditOrig, a.termTabEditFocus = 0, "", false
	a.focusTermCanvas()
	a.invalidate()
}

// finishTermTabRename commits an open inline editor before an action
// takes the strip away.
func (a *App) finishTermTabRename() {
	if a.termTabEdit <= 0 {
		return
	}
	i := a.termTabEdit - 1
	text := ""
	if a.termTabEditText != nil {
		text = a.termTabEditText.Peek()
	}
	a.commitTermTabRename(i, text)
}

// focusTermCanvas hands the keyboard back to the active pane after the
// inline name editor closes.
func (a *App) focusTermCanvas() {
	if p := a.focusedTermPane(); p != nil && p.tv != nil {
		p.tv.FocusCanvas()
	}
}

// closeTermTabViews ends every shell in one session and drops them from
// the app-wide roster.
func (a *App) closeTermTabViews(st *termTabState) {
	if st == nil {
		return
	}
	roots := []*termPane{st.root}
	for _, f := range st.floats {
		if f != nil {
			roots = append(roots, f.root)
		}
	}
	for _, root := range roots {
		for _, p := range termLeaves(root) {
			if p.task != nil && a.Host != nil {
				a.Host.removeTaskRun(a, p)
			}
			if p.tv == nil {
				continue
			}
			p.tv.Close()
			a.forgetTermTab(p.tv)
		}
	}
	st.root, st.focus, st.view, st.floats, st.zoom = nil, nil, nil, nil, nil
}

// termTabPersonas builds a tab's persona stack: the focused pane first,
// then the tree's other panes, deduped by icon+label and capped at three.
func (a *App) termTabPersonas(i int) []persona {
	views := a.termTabPanes(i)
	out := make([]persona, 0, 3)
	var seen [3]string
	for _, tv := range views {
		per := a.panePersona(tv)
		key := per.icon + "\x00" + per.label
		dup := false
		for n := 0; n < len(out); n++ {
			if seen[n] == key {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		seen[len(out)] = key
		out = append(out, per)
		if len(out) == 3 {
			break
		}
	}
	if len(out) == 0 {
		// A tab that has not painted yet still shows its shell persona,
		// wearing the default profile's icon/color when it has one.
		sp := a.termSpawnSpec()
		snap := personaSnapshot{Program: sp.Shell}
		per := personaFor(snap)
		if p := profileByName(a.termProfiles(), sp.Profile); p != nil {
			per = profilePersona(per, snap, p)
		}
		return []persona{per}
	}
	return out
}

// termTabPanes lists a tab's shells: the focused pane first, then the
// tree's leaves in order.
func (a *App) termTabPanes(i int) []*term.View {
	if i < 0 || i >= len(a.termTabSet) {
		return nil
	}
	var focused *term.View
	var root *termPane
	var floatRoots []*termPane
	if i == a.termTabActive {
		focused, root = a.termView, a.termRoot
		floatRoots = termFloatRoots(a.termFloats)
	} else {
		st := a.termTabSet[i]
		focused, root = st.view, st.root
		floatRoots = termFloatRoots(st.floats)
	}
	out := make([]*term.View, 0, 4)
	if focused != nil {
		out = append(out, focused)
	}
	for _, p := range termLeaves(root) {
		if p.tv != nil && p.tv != focused {
			out = append(out, p.tv)
		}
	}
	for _, fr := range floatRoots {
		for _, p := range termLeaves(fr) {
			if p.tv != nil && p.tv != focused {
				out = append(out, p.tv)
			}
		}
	}
	if len(out) == 0 {
		if st := a.termTabSet[i]; st.focus != nil && st.focus.tv != nil {
			out = append(out, st.focus.tv)
		} else if p := firstTermLeaf(a.termTabSet[i].root); p != nil && p.tv != nil {
			out = append(out, p.tv)
		}
	}
	return out
}

// termFloatRoots lists the float cards' roots in stack order.
func termFloatRoots(floats []*termFloat) []*termPane {
	out := make([]*termPane, 0, len(floats))
	for _, f := range floats {
		if f != nil {
			out = append(out, f.root)
		}
	}
	return out
}

// termTabTitleMax caps a tab title before pixel fitting: an OSC title can
// carry a whole command line, and the pill only ever shows a head of it.
const termTabTitleMax = 40

// shortTabTitle collapses whitespace and caps a tab title at the rune
// budget, with an ellipsis marking the cut.
func shortTabTitle(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) <= termTabTitleMax {
		return s
	}
	return string(r[:termTabTitleMax-1]) + "…"
}

// termTabLabel is the pill's title: the shell's OSC 0/2 title, then the
// running foreground persona's label, then the seat's default name.
func (a *App) termTabLabel(i int) string {
	if i >= 0 && i < len(a.termTabSet) && a.termTabSet[i] != nil && a.termTabSet[i].name != "" {
		return a.termTabSet[i].name
	}
	fallback := ""
	if i >= 0 && i < len(a.termTabSet) {
		fallback = a.termTabSet[i].label
	}
	panes := a.termTabPanes(i)
	if len(panes) == 0 || panes[0] == nil {
		return terminalSeatLabel(fallback)
	}
	tv := panes[0]
	if title := shortTabTitle(tv.Title()); title != "" {
		return title
	}
	if snap := a.personaSnap(tv); snap.Available && !snap.Idle {
		if per := personaFor(snap); per.label != "" {
			return per.label
		}
	}
	return terminalSeatLabel(fallback)
}

// terminalSeatLabel localizes the seat's default name ("Terminal 3")
// while a program title or persona label passes through untouched.
func terminalSeatLabel(label string) string {
	rest, ok := strings.CutPrefix(label, "Terminal ")
	if !ok {
		return label
	}
	n, err := strconv.Atoi(rest)
	if err != nil {
		return label
	}
	return i18n.Sprintf("Terminal %d", n)
}

// termTabGlyph maps a shell to basco's tab persona art. Shells share the
// terminal mark except fish, which kept its brand silhouette; anything the
// table does not know falls back to the generic square terminal.
func termTabGlyph(shell string) string {
	switch strings.ToLower(filepath.Base(shell)) {
	case "fish":
		return "fishshell"
	case "zsh", "bash", "sh", "dash", "nu", "pwsh", "powershell", "cmd", "ksh", "csh", "tcsh", "elvish", "xonsh":
		return "terminal"
	}
	return "square-terminal"
}
