package serow

// settings_codemap.go owns the Font Fallback Map editor's app side: the
// staged row signals, validation and commit into [terminal.codepoint_map].

import (
	"strings"

	"github.com/antgroup/hugescm/internal/config"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/egoist/mygo/ui"
)

func (a *App) ensureCodeMapSignals() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.codeMapOpen == nil {
		a.codeMapOpen = ui.NewSignal(false)
	}
}

// openCodeMapEditor stages the stored mappings (one blank row when empty).
func (a *App) openCodeMapEditor() {
	a.ensureSettingsSignals()
	a.ensureCodeMapSignals()
	a.mu.Lock()
	entries := append([]CodepointMapEntry(nil), a.termCodepointMap...)
	a.codeMapRows = make([]codeMapRow, 0, len(entries)+1)
	for _, e := range entries {
		r := ui.NewSignal(e.Range)
		f := ui.NewSignal(e.Family)
		a.codeMapRows = append(a.codeMapRows, codeMapRow{rangeText: r, family: f})
	}
	if len(a.codeMapRows) == 0 {
		a.codeMapRows = append(a.codeMapRows, codeMapRow{rangeText: ui.NewSignal(""), family: ui.NewSignal("")})
	}
	a.codeMapErr = ""
	a.mu.Unlock()
	a.codeMapOpen.Set(true)
	a.refreshSettingWindows()
}

// addCodeMapRow appends a blank mapping row.
func (a *App) addCodeMapRow() {
	a.ensureCodeMapSignals()
	a.mu.Lock()
	a.codeMapRows = append(a.codeMapRows, codeMapRow{rangeText: ui.NewSignal(""), family: ui.NewSignal("")})
	a.mu.Unlock()
	a.refreshSettingWindows()
}

// delCodeMapRow removes one mapping row; the last row collapses to blank.
func (a *App) delCodeMapRow(i int) {
	a.ensureCodeMapSignals()
	a.mu.Lock()
	if i >= 0 && i < len(a.codeMapRows) {
		a.codeMapRows = append(a.codeMapRows[:i], a.codeMapRows[i+1:]...)
	}
	if len(a.codeMapRows) == 0 {
		a.codeMapRows = append(a.codeMapRows, codeMapRow{rangeText: ui.NewSignal(""), family: ui.NewSignal("")})
	}
	a.mu.Unlock()
	a.refreshSettingWindows()
}

// saveCodeMapEditor validates and commits the staged rows.
func (a *App) saveCodeMapEditor() {
	a.ensureCodeMapSignals()
	a.mu.Lock()
	rows := append([]codeMapRow(nil), a.codeMapRows...)
	a.mu.Unlock()
	out := make([]CodepointMapEntry, 0, len(rows))
	for i, r := range rows {
		rng := strings.TrimSpace(r.rangeText.Peek())
		fam := strings.TrimSpace(r.family.Peek())
		if rng == "" && fam == "" {
			continue
		}
		if _, _, ok := config.ParseCodepointRange(rng); !ok {
			a.codeMapErr = i18n.Sprintf("Map entry %d: range must be U+XXXX or U+XXXX-U+YYYY", i+1)
			a.refreshSettingWindows()
			return
		}
		if fam == "" {
			a.codeMapErr = i18n.Sprintf("Map entry %d: family must not be empty", i+1)
			a.refreshSettingWindows()
			return
		}
		out = append(out, CodepointMapEntry{Range: rng, Family: fam})
	}
	a.mu.Lock()
	a.codeMapErr = ""
	a.termCodepointMap = out
	a.mu.Unlock()
	a.codeMapOpen.Set(false)
	a.saveSettings()
	a.applyTerminalPrefs()
	a.refreshSettingWindows()
}

// cancelCodeMapEditor discards the staging.
func (a *App) cancelCodeMapEditor() {
	a.ensureCodeMapSignals()
	a.mu.Lock()
	a.codeMapErr = ""
	a.mu.Unlock()
	a.codeMapOpen.Set(false)
	a.refreshSettingWindows()
}
