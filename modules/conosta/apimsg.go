//go:build windows

package conosta

import "unsafe"

// Console-API message layer: each USER_DEFINED body is CONSOLE_MSG_HEADER + API struct (+ trailing data), read and written in place; layouts verified against the Win64 ABI.

// consoleMsgHeader is CONSOLE_MSG_HEADER {ULONG APINumber; ULONG APIDescriptorSize}; the top byte of APINumber is the layer, the low 24 bits the API index.
type consoleMsgHeader struct {
	APINumber         uint32
	APIDescriptorSize uint32
}

// headerSize is the per-API body offset inside ioMsg.body (unsafe.Sizeof, so it cannot drift).
const headerSize = int(unsafe.Sizeof(consoleMsgHeader{}))

// Layer numbers occupy the top byte of APINumber (CONSOLE_FIRST_API_NUMBER = Layer<<24); only L1/L2/L3 are used.
const (
	consoleLayer1 uint32 = 1
	consoleLayer2 uint32 = 2
	consoleLayer3 uint32 = 3
)

// L1 API indices (CONSOLE_API_NUMBER_L1, conmsgl1.h); APINumber = (consoleLayer1<<24) | index.
const (
	consoleL1GetCP             uint32 = 0
	consoleL1GetMode           uint32 = 1
	consoleL1SetMode           uint32 = 2
	consoleL1GetNumInputEvents uint32 = 3
	consoleL1GetConsoleInput   uint32 = 4
	consoleL1ReadConsole       uint32 = 5
	consoleL1WriteConsole      uint32 = 6
	consoleL1NotifyLastClose   uint32 = 7
	consoleL1GetLangID         uint32 = 8
	consoleL1MapBitmap         uint32 = 9
)

// L2 API indices (CONSOLE_API_NUMBER_L2, conmsgl2.h); APINumber = (consoleLayer2<<24) | index.
const (
	consoleL2FillOutput               uint32 = 0
	consoleL2GenerateCtrlEvent        uint32 = 1
	consoleL2SetActiveScreenBuffer    uint32 = 2
	consoleL2FlushInputBuffer         uint32 = 3
	consoleL2SetCP                    uint32 = 4
	consoleL2GetCursorInfo            uint32 = 5
	consoleL2SetCursorInfo            uint32 = 6
	consoleL2GetScreenBufferInfo      uint32 = 7
	consoleL2SetScreenBufferInfo      uint32 = 8
	consoleL2SetScreenBufferSize      uint32 = 9
	consoleL2SetCursorPosition        uint32 = 10
	consoleL2GetLargestWindowSize     uint32 = 11
	consoleL2ScrollScreenBuffer       uint32 = 12
	consoleL2SetTextAttribute         uint32 = 13
	consoleL2SetWindowInfo            uint32 = 14
	consoleL2ReadConsoleOutputString  uint32 = 15
	consoleL2WriteConsoleInput        uint32 = 16
	consoleL2WriteConsoleOutput       uint32 = 17
	consoleL2WriteConsoleOutputString uint32 = 18
	consoleL2ReadConsoleOutput        uint32 = 19
	consoleL2GetTitle                 uint32 = 20
	consoleL2SetTitle                 uint32 = 21
)

// L3 API indices (conmsgl3.h); the console runtime serves the font/display/alias/history families like corehost.
const (
	consoleL3GetConsoleMouse         uint32 = 1
	consoleL3GetFontSize             uint32 = 3
	consoleL3GetCurrentFont          uint32 = 4
	consoleL3SetDisplayMode          uint32 = 13
	consoleL3GetDisplayMode          uint32 = 17
	consoleL3AddAlias                uint32 = 18
	consoleL3GetAlias                uint32 = 19
	consoleL3GetAliasesLength        uint32 = 20
	consoleL3GetAliasExesLength      uint32 = 21
	consoleL3GetAliases              uint32 = 22
	consoleL3GetAliasExes            uint32 = 23
	consoleL3ExpungeCommandHistory   uint32 = 24
	consoleL3SetNumberOfCommands     uint32 = 25
	consoleL3GetCommandHistoryLength uint32 = 26
	consoleL3GetCommandHistory       uint32 = 27
	consoleL3GetConsoleWindow        uint32 = 31
	consoleL3GetSelectionInfo        uint32 = 40
	consoleL3GetProcessList          uint32 = 41
	consoleL3GetHistory              uint32 = 42
	consoleL3SetHistory              uint32 = 43
	consoleL3SetCurrentFont          uint32 = 44
)

