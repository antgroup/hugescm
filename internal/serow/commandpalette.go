package serow

// commandpalette.go owns the Command Palette's command registry and the
// app-level commands it lists by name. The palette reuses the Command
// Center float: commandcenter.go switches the rows when the query opens
// with '>', and the keymap.go onKey seam records the same closure each
// window's chord fires.

import (
	"sort"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/keymap"
	"github.com/antgroup/hugescm/internal/serow/tasks"
)

// commandState holds one window's registered verbs by keymap action id.
// The palette calls the same closure a chord fires, so the two entry
// points cannot drift.
type commandState struct {
	mu  sync.RWMutex
	fns map[string]func()
}

// recordCommand stores fn under id; a rebuild overwrites the closure.
func (a *App) recordCommand(id string, fn func()) {
	a.commands.mu.Lock()
	if a.commands.fns == nil {
		a.commands.fns = make(map[string]func())
	}
	a.commands.fns[id] = fn
	a.commands.mu.Unlock()
}

// command returns the window's registered closure for id.
func (a *App) command(id string) (func(), bool) {
	a.commands.mu.RLock()
	fn, ok := a.commands.fns[id]
	a.commands.mu.RUnlock()
	return fn, ok
}

// clearCommands drops the registry between tests or window reuses.
func (a *App) clearCommands() {
	a.commands.mu.Lock()
	a.commands.fns = nil
	a.commands.mu.Unlock()
}

// paletteCommand is one command palette entry.
type paletteCommand struct {
	id    string // action id or "task:<label>"
	group string // catalog group key, translated at paint time
	label string // display label, already localized
	key   string // key hint, already localized; "" when unbound
	run   func()
}

// paletteGroupOrder places the palette's groups in reading order.
var paletteGroupOrder = []string{
	keymap.GroupGlobal, "View", keymap.GroupFiles, keymap.GroupEditor,
	"Git", "Stash", keymap.GroupTerminal, "Tasks", "Workspace",
}

// paletteCommands assembles the open palette's command list: the catalog
// verbs registered in this window, the app-level commands available in
// the current context, and the repository's discovered tasks.
func (a *App) paletteCommands() []paletteCommand {
	byGroup := map[string][]paletteCommand{}
	add := func(c paletteCommand) {
		byGroup[c.group] = append(byGroup[c.group], c)
	}
	for _, act := range keymap.Catalog {
		fn, ok := a.command(act.ID)
		if !ok {
			continue
		}
		add(paletteCommand{
			id: act.ID, group: act.Group, label: i18n.T(act.Label),
			key: i18n.T(a.keyLabel(act.ID)), run: fn,
		})
	}
	for _, c := range paletteAppCommands {
		if c.avail != nil && !c.avail(a) {
			continue
		}
		add(paletteCommand{
			id: c.id, group: c.group, label: i18n.T(c.label),
			run: func() { c.run(a) },
		})
	}
	for _, c := range a.paletteTaskCommands() {
		add(c)
	}
	out := make([]paletteCommand, 0, len(paletteAppCommands))
	seen := map[string]bool{}
	for _, g := range paletteGroupOrder {
		out = append(out, byGroup[g]...)
		seen[g] = true
	}
	// A group added later still shows rather than vanishing.
	for g, rows := range byGroup {
		if !seen[g] {
			out = append(out, rows...)
		}
	}
	return out
}

// paletteTaskCommands lists the repository's discovered tasks as their
// own Run Task commands.
func (a *App) paletteTaskCommands() []paletteCommand {
	root := a.taskRoot()
	if root == "" {
		return nil
	}
	list, err := tasks.Discover(root)
	if err != nil || len(list) == 0 {
		return nil
	}
	out := make([]paletteCommand, 0, len(list))
	for _, task := range list {
		out = append(out, paletteCommand{
			id:    "task:" + task.Label,
			group: "Tasks",
			label: i18n.Sprintf("Run Task: %s", task.Label),
			run:   func() { a.taskRunTask(task) },
		})
	}
	return out
}

// paletteAppCommand is one app-level palette entry with its context
// availability; a nil avail always shows.
type paletteAppCommand struct {
	id    string
	group string
	label string
	avail func(*App) bool
	run   func(*App)
}

// paletteRepo returns the active tab when a repository backend is open.
func paletteRepo(a *App) *workspaceTab {
	t := a.tab()
	if t == nil || t.remoteBackend() == nil {
		return nil
	}
	return t
}

// paletteHasTab gates the view verbs.
func paletteHasTab(a *App) bool { return a.tab() != nil }

// paletteHasCap gates a verb on the backend's capability bits.
func paletteHasCap(check func(git.RepoBackend) bool) func(*App) bool {
	return func(a *App) bool {
		t := paletteRepo(a)
		if t == nil {
			return false
		}
		b := t.remoteBackend()
		return b != nil && check(b)
	}
}

