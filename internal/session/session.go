// Package session owns the persisted session schema and its bounds.
package session

import (
	"slices"
	"sort"
	"strings"
)

// Version is the current schema version written back to session.json.
const Version = 2

// Session bounds shared by the schema and the view model.
const (
	MaxTabs      = 32
	MaxOpenFiles = 24
	MaxOpenDirs  = 128
	MaxSidebar   = 360
	MinSidebar   = 240
	TopRepos     = 20
	// MaxHistoryFilter caps the persisted History search field.
	MaxHistoryFilter = 200
	// MaxSearchHistory caps the persisted workspace-search queries.
	MaxSearchHistory = 20
	// MaxDraftBytes caps one crash-recovery buffer; MaxDraftTotal caps
	// the whole file so a session write stays bounded.
	MaxDraftBytes = 2 << 20
	MaxDraftTotal = 8 << 20
	// MaxTermPanes bounds the terminal's split tree; MaxTermPaneDepth
	// bounds how many splits can nest before the clamp flattens them.
	MaxTermPanes     = 4
	MaxTermPaneDepth = 3
	// MaxTermRepos bounds the per-repository terminal trees kept in a
	// session.
	MaxTermRepos = 16
)

// TermPane is one node of the terminal's split tree: a split when Axis is
// set ("columns" side by side or "rows" stacked), a leaf otherwise.
type TermPane struct {
	Axis   string    `json:"axis,omitempty"`
	Ratio  float32   `json:"ratio,omitempty"` // the first child's percentage
	First  *TermPane `json:"first,omitempty"`
	Second *TermPane `json:"second,omitempty"`
	// Profile names the leaf's chosen terminal profile; empty uses the
	// effective default when the shell respawns.
	Profile string `json:"profile,omitempty"`
}

// TermTree is one repository's terminal layout.
type TermTree struct {
	Panes *TermPane `json:"panes,omitempty"`
	Focus int       `json:"focus,omitempty"`
}

// OpenFile is one persisted file tab.
type OpenFile struct {
	Kind string `json:"kind"`
	Path string `json:"path"`
	// External marks a path outside the repository (standard library,
	// module cache), opened read-only from disk.
	External bool `json:"external,omitempty"`
	// Group marks a group review tab (a whole comparison side); Path is
	// the file it currently shows and GroupPrefix a folder scope.
	Group       bool   `json:"group,omitempty"`
	GroupPrefix string `json:"groupPrefix,omitempty"`
	// Compare carries a compare tab's two revisions and picked file.
	Compare *CompareRefs `json:"compare,omitempty"`
	// Retired; old sessions may still carry it.
	Rev string `json:"rev,omitempty"`
	// The active reader's caret and vertical scroll, in DIPs. Only one
	// open file per record carries live state.
	CursorLine int     `json:"cursorLine,omitempty"`
	CursorCol  int     `json:"cursorCol,omitempty"`
	ScrollY    float32 `json:"scrollY,omitempty"`
	// Draft is unsaved buffer text a crash left behind; nil when clean.
	// DraftBase is the disk stamp the draft was edited from.
	Draft     *string `json:"draft,omitempty"`
	DraftBase string  `json:"draftBase,omitempty"`
}

// CompareRefs is a compare tab's persisted identity: the two revisions
// (Head empty names the working tree), their display labels and the
// picked file.
type CompareRefs struct {
	Base      string `json:"base"`
	Head      string `json:"head,omitempty"`
	BaseLabel string `json:"baseLabel,omitempty"`
	HeadLabel string `json:"headLabel,omitempty"`
	Selected  string `json:"selected,omitempty"`
}