// CONSOLE_FULLSCREEN_MODE / CONSOLE_WINDOWED_MODE (wincon.h) and LF_FACESIZE.
const (
	consoleFullscreenMode uint32 = 1
	consoleWindowedMode   uint32 = 2
	lfFaceSize                   = 32
)

// CONSOLE_GETFONTSIZE_MSG {IN ULONG FontIndex; OUT COORD FontSize}.
type consoleGetFontSizeMsg struct {
	FontIndex uint32
	FontSize  COORD
}

// CONSOLE_CURRENTFONT_MSG {IN BOOLEAN MaximumWindow; IN OUT ULONG FontIndex; COORD FontSize; ULONG FontFamily; ULONG FontWeight; WCHAR FaceName[LF_FACESIZE]}.
type consoleCurrentFontMsg struct {
	MaximumWindow uint8
	_             [3]byte
	FontIndex     uint32
	FontSize      COORD
	FontFamily    uint32
	FontWeight    uint32
	FaceName      [lfFaceSize]uint16
}

// CONSOLE_GETDISPLAYMODE_MSG {OUT ULONG ModeFlags} / CONSOLE_SETDISPLAYMODE_MSG {IN ULONG dwFlags; OUT COORD ScreenBufferDimensions}.
type consoleGetDisplayModeMsg struct {
	ModeFlags uint32
}

type consoleSetDisplayModeMsg struct {
	Flags                  uint32
	ScreenBufferDimensions COORD
}

// CONSOLE_ADDALIAS_MSG / CONSOLE_GETALIAS_MSG: lengths are characters (UTF-16 units or bytes).
type consoleAddAliasMsg struct {
	SourceLength uint16
	TargetLength uint16
	ExeLength    uint16
	Unicode      uint8
	_            [1]byte
}

type consoleGetAliasMsg struct {
	SourceLength uint16
	TargetLength uint16
	ExeLength    uint16
	Unicode      uint8
	_            [1]byte
}

// Alias/history reply structs (conmsgl3.h).
type consoleAliasesLengthMsg struct {
	AliasesLength uint32
	Unicode       uint8
	_             [3]byte
}

type consoleAliasExesLengthMsg struct {
	AliasExesLength uint32
	Unicode         uint8
	_               [3]byte
}

type consoleAliasesMsg struct {
	Unicode             uint8
	_                   [3]byte
	AliasesBufferLength uint32
}

type consoleAliasExesMsg struct {
	AliasExesBufferLength uint32
	Unicode               uint8
	_                     [3]byte
}

type consoleSetNumCommandsMsg struct {
	NumCommands uint32
	Unicode     uint8
	_           [3]byte
}

type consoleHistoryLengthMsg struct {
	CommandHistoryLength uint32
	Unicode              uint8
	_                    [3]byte
}

type consoleCommandHistoryMsg struct {
	CommandBufferLength uint32
	Unicode             uint8
	_                   [3]byte
}

type consoleHistoryInfoMsg struct {
	HistoryBufferSize      uint32
	NumberOfHistoryBuffers uint32
	Flags                  uint32
}

// CONSOLE_SELECTION_INFO {flags, anchor, region} (wincon.h).
type consoleSelectionInfoMsg struct {
	Flags  uint32
	Anchor COORD
	Region smallRect
}

// CONSOLE_GETMOUSEINFO_MSG (conmsgl3.h:39-41).
type consoleMouseMsg struct {
	NumButtons uint32
}