// paletteHasTip gates the compare verbs on having a commit to compare.
func paletteHasTip(a *App) bool {
	t := paletteRepo(a)
	if t == nil {
		return false
	}
	_, ok := t.tipRow()
	return ok
}

// paletteSetView switches the active tab to one view.
func paletteSetView(kind viewKind) func(*App) {
	return func(a *App) {
		t := a.tab()
		if t == nil {
			return
		}
		a.sidebarCollapsed = false
		t.viewSel = kind
		a.invalidate()
	}
}

// paletteSwitchBranch opens the branch picker from the palette.
func (a *App) paletteSwitchBranch() {
	t := a.tab()
	if t == nil {
		return
	}
	a.ensurePickerSignals()
	a.closePickers()
	a.branchPicker.open.Set(true)
	a.branchPicker.query.Set("")
	a.branchPicker.sel.Set(0)
	a.branchPicker.mode = ""
	a.branchPicker.renameFrom = ""
	a.branchPicker.compareFor, a.branchPicker.compareLabel = "", ""
	a.branchPicker.placeholder.Set("Switch or type to create a branch…")
	a.branchPicker.listScroll = *ui.NewScrollState()
	a.branchPicker.revealed.Set(-1)
	go t.loadBranches()
	go t.loadSync()
	go t.loadRefs()
	a.invalidate()
}

// paletteCompare opens the compare-base picker against HEAD.
func (a *App) paletteCompare() {
	t := paletteRepo(a)
	if t == nil {
		return
	}
	rev, label := "HEAD", "HEAD"
	if name := t.currentBranchName(); name != "" && !placeholderBranch(name) {
		rev, label = name, name
	}
	a.promptComparePicker(t, rev, label)
}

// paletteAppCommands is the app-level command catalog. Context gates keep
// repository verbs out of the welcome state and hide unsupported backend
// capabilities.
var paletteAppCommands = []paletteAppCommand{
	// View
	{id: "view_files", group: "View", label: "Show Files", avail: paletteHasTab, run: paletteSetView(viewFiles)},
	{id: "view_changes", group: "View", label: "Show Changes", avail: paletteHasTab, run: paletteSetView(viewChanges)},
	{id: "view_history", group: "View", label: "Show History", avail: paletteHasTab, run: paletteSetView(viewHistory)},
	{id: "view_graph", group: "View", label: "Show Graph", avail: paletteHasTab, run: paletteSetView(viewGraph)},
	{id: "view_stashes", group: "View", label: "Show Stashes", avail: paletteHasTab, run: paletteSetView(viewStashes)},
	{id: "view_diagnostics", group: "View", label: "Show Diagnostics", avail: paletteHasTab, run: paletteSetView(viewDiagnostics)},

	// Git
	{id: "git_switch_branch", group: "Git", label: "Switch branch", avail: paletteHasRepo, run: func(a *App) { a.paletteSwitchBranch() }},
	{id: "git_fetch", group: "Git", label: "Fetch", avail: paletteHasRepo, run: func(a *App) {
		if t := paletteRepo(a); t != nil {
			t.fetchRemote()
		}
	}},
	{id: "git_pull", group: "Git", label: "Pull", avail: paletteHasRepo, run: func(a *App) {
		if t := paletteRepo(a); t != nil {
			t.pullRemote()
		}
	}},
	{id: "git_push", group: "Git", label: "Push", avail: paletteHasRepo, run: func(a *App) {
		if t := paletteRepo(a); t != nil {
			t.pushRemote()
		}
	}},
	{id: "git_push_tags", group: "Git", label: "Push tags", avail: paletteHasCap(func(b git.RepoBackend) bool { return b.CanPushTags() }), run: func(a *App) {
		if t := paletteRepo(a); t != nil {
			t.pushTagsRemote()
		}
	}},
	{id: "git_manage_remotes", group: "Git", label: "Manage remotes…", avail: paletteHasCap(func(b git.RepoBackend) bool { return b.CanRemoteManage() }), run: func(a *App) {
		a.openRemotes()
	}},
	{id: "git_compare", group: "Git", label: "Compare with…", avail: paletteHasTip, run: func(a *App) { a.paletteCompare() }},
	{id: "git_compare_worktree", group: "Git", label: "Compare with Working Tree", avail: paletteHasTip, run: func(a *App) {
		if t := paletteRepo(a); t != nil {
			a.openCompare(t, "HEAD", "", "HEAD", i18n.T("Working Tree"))
		}
	}},

	// Stash
	{id: "stash_all", group: "Stash", label: "Stash all changes (including untracked)",
		avail: paletteHasCap(func(b git.RepoBackend) bool { return b.CanStashCreate() }),
		run: func(a *App) {
			if t := paletteRepo(a); t != nil {
				go t.stashAll()
			}
		}},
	{id: "stash_staged", group: "Stash", label: "Stash staged changes only",
		avail: paletteHasCap(func(b git.RepoBackend) bool { return b.CanStashCreate() && b.CanStashStagedOnly() }),
		run: func(a *App) {
			if t := paletteRepo(a); t != nil {
				go t.stashStaged()
			}
		}},
	{id: "stash_message", group: "Stash", label: "Stash with message…",
		avail: paletteHasCap(func(b git.RepoBackend) bool { return b.CanStashCreate() && b.CanStashMessage() }),
		run:   func(a *App) { a.openStashPrompt() }},
	{id: "stash_drop_all", group: "Stash", label: "Drop all stashes…",
		avail: func(a *App) bool {
			t := paletteRepo(a)
			return t != nil && t.remoteBackend().CanStashDrop() && len(t.stashesSnapshot()) > 0
		},
		run: func(a *App) { a.askDropAllStashes() }},

	// Terminal
	{id: "term_new_window", group: keymap.GroupTerminal, label: "New terminal window",
		run: func(a *App) { a.newTerminalWindow("") }},

	// Workspace
	{id: "repo_init", group: "Workspace", label: "Initialize repository…",
		avail: func(a *App) bool { return len(initKindsFn()) > 0 },
		run:   func(a *App) { a.openInitDialog() }},
	{id: "repo_clone", group: "Workspace", label: "Clone repository…",
		avail: func(a *App) bool { return len(cloneKindsFn()) > 0 },
		run:   func(a *App) { a.openCloneDialog() }},
}