// TabRecord is one workspace tab's persisted state.
type TabRecord struct {
	Path        string     `json:"path"`
	View        string     `json:"view"`
	SidebarW    float32    `json:"sidebarW"`
	CommitDraft string     `json:"commitDraft"`
	SelFile     string     `json:"selFile"`
	SelStaged   string     `json:"selStaged"`
	SelCommit   string     `json:"selCommit"`
	SelStash    string     `json:"selStash"`
	DiffStaged  bool       `json:"diffStaged"`
	FilesSel    string     `json:"filesSel"`
	OpenFiles   []OpenFile `json:"openFiles,omitempty"`
	ActiveFile  int        `json:"activeFile"`

	// Expanded directory sets for the Changes and Files trees.
	ChangesOpen []string `json:"changesOpen,omitempty"`
	FilesOpen   []string `json:"filesOpen,omitempty"`
	// ChangesFlat keeps the Changes list in its directory-group form;
	// ChangesSort picks path/name/status order inside a folder.
	ChangesFlat bool `json:"changesFlat,omitempty"`
	ChangesSort int  `json:"changesSort,omitempty"`

	// List scroll offsets, in DIPs.
	ChangesScroll float32 `json:"changesScroll,omitempty"`
	FilesScroll   float32 `json:"filesScroll,omitempty"`
	HistoryScroll float32 `json:"historyScroll,omitempty"`
	GraphScroll   float32 `json:"graphScroll,omitempty"`
	StashesScroll float32 `json:"stashesScroll,omitempty"`

	// HistoryFilter is the History/Graph search field as it stood.
	HistoryFilter string `json:"historyFilter,omitempty"`

	// Blame keeps the inline line annotation on for this tab.
	Blame bool `json:"blame,omitempty"`

	// FilesDraft is the Files reader's unsaved buffer, keyed by FilesSel;
	// FilesDraftBase is its disk stamp. Both nil when the reader is clean.
	FilesDraft     *string `json:"filesDraft,omitempty"`
	FilesDraftBase string  `json:"filesDraftBase,omitempty"`
}

// Data is the JSON shape of session.json.
type Data struct {
	Version     int     `json:"version"`
	View        string  `json:"view"`
	SidebarW    float32 `json:"sidebarW"`
	SelFile     string  `json:"selFile"`
	SelStaged   string  `json:"selStaged"`
	SelCommit   string  `json:"selCommit"`
	SelStash    string  `json:"selStash"`
	CommitDraft string  `json:"commitDraft"`
	DiffStaged  bool    `json:"diffStaged"`
	TermTabs    int     `json:"termTabs"`
	TermTab     int     `json:"termTab"`
	// TermPanes is the split tree; TermFocus is the focused leaf's index
	// in tree order. Both absent in legacy sessions. The active
	// repository's copy also rides TermRepos for repository-scoped
	// restoration; older readers use these.
	TermPanes *TermPane `json:"termPanes,omitempty"`
	TermFocus int       `json:"termFocus,omitempty"`
	// TermRepos keeps each visited repository's terminal layout, keyed by
	// repository root.
	TermRepos map[string]TermTree `json:"termRepos,omitempty"`
	TermOpen  bool                `json:"termOpen"`
	TermH     float32             `json:"termH"`
	// Folds apply only over an open terminal panel.
	TermCollapsed bool        `json:"termCollapsed"`
	TermZoomed    bool        `json:"termZoomed"`
	SideCollapsed bool        `json:"sideCollapsed"`
	Active        int         `json:"active"`
	Tabs          []TabRecord `json:"tabs"`
	RecentRepos   []string    `json:"recentRepos"`
	// SearchHistory is the workspace search's recent queries, newest
	// first.
	SearchHistory []string `json:"searchHistory,omitempty"`
}

// Options supplies the view names and defaults Clamp needs.
type Options struct {
	KnownViews     []string
	DefaultView    string
	DefaultSidebar float32
	MinSidebar     float32
	MaxSidebar     float32
	TermMin        float32
}

// KnownKind reports whether the persisted tab kind is valid.
func KnownKind(name string) bool {
	switch name {
	case "code", "diff", "preview", "compare":
		return true
	}
	return false
}

// ClampActiveFile keeps the active index inside the kept set.
func ClampActiveFile(i, n int) int {
	if i < 0 || i >= n {
		return -1
	}
	return i
}

