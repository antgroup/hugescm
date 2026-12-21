package serow

// termformsession.go persists the --terminal window's sessions when the
// remember_sessions preference is on: each tab's label, its split tree
// (floating cards folded back into the tree by their dock placement) and
// the pane displays, in terminal-session.json beside session.json. The
// workbench's own session file stays untouched.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/antgroup/hugescm/internal/serow/fsutil"
	"github.com/antgroup/hugescm/internal/serow/term"
	"github.com/antgroup/hugescm/internal/session"
)

const (
	termFormSessionVersion = 1
	termFormMaxTabs        = 16
)

type termFormSessionRecord struct {
	Version int                 `json:"version"`
	Active  int                 `json:"active"`
	Tabs    []termFormTabRecord `json:"tabs,omitempty"`
}

type termFormTabRecord struct {
	Label     string            `json:"label,omitempty"`
	Name      string            `json:"name,omitempty"`
	Panes     *session.TermPane `json:"panes,omitempty"`
	Focus     int               `json:"focus,omitempty"`
	Histories []termPaneRecord  `json:"histories,omitempty"`
}

// termFormSessionPath returns terminal-session.json beside session.json.
func termFormSessionPath() (string, error) {
	p, err := sessionFile()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(p), "terminal-session.json"), nil
}

// mergeTermFloatSession folds one float card's session tree onto root by
// the card's dock placement, matching dockTermFloatNow.
func mergeTermFloatSession(root *session.TermPane, f *termFloat) *session.TermPane {
	if f == nil || f.root == nil {
		return root
	}
	ft := termPaneToSession(f.root)
	if ft == nil {
		return root
	}
	if root == nil {
		return ft
	}
	axis := f.dockAxis
	if axis != termAxisCols && axis != termAxisRows {
		axis = termAxisCols
	}
	ratio := f.dockRatio
	if ratio <= 0 || ratio >= 100 {
		ratio = 50
	}
	node := &session.TermPane{Axis: "columns", Ratio: ratio}
	if axis == termAxisRows {
		node.Axis = "rows"
	}
	if f.dockFirst {
		node.First, node.Second = ft, root
	} else {
		node.First, node.Second = root, ft
	}
	return node
}

// mergedTermFloatLeaves folds the tab's floats into the tiled tree in
// the same order dockTermFloatNow would, returning the leaf order that
// pairs with the session tree for displays.
func mergedTermFloatLeaves(root *termPane, floats []*termFloat) ([]*termPane, *session.TermPane) {
	order := persistentTermLeaves(root)
	tree := termPaneToSession(root)
	for _, f := range floats {
		if f == nil || f.root == nil {
			continue
		}
		fl := persistentTermLeaves(f.root)
		if len(fl) == 0 {
			continue
		}
		if f.dockFirst {
			order = append(append([]*termPane(nil), fl...), order...)
		} else {
			order = append(order, fl...)
		}
		tree = mergeTermFloatSession(tree, f)
	}
	return order, tree
}

// paneHistory reads one leaf's display, current or parked.
func paneHistory(p *termPane) *term.History {
	if p == nil {
		return nil
	}
	if p.tv != nil {
		return p.tv.History()
	}
	return p.history
}

// encodeTermPaneHistory renders displays one record per leaf so the
// tree-order pairing survives, charging a shared payload budget.
func encodeTermPaneHistory(hs []*term.History, budget *int) []termPaneRecord {
	out := make([]termPaneRecord, 0, len(hs))
	for _, h := range hs {
		rec := termPaneRecord{Cols: 80, Rows: 24}
		if h != nil && h.Cols >= 2 && h.Cols <= 512 && h.Rows >= 2 && h.Rows <= 256 {
			rec.Cols, rec.Rows = h.Cols, h.Rows
			rec.CWD, rec.Shell, rec.Styled = h.CWD, h.Shell, h.Styled
			text := h.Text
			if budget != nil {
				if len(text) > *budget {
					text = ""
				}
				*budget -= len(text)
			}
			rec.History = text
		}
		out = append(out, rec)
	}
	return out
}

// decodeTermPaneHistory parses one tab's saved displays in leaf order.
func decodeTermPaneHistory(records []termPaneRecord, budget *int) []*term.History {
	out := make([]*term.History, 0, len(records))
	for _, rec := range records {
		if budget != nil {
			if len(rec.History) > *budget {
				rec.History = ""
			}
			*budget -= len(rec.History)
		}
		h := historyFromRecord(rec, false)
		if h == nil {
			h = &term.History{Cols: 80, Rows: 24}
		}
		out = append(out, h)
	}
	return out
}

