package serow

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/antgroup/hugescm/internal/config"
	"github.com/antgroup/hugescm/internal/serow/term"
	"github.com/antgroup/hugescm/modules/vt"
	"github.com/antgroup/hugescm/modules/vt/crosswords"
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
	if a.termRoot == nil && len(a.termFloats) == 0 {
		p := &termPane{id: a.nextTermPaneID()}
		if len(a.pendingTermHistories) > 0 {
			p.history = a.pendingTermHistories[0]
		}
		a.termRoot = p
		a.termFocus = p
	}
	name := a.terminalThemeName()
	a.ensureTermLeaves(a.termRoot, name)
	for _, f := range a.termFloats {
		if f != nil {
			a.ensureTermLeaves(f.root, name)
		}
	}
	a.pendingTermHistories = nil
	a.ensureTermFocus()
	if a.termFocus != nil {
		a.termView = a.termFocus.tv
	} else {
		a.termView = nil
	}
	return a.termRoot
}

// ensureTermLeaves spawns the tree's missing leaves, replaying saved
// displays and keeping existing shells' themes current.
func (a *App) ensureTermLeaves(root *termPane, name string) {
	for i, p := range termLeaves(root) {
		if p.tv != nil {
			if p.tv.Theme.Name != name {
				p.tv.LiveApply(a.termLook())
			}
			continue
		}
		h := p.history
		p.history = nil
		if h == nil && root == a.termRoot && i < len(a.pendingTermHistories) {
			h = a.pendingTermHistories[i]
		}
		if h != nil {
			debugLog("terminal pane %d: replaying %d bytes at %dx%d", i, len(h.Text), h.Cols, h.Rows)
		} else if p.resume != nil {
			debugLog("terminal pane %d: resuming pid %d", i, p.resume.Pid)
		} else {
			debugLog("terminal pane %d: fresh shell (no saved display)", i)
		}
		rec := p.resume
		p.resume = nil
		if p.task != nil {
			p.tv = a.newTaskTermView(p)
		} else {
			p.tv = a.newTermViewWithProfile(p.startDir, h, rec, p.profile)
		}
		p.tv.Restart = func() { a.restartTermPane(p) }
	}
}

// ensureTermFocus picks a focused pane when none holds a shell.
func (a *App) ensureTermFocus() {
	if a.termFocus != nil && a.termFocus.tv != nil {
		return
	}
	if p := firstTermLeaf(a.termRoot); p != nil && p.tv != nil {
		a.termFocus = p
		return
	}
	for _, f := range a.termFloats {
		if f == nil {
			continue
		}
		if p := firstTermLeaf(f.root); p != nil && p.tv != nil {
			a.termFocus = p
			return
		}
	}
}

// bindTreeHistories ties saved displays to a tree's leaves in order.
func bindTreeHistories(root *termPane, hs []*term.History) {
	if root == nil || len(hs) == 0 {
		return
	}
	for i, p := range persistentTermLeaves(root) {
		if i >= len(hs) {
			break
		}
		if p.tv == nil && p.history == nil {
			p.history = hs[i]
		}
	}
}

// bindPendingHistories ties the pending replays to the tree's leaves in
// order, so they stay with the repository that owns them.
func (a *App) bindPendingHistories(root *termPane) {
	if len(a.pendingTermHistories) == 0 {
		return
	}
	bindTreeHistories(root, a.pendingTermHistories)
	a.pendingTermHistories = nil
}

// bindRestoredHistories attaches each repository's saved displays to its
// tree. A repository with displays but no saved tree keeps them for the
// shell its panel spawns later.
func (a *App) bindRestoredHistories(set termHistorySet, sessionRepo string) {
	for root, st := range a.termRepos {
		bindTreeHistories(st.root, set.Repos[root])
	}
	active := a.repoRoot()
	if a.termRoot != nil {
		bindTreeHistories(a.termRoot, set.Repos[active])
	}
	if len(set.Repos) == 0 && len(set.Legacy) > 0 {
		// Versions 1–3 carried the session repository's single list.
		target := sessionRepo
		if target == "" {
			target = active
		}
		switch {
		case a.termRoot != nil && sameRepoPath(active, target):
			bindTreeHistories(a.termRoot, set.Legacy)
		case a.termRepos[target] != nil:
			bindTreeHistories(a.termRepos[target].root, set.Legacy)
		default:
			a.pendingTermHistories = set.Legacy
		}
		return
	}
	if a.termRoot == nil {
		if hs := set.Repos[active]; len(hs) > 0 {
			a.pendingTermHistories = hs
		}
	}
}