// Clamp fixes a parsed session's values to safe ranges.
func Clamp(d Data, o Options) Data {
	if d.Version <= 0 {
		d.Version = Version
	}
	if d.View != "" && !contains(o.KnownViews, d.View) {
		d.View = o.DefaultView
	}
	if d.SidebarW == 0 {
		d.SidebarW = o.DefaultSidebar
	}
	d.SidebarW = max(o.MinSidebar, min(o.MaxSidebar, d.SidebarW))
	if d.TermH != 0 {
		d.TermH = max(o.TermMin, d.TermH)
	}
	if !d.TermOpen {
		d.TermCollapsed, d.TermZoomed = false, false
	}
	if d.Active < 0 {
		d.Active = 0
	}
	seenTab := make(map[string]bool, len(d.Tabs))
	var tabs []TabRecord
	draftBytes := 0
	for _, rec := range d.Tabs {
		if rec.Path == "" || seenTab[rec.Path] {
			continue
		}
		if len(tabs) == MaxTabs {
			break
		}
		seenTab[rec.Path] = true
		if rec.SidebarW != 0 {
			rec.SidebarW = max(o.MinSidebar, min(o.MaxSidebar, rec.SidebarW))
		}
		seenOpen := make(map[string]bool, len(rec.OpenFiles))
		var opens []OpenFile
		for _, f := range rec.OpenFiles {
			if !KnownKind(f.Kind) || f.Path == "" || seenOpen[f.Kind+"\x00"+f.Path] {
				continue
			}
			if f.Rev != "" {
				continue
			}
			if len(opens) == MaxOpenFiles {
				break
			}
			seenOpen[f.Kind+"\x00"+f.Path] = true
			draft := f.Draft
			if draft != nil {
				// Only code tabs carry a draft, and the whole session
				// stays bounded; a dropped draft is still on disk.
				if f.Kind != "code" || len(*draft) > MaxDraftBytes ||
					draftBytes+len(*draft) > MaxDraftTotal {
					draft = nil
				} else {
					draftBytes += len(*draft)
				}
			}
			base := f.DraftBase
			if draft == nil {
				base = ""
			}
			var cmp *CompareRefs
			if f.Kind == "compare" {
				if f.Compare == nil || f.Compare.Base == "" {
					continue
				}
				c := *f.Compare
				c.Base = clampText(c.Base, 512)
				c.Head = clampText(c.Head, 512)
				c.BaseLabel = clampText(c.BaseLabel, 256)
				c.HeadLabel = clampText(c.HeadLabel, 256)
				c.Selected = clampText(c.Selected, 1024)
				cmp = &c
			}
			opens = append(opens, OpenFile{
				Kind:        f.Kind,
				Path:        f.Path,
				External:    f.External,
				Group:       f.Group,
				GroupPrefix: f.GroupPrefix,
				Compare:     cmp,
				CursorLine:  max(0, f.CursorLine),
				CursorCol:   max(0, f.CursorCol),
				ScrollY:     max(0, f.ScrollY),
				Draft:       draft,
				DraftBase:   base,
			})
		}
		rec.OpenFiles = opens
		if rec.FilesDraft != nil {
			if rec.FilesSel == "" || len(*rec.FilesDraft) > MaxDraftBytes ||
				draftBytes+len(*rec.FilesDraft) > MaxDraftTotal {
				rec.FilesDraft = nil
				rec.FilesDraftBase = ""
			}
		}
		rec.ActiveFile = ClampActiveFile(rec.ActiveFile, len(opens))
		rec.ChangesOpen = normalizeDirs(rec.ChangesOpen)
		rec.FilesOpen = normalizeDirs(rec.FilesOpen)
		rec.ChangesScroll = max(0, rec.ChangesScroll)
		rec.FilesScroll = max(0, rec.FilesScroll)
		rec.HistoryScroll = max(0, rec.HistoryScroll)
		rec.GraphScroll = max(0, rec.GraphScroll)
		rec.StashesScroll = max(0, rec.StashesScroll)
		rec.HistoryFilter = clampText(rec.HistoryFilter, MaxHistoryFilter)
		if rec.ChangesSort < 0 || rec.ChangesSort > 2 {
			rec.ChangesSort = 0
		}
		tabs = append(tabs, rec)
	}
	d.Tabs = tabs
	if d.Active >= len(d.Tabs) {
		d.Active = len(d.Tabs) - 1
	}
	if d.Active < 0 {
		d.Active = 0
	}
	d.TermTabs = max(0, min(MaxTabs, d.TermTabs))
	if d.TermTabs > 0 {
		d.TermTab = max(0, min(d.TermTabs-1, d.TermTab))
	} else {
		d.TermTab = 0
	}
	leaves := 0
	d.TermPanes = clampTermPane(d.TermPanes, 0, &leaves)
	if d.TermPanes == nil || leaves == 0 {
		d.TermPanes, d.TermFocus = nil, 0
	} else {
		d.TermFocus = max(0, min(leaves-1, d.TermFocus))
	}
	if len(d.TermRepos) > MaxTermRepos {
		roots := make([]string, 0, len(d.TermRepos))
		for root := range d.TermRepos {
			roots = append(roots, root)
		}
		sort.Strings(roots)
		// The window's own repository outranks the alphabetical cut.
		preferred := ""
		if len(d.Tabs) > 0 {
			preferred = d.Tabs[0].Path
		}
		ordered := make([]string, 0, len(roots))
		if _, ok := d.TermRepos[preferred]; ok {
			ordered = append(ordered, preferred)
		}
		for _, root := range roots {
			if root != preferred {
				ordered = append(ordered, root)
			}
		}
		kept := make(map[string]TermTree, MaxTermRepos)
		for _, root := range ordered[:MaxTermRepos] {
			kept[root] = d.TermRepos[root]
		}
		d.TermRepos = kept
	}
	for root, tree := range d.TermRepos {
		repoLeaves := 0
		panes := clampTermPane(tree.Panes, 0, &repoLeaves)
		if panes == nil || repoLeaves == 0 {
			delete(d.TermRepos, root)
			continue
		}
		d.TermRepos[root] = TermTree{Panes: panes, Focus: max(0, min(repoLeaves-1, tree.Focus))}
	}
	if len(d.TermRepos) == 0 {
		d.TermRepos = nil
	}
	seen := make(map[string]bool, len(d.RecentRepos))
	var repos []string
	for _, r := range d.RecentRepos {
		if r == "" || seen[r] {
			continue
		}
		if len(repos) == TopRepos {
			break
		}
		seen[r] = true
		repos = append(repos, r)
	}
	d.RecentRepos = repos
	seenQuery := make(map[string]bool, len(d.SearchHistory))
	var queries []string
	for _, q := range d.SearchHistory {
		q = clampText(strings.TrimSpace(q), MaxHistoryFilter)
		if q == "" || seenQuery[q] {
			continue
		}
		if len(queries) == MaxSearchHistory {
			break
		}
		seenQuery[q] = true
		queries = append(queries, q)
	}
	d.SearchHistory = queries
	return d
}

