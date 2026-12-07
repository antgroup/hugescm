package crane

// termtabs.go owns the terminal form's sessions: one tab per pane tree.
// Only the active tab's tree/focus/view live in the app's termRoot/
// termFocus/termView fields; switching swaps them with the saved state.
// The workbench never creates tabs.

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/term"
)

// saveActiveTermTab copies the live tree into the active tab's seat.
func (a *App) saveActiveTermTab() {
	if a.termTabActive < 0 || a.termTabActive >= len(a.termTabSet) {
		return
	}
	st := a.termTabSet[a.termTabActive]
	st.root, st.focus, st.view = a.termRoot, a.termFocus, a.termView
}

// loadActiveTermTab installs the active tab's seat, building its shell if
// the tab has not painted yet.
func (a *App) loadActiveTermTab() {
	if a.termTabActive < 0 || a.termTabActive >= len(a.termTabSet) {
		return
	}
	st := a.termTabSet[a.termTabActive]
	a.termRoot, a.termFocus, a.termView = st.root, st.focus, st.view
	if a.termRoot == nil {
		a.ensureTermTree()
	}
	if a.termView != nil {
		a.termView.FocusCanvas()
	}
}

// newTermTab appends a fresh session and makes it active.
func (a *App) newTermTab() {
	if a.surface != surfaceTerminal {
		return
	}
	a.saveActiveTermTab()
	a.termTabSeq++
	a.termTabSet = append(a.termTabSet, &termTabState{
		label: fmt.Sprintf("Terminal %d", a.termTabSeq),
	})
	a.termTabActive = len(a.termTabSet) - 1
	a.termRoot, a.termFocus, a.termView = nil, nil, nil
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
	a.saveActiveTermTab()
	a.termTabActive = i
	a.loadActiveTermTab()
	a.wakePersonaBeat()
	a.invalidate()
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
	if i == a.termTabActive {
		a.saveActiveTermTab()
	}
	a.closeTermTabViews(a.termTabSet[i])
	a.termTabSet = append(a.termTabSet[:i], a.termTabSet[i+1:]...)
	if len(a.termTabSet) == 0 {
		a.termRoot, a.termFocus, a.termView = nil, nil, nil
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
		a.termRoot, a.termFocus, a.termView = nil, nil, nil
		a.loadActiveTermTab()
	}
	a.wakePersonaBeat()
	a.invalidate()
}

// closeTermTabViews ends every shell in one session and drops them from
// the app-wide roster.
func (a *App) closeTermTabViews(st *termTabState) {
	if st == nil {
		return
	}
	for _, p := range termLeaves(st.root) {
		if p.tv == nil {
			continue
		}
		p.tv.Close()
		a.forgetTermTab(p.tv)
	}
	st.root, st.focus, st.view = nil, nil, nil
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
		// A tab that has not painted yet still shows its shell persona.
		return []persona{personaFor(personaSnapshot{Program: a.termSpawnSpec().Shell})}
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
	if i == a.termTabActive {
		focused, root = a.termView, a.termRoot
	} else {
		st := a.termTabSet[i]
		focused, root = st.view, st.root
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
	if len(out) == 0 {
		if st := a.termTabSet[i]; st.focus != nil && st.focus.tv != nil {
			out = append(out, st.focus.tv)
		} else if p := firstTermLeaf(a.termTabSet[i].root); p != nil && p.tv != nil {
			out = append(out, p.tv)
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
