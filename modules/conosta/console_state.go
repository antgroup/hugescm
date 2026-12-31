//go:build windows

package conosta

import "github.com/antgroup/hugescm/modules/vt/console"

// console_state mirrors corehost console_state + CREATE_OBJECT id records: modes, code pages, cursor, buffer size, attributes, color table, and io handle ids.

const (
	defaultConsoleWidth  = 120 // corehost default_console_size.hpp
	defaultConsoleHeight = 30
	defaultCursorSize    = 25 // Win32 cursor height %, 1-100
)

const (
	// whiteOnBlack is the 0x07 white-on-black default (corehost console_state.hpp:171).
	whiteOnBlack uint16 = 0x07
)

// objectKind classifies a USER_DEFINED descriptor.Object against the open input/output handle registries.
type objectKind uint8

const (
	kindUnknown         objectKind = iota
	kindInput                      // descriptor.Object == inputID
	kindOutput                     // descriptor.Object == outputID
	kindAlternateOutput            // descriptor.Object is an API screen buffer
)

type consoleState struct {
	// Modes (wincon.h ENABLE_* bits); defaults mirror console_state.hpp DEFAULT_*.
	// Output mode is per screen buffer; input mode is console-wide.
	inputMode        uint32
	inputPrivateMode uint32 // ENABLE_INSERT_MODE / QUICK_EDIT / EXTENDED_FLAGS / AUTO_POSITION
	mainOutputMode   uint32
	modes            privateModes // application DEC private modes mirrored for ConPTY input
	// vtDefault folds conhost's per-user VirtualTerminalLevel switch into new buffers' default mode.
	vtDefault bool

	// Code pages from GetACP()/GetOEMCP() at construction so a non-Unicode shell boots host-native.
	inputCodePage  uint32
	outputCodePage uint32

	// Cursor (corehost cursor_state).
	cursorSize    uint32 // height %, 1-100
	cursorVisible bool
	cursorPos     COORD

	// Screen-buffer metadata; the CHAR_INFO grid itself lives elsewhere.
	screenBufferSize COORD // the main buffer's extent
	windowSize       COORD // visible viewport, ≤ screenBufferSize
	viewportOrigin   COORD // ScrollPosition: the buffer row shown at the window top
	maxWindowSize    COORD
	// buffers holds API-created buffers' extents, pages, and output modes keyed by handle (main keeps screenBufferSize).
	buffers map[uintptr]bufferInfo

	// defaultAttributes is the fixed 16-color theme baseline console.SGR uses for 39/49 resets; currentAttr is the buffer's write attribute (TextBuffer::GetCurrentAttributes).
	defaultAttributes uint16
	currentAttr       uint16
	popupAttributes   uint16
	colorTable        [16]uint32 // COLORREF 0x00BBGGRR

	// Console title canonical UTF-16; originalTitle is the first title set; Get returns nonzero length so cmd skips its stale-error branch.
	title         []uint16
	originalTitle []uint16

	// Per-session attached-client table; see process_attach.go for the two-coordinate rationale.
	attach attachList

	// altBufferActive tracks the alternate screen so API→VT emits DECSET 1049 only on a real transition.
	altBufferActive bool

	// L3 font/display state (corehost console_state defaults).
	fontIndex   uint32
	fontSize    COORD
	fontFamily  uint32
	fontWeight  uint32
	faceName    []uint16
	displayMode uint32

	// DOSKEY aliases and command history (conhost defaults: 50 commands, 4 history buffers).
	aliases           []aliasEntry
	commandHistory    []string
	commandLimit      int
	historyBufferSize uint32
	historyBuffers    uint32
	historyFlags      uint32

	// Cooked-read Up/Down browsing (corehost history_browse_index/history_saved_input).
	historyBrowseIndex int // noHistorySelection when not browsing
	historySavedInput  []byte
	// ReadConsole continuation left by a truncated alias expansion (UTF-16 units).
	pendingInput []uint16

	// CREATE_OBJECT id records: handle values released to ConDrv (not owned); kindFromObject classifies descriptor.Object.
	inputID  uintptr
	outputID uintptr
	// Open handle registries (corehost condrv_objects): per-handle kind and owning Process token.
	inputIDs    map[uintptr]struct{}
	outputIDs   map[uintptr]struct{}
	handleOwner map[uintptr]uintptr
}

// defaultCodePage is UTF-8 for both directions (corehost v0.1 RUN_AS_UTF8 default; conhost itself starts on ACP/OEM).
const defaultCodePage = 65001