// clampTermPane sanitizes a split tree: unknown axes become leaves,
// missing children collapse, ratios come back into 10–90%, nesting flattens
// past MaxTermPaneDepth and leaves past MaxTermPanes drop in tree order.
// leaves counts the leaves kept so far.
func clampTermPane(p *TermPane, depth int, leaves *int) *TermPane {
	if p == nil {
		return nil
	}
	split := (p.Axis == "columns" || p.Axis == "rows") && depth < MaxTermPaneDepth
	if !split {
		if *leaves >= MaxTermPanes {
			return nil
		}
		*leaves++
		return &TermPane{}
	}
	first := clampTermPane(p.First, depth+1, leaves)
	second := clampTermPane(p.Second, depth+1, leaves)
	switch {
	case first == nil:
		return second
	case second == nil:
		return first
	}
	ratio := p.Ratio
	if ratio < 10 || ratio > 90 || ratio != ratio { // NaN
		ratio = 50
	}
	return &TermPane{Axis: p.Axis, Ratio: ratio, First: first, Second: second}
}

// clampText trims a persisted free-text field and cuts it to n runes.
func clampText(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
	}
	return s
}

func contains(list []string, want string) bool {
	return slices.Contains(list, want)
}

// normalizeDirs dedupes, bounds and sorts an expanded-directory set.
func normalizeDirs(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, min(len(in), MaxOpenDirs))
	for _, d := range in {
		if d == "" || seen[d] {
			continue
		}
		if len(out) == MaxOpenDirs {
			break
		}
		seen[d] = true
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}