// switchWorkbenchTerminals parks the live workbench tree under oldRoot and
// installs newRoot's parked tree. The shells keep running while parked,
// like a workspace's terminals in VS Code.
func (a *App) switchWorkbenchTerminals(oldRoot, newRoot string) {
	if a.surface != surfaceFull || oldRoot == newRoot {
		return
	}
	if a.termRoot != nil || len(a.termFloats) > 0 {
		a.bindPendingHistories(a.termRoot)
		if a.termRepos == nil {
			a.termRepos = make(map[string]*termRepoState)
		}
		a.termRepos[oldRoot] = &termRepoState{root: a.termRoot, focus: a.termFocus, floats: a.termFloats}
	} else if oldRoot != "" && len(a.pendingTermHistories) > 0 {
		// A repository whose displays outlived its tree keeps a single
		// replay leaf until the panel spawns it. An unkeyed welcome
		// display stays live for the first repository that opens.
		leaf := &termPane{axis: termAxisLeaf, history: a.pendingTermHistories[0]}
		if a.termRepos == nil {
			a.termRepos = make(map[string]*termRepoState)
		}
		a.termRepos[oldRoot] = &termRepoState{root: leaf, focus: leaf}
		a.pendingTermHistories = nil
	}
	a.termRoot, a.termFocus, a.termView = nil, nil, nil
	a.termFloats = nil
	a.termPaneZoom = nil
	st := a.termRepos[newRoot]
	if st == nil {
		return
	}
	delete(a.termRepos, newRoot)
	a.termRoot, a.termFocus, a.termFloats = st.root, st.focus, st.floats
	if a.termFocus == nil {
		a.termFocus = a.firstTabTermLeaf()
	}
	if a.termFocus != nil {
		a.termView = a.termFocus.tv
	}
}

// prepareResumeSpawn rewrites the spawn for one stored resume record and
// returns the reader line to type at the shell's first prompt (empty for
// a direct spawn).
func (a *App) prepareResumeSpawn(sp *term.Spawn, rec resumeRecord) (string, error) {
	cwd, _, err := resumeRestoreCwd(rec)
	if err != nil {
		return "", err
	}
	if cwd != "" {
		sp.Dir = cwd
	}
	if runtime.GOOS == "windows" {
		sp.Shell = rec.Argv[0]
		sp.Args = append([]string(nil), rec.Argv[1:]...)
		return "", nil
	}
	shell := sp.Shell
	if shell == "" {
		shell = os.Getenv("SHELL")
	}
	if shell == "" {
		shell = "/bin/bash"
	}
	args := append([]string(nil), sp.Args...)
	if len(args) == 0 {
		args = []string{"-i"}
	}
	sp.Shell, sp.Args = shell, args
	if path, line, ok := a.resumeStore().resumeJobFile(shell, rec); ok {
		sp.Env = append(append([]string(nil), sp.Env...), "OSC7577_RESUME_FILE="+path)
		return line, nil
	}
	if wrap := resumeWrapArgv(shell, args, rec.Argv); wrap != nil {
		sp.Args = wrap
		return "", nil
	}
	sp.Shell = rec.Argv[0]
	sp.Args = append([]string(nil), rec.Argv[1:]...)
	return "", nil
}

// newTermView builds one shell and its surface, without wiring the pane
// that owns it.
func (a *App) newTermView(dir string, restore *term.History) *term.View {
	return a.newTermViewWith(dir, restore, nil)
}

// newTermViewWith is newTermView plus an optional OSC 7577 record to
// restore: an interactive shell whose first prompt runs the stored argv
// as data, or the direct argv where no shell reader exists.
func (a *App) newTermViewWith(dir string, restore *term.History, rec *resumeRecord) *term.View {
	return a.newTermViewWithProfile(dir, restore, rec, "")
}

