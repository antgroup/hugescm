package crane

// termhistory.go persists the terminal's display beside session.json, so
// a restart keeps the scrollback, its colors and the cwd. The text is
// SGR-annotated: hard rows end lines, soft wraps join, and the vt grid's
// trailing blanks are already trimmed.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// termHistSaveDelay is the quiet beat after output before the history is
// written; a crash costs at most the last burst. termHistMaxAge forces a
// save under output that never pauses, so a long build still checkpoints.
const (
	termHistSaveDelay = 800 * time.Millisecond
	termHistMaxAge    = 15 * time.Second
)

// termHistoryFile returns the side file next to session.json.
var termHistoryFile = func() (string, error) {
	p, err := sessionFile()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(p), "terminal-history.json"), nil
}

// termHistoryRecord is the side file's JSON shape.
type termHistoryRecord struct {
	Version int    `json:"version"`
	Cols    int    `json:"cols"`
	Rows    int    `json:"rows"`
	Cwd     string `json:"cwd,omitempty"`
	Shell   string `json:"shell,omitempty"`
	History string `json:"history"`
	Styled  bool   `json:"styled,omitempty"`
}

// termHistoryVersion is the record's schema version.
const termHistoryVersion = 2

// readTermHistory loads the saved display; a missing or broken file is a
// fresh terminal, not an error to show.
func readTermHistory() *History {
	path, err := termHistoryFile()
	if err != nil {
		return nil
	}
	if info, err := os.Stat(path); err != nil || info.Size() > 50<<20 {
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
	if rec.Version != 1 && rec.Version != termHistoryVersion {
		return nil
	}
	// Version 1 stored plain text; version 2 carries whitelisted SGR.
	styled := rec.Version >= 2 && rec.Styled
	h := &History{Cols: rec.Cols, Rows: rec.Rows, Cwd: rec.Cwd, Shell: rec.Shell, Text: rec.History, Styled: styled}
	if h.Cols < 2 || h.Cols > 512 || h.Rows < 2 || h.Rows > 256 ||
		len(h.Text) > 8<<20 || (h.Text == "" && h.Cwd == "") {
		return nil
	}
	return h
}

// writeTermHistory writes the display atomically, private like the
// session that names repositories.
func writeTermHistory(h *History) error {
	if h == nil {
		return nil
	}
	if h.Cols < 2 || h.Cols > 512 || h.Rows < 2 || h.Rows > 256 || len(h.Text) > 8<<20 {
		return nil // a corrupted surface is not worth persisting
	}
	path, err := termHistoryFile()
	if err != nil {
		return err
	}
	body, err := json.Marshal(termHistoryRecord{
		Version: termHistoryVersion,
		Cols:    h.Cols, Rows: h.Rows,
		Cwd: h.Cwd, Shell: h.Shell, History: h.Text, Styled: h.Styled,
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
	return os.Rename(tmp, path)
}

// trackTermHistory schedules a save once the display's output settles.
// It runs on the frame, where the widget's revision is readable.
func (a *App) trackTermHistory() {
	tv := a.termView
	if tv == nil || tv.Exited.Load() {
		return
	}
	rev := tv.HistRev.Load()
	a.mu.Lock()
	defer a.mu.Unlock()
	if rev == a.termHistRev || a.termHistWriting {
		return
	}
	a.termHistRev = rev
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

// flushTermHistoryTick snapshots a due display on the frame and writes it
// off it. A sealed app (quitting) leaves the final write to flushSession.
func (a *App) flushTermHistoryTick() {
	a.mu.Lock()
	due, writing, tv := a.termHistDue, a.termHistWriting, a.termView
	if due && !writing && tv != nil {
		a.termHistDue, a.termHistWriting = false, true
	}
	a.mu.Unlock()
	if !due || writing || tv == nil {
		return
	}
	h := tv.History() // the surface lock; bounded by the history caps
	go func() {
		a.termHistWriteMu.Lock()
		defer a.termHistWriteMu.Unlock()
		a.mu.Lock()
		sealed := a.sealed
		a.mu.Unlock()
		if !sealed {
			_ = writeTermHistory(h)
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

// flushTermHistoryNow writes the display synchronously as the window
// closes; it follows any in-flight tick write so the newest text wins.
func (a *App) flushTermHistoryNow() {
	tv := a.termView
	if tv == nil {
		return
	}
	h := tv.History()
	a.termHistWriteMu.Lock()
	defer a.termHistWriteMu.Unlock()
	_ = writeTermHistory(h)
	a.mu.Lock()
	a.termHistSaved = time.Now()
	a.mu.Unlock()
}