// consoleL3GetConsoleProcessList is index 41 (conmsgl3.h); cygwin/MSYS bash polls it — the handler returns the shell's own PID as sole owner.
const consoleL3GetConsoleProcessList uint32 = 41

// NTSTATUS codes for rejected APIs, as positive uint32 (see statusNotImplemented in types.go); match corehost api_handlers.hpp NT_* values.
const (
	statusIllegalFunction  uint32 = 0xC00000AF // STATUS_ILLEGAL_FUNCTION
	statusInvalidParameter uint32 = 0xC000000D // STATUS_INVALID_PARAMETER
	statusBufferTooSmall   uint32 = 0xC0000023 // STATUS_BUFFER_TOO_SMALL
	statusNotSupported     uint32 = 0xC00000BB // STATUS_NOT_SUPPORTED → Win32 ERROR_NOT_SUPPORTED (50), NOT errno 8.
	statusAlerted          uint32 = 0x00000101 // STATUS_ALERTED: Ctrl-C ended a cooked read.
)

// Console input/output mode bits (wincon.h); the valid_* masks follow corehost SetMode validation.
const (
	enableProcessedInput       uint32 = 0x00000001
	enableLineInput            uint32 = 0x00000002
	enableEchoInput            uint32 = 0x00000004
	enableWindowInput          uint32 = 0x00000008
	enableMouseInput           uint32 = 0x00000010
	enableInsertMode           uint32 = 0x00000020
	enableQuickEditMode        uint32 = 0x00000040
	enableExtendedFlags        uint32 = 0x00000080
	enableAutoPosition         uint32 = 0x00000100
	enableVirtualTerminalInput uint32 = 0x00000200

	enableProcessedOutput           uint32 = 0x00000001
	enableWrapAtEolOutput           uint32 = 0x00000002
	enableVirtualTerminalProcessing uint32 = 0x00000004
	disableNewlineAutoReturn        uint32 = 0x00000008
	enableLvbGridWorldwide          uint32 = 0x00000010

	validInputModes = enableLineInput | enableProcessedInput | enableEchoInput |
		enableWindowInput | enableMouseInput | enableVirtualTerminalInput
	privateInputModes = enableInsertMode | enableQuickEditMode | enableExtendedFlags | enableAutoPosition
	validOutputModes  = enableProcessedOutput | enableWrapAtEolOutput |
		enableVirtualTerminalProcessing | disableNewlineAutoReturn | enableLvbGridWorldwide
)

// Default console modes, matching corehost DEFAULT_INPUT_MODE (0x17) / DEFAULT_OUTPUT_MODE (0x03).
const (
	defaultInputMode  = enableProcessedInput | enableLineInput | enableEchoInput | enableMouseInput
	defaultOutputMode = enableProcessedOutput | enableWrapAtEolOutput
)

// CD_IO_OBJECT_TYPE_* (condrv.h); GENERIC resolves to CURRENT_INPUT/CURRENT_OUTPUT from DesiredAccess.
const (
	cdObjectTypeCurrentInput  uint32 = 0x01
	cdObjectTypeCurrentOutput uint32 = 0x02
	cdObjectTypeNewOutput     uint32 = 0x03
	cdObjectTypeGeneric       uint32 = 0x04
)

// cdCreateObjectInformation is CD_CREATE_OBJECT_INFORMATION (12 bytes), carried raw in ioMsg.body for CREATE_OBJECT.
type cdCreateObjectInformation struct {
	ObjectType    uint32
	ShareMode     uint32
	DesiredAccess uint32
}

// L1 bodies (conmsgl1.h): IN/OUT fields sit in place after the header; explicit pads make each struct size match sizeof(C).

// CONSOLE_GETCP_MSG {OUT ULONG CodePage; IN BOOLEAN Output}: 4+1+3pad = 8.
type consoleGetCPMsg struct {
	CodePage uint32
	Output   uint8
	_        [3]byte
}

