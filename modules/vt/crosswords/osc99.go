// osc99.go is the kitty desktop notification protocol (OSC 99): option scanning, multi-part d=0 assembly into Delegate callbacks; parser semantics mirror ghostty's kitty_desktop_notification.zig.

package crosswords

import (
	"encoding/base64"
	"strconv"
	"strings"
	"unicode/utf8"
)

// osc99 payload caps (ghostty MAX_PLAIN/ENCODED_PAYLOAD_BYTES).
const (
	osc99MaxPlain   = 2048
	osc99MaxEncoded = 4096
)

// osc99MaxPending caps in-flight d=0 assemblies so i= floods cannot grow the map unbounded.
const osc99MaxPending = 256

// osc99MaxReported caps ids owing a close report; over cap drops the new id like osc99MaxPending.
const osc99MaxReported = 256

// osc99MaxAssembled is kitty's assembled-body cap (limit_size, notifications.py:230): overflow truncates the tail, assembly continues.
const osc99MaxAssembled = 1024

// osc99MaxMeta caps one frame's metadata section so repeated/absurd options cannot grow memory unbounded.
const osc99MaxMeta = 16 << 10

// osc99MaxList caps the accumulated icon/type lists of one assembly.
const osc99MaxList = 64

// osc99IdlessReportID: kitty replies to id-less notifications as i=0 (notifications.py:1009).
const osc99IdlessReportID = "0"

// OSC99Notification is one assembled kitty OSC 99 notification event; the host consumes Title/Body or reacts to Close. It rides Delegate callbacks.
type OSC99Notification struct {
	ID       string
	Title    string
	Body     string
	Close    bool     // p=close; ID left the queue, Title/Body empty
	Urgency  uint8    // 0 low / 1 normal / 2 high (kitty u=)
	Occasion uint8    // 0 always / 1 invisible / 2 unfocused (kitty o=)
	Timeout  int32    // w= seconds, -1 = terminal default
	AppName  string   // f=
	Icons    []string // n= icon names in order
	Sound    string   // s=
	Types    []string // t= notification types in order
	Buttons  []string // p=buttons labels, U+2028 separated
	Focus    bool     // a=focus (default true)
	Report   bool     // a=report: app wants click-activation reports
}

// NotifySupport is what the embedder's notification surface supports, reported by p=?.
type NotifySupport struct {
	Body        bool
	Buttons     bool
	CloseEvents bool
}

// DefaultNotifySupport is the full support kitty's Linux desktop integration has.
var DefaultNotifySupport = NotifySupport{Body: true, Buttons: true, CloseEvents: true}

// SetNotifySupport installs the platform notification capabilities for p=? replies.
func (t *Crosswords) SetNotifySupport(support NotifySupport) {
	t.notifySupport = support
	t.notifySupportSet = true
}

func (t *Crosswords) effectiveNotifySupport() NotifySupport {
	if !t.notifySupportSet {
		return DefaultNotifySupport
	}
	return t.notifySupport
}

type osc99Payload uint8

const (
	osc99PayloadUnknown osc99Payload = iota
	osc99Title
	osc99Body
	osc99Close
	osc99Alive
	osc99Icon
	osc99Buttons
	osc99Query
)

func parseOsc99Payload(s string) osc99Payload {
	switch s {
	case "?":
		return osc99Query
	case "title":
		return osc99Title
	case "body":
		return osc99Body
	case "close":
		return osc99Close
	case "alive":
		return osc99Alive
	case "icon":
		return osc99Icon
	case "buttons":
		return osc99Buttons
	default:
		// the literal "query" is not the query form; anything else unknown
		return osc99PayloadUnknown
	}
}

func parseOsc99Urgency(s string) uint8 {
	switch s {
	case "0":
		return 0
	case "2":
		return 2
	default:
		return 1
	}
}

func parseOsc99Occasion(s string) uint8 {
	switch s {
	case "invisible":
		return 1
	case "unfocused":
		return 2
	default:
		return 0
	}
}