// paletteHasRepo gates the repository verbs.
func paletteHasRepo(a *App) bool { return paletteRepo(a) != nil }

// ccIsCommandQuery reports the Command Center's command mode: a leading
// '>' switches the file list for the command list.
func ccIsCommandQuery(query string) bool {
	return strings.HasPrefix(query, ">")
}

// ccRecentMax caps the palette's recently used section.
const ccRecentMax = 5

// ccBuildCommandRows filters the command list for the text after the
// leading '>'. An empty query lists recently used commands first under
// their own section, then every command in catalog order; a query keeps
// the grouped order and matches the label or either spelling of the group.
func ccBuildCommandRows(cmds []paletteCommand, query string, recent []string) []ccRow {
	query = strings.TrimSpace(query)
	if query == "" {
		byID := make(map[string]paletteCommand, len(cmds))
		for _, c := range cmds {
			byID[c.id] = c
		}
		seen := map[string]bool{}
		rows := make([]ccRow, 0, len(cmds)+len(recent))
		for _, id := range recent {
			c, ok := byID[id]
			if !ok || seen[id] {
				continue
			}
			seen[id] = true
			rows = append(rows, ccCommandRow(c, "Recently used", nil))
		}
		for _, c := range cmds {
			if seen[c.id] {
				continue
			}
			rows = append(rows, ccCommandRow(c, c.group, nil))
		}
		return rows
	}
	rows := make([]ccRow, 0, len(cmds))
	scores := make([]int, 0, len(cmds))
	for _, c := range cmds {
		hits := fuzzyMatch(c.label, query)
		groupHits := fuzzyMatch(c.group, query)
		if groupHits == nil {
			groupHits = fuzzyMatch(i18n.T(c.group), query)
		}
		if hits == nil && groupHits == nil {
			continue
		}
		// A tight match near the start wins: "stash" lands on the stash
		// verbs before the scattered hits that greedy subsequence matching
		// also accepts. A group hit ranks just behind an equal label hit.
		score := int(^uint(0) >> 1)
		if hits != nil {
			score = paletteScore(hits)
		}
		if groupHits != nil {
			if gs := paletteScore(groupHits) + 1; gs < score {
				score = gs
			}
		}
		rows = append(rows, ccCommandRow(c, c.group, hits))
		scores = append(scores, score)
	}
	order := make([]int, len(rows))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		return scores[order[i]] < scores[order[j]]
	})
	sorted := make([]ccRow, len(rows))
	for i, oi := range order {
		sorted[i] = rows[oi]
	}
	return sorted
}

// paletteScore ranks one fuzzy hit set: tight spans near the start win.
func paletteScore(hits []int) int {
	return hits[0] + 8*(hits[len(hits)-1]-hits[0])
}

// ccCommandRow turns one command into the Command Center's row shape.
func ccCommandRow(c paletteCommand, group string, hits []int) ccRow {
	return ccRow{cmdID: c.id, name: c.label, group: group, key: c.key, hits: hits}
}

// noteRecentCommand moves id to the front of the session's recent list.
func (a *App) noteRecentCommand(id string) {
	if id == "" {
		return
	}
	out := []string{id}
	for _, prev := range a.commandCenter.recent {
		if prev != id && len(out) < ccRecentMax {
			out = append(out, prev)
		}
	}
	a.commandCenter.recent = out
}
