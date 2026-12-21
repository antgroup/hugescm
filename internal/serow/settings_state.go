package serow

// settings_state.go holds the settings window and appearance-derived
// caches; the setters live in settings_apply.go.

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"

	settingsui "github.com/antgroup/hugescm/internal/serow/ui/settings"
)

// codeMapRow is one staged row of the Codepoint Map editor.
type codeMapRow struct {
	rangeText, family *ui.Signal[string]
}

// settingsState groups the settings window and appearance-derived caches.
type settingsState struct {
	settingsWin    *mygo.Window
	settingsPane   *ui.Signal[int] // the left nav's active section (0 Appearance .. 4 About)
	settingsScroll *ui.ScrollState // the island's card stack scroll, kept across page rebuilds
	profilesScroll *ui.ScrollState // the Startup pane's profile list scroll

	profileEditOpen *ui.Signal[bool]
	profileEditIdx  int
	profileName     *ui.Signal[string]
	profileShell    *ui.Signal[string]
	profileCWD      *ui.Signal[string]
	profileArgsText *ui.Signal[string]
	profileEnvText  *ui.Signal[string]
	profileIcon     *ui.Signal[string]
	profileColor    *ui.Signal[string]
	profileErr      string

	confirmRestart    *ui.Signal[bool]
	confirmProfileDel *ui.Signal[bool]
	profileDelIdx     int

	// The keymap chord editor: one action at a time.
	keyEditOpen *ui.Signal[bool]
	keyEditID   string
	keyEditText *ui.Signal[string]
	keyEditErr  string

	uiFont, codeFont                       string // the UI and code font families
	uiSize                                 UIPt   // the HIG-ladder interface size
	codeSize                               CodePt // the free code size
	zoomPct                                int    // the window content zoom in percent
	language                               string // the interface language word: auto/en/zh-CN
	processReadout                         bool   // the status bar's CPU · memory readout
	minimap                                bool   // the code minimap beside the editor
	followSystem                           bool   // the window follows the system appearance
	fixedDark                              bool   // the pinned appearance while followSystem is off
	glassOn                                bool   // the window material behind translucent surfaces
	termClipboardPolicy                    string // OSC 52 clipboard policy: off/read/write/rw
	termProgramResume                      bool   // OSC 7577 Program Resume Protocol
	termCodepointMap                       []CodepointMapEntry
	windowCols, windowRows                 int
	codeMapOpen                            *ui.Signal[bool]
	codeMapRows                            []codeMapRow
	codeMapErr                             string
	stepPtText, stepLhText, stepZoomText   settingsui.Stepper
	stepUISizeText, stepCodeSizeText       settingsui.Stepper
	stepWindowColsText, stepWindowRowsText settingsui.Stepper

	mdOptions            *markdown.Options
	mdDark               bool
	mdBase               string // the file directory the options' image loader reads
	readerTheme          *editor.Theme
	readerEdDark         bool
	diffSplit            bool
	diffIgnoreWhitespace bool // review option: compare ignoring ASCII whitespace
	hexEdTheme           *editor.Theme
	hexDark              bool

	resume *resumeStore

	cfg Config
}