// osc99ParseIdentifier accepts alnum plus -_+. (ghostty's identifier set); anything else reads as absent.
func osc99ParseIdentifier(s string) (string, bool) {
	if s == "" {
		return "", false
	}
	for i := range len(s) {
		c := s[i]
		ok := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
			c == '-' || c == '_' || c == '+' || c == '.'
		if !ok {
			return "", false
		}
	}
	return s, true
}

// osc99Options is the parsed metadata slab (first-value-wins scalars for i/s/f; n/t are multi-value lists in order; the present bits and soundSeen mark keys seen this frame so continuations merge kitty-style instead of resetting).
type osc99Options struct {
	id, app, sound                                                                  string
	icons, types                                                                    []string
	urgency                                                                         uint8
	occasion                                                                        uint8
	timeout                                                                         int32
	urgencyPresent, occasionPresent, timeoutPresent, appPresent, closeReportPresent bool
	soundSeen                                                                       bool
	encoded                                                                         bool
	done                                                                            bool
	closeReport                                                                     bool
	focus, report                                                                   bool // the frame's a= folded onto the default set; continuations fold actionEdits onto the running set instead
	actionEdits                                                                     []osc99ActionEdit
	payload                                                                         osc99Payload
}

// osc99ActionEdit is one a= entry: the action named by focus and its add/remove sense ("-" removes).
type osc99ActionEdit struct {
	focus bool
	add   bool
}

// osc99ScanOptions mirrors ghostty Option.read over a metadata string: first value wins, unknown keys never hide a later valid pair of the same key family. Present bits ride per key so osc99Merge can tell "sent with this frame" from "sent with an earlier one".
func osc99ScanOptions(meta string) osc99Options {
	o := osc99Options{timeout: -1, sound: "system", done: true, payload: osc99Title}
	for pair := range strings.SplitSeq(meta, ":") {
		pair = strings.TrimSpace(pair)
		eq := strings.IndexByte(pair, '=')
		if eq < 0 {
			continue
		}
		key, value := strings.TrimSpace(pair[:eq]), strings.TrimSpace(pair[eq+1:])
		switch key {
		case "i":
			if v, ok := osc99ParseIdentifier(value); ok && o.id == "" {
				o.id = v
			}
		case "g":
			// icon-data ids have no consumer below the protocol layer (drop = parity)
		case "f":
			if o.app == "" {
				o.app = value
				o.appPresent = true
			}
		case "n":
			if value != "" {
				o.icons = append(o.icons, value)
			}
		case "t":
			if value != "" {
				o.types = append(o.types, value)
			}
		case "s":
			if !o.soundSeen {
				o.sound = value
				o.soundSeen = true
			}
		case "e":
			o.encoded = value == "1"
		case "d":
			o.done = value != "0"
		case "c":
			o.closeReport = value == "1"
			o.closeReportPresent = true
		case "a":
			o.actionEdits = append(o.actionEdits, osc99ScanAction(value)...)
		case "o":
			o.occasion = parseOsc99Occasion(value)
			o.occasionPresent = true
		case "u":
			o.urgency = parseOsc99Urgency(value)
			o.urgencyPresent = true
		case "p":
			if o.payload == osc99Title {
				o.payload = parseOsc99Payload(value)
			}
		case "w":
			if v, err := strconv.Atoi(value); err == nil && v >= -1 && v <= 1<<31-1 {
				o.timeout = int32(v)
				o.timeoutPresent = true
			}
		}
	}
	focus, report := true, false
	for _, e := range o.actionEdits {
		if e.focus {
			focus = e.add
		} else {
			report = e.add
		}
	}
	o.focus, o.report = focus, report
	return o
}