// CONSOLE_MODE_MSG {IN OUT ULONG Mode}: 4. GetConsoleMode + SetConsoleMode share it.
type consoleModeMsg struct {
	Mode uint32
}

// CONSOLE_GETNUMBEROFINPUTEVENTS_MSG {OUT ULONG ReadyEvents}: 4.
type consoleGetNumInputEventsMsg struct {
	ReadyEvents uint32
}

// CONSOLE_GETCONSOLEINPUT_MSG (8 bytes); the INPUT_RECORD array follows the body in the reply at body[headerSize+8:].
type consoleGetConsoleInputMsg struct {
	NumRecords uint32
	Flags      uint16
	Unicode    uint8
	_          [1]byte
}

// CONSOLE_READ_* bits (ntcon.h): NOREMOVE = peek, NOWAIT = return 0 immediately; values outside these reject with INVALID_PARAMETER.
const (
	consoleReadNoRemove uint16 = 0x0001
	consoleReadNoWait   uint16 = 0x0002
)

// CONSOLE_WRITECONSOLE_MSG (8 bytes); the text payload follows at headerSize+8.
type consoleWriteConsoleMsg struct {
	NumBytes uint32
	Unicode  uint8
	_        [3]byte
}

// CONSOLE_READCONSOLE_MSG (20 bytes): BOOLEAN×2 + USHORT then four ULONGs; natural alignment reproduces the Win64 layout.
type consoleReadConsoleMsg struct {
	Unicode         uint8
	ProcessControlZ uint8
	ExeNameLength   uint16
	InitialNumBytes uint32
	CtrlWakeupMask  uint32
	ControlKeyState uint32
	NumBytes        uint32
}

// consoleReadDataCapacity is the max text bytes a ReadConsole reply can carry: client OutputSize minus the descriptor, clamped to the local 4 KB body.
func consoleReadDataCapacity(outputSize uint32) uint32 {
	const descriptorSize = uint32(unsafe.Sizeof(consoleReadConsoleMsg{}))
	localCap := uint32(ioMsgBodySize) - uint32(headerSize) - descriptorSize
	if outputSize <= descriptorSize {
		return 0
	}
	return min(outputSize-descriptorSize, localCap)
}

// CONSOLE_GETCURSORINFO_MSG / CONSOLE_SETCURSORINFO_MSG {ULONG CursorSize; BOOLEAN Visible}: 8 bytes.
type consoleCursorInfoMsg struct {
	CursorSize uint32
	Visible    uint8
	_          [3]byte
}

// CONSOLE_SCREENBUFFERINFO_MSG: 92 bytes; COLORREF is 0x00BBGGRR, and the pad pins ColorTable at offset 28 (Win64 layout).
type consoleScreenBufferInfoMsg struct {
	Size                COORD
	CursorPosition      COORD
	ScrollPosition      COORD
	Attributes          uint16
	CurrentWindowSize   COORD
	MaximumWindowSize   COORD
	PopupAttributes     uint16
	FullscreenSupported byte
	_                   [3]byte
	ColorTable          [16]uint32
}

// CONSOLE_SETCURSORPOSITION_MSG {IN COORD CursorPosition}: 4.
type consoleSetCursorPositionMsg struct {
	CursorPosition COORD
}

// CONSOLE_GETTITLE_MSG {OUT TitleLength; IN Unicode; IN Original}: 8 bytes; TitleLength is characters for W and bytes for A, without the NUL.
type consoleGetTitleMsg struct {
	TitleLength uint32
	Unicode     uint8
	Original    uint8
	_           [2]byte
}

// CONSOLE_SETTITLE_MSG {IN Unicode}: 1 byte; a lone BOOLEAN has no padding, and the title text trails it.
type consoleSetTitleMsg struct {
	Unicode uint8
}

// CONSOLE_GETCONSOLEWINDOW_MSG {OUT HWND}: 8 bytes; must be non-NULL — cygwin bash silently fails on 0 (OpenConsole getset.cpp:1266-1274).
type consoleGetConsoleWindowMsg struct {
	Hwnd uintptr // @0 OUT
}