// newConsoleState builds corehost defaults; both console code pages start at UTF-8.
func newConsoleState() *consoleState {
	s := &consoleState{
		inputMode:          defaultInputMode,
		mainOutputMode:     defaultOutputMode,
		modes:              defaultPrivateModes(),
		inputCodePage:      defaultCodePage,
		outputCodePage:     defaultCodePage,
		cursorSize:         defaultCursorSize,
		cursorVisible:      true,
		screenBufferSize:   COORD{X: defaultConsoleWidth, Y: defaultConsoleHeight},
		windowSize:         COORD{X: defaultConsoleWidth, Y: defaultConsoleHeight},
		maxWindowSize:      COORD{X: defaultConsoleWidth, Y: defaultConsoleHeight},
		defaultAttributes:  whiteOnBlack,
		currentAttr:        whiteOnBlack,
		popupAttributes:    whiteOnBlack,
		fontSize:           COORD{X: 8, Y: 12},
		fontWeight:         400,
		faceName:           []uint16{'C', 'o', 'n', 's', 'o', 'l', 'a', 's'},
		commandLimit:       50,
		historyBufferSize:  50,
		historyBuffers:     4,
		historyBrowseIndex: noHistorySelection,
	}
	// Canonical 16-color Windows console palette in COLORREF (0x00BBGGRR).
	s.colorTable = [16]uint32{
		0x00000000, 0x00800000, 0x00008000, 0x00808000,
		0x00000080, 0x00800080, 0x00008080, 0x00c0c0c0,
		0x00808080, 0x00ff0000, 0x0000ff00, 0x00ffff00,
		0x000000ff, 0x00ff00ff, 0x0000ffff, 0x00ffffff,
	}
	return s
}

// mouseInputActive reports whether console mouse input is currently effective; quick edit suppresses it.
func (s *consoleState) mouseInputActive() bool {
	return s.inputMode&enableMouseInput != 0 && s.inputPrivateMode&enableQuickEditMode == 0
}

// bufferInfo is one API screen buffer's extent, model page, and output mode.
type bufferInfo struct {
	size COORD
	page console.Page
	mode uint32
}

func (s *consoleState) registerInputHandle(id uintptr, owner uintptr) {
	if id == 0 {
		return
	}
	if s.inputIDs == nil {
		s.inputIDs = make(map[uintptr]struct{})
	}
	if s.handleOwner == nil {
		s.handleOwner = make(map[uintptr]uintptr)
	}
	s.inputIDs[id] = struct{}{}
	s.handleOwner[id] = owner
}

func (s *consoleState) registerOutputHandle(id uintptr, owner uintptr) {
	if id == 0 {
		return
	}
	if s.outputIDs == nil {
		s.outputIDs = make(map[uintptr]struct{})
	}
	if s.handleOwner == nil {
		s.handleOwner = make(map[uintptr]uintptr)
	}
	s.outputIDs[id] = struct{}{}
	s.handleOwner[id] = owner
}

func (s *consoleState) isInputHandle(id uintptr) bool {
	if id == 0 {
		return false
	}
	if id == s.inputID {
		return true
	}
	_, ok := s.inputIDs[id]
	return ok
}

func (s *consoleState) isOutputHandle(id uintptr) bool {
	if id == 0 {
		return false
	}
	if id == s.outputID {
		return true
	}
	if _, ok := s.outputIDs[id]; ok {
		return true
	}
	_, ok := s.buffers[id]
	return ok
}

func (s *consoleState) removeHandle(id uintptr) {
	delete(s.inputIDs, id)
	delete(s.outputIDs, id)
	delete(s.handleOwner, id)
	if s.inputID == id {
		s.inputID = 0
	}
	if s.outputID == id {
		s.outputID = 0
	}
}

func (s *consoleState) handlesOwnedBy(owner uintptr) []uintptr {
	var out []uintptr
	for id, o := range s.handleOwner {
		if o == owner {
			out = append(out, id)
		}
	}
	return out
}

// apiBuffer resolves a handle to an API buffer; zero, main, and unknown handles miss.
func (s *consoleState) apiBuffer(handle uintptr) (bufferInfo, bool) {
	if handle == 0 || handle == s.outputID {
		return bufferInfo{}, false
	}
	b, ok := s.buffers[handle]
	return b, ok
}

// addBuffer records a new API buffer under its handle.
func (s *consoleState) addBuffer(handle uintptr, page console.Page, size COORD) {
	if s.buffers == nil {
		s.buffers = make(map[uintptr]bufferInfo)
	}
	s.buffers[handle] = bufferInfo{size: size, page: page, mode: s.newBufferOutputMode()}
}

// removeBuffer drops an API buffer record.
func (s *consoleState) removeBuffer(handle uintptr) { delete(s.buffers, handle) }

// sizeFor returns the addressed buffer's extent; handle 0 and non-API handles address main.
func (s *consoleState) sizeFor(handle uintptr) COORD {
	if b, ok := s.apiBuffer(handle); ok {
		return b.size
	}
	return s.screenBufferSize
}

// setSizeFor stores the addressed buffer's extent.
func (s *consoleState) setSizeFor(handle uintptr, sz COORD) {
	if b, ok := s.apiBuffer(handle); ok {
		b.size = sz
		s.buffers[handle] = b
		return
	}
	s.screenBufferSize = sz
}

// applyHostDefaults folds conhost's per-user switches into the session defaults; vtDefault is
// HKCU\Console\VirtualTerminalLevel, the global opt-in for ENABLE_VIRTUAL_TERMINAL_PROCESSING.
func (s *consoleState) applyHostDefaults(vtDefault bool) {
	s.vtDefault = vtDefault
	if vtDefault {
		s.mainOutputMode |= enableVirtualTerminalProcessing
	}
}

