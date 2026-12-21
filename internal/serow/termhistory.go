package serow

// termhistory.go persists the terminal's displays beside session.json, so
// a restart keeps every pane's scrollback, its colors and the cwd. The
// text is SGR-annotated: hard rows end lines, soft wraps join, and the vt
// grid's trailing blanks are already trimmed.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/antgroup/hugescm/internal/serow/fsutil"
	"github.com/antgroup/hugescm/internal/serow/term"
	"github.com/antgroup/hugescm/internal/session"
)

// termHistSaveDelay is the quiet beat after output before the history is
// written; a crash costs at most the last burst. termHistMaxAge forces a
// save under output that never pauses, so a long build still checkpoints.
const (
	termHistSaveDelay = 800 * time.Millisecond
	termHistMaxAge    = 15 * time.Second
)

// termHistTotalBytes bounds every pane's replay payload together, so a
// four-pane session stays the size of one shell's old record.
const termHistTotalBytes = 8 << 20

// termHistoryFile returns the side file next to session.json.
var termHistoryFile = func() (string, error) {
	p, err := sessionFile()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(p), "terminal-history.json"), nil
}

// termPaneRecord is one pane's saved display.
type termPaneRecord struct {
	Cols    int    `json:"cols"`
	Rows    int    `json:"rows"`
	CWD     string `json:"cwd,omitempty"`
	Shell   string `json:"shell,omitempty"`
	History string `json:"history"`
	Styled  bool   `json:"styled,omitempty"`
}

// termHistoryRecord is the side file's JSON shape. Version 4 keys one
// pane list per repository; version 3 carried one list for the session's
// repository, and versions 1 and 2 carried a single shell's fields.
type termHistoryRecord struct {
	Version int                         `json:"version"`
	Repos   map[string][]termPaneRecord `json:"repos,omitempty"`
	Panes   []termPaneRecord            `json:"panes,omitempty"`
	Cols    int                         `json:"cols,omitempty"`
	Rows    int                         `json:"rows,omitempty"`
	CWD     string                      `json:"cwd,omitempty"`
	Shell   string                      `json:"shell,omitempty"`
	History string                      `json:"history,omitempty"`
	Styled  bool                        `json:"styled,omitempty"`
}

// termHistoryVersion is the record's schema version.
const termHistoryVersion = 4

// termHistorySet is the decoded side file: pane displays keyed by
// repository root. Legacy files (v1–v3) carry one list without a key;
// it belongs to the session's repository.
type termHistorySet struct {
	Repos  map[string][]*term.History
	Legacy []*term.History
}

// repo returns the displays saved for one repository.
func (s termHistorySet) repo(root string) []*term.History {
	return s.Repos[root]
}