// osc99ScanAction parses the packed-action grammar into ordered set edits ("-" removes), kitty's union/subtract sequence (notifications.py:309-325).
func osc99ScanAction(v string) []osc99ActionEdit {
	var edits []osc99ActionEdit
	for part := range strings.SplitSeq(v, ",") {
		part = strings.TrimSpace(part)
		rest, negated := strings.CutPrefix(part, "-")
		switch rest {
		case "focus":
			edits = append(edits, osc99ActionEdit{focus: true, add: !negated})
		case "report":
			edits = append(edits, osc99ActionEdit{add: !negated})
		}
	}
	return edits
}

// osc99PayloadSizeLimit: the e= encoded form takes the wider cap.
func osc99PayloadSizeLimit(o osc99Options) int {
	if o.encoded {
		return osc99MaxEncoded
	}
	return osc99MaxPlain
}

// osc99LimitSize truncates to the first osc99MaxAssembled codepoints, kitty's limit_size on every body commit (notifications.py:417-420).
func osc99LimitSize(s string) string {
	if utf8.RuneCountInString(s) <= osc99MaxAssembled {
		return s
	}
	return string([]rune(s)[:osc99MaxAssembled])
}

// osc99IsSafeUtf8 is ghostty's isSafeUtf8 (kitty's escape-safe UTF-8): RFC 3629 valid UTF-8 with C0, DEL and C1 excluded.
func osc99IsSafeUtf8(s []byte) bool {
	for i := 0; i < len(s); {
		var r int
		if s[i] < 0x80 {
			r = int(s[i])
			i++
		} else {
			n := utf8Len(s[i])
			if n == 0 || i+n > len(s) {
				return false
			}
			r = int(s[i]&byte(0xFF>>uint(n))) << ((n - 1) * 6)
			for k := 1; k < n; k++ {
				if s[i+k]&0xC0 != 0x80 {
					return false
				}
				r |= int(s[i+k]&0x3F) << ((n - k - 1) * 6)
			}
			switch {
			case n == 2 && r < 0x80, n == 3 && r < 0x800, n == 4 && r < 0x10000:
				return false // RFC 3629 overlong form
			case r >= 0xD800 && r <= 0xDFFF, r > 0x10FFFF:
				return false // surrogate half or beyond Unicode (ghostty rides Utf8View.init, which rejects both)
			}
			i += n
		}
		switch {
		case r < 0x20, r == 0x7F, r >= 0x80 && r <= 0x9F:
			return false
		}
	}
	return true
}

func utf8Len(b byte) int {
	switch {
	case b&0xE0 == 0xC0:
		return 2
	case b&0xF0 == 0xE0:
		return 3
	case b&0xF8 == 0xF0:
		return 4
	default:
		return 0
	}
}

// osc99Assembly is one in-flight multi-part notification. It seeds the kitty defaults (create_notification_cmd: actions={focus}, timeout unset reads -1, sound unset reads "system") so mergeMetadata only moves fields a frame actually sent.
type osc99Assembly struct {
	title, body string
	buttonsText string
	urgency     uint8
	occasion    uint8
	timeout     int32
	appName     string
	icons       []string
	sound       string
	types       []string
	focus       bool
	report      bool
	closeReport bool
}

// mergeMetadata folds one frame's metadata into the assembly kitty-style (notifications.py:360-397): scalars sent with this frame override, absent fields keep what earlier frames set, icon/type lists concatenate, and a= edits fold onto the running set. Kitty's merge unions the current frame's default {focus} into the result (notifications.py:362), which forces focus back on after every continuation; that quirk is not carried — an absent a= leaves the set untouched.
func (a *osc99Assembly) mergeMetadata(opts osc99Options) {
	if opts.urgencyPresent {
		a.urgency = opts.urgency
	}
	if opts.occasionPresent {
		a.occasion = opts.occasion
	}
	if opts.timeoutPresent {
		a.timeout = opts.timeout
	}
	if opts.appPresent {
		a.appName = opts.app
	}
	if opts.soundSeen {
		a.sound = opts.sound
	}
	if opts.closeReportPresent {
		a.closeReport = opts.closeReport
	}
	if room := osc99MaxList - len(a.icons); room > 0 {
		a.icons = append(a.icons, opts.icons[:min(len(opts.icons), room)]...)
	}
	if room := osc99MaxList - len(a.types); room > 0 {
		a.types = append(a.types, opts.types[:min(len(opts.types), room)]...)
	}
	for _, e := range opts.actionEdits {
		if e.focus {
			a.focus = e.add
		} else {
			a.report = e.add
		}
	}
}

