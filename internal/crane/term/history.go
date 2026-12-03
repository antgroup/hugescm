package term

// history.go — the display readback and its replay: a shell's plain text
// and geometry survive a restart as a payload the new surface takes
// before the shell starts.

import (
	"os"
	"path/filepath"
	"strings"
)

const (
	// HistoryMaxLines and HistoryMaxBytes bound the replay payload: ten
	// thousand lines or eight mebibytes, whichever comes first.
	HistoryMaxLines = 10000
	HistoryMaxBytes = 8 << 20
)

// History is one shell's persisted display: the grid it was laid out at,
// the plain text of its scrollback and screen, and the cwd and shell the
// next start can return to.
type History struct {
	Cols, Rows int
	Text       string // ANSI when Styled, plain text from an old record otherwise
	Styled     bool
	Cwd        string
	Shell      string
}

// History captures the display for the next start.
func (tv *View) History() *History {
	if tv == nil || tv.Surf == nil {
		return nil
	}
	cols, rows := tv.Surf.Dims()
	h := &History{
		Cols: cols, Rows: rows,
		Text:   tv.Surf.HistorySGR(HistoryMaxLines, HistoryMaxBytes),
		Styled: true,
		Shell:  tv.spawn.Shell,
	}
	tv.oscMu.Lock()
	h.Cwd = tv.cwd
	tv.oscMu.Unlock()
	return h
}

// restoreHistory replays a saved display into the fresh surface, at the
// geometry it was laid out at, with a quiet line between it and the new
// shell's prompt.
func (tv *View) restoreHistory(h *History) {
	if h == nil || tv.Surf == nil {
		return
	}
	cols, rows := h.Cols, h.Rows
	if cols < 2 {
		cols = 2
	}
	if rows < 2 {
		rows = 2
	}
	tv.Surf.Resize(uint16(cols), uint16(rows), 0, 0)
	text := strings.TrimRight(h.Text, "\n")
	if text == "" {
		return
	}
	tv.Surf.Inject([]byte(strings.ReplaceAll(text, "\n", "\r\n") + "\r\n"))
	// The dim line marks where the saved display ends; a program reading
	// its own output may print over the line as it draws.
	tv.Surf.Inject([]byte("\x1b[90mfresh shell\x1b[0m\r\n"))
}

// restoreDir answers the cwd a restored shell starts in: the saved cwd
// when it is still an absolute directory, else the spec's.
func restoreDir(spec, saved string) string {
	if filepath.IsAbs(saved) {
		if info, err := os.Stat(saved); err == nil && info.IsDir() {
			return saved
		}
	}
	return spec
}

// restoreShell answers the shell a restored terminal starts, preferring
// the spec's unless it named none and the saved one still exists.
func restoreShell(spec, saved string) string {
	if spec != "" || saved == "" {
		return spec
	}
	if info, err := os.Stat(saved); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
		return saved
	}
	return spec
}