// readTermHistories loads every repository's saved pane displays in tree
// order.
func readTermHistories() termHistorySet {
	path, err := termHistoryFile()
	if err != nil {
		return termHistorySet{}
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() > 50<<20 {
		return termHistorySet{}
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return termHistorySet{}
	}
	var rec termHistoryRecord
	if err := json.Unmarshal(body, &rec); err != nil {
		return termHistorySet{}
	}
	switch rec.Version {
	case 1, 2, 3:
		records := rec.Panes
		if rec.Version < 3 {
			// Version 1 stored plain text; version 2 carries whitelisted SGR.
			records = []termPaneRecord{{
				Cols: rec.Cols, Rows: rec.Rows, CWD: rec.CWD, Shell: rec.Shell,
				History: rec.History, Styled: rec.Version >= 2 && rec.Styled,
			}}
		}
		hs := decodePaneRecords(records, rec.Version < 3, nil)
		if len(hs) == 0 {
			return termHistorySet{}
		}
		debugLog("terminal history: %s: %d legacy pane display(s), %d bytes", path, len(hs), len(body))
		return termHistorySet{Legacy: hs}
	case termHistoryVersion:
		out := make(map[string][]*term.History, len(rec.Repos))
		budget := termHistTotalBytes
		roots := make([]string, 0, len(rec.Repos))
		for root := range rec.Repos {
			roots = append(roots, root)
		}
		sort.Strings(roots)
		for _, root := range roots {
			if len(out) >= session.MaxTermRepos {
				break
			}
			hs := decodePaneRecords(rec.Repos[root], false, &budget)
			if len(hs) > 0 {
				out[root] = hs
			}
		}
		if len(out) == 0 {
			return termHistorySet{}
		}
		debugLog("terminal history: %s: %d repo(s), %d bytes", path, len(out), len(body))
		return termHistorySet{Repos: out}
	default:
		return termHistorySet{}
	}
}

// decodePaneRecords turns one repository's pane records into histories,
// charging the shared payload budget. A corrupt pane keeps its slot so
// later leaves still pair; strict drops a legacy record with neither text
// nor cwd, which was the old "nothing to restore" rule.
func decodePaneRecords(records []termPaneRecord, strict bool, budget *int) []*term.History {
	out := make([]*term.History, 0, len(records))
	for _, p := range records {
		if len(out) >= termMaxPanes {
			break
		}
		if budget != nil {
			if len(p.History) > *budget {
				p.History = "" // keep the pane's slot and geometry
			}
			*budget -= len(p.History)
		} else if len(p.History) > termHistTotalBytes {
			p.History = ""
		}
		h := historyFromRecord(p, strict)
		if h == nil && !strict {
			// A corrupt pane keeps its slot so later leaves still pair.
			h = &term.History{Cols: 80, Rows: 24}
		}
		if h != nil {
			out = append(out, h)
		}
	}
	return out
}

// historyFromRecord validates one pane's record; a corrupt pane is left
// out rather than failing the whole file. strict drops a legacy record
// that carries neither text nor a cwd, which was the old "nothing to
// restore" rule; v3 keeps placeholders so leaf order survives.
func historyFromRecord(rec termPaneRecord, strict bool) *term.History {
	h := &term.History{Cols: rec.Cols, Rows: rec.Rows, CWD: rec.CWD, Shell: rec.Shell,
		Text: rec.History, Styled: rec.Styled}
	if h.Cols < 2 || h.Cols > 512 || h.Rows < 2 || h.Rows > 256 ||
		len(h.Text) > termHistTotalBytes {
		return nil
	}
	if strict && h.Text == "" && h.CWD == "" {
		return nil
	}
	return h
}

// writeTermHistories writes each repository's pane displays atomically,
// private like the session that names repositories. The payload budget is
// shared so the file stays bounded however many repositories are visited.
func writeTermHistories(repos map[string][]*term.History) error {
	if len(repos) == 0 {
		return nil
	}
	roots := make([]string, 0, len(repos))
	for root := range repos {
		roots = append(roots, root)
	}
	sort.Strings(roots)
	rec := termHistoryRecord{Version: termHistoryVersion, Repos: make(map[string][]termPaneRecord, len(roots))}
	budget := termHistTotalBytes
	for _, root := range roots {
		records := make([]termPaneRecord, 0, len(repos[root]))
		for _, h := range repos[root] {
			if h == nil || h.Cols < 2 || h.Cols > 512 || h.Rows < 2 || h.Rows > 256 {
				continue // a corrupted surface is not worth persisting
			}
			text := h.Text
			if len(text) > budget {
				text = "" // keep the cwd and geometry; drop the overflow text
			}
			budget -= len(text)
			records = append(records, termPaneRecord{
				Cols: h.Cols, Rows: h.Rows, CWD: h.CWD, Shell: h.Shell,
				History: text, Styled: h.Styled,
			})
		}
		if len(records) > 0 {
			rec.Repos[root] = records
		}
	}
	if len(rec.Repos) == 0 {
		return nil
	}
	path, err := termHistoryFile()
	if err != nil {
		return err
	}
	body, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(path, body, 0o600); err != nil {
		return err
	}
	debugLog("terminal history: wrote %d repo(s), %d bytes to %s", len(rec.Repos), len(body), path)
	return nil
}

// termHistorySnapshots reads every live repository tree's display, keyed
// by repository root. It runs on the frame, where the surfaces are safe to
// lock.
func (a *App) termHistorySnapshots() map[string][]*term.History {
	out := make(map[string][]*term.History, len(a.termRepos)+1)
	active := a.repoRoot()
	if order, tree := mergedTermFloatLeaves(a.termRoot, a.termFloats); tree != nil {
		out[active] = termHistoryForLeaves(order)
	} else if len(a.pendingTermHistories) > 0 {
		// Displays restored without a tree still need their save.
		out[active] = a.pendingTermHistories
	}
	for root, st := range a.termRepos {
		if _, ok := out[root]; ok || st == nil {
			continue
		}
		if order, tree := mergedTermFloatLeaves(st.root, st.floats); tree != nil {
			out[root] = termHistoryForLeaves(order)
		}
	}
	return out
}

// termHistoryForLeaves snapshots one leaf order's displays, keeping a
// placeholder for a leaf that has not spawned yet.
func termHistoryForLeaves(leaves []*termPane) []*term.History {
	if len(leaves) == 0 {
		return nil
	}
	out := make([]*term.History, 0, len(leaves))
	for _, p := range leaves {
		h := paneHistory(p)
		if h == nil {
			h = &term.History{Cols: 80, Rows: 24}
		}
		out = append(out, h)
	}
	return out
}

// treeHistorySnapshots reads one tree's panes in tree order. A leaf that
// has not spawned yet still occupies its slot: its parked display is
// reused, or an empty placeholder keeps later leaves paired.
func treeHistorySnapshots(root *termPane) []*term.History {
	return termHistoryForLeaves(persistentTermLeaves(root))
}

// termHistorySig folds every shell's revision into one value, so a write
// is scheduled only when some display moved.
func (a *App) termHistorySig() uint64 {
	const offset64, prime64 = 14695981039346656037, 1099511628211
	sig := uint64(offset64)
	for _, tv := range a.termTabs {
		if tv == nil || tv.Exited.Load() || tv.KeepOutput {
			continue
		}
		sig = (sig ^ tv.HistRev.Load()) * prime64
	}
	return sig ^ uint64(len(a.termTabs))
}

// trackTermHistory schedules a save once the displays settle. It runs on
// the frame, where the widgets' revisions are readable.
func (a *App) trackTermHistory() {
	if a.termRoot == nil && len(a.termRepos) == 0 && len(a.termFloats) == 0 {
		return
	}
	sig := a.termHistorySig()
	a.mu.Lock()
	defer a.mu.Unlock()
	if sig == a.termHistRev || a.termHistWriting {
		return
	}
	a.termHistRev = sig
	if time.Since(a.termHistSaved) >= termHistMaxAge {
		// Output that never pauses still checkpoints on this frame.
		a.termHistDue = true
		return
	}
	if a.termHistTimer != nil {
		a.termHistTimer.Stop()
	}
	a.termHistTimer = time.AfterFunc(termHistSaveDelay, func() {
		a.mu.Lock()
		a.termHistDue = true
		a.mu.Unlock()
		// Wake a frame, not a page rebuild: the frame's history flush
		// writes the display, and no hover animation restarts.
		a.wake()
	})
}

// flushTermHistoryTick snapshots the due displays on the frame and writes
// them off it. A sealed app (quitting) leaves the final write to
// flushSession.
func (a *App) flushTermHistoryTick() {
	a.mu.Lock()
	due, writing := a.termHistDue, a.termHistWriting
	if due && !writing {
		a.termHistDue, a.termHistWriting = false, true
	}
	a.mu.Unlock()
	if !due || writing {
		return
	}
	hs := a.termHistorySnapshots()
	go func() {
		a.termHistWriteMu.Lock()
		defer a.termHistWriteMu.Unlock()
		a.mu.Lock()
		sealed := a.sealed
		a.mu.Unlock()
		if !sealed {
			_ = writeTermHistories(hs)
		}
		a.mu.Lock()
		a.termHistWriting = false
		if !sealed {
			a.termHistSaved = time.Now()
		}
		a.mu.Unlock()
		// The write changes nothing on screen: no rebuild follows it.
	}()
}

// flushTermHistoryNow writes the displays synchronously as the window
// closes; it follows any in-flight tick write so the newest text wins.
func (a *App) flushTermHistoryNow() {
	hs := a.termHistorySnapshots()
	if len(hs) == 0 {
		return
	}
	a.termHistWriteMu.Lock()
	defer a.termHistWriteMu.Unlock()
	_ = writeTermHistories(hs)
	a.mu.Lock()
	a.termHistSaved = time.Now()
	a.mu.Unlock()
}
