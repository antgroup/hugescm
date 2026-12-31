// XTGETTCAP: compile-time cap table; miss is silent, TN rides host name.

package crosswords

import (
	"bytes"
	"encoding/hex"
	"sort"
)

// xtgettcapCap: hex cap-name key + full reply bytes.
type xtgettcapCap struct {
	key   string
	reply []byte
}

// xtgettcapTable: compile-time cap table, sorted for binary search.
var xtgettcapTable = []xtgettcapCap{
	// AX: SGR 39/49 default fg/bg (sgr.go 39/49)
	{"4158", []byte("\x1bP1+r4158\x1b\\")},
	// BD: DECSET ?2004 unset (PrivateBracketedPaste)
	{"4244", []byte("\x1bP1+r4244=1B5B3F323030346C\x1b\\")},
	// BE: DECSET ?2004 set (PrivateBracketedPaste)
	{"4245", []byte("\x1bP1+r4245=1B5B3F3230303468\x1b\\")},
	// Co: 256-color palette (SGR 38;5/48;5)
	{"436F", []byte("\x1bP1+r436F=323536\x1b\\")},
	// E3: CSI 3J ClearSaved (J case 3)
	{"4533", []byte("\x1bP1+r4533=1B5B334A\x1b\\")},
	// Ms: OSC 52 clipboard (case "52")
	{"4D73", []byte("\x1bP1+r4D73=5C455D35323B25703125733B25703225735C303037\x1b\\")},
	// PE: bracketed-paste wrap (surface.go Paste)
	{"5045", []byte("\x1bP1+r5045=1B5B3230317E\x1b\\")},
	// PS: bracketed-paste wrap (surface.go Paste)
	{"5053", []byte("\x1bP1+r5053=1B5B3230307E\x1b\\")},
	// Pst: OSC 7501 program-status report; the `?` probe is the support check.
	{"507374", []byte("\x1bP1+r507374=5C455D373530313B25703125735C455C5C\x1b\\")},
	// RGB: 24-bit direct color 38;2/48;2 (38/48 case 2)
	{"524742", []byte("\x1bP1+r524742=38\x1b\\")},
	// RV: DA2 query CSI > c (inter0 > c)
	{"5256", []byte("\x1bP1+r5256=1B5B3E63\x1b\\")},
	// Se: DECSCUSR 0 default (DECSCUSR case 0)
	{"5365", []byte("\x1bP1+r5365=1B5B302071\x1b\\")},
	// Setulc: SGR 58 underline color (case 58)
	{"536574756C63", []byte("\x1bP1+r536574756C63=5C455B35383A323A3A257031257B36353533367D252F25643A257031257B3235367D252F257B3235357D252625643A257031257B3235357D25262564253B6D\x1b\\")},
	// Smulx: SGR 4:1..4:5 fancy underlines (case 4 subparams)
	{"536D756C78", []byte("\x1bP1+r536D756C78=5C455B343A25703125646D\x1b\\")},
	// Ss: DECSCUSR Ps SP q (DECSCUSR dispatch)
	{"5373", []byte("\x1bP1+r5373=5C455B25703125642071\x1b\\")},
	// Su: SGR 4:1..4:5 + 58 underline color (case 4 subparams + 58)
	{"5375", []byte("\x1bP1+r5375\x1b\\")},
	// Sync: DECSET ?2026 BSU/ESU + the legacy DCS form
	{"53796E63", []byte("\x1bP1+r53796E63=5C455B3F32303236253F257031257B317D252D25746C256568253B\x1b\\")},
	// Tc: truecolor 38;2/48;2 (38/48 case 2)
	{"5463", []byte("\x1bP1+r5463\x1b\\")},
	// XM: DECSET ?1000/?1006 mouse modes (PrivateSgrMouse)
	{"584D", []byte("\x1bP1+r584D=5C455B3F313030363B31303030253F257031257B317D253D25746825656C253B\x1b\\")},
	// XR: XTVERSION query CSI > 0 q (inter0 > q)
	{"5852", []byte("\x1bP1+r5852=1B5B3E3071\x1b\\")},
	// XT: XTVERSION CSI > q + DA1/DA2
	{"5854", []byte("\x1bP1+r5854\x1b\\")},
	// am: ModeLineWrap default set
	{"616D", []byte("\x1bP1+r616D\x1b\\")},
	// bce: erase fills with template bg
	{"626365", []byte("\x1bP1+r626365\x1b\\")},
	// bel: BEL bell (Execute 0x07)
	{"62656C", []byte("\x1bP1+r62656C=07\x1b\\")},
	// bold: SGR 1 bold (sgr.go attrBold)
	{"626F6C64", []byte("\x1bP1+r626F6C64=1B5B316D\x1b\\")},
	// cbt: CSI Z back-tab (performer.go moveBackwardTabs)
	{"636274", []byte("\x1bP1+r636274=1B5B5A\x1b\\")},
	// ccc: OSC 4 palette overrides (terminal_osc.go case "4")
	{"636363", []byte("\x1bP1+r636363\x1b\\")},
	// civis: DECSET ?25 hide (PrivateShowCursor)
	{"6369766973", []byte("\x1bP1+r6369766973=1B5B3F32356C\x1b\\")},
	// clear: CSI H + CSI 2J (H/f + J ClearAll)
	{"636C656172", []byte("\x1bP1+r636C656172=1B5B481B5B324A\x1b\\")},
	// cnorm: ?12 blink off + ?25 show
	{"636E6F726D", []byte("\x1bP1+r636E6F726D=1B5B3F31326C1B5B3F323568\x1b\\")},
	// cr: CR (Execute 0x0D)
	{"6372", []byte("\x1bP1+r6372=0D\x1b\\")},
	// csr: DECSTBM (r branch)
	{"637372", []byte("\x1bP1+r637372=5C455B256925703125643B257032256472\x1b\\")},
	// cub: CSI D moveBackward
	{"637562", []byte("\x1bP1+r637562=5C455B257031256444\x1b\\")},
	// cub1: BS (Execute 0x08)
	{"63756231", []byte("\x1bP1+r63756231=08\x1b\\")},
	// cud: CSI B moveDown
	{"637564", []byte("\x1bP1+r637564=5C455B257031256442\x1b\\")},
	// cud1: LF (Execute 0x0A)
	{"63756431", []byte("\x1bP1+r63756431=0A\x1b\\")},
	// cuf: CSI C moveForward
	{"637566", []byte("\x1bP1+r637566=5C455B257031256443\x1b\\")},
	// cuf1: CSI C default
	{"63756631", []byte("\x1bP1+r63756631=1B5B43\x1b\\")},
	// cup: CSI H cursorTo (H/f)
	{"637570", []byte("\x1bP1+r637570=5C455B256925703125643B257032256448\x1b\\")},
	// cuu: CSI A moveUp
	{"637575", []byte("\x1bP1+r637575=5C455B257031256441\x1b\\")},
	// cuu1: CSI A default
	{"63757531", []byte("\x1bP1+r63757531=1B5B41\x1b\\")},
	// cvvis: ?12 blink on + ?25 show (PrivateBlinkingCursor/PrivateShowCursor)
	{"6376766973", []byte("\x1bP1+r6376766973=1B5B3F31323B323568\x1b\\")},
	// dch: CSI P deleteChars
	{"646368", []byte("\x1bP1+r646368=5C455B257031256450\x1b\\")},
	// dch1: CSI P default
	{"64636831", []byte("\x1bP1+r64636831=1B5B50\x1b\\")},
	// dim: SGR 2 dim (sgr.go attrDim)
	{"64696D", []byte("\x1bP1+r64696D=1B5B326D\x1b\\")},
	// dl: CSI M deleteLines
	{"646C", []byte("\x1bP1+r646C=5C455B25703125644D\x1b\\")},
	// dl1: CSI M default
	{"646C31", []byte("\x1bP1+r646C31=1B5B4D\x1b\\")},
	// ech: CSI X eraseChars
	{"656368", []byte("\x1bP1+r656368=5C455B257031256458\x1b\\")},
	// ed: CSI J ClearBelow (J default)
	{"6564", []byte("\x1bP1+r6564=1B5B4A\x1b\\")},
	// el: CSI K LineClearRight (K case 0)
	{"656C", []byte("\x1bP1+r656C=1B5B4B\x1b\\")},
	// el1: CSI 1K LineClearLeft (K case 1)
	{"656C31", []byte("\x1bP1+r656C31=1B5B314B\x1b\\")},
	// fd: DECSET ?1004 unset (PrivateReportFocusInOut)
	{"6664", []byte("\x1bP1+r6664=1B5B3F313030346C\x1b\\")},
	// fe: DECSET ?1004 set (PrivateReportFocusInOut)
	{"6665", []byte("\x1bP1+r6665=1B5B3F3130303468\x1b\\")},
	// fsl: OSC terminated by BEL or ST both accepted (bellTerminated)
	{"66736C", []byte("\x1bP1+r66736C=07\x1b\\")},
	// fullkbd: kitty keyboard stack: CSI >/</= u + CSI ? u (keyboard_mode.go)
	{"66756C6C6B6264", []byte("\x1bP1+r66756C6C6B6264\x1b\\")},
	// home: CSI H cursorTo(0,0) (H/f)
	{"686F6D65", []byte("\x1bP1+r686F6D65=1B5B48\x1b\\")},
	// hpa: CSI G gotoCol (G/`)
	{"687061", []byte("\x1bP1+r687061=5C455B2569257031256447\x1b\\")},
	// hs: window title OSC 0/2 (case "0","2" -> setTitle)
	{"6873", []byte("\x1bP1+r6873\x1b\\")},
	// ht: HT putTab (Execute 0x09)
	{"6874", []byte("\x1bP1+r6874=09\x1b\\")},
	// hts: ESC H setHorizontalTabstop (EscDispatch)
	{"687473", []byte("\x1bP1+r687473=1B48\x1b\\")},
	// ich: CSI @ insertBlank
	{"696368", []byte("\x1bP1+r696368=5C455B257031256440\x1b\\")},
	// ich1: CSI @ default
	{"69636831", []byte("\x1bP1+r69636831=1B5B40\x1b\\")},
	// il: CSI L insertBlankLines
	{"696C", []byte("\x1bP1+r696C=5C455B25703125644C\x1b\\")},
	// il1: CSI L default
	{"696C31", []byte("\x1bP1+r696C31=1B5B4C\x1b\\")},
	// ind: LF linefeed (Execute 0x0A)
	{"696E64", []byte("\x1bP1+r696E64=0A\x1b\\")},
	// indn: CSI S scroll-up (performer.go S; ghostty indn = CSI Ps S)
	{"696E646E", []byte("\x1bP1+r696E646E=5C455B257031256453\x1b\\")},
	// initc: OSC 4 set rgb: (case "4")
	{"696E697463", []byte("\x1bP1+r696E697463=5C455D343B25703125643B7267625C3A257032257B3235357D252A257B313030307D252F25322E32582F257033257B3235357D252A257B313030307D252F25322E32582F257034257B3235357D252A257B313030307D252F25322E32585C455C5C\x1b\\")},
	// invis: SGR 8 hidden (attrHidden)
	{"696E766973", []byte("\x1bP1+r696E766973=1B5B386D\x1b\\")},
	// kbs: key encoder sends 0x7F for backspace (modules/vt/key.go)
	{"6B6273", []byte("\x1bP1+r6B6273=7F\x1b\\")},
	// kcbt: Shift-Tab sends CSI Z (modules/vt/key.go:400 KeyTab+Shift)
	{"6B636274", []byte("\x1bP1+r6B636274=1B5B5A\x1b\\")},
	// km: app keypad ESC=/ESC> (EscDispatch)
	{"6B6D", []byte("\x1bP1+r6B6D\x1b\\")},
	// kxIN: focus-in report (surface.go FocusReport under ?1004)
	{"6B78494E", []byte("\x1bP1+r6B78494E=1B5B49\x1b\\")},
	// kxOUT: focus-out report (surface.go FocusReport under ?1004)
	{"6B784F5554", []byte("\x1bP1+r6B784F5554=1B5B4F\x1b\\")},
	// mc5i: no printer echo (host property, per ghostty)
	{"6D633569", []byte("\x1bP1+r6D633569\x1b\\")},
	// mir: insert mode shifts on write (shiftRowRight under ModeInsert)
	{"6D6972", []byte("\x1bP1+r6D6972\x1b\\")},
	// msgr: movement never alters attributes (the movers)
	{"6D736772", []byte("\x1bP1+r6D736772\x1b\\")},
	// npc: no pad chars (host property, per ghostty)
	{"6E7063", []byte("\x1bP1+r6E7063\x1b\\")},
	// oc: OSC 104 palette reset; BEL terminator
	{"6F63", []byte("\x1bP1+r6F63=1B5D31303407\x1b\\")},
	// op: SGR 39/49 defaults
	{"6F70", []byte("\x1bP1+r6F70=1B5B33393B34396D\x1b\\")},
	// rc: DECRC ESC 8 / CSI u (EscDispatch + u branch)
	{"7263", []byte("\x1bP1+r7263=1B38\x1b\\")},
	// rep: REP CSI b (b branch)
	{"726570", []byte("\x1bP1+r726570=25703125635C455B257032257B317D252D256462\x1b\\")},
	// rev: SGR 7 inverse (attrReverse)
	{"726576", []byte("\x1bP1+r726576=1B5B376D\x1b\\")},
	// ri: ESC M reverseIndex (EscDispatch)
	{"7269", []byte("\x1bP1+r7269=1B4D\x1b\\")},
	// rin: CSI T scrollDown
	{"72696E", []byte("\x1bP1+r72696E=5C455B257031256454\x1b\\")},
	// ritm: SGR 23 cancel italic (attrCancelItalic)
	{"7269746D", []byte("\x1bP1+r7269746D=1B5B32336D\x1b\\")},
	// rmacs: charset designation ESC ( B (EscDispatch charset)
	{"726D616373", []byte("\x1bP1+r726D616373=1B2842\x1b\\")},
	// rmam: DECSET ?7 unset (PrivateLineWrap)
	{"726D616D", []byte("\x1bP1+r726D616D=1B5B3F376C\x1b\\")},
	// rmcup: DECSET ?1049 leave alt (PrivateSwapScreenAndSetRestoreCursor)
	{"726D637570", []byte("\x1bP1+r726D637570=1B5B3F313034396C\x1b\\")},
	// rmir: CSI 4l insert off (NamedModeInsert)
	{"726D6972", []byte("\x1bP1+r726D6972=1B5B346C\x1b\\")},
	// rmkx: DECSET ?1 + ESC > (PrivateCursorKeys + EscDispatch)
	{"726D6B78", []byte("\x1bP1+r726D6B78=1B5B3F316C1B3E\x1b\\")},
	// rmso: SGR 27 (attrCancelReverse)
	{"726D736F", []byte("\x1bP1+r726D736F=1B5B32376D\x1b\\")},
	// rmul: SGR 24 (attrCancelUnderline)
	{"726D756C", []byte("\x1bP1+r726D756C=1B5B32346D\x1b\\")},
	// rmxx: SGR 29 (attrCancelStrike)
	{"726D7878", []byte("\x1bP1+r726D7878=1B5B32396D\x1b\\")},
	// rv: DA2 reply regex CSI > n;m;1 c (identifyTerminal)
	{"7276", []byte("\x1bP1+r7276=1B5C5B5B302D395D2B3B5B302D395D2B3B5B302D395D2B63\x1b\\")},
	// sc: DECSC ESC 7 / CSI s (EscDispatch + s branch)
	{"7363", []byte("\x1bP1+r7363=1B37\x1b\\")},
	// setab: indexed bg 40-47/100-107/48;5 (namedColorSGR + parseSGRColor)
	{"7365746162", []byte("\x1bP1+r7365746162=5C455B253F257031257B387D253C25743425703125642565257031257B31367D253C25743130257031257B387D252D2564256534383B353B2570312564253B6D\x1b\\")},
	// setaf: indexed fg 30-37/90-97/38;5 (namedColorSGR + parseSGRColor)
	{"7365746166", []byte("\x1bP1+r7365746166=5C455B253F257031257B387D253C25743325703125642565257031257B31367D253C257439257031257B387D252D2564256533383B353B2570312564253B6D\x1b\\")},
	// setrgbb: 48:2:r:g:b colon RGB (handleColonRGB)
	{"73657472676262", []byte("\x1bP1+r73657472676262=5C455B34383A323A25703125643A25703225643A25703325646D\x1b\\")},
	// setrgbf: 38:2:r:g:b colon RGB (handleColonRGB)
	{"73657472676266", []byte("\x1bP1+r73657472676266=5C455B33383A323A25703125643A25703225643A25703325646D\x1b\\")},
	// sitm: SGR 3 italic (attrItalic)
	{"7369746D", []byte("\x1bP1+r7369746D=1B5B336D\x1b\\")},
	// smacs: charset designation ESC ( 0 (EscDispatch charset)
	{"736D616373", []byte("\x1bP1+r736D616373=1B2830\x1b\\")},
	// smam: DECSET ?7 set (PrivateLineWrap)
	{"736D616D", []byte("\x1bP1+r736D616D=1B5B3F3768\x1b\\")},
	// smcup: DECSET ?1049 enter alt (PrivateSwapScreenAndSetRestoreCursor)
	{"736D637570", []byte("\x1bP1+r736D637570=1B5B3F3130343968\x1b\\")},
	// smir: CSI 4h insert (NamedModeInsert)
	{"736D6972", []byte("\x1bP1+r736D6972=1B5B3468\x1b\\")},
	// smkx: DECSET ?1 + ESC = (PrivateCursorKeys + EscDispatch)
	{"736D6B78", []byte("\x1bP1+r736D6B78=1B5B3F31681B3D\x1b\\")},
	// smso: SGR 7 (attrReverse)
	{"736D736F", []byte("\x1bP1+r736D736F=1B5B376D\x1b\\")},
	// smul: SGR 4 (attrUnderline)
	{"736D756C", []byte("\x1bP1+r736D756C=1B5B346D\x1b\\")},
	// smxx: SGR 9 strikeout (attrStrike)
	{"736D7878", []byte("\x1bP1+r736D7878=1B5B396D\x1b\\")},
	// tbc: CSI 3 g TabClearAll (g case 3)
	{"746263", []byte("\x1bP1+r746263=1B5B3367\x1b\\")},
	// tsl: OSC 2 title (case "0","2")
	{"74736C", []byte("\x1bP1+r74736C=1B5D323B\x1b\\")},
	// u6: CPR reply CSI {row};{col} R (deviceStatus 6)
	{"7536", []byte("\x1bP1+r7536=5C455B256925643B256452\x1b\\")},
	// u7: DSR 6 (deviceStatus 6)
	{"7537", []byte("\x1bP1+r7537=1B5B366E\x1b\\")},
	// u8: DA1 reply regex CSI ? n;n;...;n c (identifyTerminal)
	{"7538", []byte("\x1bP1+r7538=5C455B3F255B3B303132333435363738395D63\x1b\\")},
	// u9: DA1 CSI c (identifyTerminal)
	{"7539", []byte("\x1bP1+r7539=1B5B63\x1b\\")},
	// vpa: CSI d gotoLine
	{"767061", []byte("\x1bP1+r767061=5C455B2569257031256464\x1b\\")},
	// xenl: deferred wrap at margin (Print SetCursorShouldWrap)
	{"78656E6C", []byte("\x1bP1+r78656E6C\x1b\\")},
	// xm: SGR mouse report CSI < b;x;y M/m (surface.go mouseReport)
	{"786D", []byte("\x1bP1+r786D=5C455B3C256925703325643B25703125643B25703225643B253F25703425744D25656D253B\x1b\\")},
	// xr: XTVERSION reply regex DCS > | <text> ST (reportVersion)
	{"7872", []byte("\x1bP1+r7872=1B503E5C7C5B202D7E5D2B611B5C\x1b\\")},
}

