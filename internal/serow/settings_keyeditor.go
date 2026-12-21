package serow

// settings_keyeditor.go owns the chord editor's app side: staging one
// action, validating the typed chord and installing it. The dialog
// renders in internal/serow/ui/settings.

import (
	"maps"
	"strings"

	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/keymap"
)

// openKeyEditor opens the chord editor on one action.
func (a *App) openKeyEditor(id string) {
	a.ensureSettingsSignals()
	act, ok := keymap.ByID(id)
	if !ok {
		return
	}
	a.keyEditID = id
	a.keyEditErr = ""
	a.mu.Lock()
	word, set := a.cfg.Keymap[id]
	a.mu.Unlock()
	if !set {
		word = act.Default
	}
	a.keyEditText.Set(word)
	a.keyEditOpen.Set(true)
	a.invalidateSettings()
}

// saveKeyEdit validates the typed chord and installs it. restore asks for
// the shipped chord regardless of the field.
func (a *App) saveKeyEdit(restore bool) {
	act, ok := keymap.ByID(a.keyEditID)
	if !ok {
		return
	}
	word := strings.TrimSpace(a.keyEditText.Peek())
	if restore {
		word = act.Default
	}
	if word == "" && act.Editor {
		a.keyEditErr = i18n.T("Editor actions cannot be unassigned.")
		return
	}
	a.mu.Lock()
	cand := make(map[string]string, len(a.cfg.Keymap)+1)
	maps.Copy(cand, a.cfg.Keymap)
	if word == "" {
		cand[act.ID] = "" // an explicit disable
	} else if keymap.ChordsEqualConfig(word, act.Default) {
		delete(cand, act.ID) // back to the shipped chord
	} else {
		cand[act.ID] = word
	}
	a.mu.Unlock()
	km, errs := keymap.Resolve(cand)
	// Only this action's refusals block the save; a stale bad entry in
	// another row was already reported when the file loaded.
	mine := errs[:0]
	for _, err := range errs {
		if strings.Contains(err.Error(), act.ID) {
			mine = append(mine, err)
		}
	}
	errs = mine
	if len(errs) > 0 {
		msgs := make([]string, len(errs))
		for i, err := range errs {
			msgs[i] = err.Error()
		}
		a.keyEditErr = i18n.Sprintf("That shortcut could not be used: %s", strings.Join(msgs, " · "))
		return
	}
	a.mu.Lock()
	a.cfg.Keymap = cand
	a.mu.Unlock()
	a.setKeymap(km)
	a.saveSettings()
	a.keyEditOpen.Set(false)
	a.keyEditErr = ""
	// One refresh: a second bump would cancel the parity and skip the rebuild.
	a.refreshSettingWindows()
	if a.settingsWin != nil {
		a.settingsWin.Invalidate()
	}
}