// newTermViewWithProfile builds a shell from a named profile ("" = the
// effective default).
func (a *App) newTermViewWithProfile(dir string, restore *term.History, rec *resumeRecord, profile string) *term.View {
	sp := a.termSpawnSpecFor(profile)
	if dir != "" {
		sp.Dir = dir
	}
	sp.Restore = restore
	token := a.resumeToken()
	if token != "" {
		sp.Env = append(append([]string(nil), sp.Env...), "OSC7577_TOKEN="+token)
		sp.ResumeToken = token
	}
	jobLine := ""
	if rec != nil {
		var err error
		jobLine, err = a.prepareResumeSpawn(&sp, *rec)
		if err != nil {
			debugLog("resume restore skipped: %v", err)
			rec = nil
		}
	}
	tv := term.New(term.Options{
		Spawn:      sp,
		Look:       a.termLook(),
		Scrollback: a.termScrollbackLines(),
		Clipboard:  term.Clipboard{Read: a.clipboardFn, Write: a.setClipboardFn},
		OnWake:     a.invalidate,
	})
	tv.ResumeID = token
	if token != "" {
		tv.OnProgramResume = func(read crosswords.ProgramResumeRead) {
			a.resumeDeliver(token, read)
		}
	}
	if jobLine != "" && !tv.Exited.Load() {
		tv.SendText(jobLine + "\r")
	}
	if rec != nil && !tv.Exited.Load() {
		a.resumeConsume(rec.Pid)
	}
	return a.adoptTermView(tv)
}

// adoptTermView wires the app-side callbacks and measurement onto a
// freshly spawned terminal view and records it among the window's shells.
func (a *App) adoptTermView(tv *term.View) *term.View {
	tv.LastScale = a.windowScale()
	tv.OnFocusChanged = func(on bool) {
		if !on {
			return
		}
		old := a.termFocus
		a.syncTermFocus()
		if a.termFocus != old {
			a.invalidate()
		}
	}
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
	if p.task != nil {
		p.tv = a.newTaskTermView(p)
	} else {
		p.tv = a.newTermViewWithProfile(p.startDir, nil, nil, p.profile)
	}
	p.tv.Restart = func() { a.restartTermPane(p) }
	if a.termFocus == p {
		a.termView = p.tv
		p.tv.FocusCanvas()
	}
	a.invalidate()
}

// termLook snapshots the live appearance into the View contract.
func (a *App) termLook() term.Look {
	a.mu.Lock()
	cur, blink := a.termCursor, a.termCursorBlink
	fontPt, family := a.termFontPt, a.termFontFamily
	lh, lig := a.termLineHeight, a.termLigatures
	bold := a.termBoldColor.Peek()
	policy := a.termClipboardPolicy
	cpm := append([]CodepointMapEntry(nil), a.termCodepointMap...)
	a.mu.Unlock()
	return term.Look{
		Shape:          cursorShapeFromWord(cur),
		Blink:          blink,
		Theme:          a.terminalThemeName(),
		FontPt:         float32(fontPt),
		Family:         family,
		LineHeight:     lh,
		Ligatures:      lig,
		BoldColor:      bold,
		LightOpt:       a.termLightOptOn(),
		ClipboardOSC52: policy,
		CodepointMap:   compileFontMap(cpm),
	}
}

// compileFontMap turns the config's range entries into shaping rules.
func compileFontMap(entries []CodepointMapEntry) []term.FontMapRule {
	if len(entries) == 0 {
		return nil
	}
	out := make([]term.FontMapRule, 0, len(entries))
	for _, e := range entries {
		lo, hi, ok := config.ParseCodepointRange(e.Range)
		fam := strings.TrimSpace(e.Family)
		if ok && fam != "" {
			out = append(out, term.FontMapRule{Lo: lo, Hi: hi, Family: fam})
		}
	}
	return out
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
		return config.DefaultScrollback
	}
	if n == 0 {
		return config.MaxScrollback
	}
	return n
}

// termSpawnSpec resolves the PTY's construction spec for the default
// profile.
func (a *App) termSpawnSpec() term.Spawn { return a.termSpawnSpecFor("") }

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
