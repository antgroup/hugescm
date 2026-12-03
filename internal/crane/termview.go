package crane

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/antgroup/hugescm/modules/vt"
)

// ---- terminal view setup and spawn ----

// ensureTermView returns the bottom panel's shell, spawning it lazily.
func (a *App) ensureTermView() *TermView {
	if a.termView == nil {
		tv := NewTermView(a.termSpawnSpec(), a.termLook(), a.termScrollbackLines(),
			a.clipboardFn, a.setClipboardFn)
		a.pendingTermHistory = nil // spent on the shell that just started
		tv.LastScale = a.windowScale()
		// The birth feed re-runs with this scale so cells measure correctly.
		tv.MeasureOnce(tv.LastScale)
		if tv.Surf != nil && tv.CellDipW > 0 && tv.CellDipH > 0 {
			tv.Surf.SetCellSize(float64(tv.CellDipW), float64(tv.CellDipH),
				float64(vt.DefaultSurfaceDesc.Cols)*float64(tv.CellDipW), float64(vt.DefaultSurfaceDesc.Rows)*float64(tv.CellDipH), float64(tv.LastScale))
		}
		tv.Restart = func() { a.restartTermView() }
		// The notification callbacks route OSC 9/777 and OSC 99 to toasts.
		tv.SetNotify(a.termNotify)
		tv.SetNotify99(a.termNotify99)
		a.termView = tv
		a.termTabs = append(a.termTabs, a.termView)
		a.termEverOpen = true
		return a.termView
	}
	// The default terminal theme follows the window; re-resolve on change.
	if name := a.terminalThemeName(); a.termView.Theme.Name != name {
		a.termView.LiveApply(a.termLook())
	}
	return a.termView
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

// restartTermView replaces a dead shell with a fresh one.
func (a *App) restartTermView() {
	if a.termView != nil {
		a.termView.Close()
	}
	for i, t := range a.termTabs {
		if t == a.termView {
			a.termTabs = append(a.termTabs[:i], a.termTabs[i+1:]...)
			break
		}
	}
	a.termView = nil
	a.ensureTermView()
	a.invalidate()
}

// termLook snapshots the live appearance into the TermView contract.
func (a *App) termLook() Look {
	a.mu.Lock()
	cur, blink := a.termCursor, a.termCursorBlink
	fontPt, family := a.termFontPt, a.termFontFamily
	lh, lig, bold := a.termLineHeight, a.termLigatures, a.termBoldColor
	a.mu.Unlock()
	return Look{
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
func (a *App) termSpawnSpec() Spawn {
	a.mu.Lock()
	shell, cwd := a.termShell, a.termCwd
	args := append([]string(nil), a.cfg.Terminal.Args...)
	profiles := append([]ProfileConfig(nil), a.cfg.Terminal.Profiles...)
	def := a.termDefaultProfile
	a.mu.Unlock()

	sp := Spawn{Shell: shell, Args: args, Version: appVersion()}
	// The first shell of a restored run replays the saved display; the
	// record is spent by ensureTermView.
	sp.Restore = a.pendingTermHistory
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