// osc99Track consumes one OSC 99 frame; drops mirror ghostty (oversize, non-RFC-3629 or unsafe UTF-8, unknown p=, base64 errors).
func (t *Crosswords) osc99Track(meta []byte, payload []byte, terminator string) {
	if len(meta) > osc99MaxMeta {
		return
	}
	opts := osc99ScanOptions(string(meta))
	if len(payload) > osc99PayloadSizeLimit(opts) || !osc99IsSafeUtf8(payload) {
		return
	}
	switch opts.payload {
	case osc99PayloadUnknown, osc99Icon:
		return
	case osc99Query:
		t.osc99Reply(t.osc99QueryReply(opts.id), terminator)
		return
	case osc99Alive:
		if opts.id == "" {
			return
		}
		t.osc99Reply("99;i="+opts.id+":p=alive;"+strings.Join(t.osc99Live, ","), terminator)
		return
	case osc99Close:
		if t.osc99Pending != nil {
			delete(t.osc99Pending, opts.id)
		}
		t.osc99Forget(opts.id)
		n := OSC99Notification{ID: opts.id, Close: true, Timeout: opts.timeout, Report: opts.closeReport}
		n.Urgency, n.Occasion, n.Focus = opts.urgency, opts.occasion, opts.focus
		t.delegate.OnOSC99Notification(n)
		return
	}
	text := string(payload)
	if opts.encoded {
		decoded, err := base64.StdEncoding.DecodeString(text)
		if err != nil {
			return
		}
		text = string(decoded)
	}
	if t.osc99Pending == nil {
		t.osc99Pending = make(map[string]*osc99Assembly)
	}
	a := t.osc99Pending[opts.id]
	if a == nil {
		if len(t.osc99Pending) >= osc99MaxPending {
			return
		}
		a = &osc99Assembly{timeout: -1, sound: "system", focus: true}
		t.osc99Pending[opts.id] = a
	}
	switch opts.payload {
	case osc99Title:
		a.title = text
	case osc99Buttons:
		a.buttonsText = osc99LimitSize(a.buttonsText + text)
	default:
		a.body = osc99LimitSize(a.body + text)
	}
	a.mergeMetadata(opts)
	if !opts.done {
		return
	}
	delete(t.osc99Pending, opts.id)
	n := OSC99Notification{
		ID: opts.id, Title: a.title, Body: a.body, Buttons: osc99SplitButtons(a.buttonsText),
		Urgency: a.urgency, Occasion: a.occasion, Timeout: a.timeout,
		AppName: a.appName, Icons: a.icons, Sound: a.sound, Types: a.types,
		Focus: a.focus, Report: a.report,
	}
	t.osc99TrackLive(n.ID, n.Report, a.closeReport)
	if a.closeReport && len(t.osc99Reported) < osc99MaxReported {
		if t.osc99Reported == nil {
			t.osc99Reported = make(map[string]bool)
		}
		key := n.ID
		if key == "" {
			key = osc99IdlessReportID
		}
		t.osc99Reported[key] = true
	}
	t.delegate.OnOSC99Notification(n)
}

// NotificationClosed writes the kitty close report (`99;i=<id>:p=close;`, notifications.py:1126-1128 with the empty close payload's trailing ';') for a host-dismissed notification, staying silent for unrequested ids; id-less notifications report as i=0 (:1009).
func (t *Crosswords) NotificationClosed(id string) {
	t.notificationClosed(id, false)
}

