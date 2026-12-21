package serow

// keymap.go binds the keymap package to the app: the resolved table the
// frame reads, the registration helpers and the editor bindings. The
// catalog, chord grammar and resolution live in internal/serow/keymap.

import (
	"sync/atomic"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/keymap"
)

// keymapState holds the app's current table.
type keymapState struct {
	km atomic.Pointer[keymap.Table]
}

// keys returns the app's current table, resolving the defaults on first
// use (a test frame may never load a config).
func (a *App) keys() *keymap.Table {
	if t := a.km.Load(); t != nil {
		return t
	}
	t := keymap.Default()
	a.km.Store(t)
	return t
}

// setKeymap installs a new resolved table.
func (a *App) setKeymap(t *keymap.Table) {
	a.km.Store(t)
	// Shortcuts are registered by the view build; a rebind must remake
	// every window or the old chords keep firing.
	a.invalidateWindows()
}

// keyOf answers one action's binding.
func (a *App) keyOf(id string) (keymap.Chord, bool) {
	return a.keys().Chord(id)
}

// onKey registers a window shortcut for an action when a key is bound.
// The same closure is recorded for the command palette whether or not a
// chord is bound: an unassigned action stays runnable by name.
func (a *App) onKey(id string, fn func()) {
	a.recordCommand(id, fn)
	ch, ok := a.keyOf(id)
	if !ok || ch.HasSecond() {
		return
	}
	ui.Shortcut(ch.Mods, ch.Key, fn)
}

// keyLabel prints an action's current chord for the UI; a disabled
// action reads "Unassigned".
func (a *App) keyLabel(id string) string {
	ch, ok := a.keyOf(id)
	if !ok {
		return "Unassigned"
	}
	return ch.String()
}

// keyHint prints an action's current chord for a tooltip; a disabled
// action leaves the hint empty so the tooltip keeps the bare verb name.
func (a *App) keyHint(id string) string {
	ch, ok := a.keyOf(id)
	if !ok {
		return ""
	}
	return ch.String()
}

// overlayKey reports that the action's chord was pressed in an overlay,
// so the overlay can close on its own toggle key.
func (a *App) overlayKey(id string, panel ui.Element, onClose func()) bool {
	ch, ok := a.keyOf(id)
	if !ok || ch.HasSecond() {
		return false
	}
	panel.OverlayShortcut(ch.Mods, ch.Key, onClose)
	return false
}

// keyParts returns a single-step action's raw binding; a disabled or
// chorded action reads zero (KeyUnknown).
func (a *App) keyParts(id string) (ui.Modifiers, ui.Key) {
	ch, ok := a.keyOf(id)
	if !ok || ch.HasSecond() {
		return 0, ui.KeyUnknown
	}
	return ch.Mods, ch.Key
}

// editorBindings returns the editor-owned actions as mygo bindings.
func (a *App) editorBindings() []editor.Binding {
	return keymap.EditorBindings(a.keys())
}