// newBufferOutputMode is DEFAULT_OUTPUT_MODE plus the host's VT opt-in for a new screen buffer.
func (s *consoleState) newBufferOutputMode() uint32 {
	mode := defaultOutputMode
	if s.vtDefault {
		mode |= enableVirtualTerminalProcessing
	}
	return mode
}

// pageFor maps a console handle to its model page; zero and non-API handles address main.
func (s *consoleState) pageFor(handle uintptr) console.Page {
	if b, ok := s.apiBuffer(handle); ok {
		return b.page
	}
	return console.PageMain
}

// outputModeFor returns the mode word of the buffer a handle addresses; handle 0 and non-API handles are main.
func (s *consoleState) outputModeFor(handle uintptr) uint32 {
	if b, ok := s.apiBuffer(handle); ok {
		return b.mode
	}
	return s.mainOutputMode
}

// setOutputModeFor stores the mode word on the addressed buffer.
func (s *consoleState) setOutputModeFor(handle uintptr, mode uint32) {
	if b, ok := s.apiBuffer(handle); ok {
		b.mode = mode
		s.buffers[handle] = b
		return
	}
	s.mainOutputMode = mode
}

// kindFromObject classifies descriptor.Object against the open handle registries (id 0 stays unknown).
func (s *consoleState) kindFromObject(id uintptr) objectKind {
	if id == 0 {
		return kindUnknown
	}
	if _, ok := s.buffers[id]; ok {
		return kindAlternateOutput
	}
	if id == s.outputID {
		return kindOutput
	}
	if _, ok := s.outputIDs[id]; ok {
		return kindOutput
	}
	if id == s.inputID {
		return kindInput
	}
	if _, ok := s.inputIDs[id]; ok {
		return kindInput
	}
	return kindUnknown
}

func (s *consoleState) seedProcess(pid uint32) { s.attach.seed(pid) }

// addAlias stores (or deletes, when target is empty) one DOSKEY alias.
func (s *consoleState) addAlias(e aliasEntry) { s.aliases = setAlias(s.aliases, e) }

// expandAlias replaces the first word of a cooked line with its alias target.
func (s *consoleState) expandAlias(line string) string { return expandAlias(s.aliases, line) }

// addCommand records a completed cooked line in the command history.
func (s *consoleState) addCommand(command string) {
	s.commandHistory = historyWith(s.commandHistory, command, s.commandLimit)
}

// setCommandLimit applies SetConsoleNumberOfCommands.
func (s *consoleState) setCommandLimit(limit int) {
	s.commandLimit = limit
	s.commandHistory = trimHistory(s.commandHistory, limit)
}

// noHistorySelection marks no active Up/Down browse.
const noHistorySelection = -1

// ResetHistoryBrowse drops the browse cursor and the saved in-progress input.
func (s *consoleState) ResetHistoryBrowse() {
	s.historyBrowseIndex = noHistorySelection
	s.historySavedInput = nil
}

// BreakBrowse stops browsing after an edit while keeping the edited line.
func (s *consoleState) BreakBrowse() {
	if s.historyBrowseIndex != noHistorySelection {
		s.ResetHistoryBrowse()
	}
}

// BrowseUp selects the previous command, saving the current input on first use.
func (s *consoleState) BrowseUp(current []byte) ([]byte, bool) {
	if len(s.commandHistory) == 0 {
		return nil, false
	}
	if s.historyBrowseIndex == noHistorySelection {
		s.historySavedInput = append(s.historySavedInput[:0], current...)
		s.historyBrowseIndex = len(s.commandHistory) - 1
	} else if s.historyBrowseIndex > 0 {
		s.historyBrowseIndex--
	}
	return []byte(s.commandHistory[s.historyBrowseIndex]), true
}

// BrowseDown selects the next command, then restores the saved input at the end.
func (s *consoleState) BrowseDown() ([]byte, bool) {
	if s.historyBrowseIndex == noHistorySelection {
		return nil, false
	}
	if s.historyBrowseIndex+1 < len(s.commandHistory) {
		s.historyBrowseIndex++
		return []byte(s.commandHistory[s.historyBrowseIndex]), true
	}
	saved := append([]byte(nil), s.historySavedInput...)
	s.ResetHistoryBrowse()
	return saved, true
}

func (s *consoleState) addProcessEntry(granted uintptr, pid, group uint32) {
	s.attach.add(granted, pid, group)
}

func (s *consoleState) removeProcessByGranted(granted uintptr) (uint32, bool) {
	return s.attach.removeByGranted(granted)
}

func (s *consoleState) pidList() []uint32 { return s.attach.pids() }

func (s *consoleState) pidsInGroup(group uint32) []uint32 { return s.attach.pidsInGroup(group) }

func (s *consoleState) hasGroup(group uint32) bool { return s.attach.hasGroup(group) }

func (s *consoleState) clientCount() int { return s.attach.activeCount() }