// TerminfoCap is one capability from the XTGETTCAP table: its short name and
// decoded terminfo source value (HasValue false = boolean).
type TerminfoCap struct {
	Name     string
	Value    []byte
	HasValue bool
}

// TerminfoCaps returns every capability in the XTGETTCAP table, sorted by name.
func TerminfoCaps() []TerminfoCap {
	caps := make([]TerminfoCap, 0, len(xtgettcapTable))
	for _, e := range xtgettcapTable {
		nameRaw, err := hex.DecodeString(e.key)
		if err != nil {
			continue
		}
		prefix := "\x1bP1+r" + e.key
		body := e.reply
		if !bytes.HasPrefix(body, []byte(prefix)) || !bytes.HasSuffix(body, []byte("\x1b\\")) {
			continue
		}
		body = body[len(prefix) : len(body)-2]
		capVal := TerminfoCap{Name: string(nameRaw)}
		if len(body) > 0 && body[0] == '=' {
			val, derr := hex.DecodeString(string(body[1:]))
			if derr != nil {
				continue
			}
			capVal.Value = val
			capVal.HasValue = true
		}
		caps = append(caps, capVal)
	}
	sort.Slice(caps, func(i, j int) bool { return caps[i].Name < caps[j].Name })
	return caps
}

// xtgettcapTNKey: hex("TN"), the terminfo-entry name key.
const xtgettcapTNKey = "544E"

