package crane

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/antgroup/hugescm/internal/crane/term"
	"github.com/antgroup/hugescm/modules/vt"
)

// ---- terminal view setup and spawn ----

// ensureTermView returns the focused pane's shell, building the tree (and
// spawning the shells missing from a restored one) on first use.
func (a *App) ensureTermView() *term.View {
	a.ensureTermTree()
	return a.termView
}

// ensureTermTree builds the split tree's missing leaves and returns its
// root. Existing shells keep their theme current; a restored leaf replays
// its saved display on the shell that starts for it.
func (a *App) ensureTermTree() *termPane {
	if a.termRoot == nil {
		p := &termPane{id: a.nextTermPaneID()}
		if len(a.pendingTermHistories) > 0 {
			p.history = a.pendingTermHistories[0]
		}
		a.termRoot = p
		a.termFocus = p
	}
	name := a.terminalThemeName()
	for i, p := range termLeaves(a.termRoot) {
		if p.tv != nil {
			if p.tv.Theme.Name != name {
				p.tv.LiveApply(a.termLook())
			}
			continue
		}
		h := p.history
		p.history = nil
		if h == nil && i < len(a.pendingTermHistories) {
			h = a.pendingTermHistories[i]
		}
		if h != nil {
			debugLog("terminal pane %d: replaying %d bytes at %dx%d", i, len(h.Text), h.Cols, h.Rows)
		} else {
			debugLog("terminal pane %d: fresh shell (no saved display)", i)
		}
		p.tv = a.newTermView("", h)
		p.tv.Restart = func() { a.restartTermPane(p) }
	}
	a.pendingTermHistories = nil
	if a.termFocus == nil || a.termFocus.tv == nil {
		a.termFocus = firstTermLeaf(a.termRoot)
	}
	if a.termFocus != nil {
		a.termView = a.termFocus.tv
	}
	return a.termRoot
}

// newTermView builds one shell and its surface, without wiring the pane
// that owns it.
func (a *App) newTermView(dir string, restore *term.History) *term.View {
	sp := a.termSpawnSpec()
	if dir != "" {
		sp.Dir = dir
	}
	sp.Restore = restore
	tv := term.NewTermView(sp, a.termLook(), a.termScrollbackLines(),
		a.clipboardFn, a.setClipboardFn)
	tv.LastScale = a.windowScale()
	// The birth feed re-runs with this scale so cells measure correctly.
	tv.MeasureOnce(tv.LastScale)
	if tv.Surf != nil && tv.CellDipW > 0 && tv.CellDipH > 0 {
		tv.Surf.SetCellSize(float64(tv.CellDipW), float64(tv.CellDipH),
			float64(vt.DefaultSurfaceDesc.Cols)*float64(tv.CellDipW), float64(vt.DefaultSurfaceDesc.Rows)*float64(tv.CellDipH), float64(tv.LastScale))
	}
	// The notification callbacks route OSC 9/777 and OSC 99 to toasts.
	tv.SetNotify(a.termNotify)
	tv.SetNotify99(a.termNotify99)
	a.termTabs = append(a.termTabs, tv)
	a.termEverOpen = true
	a.watchTermProcessEvents(tv)
	return tv
}

// windowScale reads the device scale the root paint last saw.
func (a *App) windowScale() float32 {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.lastWinScale < 1 {
		return 1
	}
	return a.lastWinScale
}

// restartTermView replaces the focused pane's dead shell with a fresh
// one. The pane keeps its seat in the tree.
func (a *App) restartTermView() {
	if a.termRoot == nil {
		a.ensureTermView()
		return
	}
	a.restartTermPane(a.focusedTermPane())
}

// restartTermPane respawns one leaf's shell, keeping the split layout.
func (a *App) restartTermPane(p *termPane) {
	if p == nil || p.tv == nil {
		return
	}
	old := p.tv
	old.Close()
	a.forgetTermTab(old)
	p.tv = a.newTermView("", nil)
	p.tv.Restart = func() { a.restartTermPane(p) }
	if a.termFocus == p {
		a.termView = p.tv
		p.tv.FocusCanvas()
	}
	a.invalidate()
}