// termFormSnapshot captures every terminal form tab, with floats folded
// into its session tree.
func (a *App) termFormSnapshot() termFormSessionRecord {
	rec := termFormSessionRecord{Version: termFormSessionVersion}
	budget := termHistTotalBytes
	type tabSnap struct {
		label  string
		name   string
		root   *termPane
		focus  *termPane
		floats []*termFloat
	}
	snaps := make([]tabSnap, 0, len(a.termTabSet))
	for i, st := range a.termTabSet {
		if i >= termFormMaxTabs || st == nil {
			break
		}
		s := tabSnap{label: st.label, name: st.name, root: st.root, focus: st.focus, floats: st.floats}
		if i == a.termTabActive {
			s.root, s.focus, s.floats = a.termRoot, a.termFocus, a.termFloats
		}
		snaps = append(snaps, s)
	}
	for _, s := range snaps {
		order, tree := mergedTermFloatLeaves(s.root, s.floats)
		t := termFormTabRecord{Label: s.label, Name: s.name, Panes: tree}
		if len(order) > 0 {
			hs := make([]*term.History, 0, len(order))
			for _, p := range order {
				hs = append(hs, paneHistory(p))
			}
			t.Histories = encodeTermPaneHistory(hs, &budget)
			t.Focus = termLeafOrderIndex(order, s.focus)
		}
		rec.Tabs = append(rec.Tabs, t)
	}
	if len(rec.Tabs) == 0 {
		rec.Active = 0
		return rec
	}
	rec.Active = max(0, min(a.termTabActive, len(rec.Tabs)-1))
	return rec
}

// termLeafOrderIndex finds target's place in a merged leaf order.
func termLeafOrderIndex(order []*termPane, target *termPane) int {
	if target == nil {
		return 0
	}
	for i, p := range order {
		if p == target {
			return i
		}
	}
	return 0
}

// saveTermFormSession writes the terminal form's sessions.
func (a *App) saveTermFormSession() {
	rec := a.termFormSnapshot()
	body, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		debugLog("terminal session: snapshot: %v", err)
		return
	}
	path, err := termFormSessionPath()
	if err != nil {
		return
	}
	if err := fsutil.WriteFileAtomic(path, append(body, '\n'), 0o600); err != nil {
		debugLog("terminal session: write: %v", err)
	}
}

// assignRestoredTermIDs gives every restored tree node a fresh pane id
// so the pane keys stay unique across the tree.
func (a *App) assignRestoredTermIDs(p *termPane) {
	if p == nil {
		return
	}
	if p.id == 0 {
		p.id = a.nextTermPaneID()
	}
	if p.axis != termAxisLeaf {
		a.assignRestoredTermIDs(p.first)
		a.assignRestoredTermIDs(p.second)
	}
}

// termTabLabelSeq reads the highest "Terminal N" number in the labels so
// a new tab never duplicates one.
func termTabLabelSeq(tabs []*termTabState) int {
	seq := len(tabs)
	for _, st := range tabs {
		if st == nil {
			continue
		}
		if n, err := strconv.Atoi(strings.TrimPrefix(st.label, "Terminal ")); err == nil && n > seq {
			seq = n
		}
	}
	return seq
}

// loadTermFormSession restores the saved terminal form sessions; false
// leaves the caller to open a fresh single tab.
func (a *App) loadTermFormSession() bool {
	path, err := termFormSessionPath()
	if err != nil {
		return false
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() > 50<<20 {
		return false
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var rec termFormSessionRecord
	if err := json.Unmarshal(body, &rec); err != nil || rec.Version != termFormSessionVersion {
		return false
	}
	if len(rec.Tabs) == 0 {
		return false
	}
	tabs := make([]*termTabState, 0, min(len(rec.Tabs), termFormMaxTabs))
	budget := termHistTotalBytes
	for i, tr := range rec.Tabs {
		if len(tabs) >= termFormMaxTabs {
			break
		}
		label := strings.TrimSpace(tr.Label)
		if label == "" {
			label = fmt.Sprintf("Terminal %d", i+1)
		}
		name := shortTabTitle(strings.TrimSpace(tr.Name))
		clamped := clampSession(session.Data{TermPanes: tr.Panes, TermFocus: tr.Focus})
		root := termPaneFromSession(clamped.TermPanes)
		if root == nil {
			root = &termPane{axis: termAxisLeaf}
		}
		a.assignRestoredTermIDs(root)
		leaves := termLeaves(root)
		histories := decodeTermPaneHistory(tr.Histories, &budget)
		for j, p := range leaves {
			if j < len(histories) {
				p.history = histories[j]
			}
		}
		focus := termPaneAt(root, clamped.TermFocus)
		if focus == nil {
			focus = leaves[0]
		}
		tabs = append(tabs, &termTabState{label: label, name: name, root: root, focus: focus})
	}
	if len(tabs) == 0 {
		return false
	}
	a.termTabSet = tabs
	a.termTabActive = max(0, min(rec.Active, len(tabs)-1))
	a.termTabSeq = termTabLabelSeq(tabs)
	st := tabs[a.termTabActive]
	a.termRoot, a.termFocus, a.termView, a.termFloats, a.termPaneZoom = st.root, st.focus, st.view, st.floats, st.zoom
	return true
}