// maxTerminfoNameBytes bounds the terminfo name the TN reply may encode.
const maxTerminfoNameBytes = 128

// xtgettcapLookup: case-fold match on sorted table; false = miss.
func xtgettcapLookup(keyHex []byte) ([]byte, bool) {
	if i := sort.Search(len(xtgettcapTable), func(i int) bool { return foldHexCompare(xtgettcapTable[i].key, keyHex) >= 0 }); i < len(xtgettcapTable) && foldHexCompare(xtgettcapTable[i].key, keyHex) == 0 {
		return xtgettcapTable[i].reply, true
	}
	return nil, false
}

// foldHexCompare case-folds ASCII hex bytes on both sides.
func foldHexCompare(a string, b []byte) int {
	for i := 0; i < len(a) && i < len(b); i++ {
		fa, fb := a[i], b[i]
		if fa >= 'a' && fa <= 'z' {
			fa &= 0xDF
		}
		if fb >= 'a' && fb <= 'z' {
			fb &= 0xDF
		}
		if fa != fb {
			if fa < fb {
				return -1
			}
			return 1
		}
	}
	switch {
	case len(a) < len(b):
		return -1
	case len(a) > len(b):
		return 1
	}
	return 0
}

// xtgettcapTNReply: builds TN reply; empty/over-long name = unanswered.
func xtgettcapTNReply(name string) ([]byte, bool) {
	if name == "" || len(name) > maxTerminfoNameBytes {
		return nil, false
	}
	dst := make([]byte, 0, len("\x1bP1+r")+len(xtgettcapTNKey)+1+2*len(name)+len("\x1b\\"))
	dst = append(dst, "\x1bP1+r"...)
	dst = append(dst, xtgettcapTNKey...)
	dst = append(dst, '=')
	const hexu = "0123456789ABCDEF"
	for i := 0; i < len(name); i++ {
		dst = append(dst, hexu[name[i]>>4], hexu[name[i]&0x0f])
	}
	dst = append(dst, "\x1b\\"...)
	return dst, true
}

// SetTerminfoName sets the terminfo name the TN query reports.
func (t *Crosswords) SetTerminfoName(name string) { t.terminfoName = name }

// replyXTGETCAP: per-cap table replies; TN rides host-set name.
func (t *Crosswords) replyXTGETCAP(body []byte) {
	for name := range bytes.SplitSeq(body, []byte(";")) {
		if len(name) == 0 {
			continue // empty slot (trailing/double ';') - no reply element.
		}
		if foldHexCompare(xtgettcapTNKey, name) == 0 {
			if reply, ok := xtgettcapTNReply(t.terminfoName); ok {
				t.writePTY(reply)
			}
			continue
		}
		if reply, ok := xtgettcapLookup(name); ok {
			t.writePTY(reply)
		}
	}
}
