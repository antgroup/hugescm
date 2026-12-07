package crane

// termhistory.go persists the terminal's displays beside session.json, so
// a restart keeps every pane's scrollback, its colors and the cwd. The
// text is SGR-annotated: hard rows end lines, soft wraps join, and the vt
// grid's trailing blanks are already trimmed.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/antgroup/hugescm/internal/crane/term"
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
	Cwd     string `json:"cwd,omitempty"`
	Shell   string `json:"shell,omitempty"`
	History string `json:"history"`
	Styled  bool   `json:"styled,omitempty"`
}

// termHistoryRecord is the side file's JSON shape. Version 3 carries one
// record per pane; versions 1 and 2 carried a single shell's fields.
type termHistoryRecord struct {
	Version int              `json:"version"`
	Panes   []termPaneRecord `json:"panes,omitempty"`
	Cols    int              `json:"cols,omitempty"`
	Rows    int              `json:"rows,omitempty"`
	Cwd     string           `json:"cwd,omitempty"`
	Shell   string           `json:"shell,omitempty"`
	History string           `json:"history,omitempty"`
	Styled  bool             `json:"styled,omitempty"`
}

// termHistoryVersion is the record's schema version.
const termHistoryVersion = 3

// readTermHistory loads the first pane's saved display, for callers that
// still name one shell; a missing or broken file is a fresh terminal.
func readTermHistory() *term.History {
	hs := readTermHistories()
	if len(hs) == 0 {
		return nil
	}
	return hs[0]
}

// readTermHistories loads every pane's saved display in tree order.
func readTermHistories() []*term.History {
	path, err := termHistoryFile()
	if err != nil {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() > 50<<20 {
		return nil
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var rec termHistoryRecord
	if err := json.Unmarshal(body, &rec); err != nil {
		return nil
	}
	if rec.Version != 1 && rec.Version != 2 && rec.Version != termHistoryVersion {
		return nil
	}
	records := rec.Panes
	if rec.Version < termHistoryVersion {
		// Version 1 stored plain text; version 2 carries whitelisted SGR.
		records = []termPaneRecord{{
			Cols: rec.Cols, Rows: rec.Rows, Cwd: rec.Cwd, Shell: rec.Shell,
			History: rec.History, Styled: rec.Version >= 2 && rec.Styled,
		}}
	}
	out := make([]*term.History, 0, len(records))
	budget := termHistTotalBytes
	for _, p := range records {
		if len(out) >= termMaxPanes {
			break
		}
		if len(p.History) > budget {
			p.History = "" // keep the pane's slot and geometry
		}
		budget -= len(p.History)
		// A v3 file carries one record per pane, a placeholder included, so
		// tree order pairs exactly; older files held one real display only.
		h := historyFromRecord(p, rec.Version < termHistoryVersion)
		if h == nil && rec.Version >= termHistoryVersion {
			// A corrupt pane keeps its slot so later leaves still pair.
			h = &term.History{Cols: 80, Rows: 24}
		}
		if h != nil {
			out = append(out, h)
		}
	}
	if len(out) == 0 {
		return nil
	}
	debugLog("terminal history: %s: %d pane display(s), %d bytes", path, len(out), len(body))
	return out
}

// historyFromRecord validates one pane's record; a corrupt pane is left
// out rather than failing the whole file. strict drops a legacy record
// that carries neither text nor a cwd, which was the old "nothing to
// restore" rule; v3 keeps placeholders so leaf order survives.
func historyFromRecord(rec termPaneRecord, strict bool) *term.History {
	h := &term.History{Cols: rec.Cols, Rows: rec.Rows, Cwd: rec.Cwd, Shell: rec.Shell,
		Text: rec.History, Styled: rec.Styled}
	if h.Cols < 2 || h.Cols > 512 || h.Rows < 2 || h.Rows > 256 ||
		len(h.Text) > termHistTotalBytes {
		return nil
	}
	if strict && h.Text == "" && h.Cwd == "" {
		return nil
	}
	return h
}

// writeTermHistory writes one pane's display; the plural writer is what
// the app uses.
func writeTermHistory(h *term.History) error {
	if h == nil {
		return nil
	}
	return writeTermHistories([]*term.History{h})
}

// writeTermHistories writes every pane's display atomically, private like
// the session that names repositories. The payload budget is shared so
// the file stays bounded however many panes are open.
func writeTermHistories(hs []*term.History) error {
	if len(hs) == 0 {
		return nil
	}
	records := make([]termPaneRecord, 0, len(hs))
	budget := termHistTotalBytes
	for _, h := range hs {
		if h == nil || h.Cols < 2 || h.Cols > 512 || h.Rows < 2 || h.Rows > 256 {
			continue // a corrupted surface is not worth persisting
		}
		text := h.Text
		if len(text) > budget {
			text = "" // keep the cwd and geometry; drop the overflow text
		}
		budget -= len(text)
		records = append(records, termPaneRecord{
			Cols: h.Cols, Rows: h.Rows, Cwd: h.Cwd, Shell: h.Shell,
			History: text, Styled: h.Styled,
		})
	}
	if len(records) == 0 {
		return nil
	}
	path, err := termHistoryFile()
	if err != nil {
		return err
	}
	body, err := json.Marshal(termHistoryRecord{
		Version: termHistoryVersion,
		Panes:   records,
	})
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, body, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	debugLog("terminal history: wrote %d pane display(s), %d bytes to %s", len(records), len(body), path)
	return nil
}

// termHistorySnapshots reads every live pane's display in tree order.
// It runs on the frame, where the surfaces are safe to lock.
func (a *App) termHistorySnapshots() []*term.History {
	var out []*term.History
	for _, p := range termLeaves(a.termRoot) {
		if p.tv != nil {
			out = append(out, p.tv.History())
		}
	}
	return out
}

// termHistorySig folds every shell's revision into one value, so a write
// is scheduled only when some display moved.
func (a *App) termHistorySig() uint64 {
	const offset64, prime64 = 14695981039346656037, 1099511628211
	sig := uint64(offset64)
	for _, tv := range a.termTabs {
		if tv == nil || tv.Exited.Load() {
			continue
		}
		sig = (sig ^ tv.HistRev.Load()) * prime64
	}
	return sig ^ uint64(len(a.termTabs))
}

// trackTermHistory schedules a save once the displays settle. It runs on
// the frame, where the widgets' revisions are readable.
func (a *App) trackTermHistory() {
	if a.termRoot == nil {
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
		a.invalidate()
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
		a.invalidate()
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