// CONSOLE_LANGID_MSG {OUT LANGID}: 2 bytes; return STATUS_NOT_SUPPORTED (errno 50) when the ACP is not East-Asian, never STATUS_UNSUCCESSFUL (errno 8).
type consoleLangIDMsg struct {
	LangID uint16
}

// CONSOLE_GETCONSOLEPROCESSLIST_MSG {OUT ULONG dwProcessCount}: 4 bytes; the DWORD pid array follows the body.
type consoleGetConsoleProcessListMsg struct {
	Count uint32
}

// CONSOLE_GETLARGESTWINDOWSIZE_MSG {OUT COORD Size}: 4.
type consoleGetLargestWindowSizeMsg struct {
	Size COORD
}

// CONSOLE_SETTEXTATTRIBUTE_MSG {IN USHORT Attributes}: 2.
type consoleSetTextAttributeMsg struct {
	Attributes uint16
}

// CONSOLE_CTRLEVENT_MSG {IN ULONG CtrlEvent; IN ULONG ProcessGroupId}: 8 (conmsgl2.h:47-50).
type consoleCtrlEventMsg struct {
	CtrlEvent      uint32
	ProcessGroupID uint32
}

// CONSOLE_SETCP_MSG {IN ULONG CodePage; IN BOOLEAN Output}: 8.
type consoleSetCPMsg struct {
	CodePage uint32
	Output   uint8
	_        [3]byte
}

// CONSOLE_SETSCREENBUFFERSIZE_MSG {IN COORD Size}: 4 (conmsgl2.h:79-80).
type consoleSetScreenBufferSizeMsg struct {
	Size COORD
}

// CONSOLE_FILLCONSOLEOUTPUT_MSG (16 bytes): Length is IN (requested) and OUT (written); ElementType picks char vs attribute fill.
type consoleFillOutputMsg struct {
	WriteCoord  COORD
	ElementType uint32
	Element     uint16
	_           [2]byte
	Length      uint32
}

// CONSOLE_SETWINDOWINFO_MSG; Absolute=false adds the current viewport offsets (conhost relative form, conmsgl2.h:104-107).
type consoleSetWindowInfoMsg struct {
	Absolute uint8
	Window   smallRect
}

// CONSOLE_SCROLLSCREENBUFFER_MSG: copy ScrollRectangle to DestinationOrigin through ClipRectangle, fill the vacated cells.
type consoleScrollMsg struct {
	ScrollRectangle   smallRect
	ClipRectangle     smallRect
	Clip              uint8
	Unicode           uint8
	DestinationOrigin COORD
	Fill              charInfoMsg
}

// charInfoMsg is the Win64 CHAR_INFO: {uint16 Char; uint16 Attr}, 4 bytes.
type charInfoMsg struct {
	Char uint16
	Attr uint16
}

// CONSOLE_READCONSOLEOUTPUT_MSG / WRITECONSOLEOUTPUT_MSG (conmsgl2.h:126-131): Region is IN OUT — the reply carries the clipped region served; a lone BOOLEAN leaves the struct at align 2.
type consoleRegionMsg struct {
	Region  smallRect
	Unicode uint8
}

// CONSOLE_READCONSOLEOUTPUTSTRING_MSG / WRITECONSOLEOUTPUTSTRING_MSG (conmsgl2.h:109-125): a row-major linear cell walk; NumRecords is OUT.
type consoleStringMsg struct {
	Coord      COORD
	StringType uint32
	NumRecords uint32
}

// CONSOLE_WRITECONSOLEINPUT_MSG: client INPUT_RECORDs (20 bytes each) follow the 8-byte body; Append=false prepends (conmsgl2.h:115-119).
type consoleWriteConsoleInputMsg struct {
	NumRecords uint32
	Unicode    uint8
	Append     uint8
	_          [2]byte
}