// NotificationClosedUntracked writes the close report with the untracked marker.
func (t *Crosswords) NotificationClosedUntracked(id string) {
	t.notificationClosed(id, true)
}

func (t *Crosswords) notificationClosed(id string, untracked bool) {
	if id == "" {
		id = osc99IdlessReportID
	}
	if !t.osc99Reported[id] {
		return
	}
	delete(t.osc99Reported, id)
	t.osc99Forget(id)
	tag := ""
	if untracked {
		tag = "untracked"
	}
	t.writePTY([]byte("\x1b]99;i=" + id + ":p=close;" + tag + "\x1b\\"))
}

// ActivateNotification answers a host activation of a displayed notification; button 0 means the notification itself.
func (t *Crosswords) ActivateNotification(id string, button int) bool {
	if id == "" {
		id = osc99IdlessReportID
	}
	info, ok := t.osc99LiveInfo[id]
	if !ok {
		return false
	}
	if !info.closeReport {
		t.osc99Forget(id)
	}
	if !info.report {
		return false
	}
	num := ""
	if button > 0 {
		num = strconv.Itoa(button)
	}
	t.writePTY([]byte("\x1b]99;i=" + id + ";" + num + "\x1b\\"))
	return true
}

func (t *Crosswords) osc99QueryReply(id string) string {
	if id == "" {
		id = osc99IdlessReportID
	}
	support := t.effectiveNotifySupport()
	kinds := "title"
	if support.Body {
		kinds += ",body"
	}
	kinds += ",?,close,icon,alive"
	if support.Buttons {
		kinds += ",buttons"
	}
	closeField := ""
	if support.CloseEvents {
		closeField = ":c=1"
	}
	return "99;i=" + id + ":p=?;a=focus,report:o=always,unfocused,invisible:u=0,1,2:p=" + kinds +
		closeField + ":w=1:s=system,silent,error,info,question,warn,warning"
}

func (t *Crosswords) osc99Reply(payload, terminator string) {
	t.writePTY([]byte("\x1b]" + payload + terminator))
}

func (t *Crosswords) osc99TrackLive(id string, report, closeReport bool) {
	if id == "" {
		return
	}
	t.osc99Forget(id)
	t.osc99Live = append(t.osc99Live, id)
	if t.osc99LiveInfo == nil {
		t.osc99LiveInfo = make(map[string]osc99LiveInfo)
	}
	t.osc99LiveInfo[id] = osc99LiveInfo{report: report, closeReport: closeReport}
	if len(t.osc99Live) > osc99MaxLive {
		dropped := t.osc99Live[0]
		copy(t.osc99Live, t.osc99Live[1:])
		t.osc99Live[len(t.osc99Live)-1] = ""
		t.osc99Live = t.osc99Live[:len(t.osc99Live)-1]
		delete(t.osc99LiveInfo, dropped)
	}
}

func (t *Crosswords) osc99Forget(id string) {
	if id == "" {
		return
	}
	for i, live := range t.osc99Live {
		if live == id {
			last := len(t.osc99Live) - 1
			copy(t.osc99Live[i:], t.osc99Live[i+1:])
			t.osc99Live[last] = ""
			t.osc99Live = t.osc99Live[:last]
			break
		}
	}
	delete(t.osc99LiveInfo, id)
}

const osc99MaxLive = 128

type osc99LiveInfo struct {
	report      bool
	closeReport bool
}

func osc99SplitButtons(text string) []string {
	if text == "" {
		return nil
	}
	parts := strings.Split(text, "\u2028")
	out := make([]string, 0, len(parts))
	for _, label := range parts {
		if label == "" {
			continue
		}
		if utf8.RuneCountInString(label) > 256 {
			label = string([]rune(label)[:256])
		}
		out = append(out, label)
		if len(out) == 8 {
			break
		}
	}
	return out
}