// termLook snapshots the live appearance into the TermView contract.
func (a *App) termLook() term.Look {
	a.mu.Lock()
	cur, blink := a.termCursor, a.termCursorBlink
	fontPt, family := a.termFontPt, a.termFontFamily
	lh, lig, bold := a.termLineHeight, a.termLigatures, a.termBoldColor
	a.mu.Unlock()
	return term.Look{
		Shape:      cursorShapeFromWord(cur),
		Blink:      blink,
		Theme:      a.terminalThemeName(),
		FontPt:     float32(fontPt),
		Family:     family,
		LineHeight: lh,
		Ligatures:  lig,
		BoldColor:  bold,
		LightOpt:   a.termLightOptOn(),
	}
}

// cursorShapeFromWord maps the configured word onto the cursor glyph.
func cursorShapeFromWord(word string) vt.CursorShape {
	switch word {
	case "block":
		return vt.CursorShapeBlock
	case "underline":
		return vt.CursorShapeUnderline
	}
	return vt.CursorShapeBeam
}

// termScrollbackLines resolves the vt ring cap from the config.
func (a *App) termScrollbackLines() int {
	a.mu.Lock()
	n := a.termScrollback
	a.mu.Unlock()
	if n < 0 {
		return DefaultScrollback
	}
	if n == 0 {
		return MaxScrollback
	}
	return n
}

// termSpawnSpec resolves the PTY's construction spec.
func (a *App) termSpawnSpec() term.Spawn {
	a.mu.Lock()
	shell, cwd := a.termShell, a.termCwd
	args := append([]string(nil), a.cfg.Terminal.Args...)
	profiles := append([]ProfileConfig(nil), a.cfg.Terminal.Profiles...)
	def := a.termDefaultProfile
	shellOverride, cwdOverride := a.termShellOverride, a.termCwdOverride
	a.mu.Unlock()

	sp := term.Spawn{Shell: shell, Args: args, Version: appVersion()}
	if p := defaultProfileOf(profiles, def); p != nil {
		if p.Shell != "" {
			sp.Shell = p.Shell
		}
		if len(p.Args) > 0 {
			sp.Args = append([]string(nil), p.Args...)
		}
		if p.Cwd != "" {
			cwd = p.Cwd
		}
		sp.Env = append(sp.Env, p.Env...)
	}
	// A launch's --shell replaces the profile's executable and its argv
	// (the flags belong to that shell); --terminal's dir or --cwd wins
	// over every policy, including the profile's.
	if shellOverride != "" {
		sp.Shell = shellOverride
		sp.Args = append([]string(nil), args...)
	}
	if cwdOverride != "" {
		cwd = cwdOverride
	}
	sp.Dir = resolveStartDir(cwd, a.repoRoot())
	return sp
}

// defaultProfileOf answers the profile a new shell should wear.
func defaultProfileOf(profiles []ProfileConfig, name string) *ProfileConfig {
	if len(profiles) == 0 {
		return nil
	}
	for i := range profiles {
		if profiles[i].Name == name {
			return &profiles[i]
		}
	}
	return &profiles[0]
}

// resolveStartDir answers the cwd policy against the repository root.
func resolveStartDir(word, repoRoot string) string {
	switch strings.ToLower(strings.TrimSpace(word)) {
	case "", "repo", "root":
		return repoRoot
	case "home":
		if h, err := os.UserHomeDir(); err == nil {
			return h
		}
	case "inherit":
		if d, err := os.Getwd(); err == nil {
			return d
		}
	}
	w := strings.TrimSpace(word)
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if w == "~" {
			return home
		}
		if strings.HasPrefix(w, "~/") {
			return filepath.Join(home, w[2:])
		}
		w = strings.ReplaceAll(w, "$HOME", home)
	}
	return w
}
